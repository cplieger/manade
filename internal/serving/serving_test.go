package serving

import (
	"reflect"
	"slices"
	"testing"
	"time"

	"github.com/cplieger/manade/internal/config"
)

const (
	alice, acme, zoo   = int64(1), int64(2), int64(3)
	app, web, api, cli = int64(11), int64(12), int64(21), int64(22)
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

func row(repo, account int64, profile string, leaving time.Time) Row {
	return Row{Repository: repo, Account: account, Profile: profile, Leaving: leaving}
}

func TestNext(t *testing.T) {
	t.Parallel()
	var never time.Time
	all := map[string][]string{"build": {"*"}}
	serving := []Row{row(app, alice, "build", never)}
	gone := func(leaving, out time.Time) Row {
		return Row{Repository: app, Account: alice, Profile: "build", Leaving: leaving, Out: out}
	}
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
		"only a ticked repository":           {nil, ticked(all, app), repos, []Row{row(app, alice, "build", never)}},
		"only a profile it may use":          {nil, ticked(map[string][]string{"build": {"*"}, "deploy": {"github:12"}}, app, web), repos, []Row{row(app, alice, "build", never), row(web, alice, "build", never), row(web, alice, "deploy", never)}},
		"one that is served stays":           {serving, ticked(all, app), repos, serving},
		"one no longer ticked leaves":        {serving, ticked(all), repos, []Row{row(app, alice, "build", t1)}},
		"one a profile lists no more leaves": {serving, ticked(map[string][]string{"build": {"github:12"}}, app), repos, []Row{row(app, alice, "build", t1)}},
		"one that leaves keeps its time":     {[]Row{row(app, alice, "build", t0)}, ticked(all), repos, []Row{row(app, alice, "build", t0)}},
		"one that leaves comes back":         {[]Row{row(app, alice, "build", t0)}, ticked(all, app), repos, serving},
		"public":                             {serving, ticked(all, app), changed(app, func(r *Repository) { r.Private = false }), []Row{gone(t1, t1)}},
		"public while it leaves":             {[]Row{row(app, alice, "build", t0)}, ticked(all), changed(app, func(r *Repository) { r.Private = false }), []Row{gone(t0, t1)}},
		"one that is out keeps its times":    {[]Row{gone(t0, t0)}, ticked(all), repos, []Row{gone(t0, t0)}},
		"one that is out comes back":         {[]Row{gone(t0, t0)}, ticked(all, app), repos, serving},
		"not seen any more":                  {serving, ticked(all, app), repos[1:], []Row{gone(t1, t1)}},
		"moved to another account":           {serving, ticked(all, app), changed(app, func(r *Repository) { r.Account = zoo }), []Row{gone(t1, t1), row(app, zoo, "build", never)}},
		"renamed":                            {serving, ticked(all, app), changed(app, func(r *Repository) { r.Name = "new" }), serving},
		"its profile is no more":             {serving, ticked(nil, app), repos, []Row{gone(t1, t1)}},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			if got := Next(tc.before, tc.set, tc.repos, t1); !reflect.DeepEqual(got, tc.want) {
				t.Errorf("Next = %+v, want %+v", got, tc.want)
			}
		})
	}
}

func TestServe(t *testing.T) {
	t.Parallel()
	set := ticked(map[string][]string{"build": {"*"}, "deploy": {"*"}}, app, api)
	set.Repositories[config.RepositoryKey(api)] = config.Repository{DefaultProfile: "deploy"}
	var never time.Time
	scopes, repos := NewPlaces(accounts, append(slices.Clone(repos), Repository{ID: cli, Account: acme, Name: "cli", Private: true}), "manade").Serve([]Row{
		row(app, alice, "build", never), row(app, alice, "deploy", t1), row(web, alice, "build", t1),
		row(api, acme, "build", never), row(api, acme, "deploy", t1), row(cli, acme, "build", t1),
		row(99, acme, "build", t1), row(99, alice, "build", never), row(app, zoo, "build", never),
		{Repository: web, Account: alice, Profile: "deploy", Leaving: t0, Out: t1},
	}, set)
	at := func(key, name string, account, repo int64) config.Place {
		p := config.Place{Key: key, Name: name, Owner: "alice", Account: account, Repository: repo, Kind: config.ScopeRepo}
		if account == acme {
			p.Owner, p.InstallationID = "acme", 7
		}
		if repo == 0 {
			p.Kind = config.ScopeOrg
		}
		return p
	}
	wantScopes := []config.Scope{
		{Place: at("org/2/build", "acme", acme, 0), RunnerGroup: "manade-build", Profiles: []string{"build"}, Repos: []string{"repo/2/21", "repo/2/22"}},
		{Place: at("org/2/deploy", "acme", acme, 0), RunnerGroup: "manade-deploy", Profiles: []string{"deploy"}, Repos: []string{"repo/2/21"}},
		{Place: at("repo/1/11", "alice/app", alice, app), Profiles: []string{"build", "deploy"}, Repos: []string{"repo/1/11"}},
		{Place: at("repo/1/12", "alice/web", alice, web), Profiles: []string{"build"}, Repos: []string{"repo/1/12"}},
	}
	wantRepos := []config.Repo{
		{Place: at("repo/1/11", "alice/app", alice, app), Profiles: []string{"build"}, Leaving: []string{"deploy"}, DefaultProfile: "build", WriteVariable: true},
		{Place: at("repo/1/12", "alice/web", alice, web), Leaving: []string{"build"}, WriteVariable: true},
		{Place: at("repo/2/21", "acme/api", acme, api), Profiles: []string{"build"}, Leaving: []string{"deploy"}, DefaultProfile: "deploy"},
		{Place: at("repo/2/22", "acme/cli", acme, cli), Leaving: []string{"build"}, WriteVariable: true},
	}
	if !reflect.DeepEqual(scopes, wantScopes) {
		t.Errorf("scopes =\n%+v\nwant\n%+v", scopes, wantScopes)
	}
	if !reflect.DeepEqual(repos, wantRepos) {
		t.Errorf("repositories =\n%+v\nwant\n%+v", repos, wantRepos)
	}
}

func TestOut(t *testing.T) {
	t.Parallel()
	got := NewPlaces(accounts, repos, "manade").Out([]Row{
		row(app, alice, "build", t0),
		{Repository: web, Account: alice, Profile: "build", Leaving: t0, Out: t1},
		{Repository: api, Account: acme, Profile: "deploy", Leaving: t0, Out: t1},
		{Repository: 99, Account: 98, Profile: "build", Leaving: t0, Out: t1},
	})
	want := []Out{
		{Profile: "build", Scope: "repo/1/12", Repository: web, Account: alice},
		{Profile: "deploy", Scope: "org/2/deploy", Repository: api, Account: acme},
		{Profile: "build", Scope: "repo/98/99", Repository: 99, Account: 98},
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("Out = %+v, want %+v", got, want)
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
