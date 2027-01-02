package main

import (
	"context"
	"crypto/rand"
	"crypto/rsa"
	"crypto/x509"
	"encoding/pem"
	"errors"
	"log/slog"
	"net/http"
	"net/url"
	"slices"
	"testing"
	"time"

	"github.com/cplieger/forgeapi/forgewire"
	"github.com/cplieger/forgeapi/v3"
	"github.com/cplieger/forgeapi/v3/creds"
	"github.com/cplieger/forgeapi/v3/github/githubtest"
	"github.com/cplieger/go/core/masked"
	"github.com/cplieger/go/core/sealed"
	"github.com/cplieger/go/core/slogx"
	"github.com/cplieger/go/measure/v3"
	"github.com/cplieger/go/sqlitestore"
	"github.com/cplieger/manade/internal/accounts"
	"github.com/cplieger/manade/internal/accounts/accountstest"
	"github.com/cplieger/manade/internal/config"
	"github.com/cplieger/manade/internal/obs"
	"github.com/cplieger/manade/internal/pool"
	"github.com/cplieger/manade/internal/serving"
	"github.com/cplieger/manade/internal/settings"
	"github.com/cplieger/manade/internal/settings/settingstest"
	"github.com/cplieger/manade/internal/store"
)

var aliceOwner = forgeapi.Owner{Login: "alice", ForgeID: 1, Kind: forgeapi.OwnerUser}

// fakeAt is a GitHub that holds repos of alice, each under the number 11 and up.
func fakeAt(t *testing.T, repos ...string) *githubtest.Fake {
	gh := githubtest.New(t, forgeapi.ProductGitHubCom)
	gh.SetUser(&githubtest.User{ID: aliceOwner.ForgeID, Login: aliceOwner.Login})
	for i, name := range repos {
		gh.AddRepo(&githubtest.Repo{ID: int64(11 + i), Name: name, Owner: aliceOwner, Private: true})
	}
	return gh
}

// connectTo makes the control plane read its keys at gh.
func connectTo(t *testing.T, gh *githubtest.Fake) {
	t.Helper()
	old := connect
	connect = func(func(*http.Request) (*url.URL, error), *slog.Logger) (forgeapi.Connection, []forgeapi.Option, error) {
		conn, opts := gh.Connection()
		return conn, opts, nil
	}
	t.Cleanup(func() { connect = old })
}

// saveToken saves a token as the key named key, as the calls will.
func saveToken(t *testing.T, st *store.Store, secrets *settings.Secrets, key, text string) {
	t.Helper()
	conn, opts, err := connect(nil, slog.New(slog.DiscardHandler))
	if err != nil {
		t.Fatal(err)
	}
	at, err := creds.DigestDestination(conn, opts...)
	if err != nil {
		t.Fatal(err)
	}
	rec := creds.Record{
		Family: forgeapi.FamilyGitHub, WebBaseURL: conn.WebBaseURL, Kind: forgeapi.CredKindStatic, Token: masked.NewSecret(text),
		Issued: time.Now(), Binding: creds.NewBinding(), Destination: at,
	}
	accountstest.Put(t, st, secrets, &store.Credential{Key: key, Name: "my token", Kind: store.CredentialToken}, &rec)
}

// saveTokenAt saves a token and what change makes of the settings below dataDir, as if the
// control plane there had saved them and stopped.
func saveTokenAt(t *testing.T, dataDir, keyPath, text string, change func(*config.Settings) error) {
	t.Helper()
	st, err := openStoreAt(dataDir)
	if err != nil {
		t.Fatal(err)
	}
	keys, err := openKeys(t.Context(), findKey(t.Context(), keyPath, slog.New(slog.DiscardHandler)), st, slog.New(slog.DiscardHandler))
	if err != nil {
		t.Fatal(err)
	}
	saveToken(t, st, settings.NewSecrets(keys.sealer()), "key", text)
	if err := errors.Join(keys.Close(), st.Close()); err != nil {
		t.Fatal(err)
	}
	settingsAt(t, dataDir, change)
}

// settingsAt saves what change makes of the settings below dataDir, where nothing runs.
func settingsAt(t *testing.T, dataDir string, change func(*config.Settings) error) {
	t.Helper()
	st, err := openStoreAt(dataDir)
	if err != nil {
		t.Fatal(err)
	}
	if err := errors.Join(st.Edit(t.Context(), "test", change), st.Close()); err != nil {
		t.Fatal(err)
	}
}

// serveIn saves settings in st that serve the repositories ids.
func serveIn(t *testing.T, st *store.Store, ids ...int64) {
	t.Helper()
	if err := st.Edit(t.Context(), "test", tick(ids...)); err != nil {
		t.Fatal(err)
	}
}

// keyIn puts a key into st whose text nobody can open, for readings that a test makes up.
func keyIn(t *testing.T, st *store.Store) {
	t.Helper()
	if ok, err := st.SaveConnection(t.Context(), &store.Actor{}, &store.Credential{Key: "key", Name: "key", Kind: store.CredentialToken, Binding: 7, Sealed: "sealed"}, 0); err != nil || !ok {
		t.Fatal(ok, err)
	}
}

// tick has the settings serve the repositories ids and no other.
func tick(ids ...int64) func(*config.Settings) error {
	return func(set *config.Settings) error {
		set.Repositories = map[string]config.Repository{}
		for _, id := range ids {
			set.Repositories[config.RepositoryKey(id)] = config.Repository{DefaultProfile: "default", WriteVariable: true}
		}
		return nil
	}
}

// feedOver is a feed over st, whose pool runs by what it is given at once and keeps
// it in given.
func feedOver(t *testing.T, st *store.Store, secrets *settings.Secrets) (f *feed, given *[]*pool.Settings) {
	t.Helper()
	m, err := obs.New(version, slog.New(slog.DiscardHandler), measure.NewErrorsLogged())
	if err != nil {
		t.Fatal(err)
	}
	f, err = newFeed(&cpRun{cfg: &config.ControlPlane{}, metrics: m, log: slog.New(slog.DiscardHandler), level: new(slog.LevelVar), form: new(slogx.FormatVar)}, st, secrets)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { f.close(context.WithoutCancel(t.Context())) })
	given = &[]*pool.Settings{}
	f.apply = func(s *pool.Settings) <-chan struct{} {
		*given = append(*given, s)
		running := make(chan struct{})
		close(running)
		return running
	}
	return f, given
}

// The pool is told of what the keys reach only where that changed, and a key
// keeps its side until it has another text.
func TestThePoolFollowsWhatTheKeysReach(t *testing.T) {
	st, secrets, gh := openStore(t), settings.NewSecrets(sealed.NewEphemeral()), fakeAt(t, "app", "other")
	connectTo(t, gh)
	saveToken(t, st, secrets, "key", "first")
	serveIn(t, st, 11)
	a, given := feedOver(t, st, secrets)
	first, err := a.first(t.Context())
	if err != nil || len(first.Sides) != 0 || len(first.Config.Repos) != 0 {
		t.Fatalf("before a reading: %+v, %v; want nothing served", first, err)
	}
	var side *pool.GitHub
	check := func(when, name string, same bool) {
		t.Helper()
		*given = nil
		if err := a.read(t.Context()); err != nil {
			t.Fatal(err)
		}
		var got *pool.Settings
		if n := len(*given); n > 0 {
			got = (*given)[n-1]
		}
		if name == "" {
			if got != nil {
				t.Errorf("%s: the pool was given %+v, want it left alone", when, got.Config.Repos)
			}
			return
		}
		if got == nil || len(got.Config.Repos) != 1 || got.Config.Repos[0].Name != name || len(got.Config.Scopes) != 1 {
			t.Fatalf("%s: the pool was given %+v, want %s served", when, got, name)
		}
		now := got.Sides[aliceOwner.ForgeID]
		if now == nil || now.ScaleSets == nil || now.REST == nil || now.Sweep == nil || side != nil && (now == side) != same {
			t.Errorf("%s: alice's side is %+v, the one before %p; want the same: %v", when, now, side, same)
		}
		side = now
		if at, ok := got.Place(got.Config.Repos[0].Key); !ok || at.Name != name {
			t.Errorf("%s: its key names %+v, %v", when, at, ok)
		}
	}
	check("a first reading", "alice/app", false)
	check("nothing new", "", false)
	gh.AddRepo(&githubtest.Repo{ID: 13, Name: "unticked", Owner: aliceOwner, Private: true})
	check("a repository nobody serves", "", false)

	o := accounts.Options{Store: st, Custody: a.custody, Log: a.r.log}
	o.Connection, o.Options = fakeAt(t, "renamed", "other").Connection()
	a.reader = accounts.NewReader(&o)
	check("another name", "alice/renamed", true)
	saveToken(t, st, secrets, "key", "second")
	check("another text", "alice/renamed", false)

	now, _, err := st.Credential(t.Context(), "key")
	if err != nil {
		t.Fatal(err)
	}
	if ok, err := st.RemoveConnection(t.Context(), &store.Actor{}, "key", now.Binding); !ok || err != nil {
		t.Fatal(ok, err)
	}
	*given = nil
	if err := a.read(t.Context()); err != nil || len(*given) != 1 || len((*given)[0].Sides) != 0 || len((*given)[0].Config.Repos) != 1 {
		t.Errorf("the key gone: %+v, %v; want the repository kept, with no key", *given, err)
	}
}

// A reading somebody asks for comes at once, and the pool gets what is new.
func TestAReadingComesWhenAskedFor(t *testing.T) {
	st, secrets, gh := openStore(t), settings.NewSecrets(sealed.NewEphemeral()), fakeAt(t, "app")
	connectTo(t, gh)
	saveToken(t, st, secrets, "key", "text")
	serveIn(t, st, 11, 12)
	a, _ := feedOver(t, st, secrets)
	if _, err := a.first(t.Context()); err != nil {
		t.Fatal(err)
	}
	given, ended := make(chan int), make(chan struct{})
	a.apply = func(s *pool.Settings) <-chan struct{} {
		given <- len(s.Config.Repos)
		return nil
	}
	ctx, stop := context.WithCancel(t.Context())
	defer stop()
	go func() {
		defer close(ended)
		a.run(ctx)
	}()
	next := func(want int) {
		t.Helper()
		select {
		case got := <-given:
			if got != want {
				t.Errorf("the pool was given %d repositories, want %d", got, want)
			}
		case <-time.After(30 * time.Second):
			t.Fatalf("no reading brought %d repositories", want)
		}
	}
	next(1)
	gh.AddRepo(&githubtest.Repo{ID: 12, Name: "second", Owner: aliceOwner, Private: true})
	a.signal()
	next(2)
	stop()
	<-ended
}

// A save takes effect in the running pool, with what follows from it, and says so.
// One that a rule refuses gives the pool nothing.
func TestASaveGoesToThePool(t *testing.T) {
	st, secrets := openStore(t), settings.NewSecrets(sealed.NewEphemeral())
	connectTo(t, fakeAt(t, "app"))
	saveToken(t, st, secrets, "key", "text")
	a, given := feedOver(t, st, secrets)
	if _, err := a.first(t.Context()); err != nil {
		t.Fatal(err)
	}
	if err := a.read(t.Context()); err != nil || len(*given) != 1 {
		t.Fatalf("Setup: %v, the pool got %d", err, len(*given))
	}
	now, err := st.Settings(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	*given = nil
	if err := st.Edit(t.Context(), "test", func(set *config.Settings) error {
		set.Log, set.Installation.HostAddress = config.Log{Level: "debug", Format: "text"}, "192.0.2.7:7464"
		return tick(11)(set)
	}); err != nil {
		t.Fatal(err)
	}
	if running := a.runs(t.Context()); !running || len(*given) != 1 {
		t.Fatalf("runs = %v, and the pool got %d; want it running by one", running, len(*given))
	}
	got := (*given)[0]
	if got.Revision <= now.Revision || len(got.Config.Repos) != 1 || a.config.Load().Installation.HostAddress != "192.0.2.7:7464" {
		t.Errorf("revision %d after %d, serving %+v at %q; want the save's", got.Revision, now.Revision, got.Config.Repos, a.config.Load().Installation.HostAddress)
	}
	if a.r.level.Level() != slog.LevelDebug || a.r.form.Format() != slogx.Text {
		t.Errorf("the log is %s and %v, want the save's", a.r.level.Level(), a.r.form.Format())
	}
	for name, sec := range got.Sections {
		if uint64(sec.Body.Revision) != got.Revision {
			t.Errorf("the part of %s has revision %d, want %d", name, sec.Body.Revision, got.Revision)
		}
	}
	for _, change := range []func(*config.Settings) error{
		func(set *config.Settings) error { delete(set.Hosts, "default"); return nil },
		func(set *config.Settings) error { set.Hosts["default"] = config.NewHost(); return nil },
	} {
		if err := st.Edit(t.Context(), "test", change); err != nil {
			t.Fatal(err)
		}
	}
	a.runs(t.Context())
	if was, is := got.Identity["default"], (*given)[len(*given)-1].Identity["default"]; was == "" || is == "" || is == was {
		t.Errorf("a host has the identity %q, and %q once it was taken away and added again; want another", was, is)
	}
	*given = nil
	if running := a.runs(t.Context()); !running || len(*given) != 0 {
		t.Errorf("runs once more = %v, and the pool got %d; want it running by what it has", running, len(*given))
	}
}

// A reading can hand over what a save saved before the save itself does. The save
// still waits for the pool.
func TestASaveWaitsForWhatAReadingHandedOver(t *testing.T) {
	st := openStore(t)
	a, _ := feedOver(t, st, settings.NewSecrets(sealed.NewEphemeral()))
	if _, err := a.first(t.Context()); err != nil {
		t.Fatal(err)
	}
	running := make(chan struct{})
	a.apply = func(*pool.Settings) <-chan struct{} { return running }
	serveIn(t, st, 11)
	for _, who := range []string{"the reading", "the save"} {
		done, err := a.publish(t.Context())
		if err != nil {
			t.Fatal(err)
		}
		select {
		case <-done:
			t.Errorf("%s: the pool runs by the settings, want it not yet", who)
		default:
		}
	}
}

// Who is served is worked out against what the store kept from the last start,
// so a repository somebody unticked while the control plane was down leaves in
// its turn.
func TestWhomThePoolServesOutlastsARestart(t *testing.T) {
	st, secrets := openStore(t), settings.NewSecrets(sealed.NewEphemeral())
	keyIn(t, st)
	reading := func(private bool) {
		t.Helper()
		if _, err := st.SaveReading(t.Context(), &store.Account{ID: 1, Name: "acme", Credential: "key", Binding: 7, ReadAt: time.Now()},
			[]serving.Repository{{ID: 11, Account: 1, Name: "app", Private: private}}); err != nil {
			t.Fatal(err)
		}
	}
	check := func(when string, want []config.Repo) {
		t.Helper()
		f, _ := feedOver(t, st, secrets)
		s, err := f.first(t.Context())
		if err != nil || len(s.Config.Repos) != len(want) || len(s.Config.Scopes) != len(want) {
			t.Fatalf("%s: %+v, %v; want %+v", when, s, err, want)
		}
		for i, r := range s.Config.Repos {
			if r.Key != want[i].Key || r.Name != want[i].Name || !slices.Equal(r.Profiles, want[i].Profiles) || !slices.Equal(r.Leaving, want[i].Leaving) {
				t.Errorf("%s: %+v, want %+v", when, r, want[i])
			}
		}
	}
	serveIn(t, st, 11)
	reading(true)
	check("ticked", []config.Repo{{Key: "repo/1/11", Name: "acme/app", Profiles: []string{"default"}}})
	serveIn(t, st)
	leaves := []config.Repo{{Key: "repo/1/11", Name: "acme/app", Leaving: []string{"default"}}}
	check("unticked", leaves)
	check("a start later", leaves)
	reading(false)
	check("public", nil)
}

// Until somebody has confirmed the settings the pool has no key, so it starts nothing. What it
// then takes for gone at GitHub is not, and is not written off.
func TestThePoolHasNoKeyBeforeSomebodyHasConfirmed(t *testing.T) {
	st, secrets, gh := openStore(t), settings.NewSecrets(sealed.NewEphemeral()), fakeAt(t, "app", "other")
	connectTo(t, gh)
	saveToken(t, st, secrets, "key", "first")
	serveIn(t, st, 11, 12)
	a, given := feedOver(t, st, secrets)
	if _, err := a.first(t.Context()); err != nil {
		t.Fatal(err)
	}
	settingstest.Unconfirm(t, st.DB())
	if err := a.read(t.Context()); err != nil {
		t.Fatal(err)
	}
	serveIn(t, st, 11)
	if !a.runs(t.Context()) {
		t.Fatal("the pool does not run by the save")
	}
	last := (*given)[len(*given)-1]
	if len(last.Sides) != 0 || !last.Unconfirmed || len(last.Config.Repos) == 0 {
		t.Fatalf("before somebody has confirmed the pool has %d keys for %+v, want none", len(last.Sides), last.Config.Repos)
	}
	leaving := []serving.Out{{Profile: "default", Scope: "repo/1/12", Repository: 12, Account: 1}}
	a.Settle(last.Turn, leaving, nil)
	if saved, err := a.saveEnded(t.Context()); saved || err != nil {
		t.Errorf("what no key can tell is saved: %v, %v", saved, err)
	}
	settingstest.Confirm(t, st.DB())
	if !a.runs(t.Context()) {
		t.Fatal("the pool does not run by the confirmed settings")
	}
	if last = (*given)[len(*given)-1]; len(last.Sides) != 1 || last.Unconfirmed {
		t.Errorf("after it the pool has %d keys, want one", len(last.Sides))
	}
}

// What the pool has read of a repository that leaves is saved, and the pool gets what
// follows: first it is out, then it is gone. What comes from before the pool was
// given something else does not count, and a save that fails is made again.
func TestARepositoryThatLeavesIsWrittenOff(t *testing.T) {
	st := openStore(t)
	keyIn(t, st)
	if _, err := st.SaveReading(t.Context(), &store.Account{ID: 1, Name: "acme", Credential: "key", Binding: 7, ReadAt: time.Now()},
		[]serving.Repository{{ID: 11, Account: 1, Name: "app", Private: true}}); err != nil {
		t.Fatal(err)
	}
	serveIn(t, st, 11)
	serveIn(t, st)
	a, _ := feedOver(t, st, settings.NewSecrets(sealed.NewEphemeral()))
	first, err := a.first(t.Context())
	if err != nil || len(first.Config.Repos) != 1 || len(first.Out) != 0 {
		t.Fatalf("first = %+v, %v; want the repository leaving", first, err)
	}
	app := []serving.Out{{Profile: "default", Scope: "repo/1/11", Repository: 11, Account: 1}}
	a.Settle(first.Turn, app, nil)
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if err := a.settle(ctx); err == nil {
		t.Fatal("a save under a call that has ended = nil, want an error")
	}

	given, ended := make(chan *pool.Settings, 9), make(chan struct{})
	a.apply = func(s *pool.Settings) <-chan struct{} { given <- s; return nil }
	ctx, stop := context.WithCancel(t.Context())
	defer stop()
	go func() {
		defer close(ended)
		a.run(ctx)
	}()
	next := func(when string, out []serving.Out) uint64 {
		t.Helper()
		select {
		case s := <-given:
			if len(s.Config.Repos) != 0 || !slices.Equal(s.Out, out) || s.Turn <= first.Turn {
				t.Errorf("%s: %d repositories, out %+v in turn %d; want none and %+v in a later one", when, len(s.Config.Repos), s.Out, s.Turn, out)
			}
			return s.Turn
		case <-time.After(30 * time.Second):
			t.Fatalf("%s: the pool was given nothing", when)
			return 0
		}
	}
	a.Settle(first.Turn, nil, nil) // what failed is still there
	turn := next("its last job has run", app)
	a.Settle(first.Turn, nil, app)
	if err := a.settle(t.Context()); err != nil {
		t.Fatal(err)
	}
	if known, err := st.GitHub(t.Context()); err != nil || len(known.Serves) != 1 {
		t.Errorf("rows %+v, %v after what the pool read before; want the repository still out", known.Serves, err)
	}
	a.Settle(turn, nil, app)
	next("GitHub has taken it out", nil)
	stop()
	<-ended
	if known, err := st.GitHub(t.Context()); err != nil || len(known.Serves) != 0 {
		t.Errorf("rows %+v, %v; want none", known.Serves, err)
	}
}

// An account the App is no longer installed at is asked nothing, as one with no key.
func TestAnAccountWithoutTheAppHasNoSide(t *testing.T) {
	st, secrets := openStore(t), settings.NewSecrets(sealed.NewEphemeral())
	connectTo(t, fakeAt(t, "app"))
	saveToken(t, st, secrets, "key", "text")
	serveIn(t, st, 11)
	a, _ := feedOver(t, st, secrets)
	if err := a.read(t.Context()); err != nil {
		t.Fatal(err)
	}
	for problem, want := range map[string]int{"": 1, accounts.ProblemNotInstalled: 0} {
		known, err := st.Accounts(t.Context())
		if err != nil || len(known) != 1 {
			t.Fatalf("accounts %+v, %v", known, err)
		}
		key, _, err := st.Credential(t.Context(), "key")
		if err != nil {
			t.Fatal(err)
		}
		known[0].Problem, known[0].Binding = problem, key.Binding
		if _, err := st.NoteAccount(t.Context(), &known[0]); err != nil {
			t.Fatal(err)
		}
		if s, _, err := a.settings(t.Context()); err != nil || len(s.Sides) != want || len(s.Config.Repos) != 1 {
			t.Errorf("with the problem %q: %d sides, %d repositories, %v; want %d and the repository kept", problem, len(s.Sides), len(s.Config.Repos), err, want)
		}
	}
}

func isGone(err error) bool {
	fe, ok := errors.AsType[*forgeapi.Error](err)
	return ok && fe.Code == forgeapi.CodeGone
}

// A code from GitHub's form for an App is turned in without any key, and once.
func TestACodeForAnApp(t *testing.T) {
	gh := fakeAt(t)
	connectTo(t, gh)
	block, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatal(err)
	}
	key := string(pem.EncodeToMemory(&pem.Block{Type: "RSA PRIVATE KEY", Bytes: x509.MarshalPKCS1PrivateKey(block)}))
	gh.Apps.AddManifest("code", &githubtest.Manifest{PEM: key, App: githubtest.App{ID: 77, Slug: "manade-home"}})
	st, err := openStoreAt(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = st.Close() })
	f, _ := feedOver(t, st, nil)
	if m, err := f.FetchApp(t.Context(), masked.NewSecret("code")); err != nil || m.App.ID != 77 || m.Key.Reveal() != key {
		t.Errorf("the App %+v, %v; want number 77 with its key", m.App, err)
	}
	if _, err := f.FetchApp(t.Context(), masked.NewSecret("code")); !isGone(err) {
		t.Errorf("the code once more: %v, want it gone", err)
	}
	for _, r := range gh.Requests() {
		if r.Authorized {
			t.Errorf("%s was sent with a credential", r.Route)
		}
	}
}

// A reading that somebody asks for ends with the next one of its key that began after
// that.
func TestAReadingSomebodyAskedForEnds(t *testing.T) {
	a := &feed{readings: map[string]reading{}, again: make(chan struct{}, 1)}
	if asked, _ := a.Reading("key"); !asked.IsZero() {
		t.Errorf("asked at %v before anybody did", asked)
	}
	early := time.Now().Add(-time.Second)
	a.ReadAgain("key")
	a.noteReading("key", early)
	if _, ended := a.Reading("key"); !ended.IsZero() {
		t.Error("ended by a reading that had begun before somebody asked")
	}
	a.noteReading("key", time.Now())
	asked, ended := a.Reading("key")
	if asked.IsZero() || ended.Before(asked) {
		t.Errorf("asked at %v and ended at %v, want the end after it", asked, ended)
	}
	a.noteReading("key", time.Now().Add(time.Hour))
	if _, again := a.Reading("key"); !again.Equal(ended) {
		t.Error("the end moved with a reading nobody asked for")
	}
	if len(a.again) != 1 {
		t.Error("nothing was told to read")
	}
}

// A reading of the accounts that hangs shows once its lease is over. Its first step
// begins the lease, and each key, each account and each wait for the next reading renews it.
func TestAHungReadingOfTheAccountsShows(t *testing.T) {
	st, secrets := openStore(t), settings.NewSecrets(sealed.NewEphemeral())
	connectTo(t, fakeAt(t, "app"))
	saveToken(t, st, secrets, "key", "text")
	a, _ := feedOver(t, st, secrets)
	if !a.Healthy() {
		t.Error("unhealthy before it began")
	}
	since := func(d time.Duration) {
		at := time.Now().Add(-d)
		a.beat.Store(&at)
	}
	if since(accountsLease - time.Minute); !a.Healthy() {
		t.Error("unhealthy within its lease")
	}
	a.mu.Lock() // so that the first step hangs
	ctx, stop := context.WithCancel(t.Context())
	a.beat.Store(nil)
	ended := make(chan struct{})
	go func() {
		defer close(ended)
		a.run(ctx)
	}()
	for wait := time.Now().Add(5 * time.Second); a.beat.Load() == nil; time.Sleep(time.Millisecond) {
		if time.Now().After(wait) {
			t.Fatal("the first step hangs without a lease")
		}
	}
	stop()
	a.mu.Unlock()
	<-ended
	for name, goOn := range map[string]func() error{
		"the next key": func() error { return a.read(t.Context()) },
		"the wait":     func() error { a.wait(t.Context(), 0); return nil },
	} {
		if since(accountsLease + time.Minute); a.Healthy() {
			t.Errorf("%s: healthy past its lease", name)
		}
		if err := goOn(); err != nil {
			t.Fatal(err)
		}
		if !a.Healthy() {
			t.Errorf("%s: it did not renew the lease", name)
		}
	}
}

// A reading has ended once what it found is saved, and not where the store failed.
func TestAReadingThatIsNotSavedHasNotEnded(t *testing.T) {
	st, secrets := openStore(t), settings.NewSecrets(sealed.NewEphemeral())
	connectTo(t, fakeAt(t, "app"))
	saveToken(t, st, secrets, "key", "text")
	a, _ := feedOver(t, st, secrets)
	do := func(sql string) {
		t.Helper()
		if err := st.DB().Save(t.Context(), func(ctx context.Context, tx *sqlitestore.Tx) error {
			_, err := tx.ExecContext(ctx, sql)
			return err
		}); err != nil {
			t.Fatal(err)
		}
	}
	a.ReadAgain("key")
	do(`create trigger refuse before insert on accounts begin select raise(abort, 'test'); end`)
	if err := a.read(t.Context()); err == nil {
		t.Fatal("a reading that the store refused = nil, want an error")
	}
	if asked, ended := a.Reading("key"); asked.IsZero() || !ended.IsZero() {
		t.Errorf("asked at %v and ended at %v, want it going on", asked, ended)
	}
	do(`drop trigger refuse`)
	if err := a.read(t.Context()); err != nil {
		t.Fatal(err)
	}
	if _, ended := a.Reading("key"); ended.IsZero() {
		t.Error("the reading that was saved has not ended")
	}
	key, _, err := st.Credential(t.Context(), "key")
	if err == nil {
		err = a.RemoveConnection(t.Context(), &store.Actor{}, &forgewire.Removing{Key: "key", Expected: key.Binding})
	}
	if asked, _ := a.Reading("key"); err != nil || !asked.IsZero() {
		t.Errorf("a key that is gone was asked for at %v, %v; want no reading of it", asked, err)
	}
}

// A key that gets another text while the one before it is read is read with that one.
func TestAKeyIsReadWithTheTextItHasNow(t *testing.T) {
	st, secrets, gh := openStore(t), settings.NewSecrets(sealed.NewEphemeral()), fakeAt(t, "app")
	connectTo(t, gh)
	saveToken(t, st, secrets, "a", "text")
	saveToken(t, st, secrets, "b", "old")
	a, _ := feedOver(t, st, secrets)
	apply := a.apply
	a.apply = func(s *pool.Settings) <-chan struct{} { // the first key was read
		if a.apply = apply; len(s.Sides) > 0 {
			saveToken(t, st, secrets, "b", "new")
			a.ReadAgain("b")
		}
		return apply(s)
	}
	if _, err := a.first(t.Context()); err != nil {
		t.Fatal(err)
	}
	if err := a.read(t.Context()); err != nil {
		t.Fatal(err)
	}
	c, _, err := st.Credential(t.Context(), "b")
	if _, ended := a.Reading("b"); err != nil || ended.IsZero() || c.Problem != "accounts_have_a_key" {
		t.Errorf("the key %+v, its reading ended at %v, %v; want its new text read", c, ended, err)
	}
}

// Somebody gives an account to a second key: the pool serves it under that one, and
// goes on with the first where GitHub refuses the second.
func TestAnAccountIsServedUnderTheKeyThatTookIt(t *testing.T) {
	st, secrets, gh := openStore(t), settings.NewSecrets(sealed.NewEphemeral()), fakeAt(t, "app")
	connectTo(t, gh)
	saveToken(t, st, secrets, "key", "text")
	serveIn(t, st, 11)
	a, given := feedOver(t, st, secrets)
	if err := a.read(t.Context()); err != nil {
		t.Fatal(err)
	}
	first := (*given)[len(*given)-1].Sides[aliceOwner.ForgeID]
	saveToken(t, st, secrets, "second", "other")
	if ok, _, err := a.TakeAccount(t.Context(), &store.Actor{}, "nobody", aliceOwner.ForgeID); ok || err != nil {
		t.Errorf("a key that is not there takes it: %v, %v", ok, err)
	}
	if ok, why, err := a.TakeAccount(t.Context(), &store.Actor{}, "second", aliceOwner.ForgeID); !ok || err != nil {
		t.Fatalf("TakeAccount = %v, %q, %v; want it taken", ok, why, err)
	}
	if len(a.again) != 1 {
		t.Error("nothing was told to give it to the pool")
	}
	if err := a.read(t.Context()); err != nil {
		t.Fatal(err)
	}
	if side := (*given)[len(*given)-1].Sides[aliceOwner.ForgeID]; first == nil || side == nil || side == first {
		t.Errorf("served under %p, before that under %p; want another key's", side, first)
	}
}

// The log names an account once whose App was installed anew, and none that has a token now
// or that was not served before.
func TestAnAppThatWasInstalledAnewIsNamedOnce(t *testing.T) {
	at := func(account, installation int64, name string) config.Scope {
		return config.Scope{Account: account, Name: name, InstallationID: installation}
	}
	was := []config.Scope{at(1, 41, "alice/app"), at(1, 41, "alice/web"), at(2, 42, "bob/app"), at(3, 43, "carol/app"), at(4, 0, "dave/app")}
	now := []config.Scope{at(1, 51, "alice/app"), at(1, 51, "alice/web"), at(2, 42, "bob/app"), at(3, 0, "carol/app"), at(4, 44, "dave/app"), at(5, 45, "erin/app")}
	if got := reinstalled(was, now); len(got) != 1 || got[0].Name != "alice/app" {
		t.Errorf("%+v, want alice's alone", got)
	}
}
