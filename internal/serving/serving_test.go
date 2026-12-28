package serving

import (
	"reflect"
	"slices"
	"testing"
	"time"

	"github.com/cplieger/manade/internal/config"
)

const (
	alice, acme, zoo = int64(1), int64(2), int64(3)
	app, web, api    = int64(11), int64(12), int64(21)
)

var (
	t0       = time.Date(2027, 1, 1, 0, 0, 0, 0, time.UTC)
	t1       = t0.Add(time.Hour)
	accounts = []Account{{ID: alice, Name: "alice"}, {ID: acme, Name: "acme", Organization: true, Installation: 7}, {ID: zoo, Name: "zoo"}}
	repos    = []Repository{
		{ID: app, Account: alice, Name: "app", Private: true},
		{ID: web, Account: alice, Name: "web", Private: true},
		{ID: api, Account: acme, Name: "api", Private: true},
	}
)

// ticked are settings that serve ids, each by its default profile build, with
// the profiles given by whom they serve.
func ticked(profiles map[string][]string, ids ...int64) *config.Settings {
	s := &config.Settings{Profiles: map[string]config.Profile{}, Repositories: map[string]config.Repository{}}
	for name, access := range profiles {
		s.Profiles[name] = config.Profile{Access: access}
	}
	for _, id := range ids {
		s.Repositories[config.RepositoryKey(id)] = config.Repository{DefaultProfile: "build", WriteVariable: true}
	}
	return s
}

func row(repo, account int64, profile string, since, leaving time.Time) Row {
	return Row{Repository: repo, Account: account, Profile: profile, Since: since, Leaving: leaving}
}

func TestNext(t *testing.T) {
	t.Parallel()
	var never time.Time
	all := map[string][]string{"build": {"*"}}
	serving := []Row{row(app, alice, "build", t0, never)}
	changed := func(id int64, f func(*Repository)) []Repository {
		out := slices.Clone(repos)
		for i := range out {
			if out[i].ID == id {
				f(&out[i])
			}
		}
		return out
	}
	for name, tc := range map[string]struct {
		before []Row
		set    *config.Settings
		repos  []Repository
		want   []Row
	}{
		"only a ticked repository":           {nil, ticked(all, app), repos, []Row{row(app, alice, "build", t1, never)}},
		"only a profile it may use":          {nil, ticked(map[string][]string{"build": {"*"}, "deploy": {"github:12"}}, app, web), repos, []Row{row(app, alice, "build", t1, never), row(web, alice, "build", t1, never), row(web, alice, "deploy", t1, never)}},
		"one that is served stays":           {serving, ticked(all, app), repos, serving},
		"one no longer ticked leaves":        {serving, ticked(all), repos, []Row{row(app, alice, "build", t0, t1)}},
		"one a profile lists no more leaves": {serving, ticked(map[string][]string{"build": {"github:12"}}, app), repos, []Row{row(app, alice, "build", t0, t1)}},
		"one that leaves keeps its time":     {[]Row{row(app, alice, "build", t0, t0)}, ticked(all), repos, []Row{row(app, alice, "build", t0, t0)}},
		"one that leaves comes back":         {[]Row{row(app, alice, "build", t0, t0)}, ticked(all, app), repos, serving},
		"public":                             {serving, ticked(all, app), changed(app, func(r *Repository) { r.Private = false }), []Row{}},
		"public while it leaves":             {[]Row{row(app, alice, "build", t0, t0)}, ticked(all), changed(app, func(r *Repository) { r.Private = false }), []Row{}},
		"not seen any more":                  {serving, ticked(all, app), repos[1:], []Row{}},
		"moved to another account":           {serving, ticked(all, app), changed(app, func(r *Repository) { r.Account = zoo }), []Row{row(app, zoo, "build", t1, never)}},
		"renamed":                            {serving, ticked(all, app), changed(app, func(r *Repository) { r.Name = "new" }), serving},
		"its profile is no more":             {serving, ticked(nil, app), repos, []Row{}},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			if got := Next(tc.before, tc.set, tc.repos, t1); !reflect.DeepEqual(got, tc.want) {
				t.Errorf("Next = %+v, want %+v", got, tc.want)
			}
		})
	}
}

func TestScopes(t *testing.T) {
	t.Parallel()
	set := ticked(map[string][]string{"build": {"*"}, "deploy": {"*"}}, app, api)
	var never time.Time
	got := NewPlaces(accounts, repos, "manade").Scopes([]Row{
		row(app, alice, "build", t0, never), row(app, alice, "deploy", t0, t1), row(web, alice, "build", t0, t1),
		row(api, acme, "build", t0, never), row(99, acme, "build", t0, t1), row(api, acme, "deploy", t0, t1), row(99, alice, "build", t0, never),
	}, set)
	want := []config.Scope{
		{Key: "org/2/build", Name: "acme", Owner: "acme", RunnerGroup: "manade-build", Account: acme, InstallationID: 7, Kind: config.ScopeOrg, Profiles: []string{"build"}, Leaving: []string{}},
		{Key: "org/2/deploy", Name: "acme", Owner: "acme", RunnerGroup: "manade-deploy", Account: acme, InstallationID: 7, Kind: config.ScopeOrg, Leaving: []string{"deploy"}},
		{Key: "repo/1/11", Name: "alice/app", Owner: "alice", Repository: app, Account: alice, Kind: config.ScopeRepo, Profiles: []string{"build"}, Leaving: []string{"deploy"}, DefaultProfile: "build", WriteVariable: true},
		{Key: "repo/1/12", Name: "alice/web", Owner: "alice", Repository: web, Account: alice, Kind: config.ScopeRepo, Leaving: []string{"build"}, WriteVariable: true},
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("Scopes =\n%+v\nwant\n%+v", got, want)
	}
}

func TestAPlaceNobodyKnows(t *testing.T) {
	t.Parallel()
	p := NewPlaces(accounts, repos, "manade")
	for _, key := range []string{"", "repo/11", "repo/1/99", "repo/1/x", "repo/2/11", "repo/9/11", "org/1/build", "org/99/build", "user/11", "acme/app"} {
		if sc, ok := p.Scope(key); ok {
			t.Errorf("Scope(%q) = %+v, want none", key, sc)
		}
	}
}
