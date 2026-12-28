package main

import (
	"context"
	"log/slog"
	"slices"
	"testing"
	"time"

	"github.com/cplieger/forgeapi/v3"
	"github.com/cplieger/forgeapi/v3/creds"
	"github.com/cplieger/forgeapi/v3/github/githubtest"
	"github.com/cplieger/go/masked"
	"github.com/cplieger/go/sealed/v2"
	"github.com/cplieger/manade/internal/accounts"
	"github.com/cplieger/manade/internal/config"
	"github.com/cplieger/manade/internal/obs"
	"github.com/cplieger/manade/internal/pool"
	"github.com/cplieger/manade/internal/serving"
	"github.com/cplieger/manade/internal/settings"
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
	connect = func(masked.Secret, *slog.Logger) (forgeapi.Connection, []forgeapi.Option) { return gh.Connection() }
	t.Cleanup(func() { connect = old })
}

// saveToken saves a token as the key named key, as the calls will.
func saveToken(t *testing.T, st *store.Store, secrets *settings.Secrets, key, text string) {
	t.Helper()
	conn, opts := connect(masked.Secret{}, slog.New(slog.DiscardHandler))
	at, err := creds.DigestDestination(conn, opts...)
	if err != nil {
		t.Fatal(err)
	}
	rec := creds.Record{
		Family: forgeapi.FamilyGitHub, WebBaseURL: conn.WebBaseURL, Kind: forgeapi.CredKindStatic, Token: masked.NewSecret(text),
		Issued: time.Now(), Binding: creds.NewBinding(), Destination: at,
	}
	if err := (accounts.Keeper{Store: st, Secrets: secrets}).Put(t.Context(), key, "my token", store.CredentialToken, &rec); err != nil {
		t.Fatal(err)
	}
}

// saveTokenAt saves a token below dataDir, as if the control plane there had
// saved it and stopped.
func saveTokenAt(t *testing.T, dataDir, keyPath, text string) {
	t.Helper()
	st, err := openStoreAt(dataDir)
	if err != nil {
		t.Fatal(err)
	}
	keys := openKeys(t.Context(), keyPath, st, slog.New(slog.DiscardHandler))
	saveToken(t, st, secretsOf(keys), "key", text)
	closeKeys(keys, slog.New(slog.DiscardHandler))
	if err := st.Close(); err != nil {
		t.Fatal(err)
	}
}

func ticked(ids ...int64) *config.Settings {
	set := config.Defaults()
	set.Repositories = map[string]config.Repository{}
	for _, id := range ids {
		set.Repositories[config.RepositoryKey(id)] = config.Repository{DefaultProfile: "default", WriteVariable: true}
	}
	return set
}

func sideOver(t *testing.T, st *store.Store, secrets *settings.Secrets, set *config.Settings) *accountsSide {
	t.Helper()
	m, err := obs.New(version, slog.New(slog.DiscardHandler))
	if err != nil {
		t.Fatal(err)
	}
	a, err := newAccountsSide(&cpRun{cfg: &config.ControlPlane{}, metrics: m, log: slog.New(slog.DiscardHandler)}, st, secrets, set)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { a.close(context.WithoutCancel(t.Context())) })
	return a
}

// The pool is told of what the keys reach only where that changed, and a key
// keeps its side until it has another text.
func TestThePoolFollowsWhatTheKeysReach(t *testing.T) {
	st, secrets, gh := openStore(t), settings.NewSecrets(sealed.NewEphemeral()), fakeAt(t, "app", "other")
	connectTo(t, gh)
	saveToken(t, st, secrets, "key", "first")
	a := sideOver(t, st, secrets, ticked(11))
	first, err := a.first(t.Context())
	if err != nil || len(first.Sides) != 0 || len(first.Config.Repos) != 0 {
		t.Fatalf("before a reading: %+v, %v; want nothing served", first, err)
	}
	var side *pool.GitHub
	check := func(when, name string, same bool) {
		t.Helper()
		var got *pool.Settings
		if err := a.read(t.Context(), func(s *pool.Settings) { got = s }); err != nil {
			t.Fatal(err)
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

	o := accounts.Options{Store: st, Custody: a.custody, Next: a.next, Log: a.r.log}
	o.Connection, o.Options = fakeAt(t, "renamed", "other").Connection()
	a.reader = accounts.NewReader(&o)
	check("another name", "alice/renamed", true)
	saveToken(t, st, secrets, "key", "second")
	check("another text", "alice/renamed", false)

	if err := st.DropCredential(t.Context(), "key"); err != nil {
		t.Fatal(err)
	}
	var got *pool.Settings
	if err := a.read(t.Context(), func(s *pool.Settings) { got = s }); err != nil || got == nil || len(got.Sides) != 0 || len(got.Config.Repos) != 1 {
		t.Errorf("the key gone: %+v, %v; want the repository kept, with no key", got, err)
	}
}

// A reading somebody asks for comes at once, and the pool gets what is new.
func TestAReadingComesWhenAskedFor(t *testing.T) {
	st, secrets, gh := openStore(t), settings.NewSecrets(sealed.NewEphemeral()), fakeAt(t, "app")
	connectTo(t, gh)
	saveToken(t, st, secrets, "key", "text")
	a := sideOver(t, st, secrets, ticked(11, 12))
	if _, err := a.first(t.Context()); err != nil {
		t.Fatal(err)
	}
	given, ended := make(chan int), make(chan struct{})
	ctx, stop := context.WithCancel(t.Context())
	defer stop()
	go func() {
		defer close(ended)
		a.run(ctx, func(s *pool.Settings) { given <- len(s.Config.Repos) })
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
	a.readAgain()
	next(2)
	stop()
	<-ended
}

// Who is served is worked out against what the store kept from the last start,
// so a repository somebody unticked while the control plane was down leaves in
// its turn.
func TestWhomThePoolServesOutlastsARestart(t *testing.T) {
	st, secrets := openStore(t), settings.NewSecrets(sealed.NewEphemeral())
	set := ticked(11)
	at := time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC)
	reading := func(private bool) {
		t.Helper()
		at = at.Add(time.Minute)
		if _, err := st.SaveReading(t.Context(), &store.Account{ID: 1, Name: "acme", Credential: "key", ReadAt: at},
			[]serving.Repository{{ID: 11, Account: 1, Name: "app", Private: private}}, sideOver(t, st, secrets, set).next); err != nil {
			t.Fatal(err)
		}
	}
	check := func(when string, want []config.Repo) {
		t.Helper()
		s, err := sideOver(t, st, secrets, set).first(t.Context())
		if err != nil || len(s.Config.Repos) != len(want) || len(s.Config.Scopes) != len(want) {
			t.Fatalf("%s: %+v, %v; want %+v", when, s, err, want)
		}
		for i, r := range s.Config.Repos {
			if r.Key != want[i].Key || r.Name != want[i].Name || !slices.Equal(r.Profiles, want[i].Profiles) || !slices.Equal(r.Leaving, want[i].Leaving) {
				t.Errorf("%s: %+v, want %+v", when, r, want[i])
			}
		}
	}
	reading(true)
	check("ticked", []config.Repo{{Key: "repo/1/11", Name: "acme/app", Profiles: []string{"default"}}})
	clear(set.Repositories)
	leaves := []config.Repo{{Key: "repo/1/11", Name: "acme/app", Leaving: []string{"default"}}}
	check("unticked", leaves)
	check("a start later", leaves)
	reading(false)
	check("public", nil)
	if known, err := st.GitHub(t.Context()); err != nil || len(known.Serves) != 0 {
		t.Errorf("the store keeps %+v, %v; want nothing", known.Serves, err)
	}
}
