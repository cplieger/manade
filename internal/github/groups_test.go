package github

import (
	"cmp"
	"errors"
	"fmt"
	"net/http"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/cplieger/forgeapi/v3"
	"github.com/cplieger/forgeapi/v3/github/actions"
	"github.com/cplieger/forgeapi/v3/github/githubtest"
	"github.com/cplieger/go/core/masked"
	"github.com/cplieger/go/core/slogx/capture"
	"github.com/cplieger/manade/internal/config"
)

var acmeOwner = forgeapi.Owner{Login: "acme", ForgeID: 1, Kind: forgeapi.OwnerOrg}

// org is acme with two repositories, seen by GitHub's API and by its service for
// scale sets.
type org struct {
	*ScaleSets
	t       *testing.T
	api     *githubtest.Fake
	sets    *broker
	cfg     *config.Config
	at      *Stand
	saved   []ScaleSet
	taken   map[string]Taken
	github  *fakeGitHub
	metrics *recorder
	log     *capture.Recorder
	clock   *clock
}

const groupName = "home-small"

func newOrg(t *testing.T) *org {
	t.Helper()
	f := newFake(t)
	cfg, _ := load(t, false, []config.Scope{grouped(groupName, served("acme", "small"))})
	o := &org{t: t, api: githubtest.New(t, forgeapi.ProductGitHubCom), sets: newBroker(t, f, "acme"), cfg: cfg}
	for id, private := range map[int64]bool{11: true, 12: true, 13: true, 14: false} {
		o.api.AddRepo(&githubtest.Repo{ID: id, Name: map[bool]string{true: "private", false: "public"}[private], Owner: acmeOwner, Private: private})
	}
	o.api.Actions.AddRunnerGroup("acme", &githubtest.RunnerGroup{ID: 1, Name: "Default", Visibility: "all", Default: true, AllowsPublicRepos: true})
	_, key := load(t, false, nil)
	key.Connection, key.Options = o.api.Connection()
	var err error
	if key.Token, err = forgeapi.NewStaticSource(key.Connection, masked.NewSecret(testToken), key.Options...); err != nil {
		t.Fatal(err)
	}
	o.clock = &clock{t: time.Now()}
	o.ScaleSets, o.metrics, o.log = newTestScaleSets(t, f, key, o.clock)
	o.rest.auth.gh = key
	o.at = &Stand{Scope: scope(t, cfg, "acme"), Made: map[string]ScaleSet{}, Repos: []int64{11, 12}}
	o.github = f
	o.named(o.at.Scope.Account)
	return o
}

// named has the organization's name belong to the organization number id.
func (o *org) named(id int64) {
	o.github.route(restPath(&o.at.Scope.Place), reply(http.StatusOK, fmt.Sprintf(`{"login":"acme","id":%d}`, id)))
}

// ensure keeps what is made as the pool does, and answers the scale set.
func (o *org) ensure() ScaleSet {
	o.t.Helper()
	o.saved = nil
	sets, taken, err := o.Ensure(o.t.Context(), o.cfg, o.at, func(ss ScaleSet) error {
		o.saved = append(o.saved, ss)
		o.at.Made[ss.Profile] = ss
		return nil
	})
	if err != nil || len(sets)+len(taken) != 1 {
		o.t.Fatalf("Ensure = %+v, %+v, %v", sets, taken, err)
	}
	if o.taken = taken; len(taken) > 0 {
		return ScaleSet{}
	}
	return sets[0]
}

func (o *org) group(id int64) githubtest.RunnerGroup {
	o.t.Helper()
	g, ok := o.api.Actions.RunnerGroup("acme", id)
	if !ok {
		o.t.Fatalf("GitHub has no runner group %d", id)
	}
	return g
}

// writes counts what was changed at either side.
func (o *org) writes() int {
	n := len(o.sets.patches) + o.sets.nextSet
	for _, r := range o.api.Requests() {
		if !strings.HasPrefix(r.Route, http.MethodGet) {
			n++
		}
	}
	return n
}

// The group is there, closed to everybody else, before the scale set, and each is
// saved by itself. A second time changes nothing.
func TestAnOrganizationGetsAGroupOfItsOwn(t *testing.T) {
	t.Parallel()
	o := newOrg(t)
	ss := o.ensure()
	g := o.group(ss.Group)
	if g.Name != groupName || g.Visibility != "selected" || g.AllowsPublicRepos || !slices.Equal(g.RepoIDs, []int64{11, 12}) {
		t.Errorf("the group %+v, want it for 11 and 12 alone", g)
	}
	if st := o.sets.sets[ss.ID]; st == nil || int64(st.group) != ss.Group || st.name != "small" {
		t.Errorf("the scale set %+v, want small in group %d", st, ss.Group)
	}
	if len(o.saved) != 2 || o.saved[0].ID != 0 || o.saved[0].Group != ss.Group || o.saved[1] != ss {
		t.Errorf("saved %+v, want the group and then its scale set", o.saved)
	}
	before := o.writes()
	if again := o.ensure(); again != ss || len(o.saved) != 0 || o.writes() != before {
		t.Errorf("a second time: %+v, saved %+v, %d writes; want nothing changed", again, o.saved, o.writes()-before)
	}
}

// What an older version left in another group takes the same jobs, and nobody serves it there.
// It is named once, and looked for once an hour.
func TestAScaleSetForTheSameJobsInAnotherGroupIsNamed(t *testing.T) {
	t.Parallel()
	o := newOrg(t)
	o.api.Actions.AddRunnerGroup("acme", &githubtest.RunnerGroup{ID: 7, Name: "theirs", Visibility: "selected", RepoIDs: []int64{13}})
	o.api.Actions.AddRunnerGroup("acme", &githubtest.RunnerGroup{ID: 8, Name: "shared", Visibility: "selected", RepoIDs: []int64{12, 13}})
	o.sets.set(70, fakeSet{name: "small", labels: []string{"small"}, group: 1})
	o.sets.set(71, fakeSet{name: "old", labels: []string{"small", "linux"}, group: 8})
	o.sets.set(72, fakeSet{name: "large", labels: []string{"large"}, group: 1})
	o.sets.set(73, fakeSet{name: "small", labels: []string{"small"}, group: 7}) // no job of ours can go there
	o.ensure()
	look := func(want float64, said int) {
		t.Helper()
		o.LookAround(t.Context(), []*Stand{o.at})
		if n, m := sample(t, o.metrics, `manade_scale_sets_foreign{scope="acme"}`), countOf(o.log.Messages(), "github.scale_set.foreign"); n != want || m != said {
			t.Errorf("%v scale sets take the same jobs, named %d times; want %v and %d", n, m, want, said)
		}
	}
	look(2, 1)
	delete(o.sets.sets, 70)
	delete(o.sets.sets, 71)
	look(2, 1) // a moment later nobody looks
	o.clock.t = o.clock.t.Add(lookAgain)
	look(0, 1)
}

// byHand changes o's group as an owner of the organization can.
func (o *org) byHand(id int64, ch *actions.RunnerGroupChange, repos []int64) {
	o.t.Helper()
	c, err := o.rest.auth.forge(o.t.Context(), &o.at.Scope.Place)
	if err == nil && ch != nil {
		ch.Name = cmp.Or(ch.Name, groupName)
		_, err = actions.UpdateRunnerGroup(o.t.Context(), c, "acme", id, ch)
	}
	if err == nil && repos != nil {
		err = actions.SetRunnerGroupRepos(o.t.Context(), c, "acme", id, repos)
	}
	if err != nil {
		o.t.Fatal(err)
	}
}

func TestAGroupIsPutRight(t *testing.T) {
	t.Parallel()
	everybody, public := actions.VisibilityAll, true
	for name, change := range map[string]func(*org, int64){
		"opened to all":              func(o *org, id int64) { o.byHand(id, &actions.RunnerGroupChange{Visibility: &everybody}, nil) },
		"opened to public ones":      func(o *org, id int64) { o.byHand(id, &actions.RunnerGroupChange{AllowsPublicRepos: &public}, nil) },
		"renamed":                    func(o *org, id int64) { o.byHand(id, &actions.RunnerGroupChange{Name: "mine"}, nil) },
		"another repository":         func(o *org, id int64) { o.byHand(id, nil, []int64{11, 12, 13}) },
		"a repository taken off":     func(o *org, id int64) { o.byHand(id, nil, []int64{12}) },
		"the pool has a new name":    func(o *org, _ int64) { o.at.Scope.RunnerGroup = "other-small" },
		"the pool serves one more":   func(o *org, _ int64) { o.at.Repos = []int64{13, 11, 12} },
		"the pool serves one fewer":  func(o *org, _ int64) { o.at.Repos = []int64{12} },
		"the pool serves none there": func(o *org, _ int64) { o.at.Repos = nil },
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			o := newOrg(t)
			ss := o.ensure()
			change(o, ss.Group)
			if again := o.ensure(); again != ss {
				t.Errorf("Ensure = %+v, want %+v as before", again, ss)
			}
			g, want := o.group(ss.Group), slices.Sorted(slices.Values(o.at.Repos))
			if g.Name != o.at.Scope.RunnerGroup || g.Visibility != "selected" || g.AllowsPublicRepos || !slices.Equal(slices.Sorted(slices.Values(g.RepoIDs)), want) {
				t.Errorf("the group %+v, want %s for %v alone", g, o.at.Scope.RunnerGroup, want)
			}
		})
	}
}

// A group or a scale set somebody deleted is made anew. The old scale set goes
// where it still stands somewhere, since it would draw jobs nobody serves.
func TestWhatSomebodyDeletedIsMadeAnew(t *testing.T) {
	t.Parallel()
	o := newOrg(t)
	first := o.ensure()
	c, err := o.rest.auth.forge(t.Context(), &o.at.Scope.Place)
	if err == nil {
		err = actions.DeleteRunnerGroup(t.Context(), c, "acme", first.Group)
	}
	if err != nil {
		t.Fatal(err)
	}
	o.sets.sets[first.ID].group = 1 // as GitHub moves the runners of a deleted group
	second := o.ensure()
	if second.ID == first.ID || o.sets.sets[first.ID] != nil || int64(o.sets.sets[second.ID].group) != second.Group {
		t.Errorf("after the group went: %+v, the old one %+v; want a new one alone", second, o.sets.sets[first.ID])
	}
	delete(o.sets.sets, second.ID)
	if third := o.ensure(); third.ID == second.ID || third.Group != second.Group || len(o.saved) != 1 {
		t.Errorf("after the scale set went: %+v, saved %+v; want a new one in group %d", third, o.saved, second.Group)
	}
}

// The scale set that manade had before it took a runner group over goes, also while another
// one has its name in there: it would draw jobs that nobody serves.
func TestTheScaleSetOfAGroupThatWentGoes(t *testing.T) {
	t.Parallel()
	o := newOrg(t)
	first := o.ensure()
	o.sets.sets[first.ID].group = 1
	o.api.Actions.AddRunnerGroup("acme", &githubtest.RunnerGroup{ID: 5, Name: groupName, Visibility: "selected"})
	o.sets.set(77, fakeSet{name: "small", labels: []string{"small"}, group: 5})
	at := *o.at
	at.Made = map[string]ScaleSet{"small": {ID: first.ID, Group: 5}}
	_, taken, err := o.Ensure(t.Context(), o.cfg, &at, func(ScaleSet) error { return nil })
	if err != nil || taken["small"] != (Taken{ID: 77, Name: "small"}) {
		t.Errorf("taken %+v, %v; want number 77 told", taken, err)
	}
	if o.sets.sets[first.ID] != nil || o.sets.sets[77] == nil {
		t.Errorf("at GitHub %+v, want the old one gone and the other left alone", o.sets.sets)
	}
}

// manade takes nothing over by its name, and changes nothing there.
func TestATakenNameIsLeftAlone(t *testing.T) {
	t.Parallel()
	t.Run("a runner group", func(t *testing.T) {
		t.Parallel()
		o := newOrg(t)
		o.api.Actions.AddRunnerGroup("acme", &githubtest.RunnerGroup{ID: 5, Name: "Home-Small", Visibility: "all"})
		before := o.writes()
		if ss := o.ensure(); ss != (ScaleSet{}) || o.taken["small"] != (Taken{Group: true, ID: 5, Name: "Home-Small"}) || len(o.saved) != 0 || o.writes() != before {
			t.Errorf("Ensure = %+v, taken %+v, saved %+v, %d writes; want group 5 told and nothing done", ss, o.taken, o.saved, o.writes()-before)
		}
	})
	t.Run("the pool's new name", func(t *testing.T) {
		t.Parallel()
		o := newOrg(t)
		ss := o.ensure()
		o.api.Actions.AddRunnerGroup("acme", &githubtest.RunnerGroup{ID: 5, Name: "other-small", Visibility: "all"})
		o.at.Scope.RunnerGroup = "other-small"
		o.byHand(ss.Group, nil, []int64{11})
		if again := o.ensure(); again != ss || o.group(ss.Group).Name != groupName || len(o.group(ss.Group).RepoIDs) != 2 {
			t.Errorf("Ensure = %+v, the group %+v; want its own one kept under its old name and put right", again, o.group(ss.Group))
		}
	})
	t.Run("a scale set", func(t *testing.T) {
		t.Parallel()
		f := newFake(t)
		cfg, key := load(t, false, []config.Scope{served("acme/app", "small", "big")})
		b := newBroker(t, f, "acme/app")
		b.set(1, fakeSet{name: "small", labels: []string{"small"}, group: 1, disableUpdate: true})
		s, _, _ := newTestScaleSets(t, f, key, &clock{t: time.Now()})
		sets, taken, err := s.Ensure(t.Context(), cfg, &Stand{Scope: scope(t, cfg, "acme/app")}, func(ScaleSet) error { return nil })
		if err != nil || len(sets) != 1 || sets[0].Profile != "big" || taken["small"] != (Taken{ID: 1, Name: "small"}) || len(taken) != 1 {
			t.Errorf("Ensure = %+v, taken %+v, %v; want big made and small told", sets, taken, err)
		}
		if len(b.patches) != 0 || b.sets[1] == nil {
			t.Error("the scale set of somebody else was changed")
		}
	})
}

// GitHub never changes the labels of a scale set, so one that takes other jobs gives way to
// one that takes the profile's.
func TestAScaleSetWithOtherLabelsIsMadeAnew(t *testing.T) {
	t.Parallel()
	for name, labels := range map[string][]string{"another one": {"linux"}, "one more": {"small", "linux"}} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			f := newFake(t)
			cfg, key := load(t, false, []config.Scope{served("acme/app", "small")})
			b := newBroker(t, f, "acme/app")
			b.set(1, fakeSet{name: "small", labels: labels, group: 1, disableUpdate: true})
			s, _, _ := newTestScaleSets(t, f, key, &clock{t: time.Now()})
			sets, taken, err := s.Ensure(t.Context(), cfg, &Stand{Scope: scope(t, cfg, "acme/app"), Made: map[string]ScaleSet{"small": {ID: 1}}}, func(ScaleSet) error { return nil })
			if err != nil || len(taken) != 0 || len(sets) != 1 || sets[0].ID == 1 || len(b.sets) != 1 || !slices.Equal(b.sets[sets[0].ID].labels, []string{"small"}) {
				t.Errorf("Ensure = %+v, taken %+v, %v; at GitHub %+v; want one new one", sets, taken, err, b.sets)
			}
		})
	}
}

// An organization's place is proven by the group's rights, its list and the scale
// set in it.
func TestAnOrganizationsPlaceIsProven(t *testing.T) {
	t.Parallel()
	everybody, public := actions.VisibilityAll, true
	for name, tc := range map[string]struct {
		change func(*org, ScaleSet)
		want   error
	}{
		"as it was made":           {func(*org, ScaleSet) {}, nil},
		"one served not on it yet": {func(o *org, ss ScaleSet) { o.byHand(ss.Group, nil, []int64{11}) }, nil},
		"open to all":              {func(o *org, ss ScaleSet) { o.byHand(ss.Group, &actions.RunnerGroupChange{Visibility: &everybody}, nil) }, errGroupOpen},
		"open to public ones": {func(o *org, ss ScaleSet) {
			o.byHand(ss.Group, &actions.RunnerGroupChange{AllowsPublicRepos: &public}, nil)
		}, errGroupOpen},
		"a repository not served":   {func(o *org, ss ScaleSet) { o.byHand(ss.Group, nil, []int64{11, 12, 13}) }, errGroupList},
		"a public repository":       {func(o *org, ss ScaleSet) { o.at.Repos = []int64{11, 12, 14}; o.byHand(ss.Group, nil, o.at.Repos) }, errGroupList},
		"the scale set moved":       {func(o *org, ss ScaleSet) { o.sets.sets[ss.ID].group = 1 }, errGroupEmpty},
		"the scale set was deleted": {func(o *org, ss ScaleSet) { delete(o.sets.sets, ss.ID) }, errGroupEmpty},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			o := newOrg(t)
			tc.change(o, o.ensure())
			if ok, err := o.Private(t.Context(), o.at); ok != (tc.want == nil) || !errors.Is(err, tc.want) {
				t.Errorf("Private = %v, %v; want %v", ok, err, tc.want)
			}
		})
	}
}

// GitHub gives its lists in pages of at most 100, and what counts can be behind
// the first one.
func TestALongListIsReadToItsEnd(t *testing.T) {
	t.Parallel()
	const pageful = 100
	t.Run("the repositories of a group", func(t *testing.T) {
		t.Parallel()
		for last, want := range map[bool]error{true: nil, false: errGroupList} {
			o := newOrg(t)
			ss := o.ensure()
			o.at.Repos = nil
			for id := int64(1001); id <= 1001+pageful; id++ {
				o.api.AddRepo(&githubtest.Repo{ID: id, Name: fmt.Sprintf("r%d", id), Owner: acmeOwner, Private: id <= 1000+pageful || last})
				o.at.Repos = append(o.at.Repos, id)
			}
			o.byHand(ss.Group, nil, o.at.Repos)
			if ok, err := o.Private(t.Context(), o.at); ok != last || !errors.Is(err, want) {
				t.Errorf("the last of %d repositories private %v: Private = %v, %v; want %v", pageful+1, last, ok, err, want)
			}
		}
	})
	t.Run("the groups", func(t *testing.T) {
		t.Parallel()
		o := newOrg(t)
		for id := int64(2); id <= 1+pageful; id++ {
			o.api.Actions.AddRunnerGroup("acme", &githubtest.RunnerGroup{ID: id, Name: fmt.Sprintf("g%d", id), Visibility: "all"})
		}
		first := o.ensure()
		if again := o.ensure(); again != first || len(o.saved) != 0 {
			t.Errorf("behind %d groups: %+v, then %+v with %+v saved; want the same one, saved once", pageful, first, again, o.saved)
		}
	})
}

// Nothing is made on top of a group the store did not take: after a restart nobody
// could say whose it is.
func TestNothingFollowsAGroupTheStoreDidNotTake(t *testing.T) {
	t.Parallel()
	o := newOrg(t)
	full := errors.New("test: the disk is full")
	sets, _, err := o.Ensure(t.Context(), o.cfg, o.at, func(ScaleSet) error { return full })
	if err == nil || len(sets) != 0 || len(o.sets.sets) != 0 {
		t.Errorf("Ensure = %+v, %v with %d scale sets at GitHub; want an error and none", sets, err, len(o.sets.sets))
	}
}

// An organization's scale set takes its runner group with it, unless somebody else's
// scale set stands in there.
func TestADeletedScaleSetTakesItsGroup(t *testing.T) {
	t.Parallel()
	for name, tc := range map[string]struct {
		arrange func(*org, ScaleSet)
		group   bool
	}{
		"alone":                    {func(*org, ScaleSet) {}, false},
		"its set is gone already":  {func(o *org, ss ScaleSet) { delete(o.sets.sets, ss.ID) }, false},
		"another set stands in it": {func(o *org, ss ScaleSet) { o.sets.set(77, fakeSet{name: "theirs", group: int(ss.Group)}) }, true},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			o := newOrg(t)
			ss := o.ensure()
			tc.arrange(o, ss)
			for range 2 { // the first answer can be lost
				if err := o.Delete(t.Context(), o.at.Scope, ss); err != nil {
					t.Fatalf("Delete = %v", err)
				}
			}
			_, group := o.api.Actions.RunnerGroup("acme", ss.Group)
			if o.sets.sets[ss.ID] != nil || group != tc.group {
				t.Errorf("the scale set %+v, its group there %t; want the set gone and the group %t", o.sets.sets[ss.ID], group, tc.group)
			}
			if _, ok := o.api.Actions.RunnerGroup("acme", 1); !ok {
				t.Error("the organization's own group is gone")
			}
		})
	}
	t.Run("another organization has the name", func(t *testing.T) {
		t.Parallel()
		o := newOrg(t)
		ss := o.ensure()
		o.named(o.at.Scope.Account + 1)
		if err := o.Delete(t.Context(), o.at.Scope, ss); !errors.Is(err, errRenamed) {
			t.Errorf("Delete = %v, want errRenamed", err)
		}
		if _, group := o.api.Actions.RunnerGroup("acme", ss.Group); !group || o.sets.sets[ss.ID] == nil {
			t.Error("something was deleted there, want nothing touched")
		}
	})
	t.Run("a group alone", func(t *testing.T) {
		t.Parallel()
		o := newOrg(t)
		ss := o.ensure()
		if err := o.Delete(t.Context(), o.at.Scope, ScaleSet{Scope: ss.Scope, Name: ss.Name, Profile: ss.Profile, Group: ss.Group}); err != nil {
			t.Fatal(err)
		}
		if _, group := o.api.Actions.RunnerGroup("acme", ss.Group); !group || o.sets.sets[ss.ID] == nil {
			t.Error("a group whose scale set the record does not name is gone, want both kept")
		}
	})
}
