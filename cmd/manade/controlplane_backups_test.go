package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"
	"net/netip"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/cplieger/access"
	"github.com/cplieger/access/account"
	"github.com/cplieger/go/core/sealed"
	"github.com/cplieger/go/httpwire"
	"github.com/cplieger/go/sqlitestore/backup"
	"github.com/cplieger/go/storewire/backupapi"
	"github.com/cplieger/go/storewire/settingsapi"
	"github.com/cplieger/manade/internal/api"
	"github.com/cplieger/manade/internal/config"
	"github.com/cplieger/manade/internal/enrol"
	"github.com/cplieger/manade/internal/settings"
	"github.com/cplieger/manade/internal/signin"
	"github.com/cplieger/manade/internal/signin/signintest"
	"github.com/cplieger/manade/internal/status"
	"github.com/cplieger/manade/internal/store"
	"github.com/cplieger/manade/internal/wire"
)

// variable reads the runner variable that the settings below dataDir have, after it has
// changed it to the one given, where one is.
func variable(t *testing.T, dataDir, to string) (now string) {
	t.Helper()
	st, err := store.Open(t.Context(), dataDir, store.Options{Log: slog.New(slog.DiscardHandler)})
	if err != nil {
		t.Fatal(err)
	}
	defer func() {
		if err := st.Close(); err != nil {
			t.Error(err)
		}
	}()
	if to != "" {
		if err := st.Edit(t.Context(), "test", func(set *config.Settings) error { set.Pool.RunnerVariable = to; return nil }); err != nil {
			t.Fatal(err)
		}
	}
	s, err := st.Settings(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	return s.Settings.Pool.RunnerVariable
}

// aBackup starts the control plane over dataDir until both files have their backup, and
// answers what brings that back, and its names.
func aBackup(t *testing.T, dataDir string) (*copies, []string) {
	t.Helper()
	t.Setenv("DATA_DIR", dataDir)
	useSocket(t)
	saved, err := newCopies(dataDir, &store.Options{Log: slog.New(slog.DiscardHandler)})
	if err != nil {
		t.Fatal(err)
	}
	out, stop := startControlPlane(t)
	makeOwner(t, out, dataDir)
	for wait := time.Now().Add(30 * time.Second); strings.Count(out.String(), "backup.made") < 2; time.Sleep(50 * time.Millisecond) {
		if time.Now().After(wait) {
			t.Fatalf("no backup of each file after 30 seconds: %s", out)
		}
	}
	if code := stop(); code != 0 {
		t.Fatalf("the control plane ended with %d", code)
	}
	f, err := saved.List(t.Context())
	if err != nil || len(f.Backups) != 2 {
		t.Fatalf("the backups are %+v, %v; want one of each file", f, err)
	}
	var names []string
	for _, b := range f.Backups {
		names = append(names, b.Name)
	}
	return saved, names
}

// makeOwner makes alice the owner of the control plane whose log out is, and answers her
// browser.
func makeOwner(t *testing.T, out *syncBuffer, dataDir string) *caller {
	t.Helper()
	code, _ := onTheServer(t, out, "setup-token")
	person, _ := ports(t, out, dataDir)
	person.twoFactors(t, person.call(t, http.MethodPost, "/api/auth/setup/password", map[string]string{"username": "alice@home.example", "password": "a long enough passphrase", "token": code}, "Account-Expect", ""))
	return person
}

// On a day on which nobody can sign in, a script can go on making backups, and none of the good
// ones goes for it.
func TestNoBackupGoesWhileNobodyCanSignIn(t *testing.T) {
	for name, tc := range map[string]struct {
		away         string
		gone, closed bool
		want         int
	}{
		"all is well":             {want: 3},
		"the key file is missing": {away: "key_file_missing", gone: true, want: 5},
		"the key file is gone":    {gone: true, want: 5},
		"the API is closed":       {closed: true, want: 5},
	} {
		t.Run(name, func(t *testing.T) {
			dir, o := t.TempDir(), store.Options{Log: slog.New(slog.DiscardHandler)}
			st, err := store.Open(t.Context(), dir, o)
			if err != nil {
				t.Fatal(err)
			}
			defer st.Close()
			saved, err := newCopies(dir, &o)
			if err != nil {
				t.Fatal(err)
			}
			saved.opened(t.Context(), st, o.Log)
			key := filepath.Join(dir, "manade.key")
			if !tc.gone {
				if err := os.WriteFile(key, []byte("a key"), 0o600); err != nil {
					t.Fatal(err)
				}
			}
			saved.keys.Store((&keyFile{KeyFile: &sealed.KeyFile{}, away: status.KeyFile{Code: tc.away, Path: key}}).known())
			saved.signsIn.Store(new(func() bool { return !tc.closed }))
			for range 5 {
				if _, err := saved.Run(t.Context(), backup.ByKey, "a script"); err != nil {
					t.Fatal(err)
				}
			}
			f, err := saved.List(t.Context())
			if err != nil || len(f.Backups) != 2*tc.want {
				t.Errorf("%d files stay, %v; want %d of each", len(f.Backups), err, tc.want)
			}
		})
	}
}

// The accounts were lost, a backup is back, and nobody has set manade up again. The nights go
// on, and none of the good backups goes for them.
func TestNoBackupGoesBeforeTheSetupAfterARestore(t *testing.T) {
	dir, log := t.TempDir(), slog.New(slog.DiscardHandler)
	saved, names := aBackup(t, dir)
	if err := errors.Join(resetStore("accounts"), saved.Ask(t.Context(), backup.Choice{Names: names, Who: "alice"}), saved.CarryOut(t.Context())); err != nil {
		t.Fatal(err)
	}
	st, err := store.Open(t.Context(), dir, store.Options{Log: log})
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	saved.opened(t.Context(), st, log)
	run, secrets := &cpRun{cfg: &config.ControlPlane{DataDir: dir, Addr: "127.0.0.1:0", PlainAddr: "127.0.0.1:0"}, log: log}, settings.NewSecrets(sealed.NewEphemeral())
	source, err := newFeed(run, st, secrets)
	if err != nil {
		t.Fatal(err)
	}
	defer source.close(t.Context())
	p, err := openAPI(t.Context(), run, st, secrets, saved, &api.Options{GitHub: source, Pool: poolNow{nil, source}, Joining: &enrol.Enrol{}, Status: &status.Watch{}})
	if err != nil {
		t.Fatal(err)
	}
	defer p.end(t.Context(), log)
	saved.signsIn.Store(new(p.signsIn))
	if err := saved.SetKeep(map[string]backup.Keep{store.File: {Nightly: 1}, store.AccountsFile: {Nightly: 1}}); err != nil {
		t.Fatal(err)
	}
	if _, err := saved.Run(t.Context(), backup.Nightly, ""); err != nil {
		t.Fatal(err)
	}
	f, err := saved.List(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	var have []string
	for _, b := range f.Backups {
		have = append(have, b.Name)
	}
	if gone := slices.DeleteFunc(slices.Clone(names), func(name string) bool { return slices.Contains(have, name) }); len(gone) != 0 || len(have) != len(names)+2 {
		t.Errorf("after the night %q are there and %q are gone; want one more of each file, and none gone", have, gone)
	}
	home := account.Client{Host: "192.168.177.2:29260", Secure: true, Direct: true, Peer: netip.MustParseAddr("192.168.177.20")}
	code, err := p.people.IssueSetupToken(t.Context(), account.OutOfBand("test"), 0)
	if err != nil {
		t.Fatal(err)
	}
	in, err := p.people.SetupWithPassword(t.Context(), home, account.SetupPassword{Token: code, Username: "alice@home.example", Password: access.NewSecret("a long enough passphrase")})
	if err != nil || in.Pending == nil {
		t.Fatalf("the setup answers %+v, %v; want a second factor asked for", in, err)
	}
	app, err := p.people.PendingTOTPBegin(t.Context(), home, in.Pending.Ticket)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := p.people.PendingTOTPFinish(t.Context(), home, in.Pending.Ticket, signintest.Code(t, app.URI.Reveal(), time.Now())); err != nil {
		t.Fatal(err)
	}
	if saved.nobodySignsIn() {
		t.Error("nobody can sign in after the setup, want alice")
	}
}

// A start at which the store did not open writes down that nobody can sign in, and reports no
// night as late for it.
func TestTheNoteOfAnOutage(t *testing.T) {
	dir := t.TempDir()
	saved, err := newCopies(dir, &store.Options{Log: slog.New(slog.DiscardHandler)})
	if err != nil {
		t.Fatal(err)
	}
	folder := filepath.Join(dir, store.Folder)
	if err := os.MkdirAll(folder, 0o700); err != nil {
		t.Fatal(err)
	}
	ctx, stop := context.WithCancel(t.Context())
	ended := make(chan struct{})
	go func() { defer close(ended); saved.note(ctx) }()
	for wait := time.Now().Add(10 * time.Second); ; time.Sleep(10 * time.Millisecond) {
		if _, err := os.Stat(filepath.Join(folder, "keep-all.json")); err == nil {
			break
		} else if time.Now().After(wait) {
			t.Fatal(err)
		}
	}
	stop()
	<-ended
	if got := saved.State(time.Now().Add(72 * time.Hour)).Conditions; len(got) != 0 {
		t.Errorf("after three days without a store %+v are wrong with its backups, want nothing", got)
	}
}

// Whoever sets manade up beside old backups could bring them back, so they give the code
// at home too. An empty share asks for nothing, and neither does manade's own folder before
// it has an owner.
func TestOldBackupsAskForTheSetupCode(t *testing.T) {
	was := backupPlace
	defer func() { backupPlace = was }()
	another, _ := aBackup(t, t.TempDir())
	of, err := another.List(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	for name, tc := range map[string]struct {
		put  func(dir, share string) error
		code bool
	}{
		"nothing":        {put: func(_, share string) error { return os.Remove(share) }},
		"an empty share": {put: func(_, share string) error { return os.Mkdir(filepath.Join(share, "lost+found"), 0o700) }},
		"a share of others": {put: func(_, share string) error {
			return errors.Join(os.Mkdir(filepath.Join(share, "photos"), 0o700), os.WriteFile(filepath.Join(share, "readme.txt"), nil, 0o600))
		}},
		"an old backup on the share": {put: func(_, share string) error { return os.CopyFS(filepath.Join(share, "nas"), os.DirFS(of.Dir)) }, code: true},
		"a broken share":             {put: func(_, share string) error { return errors.Join(os.Remove(share), os.WriteFile(share, nil, 0o600)) }, code: true},
		"a backup":                   {put: func(dir, _ string) error { return os.CopyFS(filepath.Join(dir, "backups"), os.DirFS(of.Dir)) }, code: true},
		"a replaced store":           {put: func(string, string) error { return resetStore("manade", "accounts") }, code: true},
	} {
		t.Run(name, func(t *testing.T) {
			dir, share := t.TempDir(), filepath.Join(t.TempDir(), "share")
			t.Setenv("DATA_DIR", dir)
			backupPlace = share
			st, err := store.Open(t.Context(), dir, store.Options{Log: slog.New(slog.DiscardHandler)})
			if err != nil {
				t.Fatal(err)
			}
			if err := errors.Join(st.Close(), os.Mkdir(share, 0o700), tc.put(dir, share)); err != nil {
				t.Fatal(err)
			}
			var saved *copies
			o := store.Options{Log: slog.New(slog.DiscardHandler)}
			if o.SignIn, err = signin.NewSettings(func(ctx context.Context) bool { return saved.calls.Found(ctx) }, nil, o.Log); err != nil {
				t.Fatal(err)
			}
			if st, err = store.Open(t.Context(), dir, o); err != nil {
				t.Fatal(err)
			}
			defer st.Close()
			if saved, err = newCopies(dir, &o); err != nil {
				t.Fatal(err)
			}
			saved.opened(t.Context(), st, slog.New(slog.DiscardHandler))
			run, secrets, p := &cpRun{cfg: &config.ControlPlane{DataDir: dir}, log: slog.New(slog.DiscardHandler)}, settings.NewSecrets(sealed.NewEphemeral()), &apiPorts{}
			source, err := newFeed(run, st, secrets)
			if err != nil {
				t.Fatal(err)
			}
			defer source.close(t.Context())
			if _, err = p.api(t.Context(), run, st, secrets, saved, &api.Options{GitHub: source, Pool: poolNow{nil, source}, Joining: &enrol.Enrol{}, Status: &status.Watch{}}); err != nil {
				t.Fatal(err)
			}
			defer func() { _ = p.close(t.Context()) }()
			home := account.Client{Host: "192.168.177.2:29260", Secure: true, Direct: true, Peer: netip.MustParseAddr("192.168.177.20")}
			asks := func(want bool) {
				t.Helper()
				if s, err := p.people.State(t.Context(), home); err != nil || !s.SetupRequired || s.SetupTokenRequired != want {
					t.Errorf("at home the setup says %+v, %v; want the code asked for: %v", s, err, want)
				}
			}
			asks(tc.code)
			if _, err := saved.Run(t.Context(), backup.Nightly, ""); err != nil {
				t.Fatal(err)
			}
			asks(tc.code)                                     // whatever manade has kept itself by now
			if err := os.MkdirAll(share, 0o700); err == nil { // somebody copies an old one there meanwhile
				if err := os.WriteFile(filepath.Join(share, "manade-20260101T000000Z.db"), nil, 0o600); err != nil {
					t.Fatal(err)
				}
				asks(true)
			}
		})
	}
}

// resetStore is `manade store reset` of the files, after which manade has no owner and what it
// had can come back.
func resetStore(files ...string) error {
	var out bytes.Buffer
	if code := runStore(append([]string{"reset"}, files...), &out, &out); code != 0 {
		return errors.New(out.String())
	}
	return nil
}

// A start makes the backup that is due, and carries out what somebody has asked for
// before it opens the store.
func TestABackupIsMadeAndComesBack(t *testing.T) {
	dir := t.TempDir()
	variable(t, dir, "BEFORE")
	saved, names := aBackup(t, dir)
	variable(t, dir, "AFTER")
	if err := saved.Ask(t.Context(), backup.Choice{Names: names, Who: "alice"}); err != nil {
		t.Fatal(err)
	}
	_, stop := startControlPlane(t)
	stop()
	if got := variable(t, dir, ""); got != "BEFORE" {
		t.Errorf("the settings are of %s, want those of the backup", got)
	}
	if last, ok, err := saved.Last(t.Context()); err != nil || !ok || last.Refused != "" || last.Ended.IsZero() || last.Who != "alice" {
		t.Errorf("the last change is %+v, %v, %v; want it done, for alice", last, ok, err)
	}
}

// Somebody makes a backup in their browser, changes something, and brings the backup back.
// The control plane ends for it, and its next start has what the backup has. The person is
// still signed in then, and sees how it went.
func TestAPersonBringsABackupBack(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("DATA_DIR", dir)
	useSocket(t)
	out, ended, _ := beginControlPlane(t)
	person := makeOwner(t, out, dir)
	hint := person.call(t, http.MethodGet, "/api/auth/me", nil).header.Get("Account-Hint")
	ask := func(method, path string, body any, more ...string) reply {
		t.Helper()
		return person.call(t, method, path, body, append([]string{"Account-Expect", hint}, more...)...)
	}
	for wait := time.Now().Add(30 * time.Second); strings.Count(out.String(), "backup.made") < 2 && time.Now().Before(wait); time.Sleep(50 * time.Millisecond) {
	} // the first nightly one, which a start without any makes at once
	// backUp asks for a backup, once no other one runs, and waits until it has ended.
	backUp := func() (made backupapi.Attempt) {
		t.Helper()
		wait := time.Now().Add(30 * time.Second)
		a := ask(http.MethodPost, "/api/backups/make", nil)
		for ; a.status == http.StatusConflict && time.Now().Before(wait); a = ask(http.MethodPost, "/api/backups/make", nil) {
			time.Sleep(50 * time.Millisecond)
		}
		made = read[backupapi.Attempt](t, a, http.StatusAccepted)
		for ; made.Ended == nil && time.Now().Before(wait); time.Sleep(50 * time.Millisecond) {
			made = read[backupapi.Attempt](t, ask(http.MethodGet, "/api/backups/attempts/"+string(made.Attempt), nil), http.StatusOK)
		}
		return made
	}
	made := backUp()
	if made.Run == "" {
		t.Fatalf("the backup is not made: %+v; log:\n%s", made, out)
	}
	first := made.Run
	was := read[poolView](t, ask(http.MethodGet, poolPath, nil), http.StatusOK)
	next := was.Value
	next.Name = "shed"
	read[poolView](t, ask(http.MethodPut, poolPath, map[string]any{"value": next}, "If-Match", `"`+was.Tag+`"`), http.StatusOK)

	keeps := read[settingsapi.View[backupapi.Settings]](t, ask(http.MethodGet, "/api/settings/backups", nil), http.StatusOK)
	keeps.Value.ByHand = 0
	read[any](t, ask(http.MethodPut, "/api/settings/backups", map[string]any{"value": keeps.Value}, "If-Match", `"`+keeps.Tag+`"`), http.StatusOK)

	asked := read[backupapi.Asked](t, ask(http.MethodPost, "/api/backups/restore", backupapi.Restore{Run: made.Run}), http.StatusAccepted)
	select {
	case code := <-ended:
		if code != restartCode || strings.Contains(out.String(), "level=ERROR") || strings.Contains(out.String(), `"level":"ERROR"`) {
			t.Fatalf("the control plane ended with %d, want %d and no error in the log:\n%s", code, restartCode, out)
		}
	case <-time.After(time.Minute):
		t.Fatalf("the control plane did not end by itself; log:\n%s", out)
	}

	out, stop := startControlPlane(t)
	again, _ := ports(t, out, dir)
	again.Jar = person.Jar
	person = again
	if got := read[poolView](t, ask(http.MethodGet, poolPath, nil), http.StatusOK).Value.Name; got != was.Value.Name {
		t.Errorf("the pool's name is %q, want %q of the backup", got, was.Value.Name)
	}
	if c := read[backupapi.State](t, ask(http.MethodGet, "/api/backups/state", nil), http.StatusOK).Change; c == nil || !c.Asked.Equal(asked.Asked) || c.Ended == nil || c.Refused != "" || c.By != "alice@home.example" || c.Run != made.Run {
		t.Errorf("the last change is %+v, want what was asked at %v, done", c, asked.Asked)
	}
	// How many stay belongs to the installation, and no backup changes it.
	made = backUp()
	if made.Failed != backupapi.TroubleNotKept {
		t.Errorf("a backup by hand is %+v, want none, as it was set before", made)
	}
	// Who did what to the backups stands in the journal.
	if a := ask(http.MethodDelete, "/api/backups/runs/"+string(first), nil); a.status != http.StatusNoContent {
		t.Fatalf("a backup deleted: %d %s", a.status, a.body)
	}
	var acts []string
	for _, l := range read[httpwire.List[wire.JournalLine]](t, ask(http.MethodGet, "/api/journal", nil), http.StatusOK).Items {
		if strings.HasPrefix(l.Action, "backup_") {
			acts = append(acts, l.Action+" "+l.Outcome+" "+l.Subject+" by "+l.By.Name)
		}
	}
	if want := []string{"backup_delete asked " + string(first) + " by alice@home.example", "backup_restore asked " + string(first) + " by alice@home.example"}; !slices.Equal(acts, want) {
		t.Errorf("the journal has %q, want %q", acts, want)
	}
	if code := stop(); code != 0 {
		t.Errorf("the control plane ended with %d", code)
	}
}

// The backups have what the store has, so a folder of theirs that everybody can read is told.
func TestAFolderOfBackupsForAllIsTold(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("DATA_DIR", dir)
	useSocket(t)
	folder := filepath.Join(dir, "backups")
	if err := errors.Join(os.Mkdir(folder, 0o700), os.Chmod(folder, 0o755)); err != nil {
		t.Fatal(err)
	}
	out, stop := startControlPlane(t)
	makeOwner(t, out, dir)
	const told = `manade_condition{code="data_reach_wide",id="backups:folder"} 1`
	for wait := time.Now().Add(20 * time.Second); ; time.Sleep(50 * time.Millisecond) {
		_, got := opsGet(t, out, http.MethodGet, "/metrics", "")
		if strings.Contains(got, told) {
			break
		}
		if time.Now().After(wait) {
			t.Fatalf("no %s among:\n%s", told, got)
		}
	}
	if code := stop(); code != 0 {
		t.Errorf("the control plane ended with %d", code)
	}
}

// A stop while the store opens, or while a backup comes back, says nothing about the files.
// What was asked for is done at the next start.
func TestAStopBeforeTheStoreIsOpen(t *testing.T) {
	dir := t.TempDir()
	variable(t, dir, "BEFORE")
	saved, names := aBackup(t, dir)
	variable(t, dir, "AFTER")
	if err := saved.Ask(t.Context(), backup.Choice{Names: names, Who: "alice"}); err != nil {
		t.Fatal(err)
	}
	t.Setenv("HOSTS_LISTEN_ADDR", "") // which a stop would end before the store
	stopped, stop := context.WithCancel(t.Context())
	stop()
	out := &syncBuffer{}
	if code := serveControlPlane(stopped, out); code != 0 || strings.Contains(out.String(), "level=ERROR") {
		t.Errorf("a stop ended with %d, want 0 and no error; log:\n%s", code, out)
	}
	if got := variable(t, dir, ""); got != "AFTER" {
		t.Errorf("the settings are of %s after the stop, want those of before it", got)
	}
	_, end := startControlPlane(t)
	end()
	if got := variable(t, dir, ""); got != "BEFORE" {
		t.Errorf("the settings are of %s, want those of the backup", got)
	}
}

// A restore that a power cut ended is told at the next start, and not tried again.
func TestARestoreThatWasCutIsTold(t *testing.T) {
	dir := t.TempDir()
	variable(t, dir, "BEFORE")
	saved, names := aBackup(t, dir)
	variable(t, dir, "AFTER")
	if err := saved.Ask(t.Context(), backup.Choice{Names: names, Who: "alice"}); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(dir, store.Folder, "restore.json")
	var asked map[string]any
	b, err := os.ReadFile(path)
	if err == nil {
		err = json.Unmarshal(b, &asked)
	}
	if err != nil {
		t.Fatal(err)
	}
	asked["Begun"] = asked["Asked"]
	if b, err = json.Marshal(asked); err == nil {
		err = os.WriteFile(path, b, 0o600)
	}
	if err != nil {
		t.Fatal(err)
	}
	out, stop := startControlPlane(t)
	stop()
	if got := variable(t, dir, ""); got != "AFTER" || !strings.Contains(out.String(), "refused="+string(backup.RefusedCut)) {
		t.Errorf("the settings are of %s and the log is %s; want nothing brought back, and that told", got, out)
	}
}

// Where today's file breaks in the middle, nothing is brought back before a person has
// agreed to lose what only that file has.
func TestABackupWaitsForAWordOnADamagedFile(t *testing.T) {
	dir := t.TempDir()
	variable(t, dir, "BEFORE")
	saved, names := aBackup(t, dir)
	manyEvents(t, dir)
	variable(t, dir, "AFTER")
	path := filepath.Join(dir, store.Folder, "manade.db")
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	const page = 4096
	copy(b[len(b)-20*page:len(b)-10*page], bytes.Repeat([]byte{0x5a}, 10*page)) // among the events, which lie last
	if err := os.WriteFile(path, b, 0o600); err != nil {
		t.Fatal(err)
	}
	restore := func(c backup.Choice) backup.Change {
		t.Helper()
		c.Names, c.Who = names, "alice"
		if err := saved.Ask(t.Context(), c); err != nil {
			t.Fatal(err)
		}
		_, stop := startControlPlane(t)
		stop()
		last, ok, err := saved.Last(t.Context())
		if err != nil || !ok {
			t.Fatalf("no word on what became of it: %v, %v", ok, err)
		}
		return last
	}
	if last := restore(backup.Choice{}); last.Refused != backup.RefusedToday || last.File != "manade" || variable(t, dir, "") != "AFTER" {
		t.Errorf("the last change is %+v and the settings are of %s; want a question about manade's file, and nothing changed", last, variable(t, dir, ""))
	}
	if last := restore(backup.Choice{WithoutToday: []string{"manade"}}); last.Refused != "" || variable(t, dir, "") != "BEFORE" {
		t.Errorf("the last change is %+v and the settings are of %s; want the backup's", last, variable(t, dir, ""))
	}
}

// manyEvents fills the file below dataDir with the events of a machine.
func manyEvents(t *testing.T, dataDir string) {
	t.Helper()
	st, err := store.Open(t.Context(), dataDir, store.Options{Log: slog.New(slog.DiscardHandler)})
	if err != nil {
		t.Fatal(err)
	}
	if err := st.UpdateHistory(t.Context(), func(h *store.HistoryTx) error {
		for i := range 4000 {
			if err := h.PutHostEvent(&store.HostEvent{At: time.UnixMilli(int64(i)), Host: "nas", Kind: store.HostEventState, State: "ready", Detail: strings.Repeat("x", 100)}); err != nil {
				return err
			}
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	if err := st.Close(); err != nil {
		t.Fatal(err)
	}
}

// The command on the server knows the same backups and brings them back.
func TestTheCommandOnTheServer(t *testing.T) {
	dir := t.TempDir()
	variable(t, dir, "BEFORE")
	_, names := aBackup(t, dir)
	variable(t, dir, "AFTER")
	command := func(want int, args ...string) string {
		t.Helper()
		var out, errs bytes.Buffer
		if code := runStore(args, &out, &errs); code != want {
			t.Fatalf("manade store %v ended with %d: %s%s", args, code, &out, &errs)
		}
		return out.String() + errs.String()
	}
	command(0, "check")
	for _, name := range names {
		if out := command(0, "backups"); !strings.Contains(out, name) {
			t.Errorf("the list is %s, want %s in it", out, name)
		}
	}
	command(0, append([]string{"restore"}, names...)...)
	if got := variable(t, dir, ""); got != "BEFORE" {
		t.Errorf("the settings are of %s, want those of the backup", got)
	}
	command(0, "back")
	if got := variable(t, dir, ""); got != "AFTER" {
		t.Errorf("the settings are of %s, want those from before the restore", got)
	}
	command(2, "nonsense")
}

// On a new server the command brings back what people had set. Who had joined and who had a
// code comes with no backup, so each machine joins once more, and an old key or code opens
// nothing.
func TestABackupInAnEmptyInstallation(t *testing.T) {
	old, dir := t.TempDir(), t.TempDir()
	variable(t, old, "BEFORE")
	st, err := store.Open(t.Context(), old, store.Options{Log: slog.New(slog.DiscardHandler)})
	if err != nil {
		t.Fatal(err)
	}
	err = errors.Join(
		st.Edit(t.Context(), "test", func(set *config.Settings) error { set.Hosts["nas"] = config.NewHost(); return nil }),
		st.UpdateEnrol(t.Context(), func(e *store.EnrolTx) error {
			return errors.Join(e.PutPin(&store.Pin{Name: "nas", EnrolledAt: time.Now(), Key: []byte("the old machine's")}),
				e.PutJoin([]byte("the old code's"), &store.Join{Name: "nas", CreatedAt: time.Now(), ExpiresAt: time.Now().Add(time.Hour)}))
		}), st.Close(),
	)
	if err != nil {
		t.Fatal(err)
	}
	_, names := aBackup(t, old)
	t.Setenv("DATA_DIR", dir)
	var out bytes.Buffer
	if code := runStore(append([]string{"restore", "--from=" + filepath.Join(old, "backups")}, names...), &out, &out); code != 0 {
		t.Fatalf("manade store restore ended with %d: %s", code, &out)
	}
	log, stop := startControlPlane(t)
	awaitHealthy(t, log)
	if code := stop(); code != 0 {
		t.Fatalf("the control plane ended with %d; log:\n%s", code, log)
	}
	if got := variable(t, dir, ""); got != "BEFORE" {
		t.Errorf("the settings are of %s, want those of the backup", got)
	}
	if st, err = store.Open(t.Context(), dir, store.Options{Log: slog.New(slog.DiscardHandler)}); err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	o, err := st.Overview(t.Context())
	if _, there := o.Settings.Settings.Hosts["nas"]; err != nil || !there || len(o.Pins) != 0 || len(o.Joins) != 0 {
		t.Errorf("nas is there %v, who joined %v, who has a code %v, %v; want nas alone", there, o.Pins, o.Joins, err)
	}
}
