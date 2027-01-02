package api_test

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"net/url"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/cplieger/access"
	"github.com/cplieger/access/accesswire/accesswiretest"
	"github.com/cplieger/access/account"
	"github.com/cplieger/go/core/keylock"
	"github.com/cplieger/go/core/sealed"
	"github.com/cplieger/go/health/v2"
	"github.com/cplieger/go/httpserver/v3"
	"github.com/cplieger/go/httpwire"
	"github.com/cplieger/go/httpwire/httpwiretest"
	"github.com/cplieger/go/sqlitestore"
	"github.com/cplieger/go/sqlitestore/backup"
	"github.com/cplieger/go/sqlitestore/storetest"
	"github.com/cplieger/go/storewire/backupapi"
	"github.com/cplieger/go/storewire/settingsapi"
	"github.com/cplieger/manade/internal/api"
	"github.com/cplieger/manade/internal/config"
	"github.com/cplieger/manade/internal/enrol"
	"github.com/cplieger/manade/internal/settings"
	"github.com/cplieger/manade/internal/settings/settingstest"
	"github.com/cplieger/manade/internal/signin"
	"github.com/cplieger/manade/internal/signin/signintest"
	"github.com/cplieger/manade/internal/status"
	"github.com/cplieger/manade/internal/store"
	"github.com/cplieger/manade/internal/wire"
)

// app is the API over a store of its own, with an owner who has a key.
type app struct {
	store   *store.Store
	people  *signin.Service
	api     *api.API
	watch   *status.Watch
	backups *backupapi.Calls
	// restarts counts how often somebody has asked for a backup to come back.
	restarts int
	keys     *sealed.KeyFile
	github   *gitHub
	pool     *poolNow
	names    httpserver.CredentialNames
	dir      string
	key      string
	session  string // of the owner, who has just signed in
	owner    int64
}

func newApp(t *testing.T) *app {
	t.Helper()
	a := &app{dir: t.TempDir()}
	a.start(t)
	t.Cleanup(func() {
		if err := a.stop(context.WithoutCancel(t.Context())); err != nil {
			t.Error(err)
		}
	})
	at := account.Client{Secure: true, Peer: netip.MustParseAddr("192.0.2.1"), Direct: true}
	in, err := a.people.SetupWithPassword(t.Context(), at, account.SetupPassword{
		Token: a.setupToken(t), Username: "alice@home.example", Password: access.NewSecret("a long enough passphrase"),
	})
	if err != nil || in.Pending == nil {
		t.Fatalf("the setup answers %+v, %v; want a second factor asked for", in, err)
	}
	app, err := a.people.PendingTOTPBegin(t.Context(), at, in.Pending.Ticket)
	if err != nil {
		t.Fatal(err)
	}
	made, err := a.people.PendingTOTPFinish(t.Context(), at, in.Pending.Ticket, signintest.Code(t, app.URI.Reveal(), time.Now()))
	if err != nil {
		t.Fatal(err)
	}
	a.owner, a.session = made.SignedIn.User.ID, made.SignedIn.Token.Reveal()
	a.key = a.newKey(t, "all", rightNames()...)
	return a
}

func (a *app) setupToken(t *testing.T) access.Secret {
	t.Helper()
	token, err := a.people.IssueSetupToken(t.Context(), account.OutOfBand("test"), 0)
	if err != nil {
		t.Fatal(err)
	}
	return token
}

func (a *app) newKey(t *testing.T, label string, rights ...string) string {
	t.Helper()
	k, err := a.people.CreateAPIKey(t.Context(), account.OutOfBand("test"), a.owner, account.NewKey{Label: label, Rights: rights})
	if err != nil {
		t.Fatal(err)
	}
	return k.Plaintext.Reveal()
}

func rightNames() (names []string) {
	for _, r := range signin.Rights() {
		names = append(names, r.Name)
	}
	return names
}

// start opens the store and serves the API over it, as at each start of manade.
func (a *app) start(t *testing.T) {
	t.Helper()
	log := slog.New(slog.DiscardHandler)
	var err error
	a.keys, err = sealed.OpenKeyFile(t.Context(), filepath.Join(a.dir, "keys", "key"), sealed.WithLogger(log))
	if err != nil {
		t.Fatal(err)
	}
	if a.keys.Sealer().KeyIDs().Current == "" {
		if err := a.keys.Create(t.Context()); err != nil {
			t.Fatal(err)
		}
	}
	if a.store, err = store.Open(t.Context(), a.dir, store.Options{Log: log}); err != nil {
		t.Fatal(err)
	}
	db, err := a.store.People()
	if err != nil {
		t.Fatal(err)
	}
	secrets := settings.NewSecrets(a.keys.Sealer())
	if a.people, err = signin.Open(t.Context(), &signin.Options{DB: db, Settings: a.store.SignIn(), Secrets: secrets, Log: log}); err != nil {
		t.Fatal(err)
	}
	if a.github == nil {
		a.github = &gitHub{t: t, fake: usualGitHub(t)}
	}
	a.github.open(a.store, secrets)
	if err := a.store.Serve(t.Context()); err != nil {
		t.Fatal(err)
	}
	conf, err := store.BackupConfig(a.dir, &store.Options{Log: log})
	if err != nil {
		t.Fatal(err)
	}
	conf.Open, conf.Changed = a.store.Set, func() { a.backups.Changed() }
	saved, err := backup.New(conf)
	if err == nil {
		a.backups, err = api.NewBackups(saved, &conf, &api.BackupsOn{Place: "/backups", Restart: func() { a.restarts++ }, Zone: func() *time.Location {
			zone, err := a.store.Zone(t.Context())
			if err != nil {
				t.Error(err)
			}
			return zone
		}, Note: func(ctx context.Context, by *store.Actor, act, subject string) error {
			return a.store.NoteAsked(ctx, by, act, subject)
		}, Log: log})
	}
	if err == nil {
		err = errors.Join(api.Begin(t.Context(), a.store, a.backups), a.backups.Apply(t.Context()))
	}
	if err != nil {
		t.Fatal(err)
	}
	a.pool = &poolNow{t: t, store: a.store}
	a.watch = &status.Watch{Read: func(ctx context.Context) (*status.Facts, error) {
		known, err := a.store.Overview(ctx)
		return &status.Facts{Known: &known, Pool: a.pool.Snapshot()}, err
	}}
	a.pool.Running(t.Context())
	join, err := enrol.New(&enrol.Options{
		Store: a.store, Secrets: secrets, Locks: keylock.New(strings.Compare), Record: noRecord{}, CloseHost: func(string) {}, TLSServing: func() bool { return true }, Log: log,
	})
	if err == nil {
		err = join.Start(t.Context())
	}
	if err != nil {
		t.Fatal(err)
	}
	if a.api, a.names, err = api.New(&api.Options{People: a.people, Store: a.store, Secrets: secrets, GitHub: a.github, Pool: a.pool, Joining: &joining{Enrol: join, pool: a.pool}, Log: log, KeyRate: httpserver.KeyedRate{Burst: 1000}, Status: a, Backups: a.backups, Started: ended, Version: "v0.0.0-test"}); err != nil {
		t.Fatal(err)
	}
}

func (a *app) stop(ctx context.Context) error {
	a.github.close(ctx)
	return errors.Join(a.people.Close(ctx), a.store.Close(), a.keys.Close())
}

// again is a restart of manade.
func (a *app) again(t *testing.T) {
	t.Helper()
	if err := a.stop(t.Context()); err != nil {
		t.Fatal(err)
	}
	a.start(t)
}

func (a *app) request(t *testing.T, method, path, body string) *http.Request {
	t.Helper()
	return a.by(t, a.key, method, path, body)
}

func (a *app) by(t *testing.T, key, method, path, body string) *http.Request {
	t.Helper()
	var in io.Reader = http.NoBody
	if body != "" {
		in = strings.NewReader(body)
	}
	r := httptest.NewRequestWithContext(httpserver.WithTestAuthorityCovering(t.Context(), "manade.internal", a.names), method, "https://manade.internal/api"+path, in)
	r.Header.Set("Authorization", "Bearer "+key)
	if body != "" {
		r.Header.Set("Content-Type", "application/json")
	}
	if method != http.MethodGet {
		r.Header.Set("Wire-Version", "1.0")
	}
	return r
}

// person is the request of the owner in their browser.
func (a *app) person(t *testing.T, method, path, body string) *http.Request {
	t.Helper()
	r := a.request(t, method, path, body)
	r.Header.Del("Authorization")
	r.Header.Set("Sec-Fetch-Site", "same-origin")
	for _, name := range a.names.Cookies {
		r.AddCookie(&http.Cookie{Name: name, Value: a.session})
	}
	if path != "/auth/me" {
		r.Header.Set("Account-Expect", a.serve(a.person(t, http.MethodGet, "/auth/me", "")).Header().Get("Account-Hint"))
	}
	return r
}

func (a *app) serve(r *http.Request) *httptest.ResponseRecorder {
	w := httptest.NewRecorder()
	a.api.ServeHTTP(w, r)
	return w
}

const poolBody = `{"value":{"name":"%","runner_variable":"MANADE_RUNNER","head_reserve_ms":120000,"image_refresh_ms":3600000}}`

// The guard decides each call by its right, for people and for keys.
func TestEveryCallAsksForItsRight(t *testing.T) {
	a := newApp(t)
	table, _, opts, _, err := api.Table(&api.Options{People: a.people, Store: a.store, GitHub: a.github, Backups: a.backups, Pool: a.pool})
	if err != nil {
		t.Fatal(err)
	}
	opts = append(opts, httpwire.WithSchema([]byte(`{"openapi":"3.1.0"}`)), httpwire.WithSealer(sealed.NewEphemeral()))
	table.Adapters = table.Adapters[:len(table.Adapters)-1] // the description's rows are for everybody
	httpwiretest.AccessMatrix(t, table, accesswiretest.Guard(t, signin.Rights()), accesswiretest.Credentials(t, signin.Rights()), accesswiretest.Expect, opts...)
}

// What lets a machine in or deletes jobs asks the owner for a new sign-in.
func TestWhatAsksForANewSignIn(t *testing.T) {
	a := newApp(t)
	table, _, _, _, err := api.Table(&api.Options{People: a.people, Store: a.store, GitHub: a.github, Backups: a.backups, Pool: a.pool})
	if err != nil {
		t.Fatal(err)
	}
	left := []string{"hosts.join", "runs.clear"}
	for i := range table.Endpoints {
		if table.Endpoints[i].Access.RecentAuth == httpwire.RecentFullSignIn {
			left = slices.DeleteFunc(left, func(name string) bool { return name == table.Endpoints[i].Name })
		}
	}
	if len(left) != 0 {
		t.Errorf("%q take an old sign-in", left)
	}
}

func TestEveryAnswerHasItsShape(t *testing.T) {
	a := newApp(t)
	var cases []httpwiretest.Case
	for _, c := range []struct{ row, method, path, body string }{
		{"settings.sections", http.MethodGet, "/settings/sections", ""},
		{"settings.changes", http.MethodGet, "/settings/changes", ""},
		{"settings.export", http.MethodGet, "/settings/export", ""},
		{"settings.general.get", http.MethodGet, "/settings/general", ""},
		{"settings.pool.get", http.MethodGet, "/settings/pool", ""},
		{"settings.history.get", http.MethodGet, "/settings/history", ""},
		{"settings.installation.get", http.MethodGet, "/settings/installation", ""},
		{"settings.log.get", http.MethodGet, "/settings/log", ""},
		{"settings.backups.get", http.MethodGet, "/settings/backups", ""},
		{"backups.runs", http.MethodGet, "/backups/runs", ""},
		{"backups.state", http.MethodGet, "/backups/state", ""},
		{"backups.replaced", http.MethodGet, "/backups/replaced", ""},
		{"settings.pool.save", http.MethodPut, "/settings/pool", strings.Replace(poolBody, "%", "shed", 1)},
		{"settings.pool.save.check", http.MethodPost, "/settings/pool/check", strings.Replace(poolBody, "%", "No Name", 1)},
		{"settings.log.save", http.MethodPut, "/settings/log", `{"value":{"level":"loud"}}`},
		{"document.version", http.MethodGet, "/version", ""},
	} {
		cases = append(cases, httpwiretest.Case{Row: c.row, Request: a.request(t, c.method, c.path, c.body)})
	}
	httpwiretest.Contract(t, a.api.API, cases)
}

// A save whose answer got lost is sent again, also after a restart.
func TestARepeatedSaveLandsOnce(t *testing.T) {
	a := newApp(t)
	other := a.newKey(t, "another", rightNames()...)
	first := true
	httpwiretest.Resend(t, &httpwiretest.Rewrite{
		Start: func() *httpwire.API {
			if !first {
				a.again(t)
			}
			first = false
			return a.api.API
		},
		Write:  a.request(t, http.MethodPut, "/settings/pool", strings.Replace(poolBody, "%", "shed", 1)),
		Change: a.request(t, http.MethodPut, "/settings/pool", strings.Replace(poolBody, "%", "barn", 1)),
		Reads:  []*http.Request{a.request(t, http.MethodGet, "/settings/pool", ""), a.request(t, http.MethodGet, "/settings/changes", "")},
		Other: func(r *http.Request) *http.Request {
			r = r.Clone(r.Context())
			r.Header.Set("Authorization", "Bearer "+other)
			return r
		},
	})
}

// The question before a save says what the save says.
func TestTheCheckSaysWhatTheSaveSays(t *testing.T) {
	for section, bodies := range map[string][]string{
		"pool": {strings.Replace(poolBody, "%", "shed", 1), strings.Replace(poolBody, "%", "No Name", 1), `{"value":{"name":"shed","runner_variable":"GITHUB_X","head_reserve_ms":0,"image_refresh_ms":1}}`},
		// 192.168.1.10 is no machine's, and an address is no port.
		"installation": {`{"value":{"host_address":"192.168.1.10:7464"}}`, `{"value":{"host_address":"192.168.1.10"}}`, `{"value":{"host_address":""}}`},
		"history":      {`{"value":{"runs_days":30,"evidence_days":7,"evidence_of_all":true,"journal_days":400}}`, `{"value":{"runs_days":3,"evidence_days":401,"evidence_of_all":false,"journal_days":400}}`},
		"general":      {`{"value":{"time_zone":"Europe/Paris"}}`, `{"value":{"time_zone":"Nowhere/Else"}}`, `{"value":{"time_zone":"Local"}}`, `{"value":{"time_zone":""}}`},
		"log":          {`{"value":{"level":"warn","format":"text"}}`, `{"value":{"level":"warn","format":""}}`},
	} {
		for i, body := range bodies {
			t.Run(section+string(rune('a'+i)), func(t *testing.T) {
				a := newApp(t)
				tag := tagOf(t, a.serve(a.request(t, http.MethodGet, "/settings/"+section, "")))
				save := a.request(t, http.MethodPut, "/settings/"+section, body)
				save.Header.Set("If-Match", `"`+tag+`"`)
				httpwiretest.Check(t, a.api.API, save)
			})
		}
	}
}

func tagOf(t *testing.T, w *httptest.ResponseRecorder) string {
	t.Helper()
	_, rest, ok := strings.Cut(w.Body.String(), `"tag":"`)
	tag, _, _ := strings.Cut(rest, `"`)
	if !ok || w.Code != http.StatusOK {
		t.Fatalf("answered %d %s, want a section with its tag", w.Code, w.Body)
	}
	return tag
}

// saved puts set into the store as the settings' tables of machines and kinds of job.
func (a *app) saved(t *testing.T, change func(*config.Settings)) {
	t.Helper()
	if err := a.store.Edit(t.Context(), "test", func(set *config.Settings) error { change(set); return nil }); err != nil {
		t.Fatal(err)
	}
}

// written changes a machine and a kind of job, so that a file holds both.
func written(s *config.Settings) {
	h, p := s.Hosts["default"], s.Profiles["default"]
	h.DNS, p.MaxRunners = h.DNS[:1], 5
	s.Hosts["default"], s.Profiles["default"] = h, p
}

func (a *app) export(t *testing.T) map[string]any {
	t.Helper()
	out := a.serve(a.request(t, http.MethodGet, "/settings/export", ""))
	var file map[string]any
	if err := json.Unmarshal(out.Body.Bytes(), &file); err != nil || out.Code != http.StatusOK {
		t.Fatalf("export answered %d %s", out.Code, out.Body)
	}
	return file
}

func (a *app) bring(t *testing.T, file map[string]any) *httptest.ResponseRecorder {
	t.Helper()
	b, err := json.Marshal(file)
	if err != nil {
		t.Fatal(err)
	}
	return a.serve(a.request(t, http.MethodPost, "/settings/import", string(b)))
}

// A file that changes two sections has a line for each in the journal, and each leads to its own
// change in the history of the settings.
func TestAFileHasALineForEachSectionItChanges(t *testing.T) {
	a := newApp(t)
	file := a.export(t)
	sections := file["sections"].(map[string]any)
	sections["general"] = map[string]any{"time_zone": "Europe/Paris"}
	sections["pool"] = map[string]any{"name": "manade", "runner_variable": "RUNNER", "head_reserve_ms": 120_000, "image_refresh_ms": 3_600_000}
	if w := a.bring(t, file); w.Code != http.StatusOK {
		t.Fatalf("the file was refused: %d %s", w.Code, w.Body)
	}
	changed := map[string]string{}
	for _, c := range want[httpwire.List[settingsapi.Change]](t, a.serve(a.request(t, http.MethodGet, "/settings/changes", "")), http.StatusOK).Items {
		changed[c.Section] = fmt.Sprint(c.ID)
	}
	lines := a.journal(t)
	for _, section := range []string{"general", "pool"} {
		if line := "alice@home.example (API key all): settings_saved " + section + " map[change:" + changed[section] + "]"; !slices.Contains(lines, line) {
			t.Errorf("the journal is %q, want %q", lines, line)
		}
	}
	if len(lines) != 2 {
		t.Errorf("the journal is %q, want two lines", lines)
	}
}

// A file that takes a machine away takes its key and its join code with it.
func TestAFileThatTakesAMachineAwayTakesItsKey(t *testing.T) {
	a := newApp(t)
	a.saved(t, func(s *config.Settings) { s.Hosts["nas"] = s.Hosts["default"] })
	if err := a.store.UpdateEnrol(t.Context(), func(e *store.EnrolTx) error {
		return errors.Join(
			e.PutPin(&store.Pin{Name: "nas", EnrolledAt: time.Now(), Key: []byte("key")}), e.PutPin(&store.Pin{Name: "default", EnrolledAt: time.Now(), Key: []byte("key")}),
			e.PutJoin([]byte("hash"), &store.Join{Name: "nas", CreatedAt: time.Now(), ExpiresAt: time.Now().Add(time.Hour)}),
		)
	}); err != nil {
		t.Fatal(err)
	}
	file := a.export(t)
	delete(file["sections"].(map[string]any)["hosts"].(map[string]any), "nas")
	if w := a.bring(t, file); w.Code != http.StatusOK {
		t.Fatalf("the file was refused: %d %s", w.Code, w.Body)
	}
	if err := a.store.ViewEnrol(t.Context(), func(v *store.EnrolView) error {
		_, gone, err1 := v.Pin("nas")
		waits, err2 := v.PendingJoin("nas", time.Now())
		_, stays, err3 := v.Pin("default")
		if gone || waits || !stays {
			t.Errorf("after the file nas has a key: %v, and a join code: %v, and default its key: %v; want only the last", gone, waits, stays)
		}
		return errors.Join(err1, err2, err3)
	}); err != nil {
		t.Fatal(err)
	}
}

// Before a file comes in, a page asks what it would change. The answer changes nothing, and a
// yes to it does not count any more once somebody has saved something else.
func TestAFileIsCheckedBeforeItComesIn(t *testing.T) {
	a := newApp(t)
	a.saved(t, func(s *config.Settings) { written(s); s.Hosts["nas"] = s.Hosts["default"]; s.History.Runs = 120 })
	file := a.export(t)
	sections := file["sections"].(map[string]any)
	delete(sections["hosts"].(map[string]any), "nas")
	sections["history"].(map[string]any)["runs_days"] = 60
	b, err := json.Marshal(file)
	if err != nil {
		t.Fatal(err)
	}
	check := func() (says settingsapi.CheckedFile) {
		t.Helper()
		w := a.serve(a.request(t, http.MethodPost, "/settings/import/check", string(b)))
		if err := json.Unmarshal(w.Body.Bytes(), &says); err != nil || w.Code != http.StatusOK {
			t.Fatalf("the check answered %d %s", w.Code, w.Body)
		}
		return says
	}
	changes := func() string {
		return a.serve(a.request(t, http.MethodGet, "/settings/changes", "")).Body.String()
	}
	before := changes()
	says := check()
	if now := changes(); now != before {
		t.Errorf("the check stands in the history: %s", now)
	}
	if len(says.Changed["hosts"]) == 0 || !slices.Contains(says.Changed["history"], "runs_days") || len(says.Changed) != 2 {
		t.Errorf("the check names %v, want the machines and the days of the history", says.Changed)
	}
	if now, err := a.store.Settings(t.Context()); err != nil || now.Settings.History.Runs != 120 || len(now.Settings.Hosts) != 2 {
		t.Errorf("after the check the settings are %d days and %d machines, %v; want them as they were", now.Settings.History.Runs, len(now.Settings.Hosts), err)
	}
	a.saved(t, func(s *config.Settings) { s.History.Runs = 121 })
	bring := func(tag string) *httptest.ResponseRecorder {
		return a.serve(a.request(t, http.MethodPost, "/settings/import?tag="+url.QueryEscape(tag), string(b)))
	}
	if w := bring(says.Tag); w.Code == http.StatusOK || !strings.Contains(w.Body.String(), "stale_version") {
		t.Errorf("a yes from before another save answers %d %s, want stale_version", w.Code, w.Body)
	}
	if w := bring(check().Tag); w.Code != http.StatusOK {
		t.Errorf("a yes to what it says now answers %d %s", w.Code, w.Body)
	}
	if now, err := a.store.Settings(t.Context()); err != nil || now.Settings.History.Runs != 60 || len(now.Settings.Hosts) != 1 {
		t.Errorf("after the file the settings are %d days and %d machines, %v; want 60 and 1", now.Settings.History.Runs, len(now.Settings.Hosts), err)
	}
}

// A machine takes its part of the settings in one piece of at most 1 MiB. A file with
// kinds of job alone can break that too.
func TestAFileWithMoreThanAMachineTakesIsRefused(t *testing.T) {
	a := newApp(t)
	a.saved(t, written)
	file := a.export(t)
	sections := file["sections"].(map[string]any)
	delete(sections, "hosts")
	kinds := sections["profiles"].(map[string]any)
	usual, err := json.Marshal(kinds["default"])
	if err != nil {
		t.Fatal(err)
	}
	var folders []map[string]any
	for i := range 60 {
		folders = append(folders, map[string]any{"source": strings.Repeat("s", 60), "target": "/" + strings.Repeat("t", 200) + "/" + strconv.Itoa(i), "read_only": false})
	}
	for i := range 60 {
		var kind map[string]any
		if err := json.Unmarshal(usual, &kind); err != nil {
			t.Fatal(err)
		}
		kind["access"], kind["container"].(map[string]any)["mounts"] = []string{"github:1"}, folders
		kinds["k"+strconv.Itoa(i)] = kind
	}
	w := a.bring(t, file)
	if w.Code == http.StatusOK || !strings.Contains(w.Body.String(), "part_too_large") {
		t.Errorf("answered %d %s, want the kinds of job refused as too much for the machine", w.Code, w.Body.String()[:min(w.Body.Len(), 400)])
	}
}

// A file of settings can do nothing that whoever brings it could not do by hand.
func TestAFileOfSettingsNeedsEveryRightInIt(t *testing.T) {
	a := newApp(t)
	a.saved(t, func(s *config.Settings) { written(s); s.History.Runs = 120 })
	out := a.serve(a.request(t, http.MethodGet, "/settings/export", ""))
	if out.Code != http.StatusOK {
		t.Fatalf("export answered %d %s", out.Code, out.Body)
	}
	file := out.Body.String()
	paused := strings.Replace(file, `"accepting": true`, `"accepting": false`, 1)
	longer := strings.Replace(paused, `"runs_days": 120`, `"runs_days": 121`, 1) // it deletes nothing of the history
	paused = strings.Replace(paused, `"runs_days": 120`, `"runs_days": 60`, 1)
	if longer == file || paused == longer {
		t.Fatalf("the file holds no machine that takes jobs, or no history: %s", file)
	}
	for _, without := range []string{access.RightSettings, access.RightCommands, access.RightConnections, signin.RightRunners, signin.RightHistory, signin.RightJobs} {
		key := a.newKey(t, "no "+without, slices.DeleteFunc(rightNames(), func(r string) bool { return r == without })...)
		if w := a.serve(a.by(t, key, http.MethodPost, "/settings/import", paused)); w.Code != http.StatusForbidden {
			t.Errorf("without %q the file was taken: %d %s", without, w.Code, w.Body)
		}
	}
	if w := a.serve(a.by(t, a.newKey(t, "deletes nothing", slices.DeleteFunc(rightNames(), func(r string) bool { return r == signin.RightHistory })...), http.MethodPost, "/settings/import", longer)); w.Code != http.StatusOK {
		t.Errorf("a file that deletes nothing asks for the right to delete: %d %s", w.Code, w.Body)
	}
	if now, err := a.store.Settings(t.Context()); err != nil || now.Settings.History.Runs != 121 {
		t.Errorf("the history stays %d days after a file with 121, %v", now.Settings.History.Runs, err)
	}
	if w := a.serve(a.request(t, http.MethodPost, "/settings/import", paused)); w.Code != http.StatusOK {
		t.Fatalf("with every right the file was refused: %d %s", w.Code, w.Body)
	}
	if now, err := a.store.Settings(t.Context()); err != nil || now.Settings.Hosts["default"].Accepting {
		t.Errorf("the machine takes jobs after the file, %v; want it paused", err)
	}
}

// A shorter time deletes what is older, so it takes the right to delete that too.
func TestAShorterHistoryNeedsTheRightToDelete(t *testing.T) {
	a := newApp(t)
	const body = `{"value":{"runs_days":%d,"evidence_days":%d,"evidence_of_all":false,"journal_days":%d}}` // 90, 7 and 400 at first
	sets, deletes := a.newKey(t, "sets", access.RightView, access.RightSettings), a.newKey(t, "deletes", access.RightView, access.RightSettings, signin.RightHistory)
	save := func(key string, runs, evidence, journal int) *httptest.ResponseRecorder {
		r := a.by(t, key, http.MethodPut, "/settings/history", fmt.Sprintf(body, runs, evidence, journal))
		r.Header.Set("If-Match", `"`+tagOf(t, a.serve(a.by(t, key, http.MethodGet, "/settings/history", "")))+`"`)
		return a.serve(r)
	}
	for _, days := range [][3]int{{89, 7, 400}, {90, 6, 400}, {90, 7, 399}, {400, 30, 399}} {
		refused(t, save(sets, days[0], days[1], days[2]), http.StatusForbidden, "right_missing")
	}
	if w := save(sets, 91, 8, 401); w.Code != http.StatusOK {
		t.Errorf("a longer time answers %d %s, want it saved", w.Code, w.Body)
	}
	if w := save(deletes, 30, 7, 400); w.Code != http.StatusOK {
		t.Errorf("a shorter time with the right answers %d %s, want it saved", w.Code, w.Body)
	}
}

// Whoever makes the history shorter hears how much goes, and has a day to think again.
func TestAShorterHistoryGoesADayLater(t *testing.T) {
	a := newApp(t)
	now := time.Now()
	old := now.Add(-60 * 24 * time.Hour).UTC().Truncate(time.Millisecond)
	if err := a.store.UpdateHistory(t.Context(), func(h *store.HistoryTx) error {
		return h.PutRun(&store.Run{ID: 1, SeenAt: old, EndedAt: old})
	}); err != nil {
		t.Fatal(err)
	}
	const body = `{"value":{"runs_days":30,"evidence_days":7,"evidence_of_all":false,"journal_days":400}}`
	if w := a.serve(a.person(t, http.MethodPost, "/settings/history/check", body)); w.Code != http.StatusOK ||
		!strings.Contains(w.Body.String(), `"count":1`) || !strings.Contains(w.Body.String(), `"oldest_at":"`+old.Format("2006-01-02T15:04:05")) {
		t.Errorf("the check answers %d %s, want one job that goes and how old it is", w.Code, w.Body)
	}
	tag := tagOf(t, a.serve(a.person(t, http.MethodGet, "/settings/history", "")))
	r := a.person(t, http.MethodPut, "/settings/history", body)
	r.Header.Set("If-Match", `"`+tag+`"`)
	if w := a.serve(r); w.Code != http.StatusOK {
		t.Fatalf("the save answers %d %s", w.Code, w.Body)
	}
	kept := func() bool {
		if err := a.store.Retain(t.Context(), &store.Retention{Runs: now.Add(-30 * 24 * time.Hour)}); err != nil {
			t.Fatal(err)
		}
		_, _, found, err := a.store.Run(t.Context(), 1)
		if err != nil {
			t.Fatal(err)
		}
		return found
	}
	if !kept() {
		t.Error("the old job goes at once")
	}
	if err := a.store.DB().Save(t.Context(), func(ctx context.Context, tx *sqlitestore.Tx) error {
		_, err := tx.ExecContext(ctx, `update settingsapi_shorter set saved_at = ?`, now.Add(-settingsapi.SpareTime-time.Minute).UnixMilli())
		return err
	}); err != nil {
		t.Fatal(err)
	}
	if kept() {
		t.Error("the old job stays though the day is over")
	}
}

// After a restore the settings wait for somebody to confirm them, and the pool hears of it.
func TestSomebodyConfirmsTheSettings(t *testing.T) {
	a := newApp(t)
	waits := func() bool {
		return slices.ContainsFunc(want[wire.StatusView](t, a.serve(a.request(t, http.MethodGet, "/status", "")), http.StatusOK).Conditions.Conditions, func(c httpwire.Condition[status.ConditionCode]) bool {
			return c.Code == "settings_unconfirmed" || c.Code == "jobs_held"
		})
	}
	if waits() {
		t.Error("a new manade waits for its settings to be confirmed")
	}
	settingstest.Unconfirm(t, a.store.DB())
	if err := errors.Join(a.store.NoteAsked(t.Context(), &store.Actor{Kind: store.ActorPerson, ID: "1"}, "tested", "nas"), api.Begin(t.Context(), a.store, a.backups)); err != nil {
		t.Fatal(err)
	}
	if !waits() {
		t.Error("the status does not say that the settings wait to be confirmed")
	}
	told := a.pool.asked
	confirm := func(tag string) *httptest.ResponseRecorder {
		r := a.person(t, http.MethodPost, "/settings/confirm", "")
		r.Header.Set("If-Match", `"`+tag+`"`)
		return a.serve(r)
	}
	read := func() string {
		return tagOf(t, a.serve(a.person(t, http.MethodGet, "/settings/sections", "")))
	}
	seen := read()
	a.saved(t, func(s *config.Settings) { s.History.Runs-- })
	refused(t, confirm(seen), http.StatusPreconditionFailed, "stale_version")
	if w := confirm(read()); w.Code != http.StatusNoContent {
		t.Fatalf("confirming answers %d %s", w.Code, w.Body)
	}
	if waits() || a.pool.asked == told {
		t.Errorf("after it the settings wait: %v, and the pool was asked %d times; want them to count and the pool to hear of it", waits(), a.pool.asked-told)
	}
}

// Whoever read a machine before somebody brought a file saves nothing over it.
func TestAFileChangesTheTagOfWhatItChanges(t *testing.T) {
	a := newApp(t)
	a.saved(t, func(s *config.Settings) { written(s); s.Hosts["nas"] = s.Hosts["default"] })
	changed, same := a.host(t, "default").Tag, a.host(t, "nas").Tag
	file := a.export(t)
	file["sections"].(map[string]any)["hosts"].(map[string]any)["default"].(map[string]any)["accepting"] = false
	if w := a.bring(t, file); w.Code != http.StatusOK {
		t.Fatalf("the file was refused: %d %s", w.Code, w.Body)
	}
	refused(t, a.serve(a.tagged(t, http.MethodPut, "/hosts/default", changed, `{"value":{`+usualNetwork+`}}`)), http.StatusPreconditionFailed, "stale_version")
	if got := a.host(t, "nas").Tag; got != same {
		t.Errorf("the tag of a machine that the file left as it was is %q, was %q", got, same)
	}
}

// Now answers what is wrong by the store and the pool of the test.
func (a *app) Now(ctx context.Context) ([]health.Condition, map[string][]string) {
	return a.watch.Now(ctx)
}

// A save that the disk refuses counts, also one that a library makes for a call.
func TestASaveOverTheAPIThatTheDiskRefuses(t *testing.T) {
	a := newApp(t)
	was := want[settingsapi.View[config.Pool]](t, a.serve(a.request(t, http.MethodGet, "/settings/pool", "")), http.StatusOK)
	storetest.RefuseSaves(t, a.store.DB(), sqlitestore.ErrFull)
	if w := a.serve(a.tagged(t, http.MethodPut, "/settings/pool", was.Tag, strings.Replace(poolBody, "%", "shed", 1))); w.Code < http.StatusInternalServerError {
		t.Errorf("saved on a full disk: %d %s", w.Code, w.Body)
	}
	if files, err := a.store.Files(t.Context()); err != nil || files["manade"].Failed != 1 || files["manade"].FailingSince.IsZero() {
		t.Errorf("the files are %+v, %v; want one save counted that failed", files, err)
	}
}
