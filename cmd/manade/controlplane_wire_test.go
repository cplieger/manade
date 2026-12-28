package main

import (
	"context"
	"log/slog"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/cplieger/manade/internal/config"
	"github.com/cplieger/manade/internal/github"
	"github.com/cplieger/manade/internal/hostlink"
	"github.com/cplieger/manade/internal/obs"
	"github.com/cplieger/manade/internal/pool"
	"github.com/cplieger/manade/internal/serving"
	"github.com/cplieger/manade/internal/store"
)

// openStoreAt opens the store under dataDir, as the control plane does.
func openStoreAt(dataDir string) (*store.Store, error) {
	return store.Open(context.Background(), dataDir, store.Options{})
}

func openStore(t *testing.T) *store.Store {
	t.Helper()
	st, err := openStoreAt(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = st.Close() })
	return st
}

// What the pool records of its scale sets reads back as it wrote it, and a
// drop removes only the record of the ID it names.
func TestScaleSetRecordsRoundTrip(t *testing.T) {
	st := openStore(t)
	recs := scaleSetRecords{st}
	at := time.Date(2026, 11, 17, 6, 0, 0, 0, time.UTC)
	sets := []github.ScaleSet{{Scope: "acme/app", Profile: "small", ID: 7}, {Scope: "acme/web", Profile: "large", ID: 9}}
	if err := recs.RecordScaleSets(t.Context(), sets, at); err != nil {
		t.Fatal(err)
	}
	got, err := recs.ScaleSets(t.Context())
	if err != nil || !slices.Equal(got, sets) {
		t.Errorf("ScaleSets() = %v, %v; want %v", got, err, sets)
	}
	stored, err := st.ScaleSets(t.Context())
	if err != nil || len(stored) != 2 || !stored[0].EnsuredAt.Equal(at) {
		t.Errorf("the store holds %+v, %v; want each ensured at %v", stored, err, at)
	}
	if err := recs.DropScaleSet(t.Context(), github.ScaleSet{Scope: "acme/app", Profile: "small", ID: 8}, at); err != nil {
		t.Fatal(err)
	}
	if err := recs.DropScaleSet(t.Context(), sets[1], at); err != nil {
		t.Fatal(err)
	}
	if got, err := recs.ScaleSets(t.Context()); err != nil || !slices.Equal(got, sets[:1]) {
		t.Errorf("ScaleSets() after the drops = %v, %v; want %v", got, err, sets[:1])
	}
}

func TestRouteRecordsRoundTrip(t *testing.T) {
	st := openStore(t)
	recs := routeRecords{st}
	at := time.Date(2026, 11, 17, 6, 0, 0, 0, time.UTC)
	rt := pool.Route{Repo: "acme/app", Variable: "MANADE_RUNNER", Value: "small"}
	if err := recs.RecordRoute(t.Context(), rt, at); err != nil {
		t.Fatal(err)
	}
	got, err := recs.Routes(t.Context())
	if err != nil || !slices.Equal(got, []pool.Route{rt}) {
		t.Errorf("Routes() = %v, %v; want %v", got, err, rt)
	}
	stored, err := st.Routes(t.Context())
	if err != nil || len(stored) != 1 || !stored[0].WrittenAt.Equal(at) {
		t.Errorf("the store holds %+v, %v; want it written at %v", stored, err, at)
	}
}

// A host with no connection answers a nil interface, which the pool reads
// as disconnected.
func TestHostLinksOfAnUnconnectedHost(t *testing.T) {
	api, ok := hostLinks{hostlink.NewServer(&hostlink.ServerOptions{Log: slog.New(slog.DiscardHandler)})}.Host("default")
	if ok || api != nil {
		t.Errorf("Host(default) = %v, %v; want nil and false", api, ok)
	}
}

func TestGitHubSideFollowsTheCredential(t *testing.T) {
	m, err := obs.New(version, slog.New(slog.DiscardHandler))
	if err != nil {
		t.Fatal(err)
	}
	if gh, err := githubSide(&config.GitHub{}, m, nil); gh != nil || err != nil {
		t.Errorf("githubSide(no credential) = %v, %v; want nil", gh, err)
	}
	t.Setenv("GITHUB_TOKEN", "test-token")
	cp, err := config.LoadControlPlane()
	if err != nil {
		t.Fatal(err)
	}
	gh, err := githubSide(&cp.GitHub, m, nil)
	if err != nil || gh == nil || gh.ScaleSets == nil || gh.REST == nil || gh.Sweep == nil {
		t.Errorf("githubSide(token) = %+v, %v; want every part", gh, err)
	}
}

// Who is served is worked out against what the store kept from the last start,
// so a repository somebody unticked while the control plane was down leaves in
// its turn.
func TestWhomThePoolServesOutlastsARestart(t *testing.T) {
	st := openStore(t)
	set := config.Defaults()
	set.Repositories = map[string]config.Repository{config.RepositoryKey(11): {DefaultProfile: "default", WriteVariable: true}}
	seen := &atGitHub{
		accounts:     []serving.Account{{ID: 1, Name: "acme"}},
		repositories: []serving.Repository{{ID: 11, Account: 1, Name: "app", Private: true}},
	}
	check := func(when string, want []config.Repo) {
		t.Helper()
		at, err := servedNow(t.Context(), st, set, seen)
		if err != nil || len(at.repos) != len(want) || len(at.scopes) != len(want) {
			t.Fatalf("%s: %+v, %v; want %+v", when, at, err, want)
		}
		for i, sc := range at.repos {
			if sc.Key != want[i].Key || sc.Name != want[i].Name || !slices.Equal(sc.Profiles, want[i].Profiles) || !slices.Equal(sc.Leaving, want[i].Leaving) {
				t.Errorf("%s: %+v, want %+v", when, sc, want[i])
			}
			if known, ok := at.places.Scope(sc.Key); !ok || known.Name != sc.Name {
				t.Errorf("%s: the key %s names %+v, %v", when, sc.Key, known, ok)
			}
		}
	}
	check("ticked", []config.Repo{{Key: "repo/1/11", Name: "acme/app", Profiles: []string{"default"}}})
	clear(set.Repositories)
	check("unticked", []config.Repo{{Key: "repo/1/11", Name: "acme/app", Leaving: []string{"default"}}})
	check("a start later", []config.Repo{{Key: "repo/1/11", Name: "acme/app", Leaving: []string{"default"}}})
	seen.repositories[0].Private = false
	check("public", nil)
	if rows, err := st.Serves(t.Context()); err != nil || len(rows) != 0 {
		t.Errorf("the store keeps %+v, %v; want nothing", rows, err)
	}
}

// Every host of the settings has the section the pool delivers it, under the
// hash the host will report for it.
func TestPoolSettingsHoldEachHostsSection(t *testing.T) {
	set, seen := firstBoot()
	s, err := poolSettings(set, &served{places: serving.NewPlaces(seen.accounts, seen.repositories, set.Pool.Name)}, 3, nil, slog.New(slog.DiscardHandler))
	if err != nil {
		t.Fatal(err)
	}
	if s.Revision != 3 || len(s.Config.Hosts) == 0 || len(s.Sections) != len(s.Config.Hosts) {
		t.Fatalf("revision %d with %d hosts and %d sections", s.Revision, len(s.Config.Hosts), len(s.Sections))
	}
	for i := range s.Config.Hosts {
		name := s.Config.Hosts[i].Name
		sec := s.Sections[name]
		if hash, err := sec.Body.Hash(); err != nil || hash != sec.Hash || sec.Body.Revision != 3 {
			t.Errorf("section of %s = %+v; its settings hash to %s, %v", name, sec, hash, err)
		}
		if _, err := config.ParsePart(&config.Self{Name: name}, sec.Body.Settings); err != nil {
			t.Errorf("%s refuses its section: %v", name, err)
		}
	}
}

// A profile that could get out of its host's job rules is in no part and in
// nothing the pool serves, whatever let it into the settings, and the log
// names it. One whose number is only too large keeps running.
func TestAProfileARuleStopsRunsNowhere(t *testing.T) {
	set := config.Defaults()
	escapes, long := set.Profiles["default"], set.Profiles["default"]
	escapes.Access, escapes.Privileged, long.MaxLifetime = []string{"github:1"}, true, config.MillisOf(144*time.Hour)
	set.Profiles["escapes"], set.Profiles["long"] = escapes, long
	set.Installation.HostAddress = "cp.example:7464"
	log := &syncBuffer{}
	s, err := poolSettings(set, &served{places: serving.NewPlaces(nil, nil, "")}, 1, nil, slog.New(slog.NewTextHandler(log, nil)))
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := s.Config.Profile("escapes"); ok || strings.Contains(string(s.Sections["default"].Body.Settings), "escapes") {
		t.Errorf("the pool serves it: %s", s.Sections["default"].Body.Settings)
	}
	if _, ok := s.Config.Profile("long"); !ok || !strings.Contains(string(s.Sections["default"].Body.Settings), "long") {
		t.Error("the pool leaves out a profile no rule stops")
	}
	for _, want := range []string{
		`level=ERROR msg="A profile runs nowhere until its settings are repaired" profile=escapes finding="profiles[escapes].container.privileged: needs_open_host"`,
		`level=ERROR msg="A host takes no job until its settings are repaired" finding="installation.host_address: pattern"`,
		`level=WARN msg="A setting is outside what this version takes, so somebody should look at it" finding="profiles[long].container.max_lifetime_ms: range"`,
	} {
		if !strings.Contains(log.String(), want) {
			t.Errorf("the log lacks %s:\n%s", want, log)
		}
	}
}
