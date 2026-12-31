package pool

import (
	"errors"
	"fmt"
	"slices"
	"testing"
	"time"

	"github.com/cplieger/manade/internal/config"
	"github.com/cplieger/manade/internal/github"
)

const (
	orgAPI = "orga/api"
	orgCLI = "orga/cli"
)

// twoRepos is an organization with two repositories, whose jobs of small run in
// one scale set.
func twoRepos() *config.Config {
	return poolConfig([]hostSpec{{name: "default", cpus: 8, mem: 32}},
		[]profileSpec{{name: "small", hosts: []string{"default"}, cpus: 2, mem: 4}}, orgAPI, orgCLI)
}

func (r *rig) shared() *book { return r.book("orga/small", "small") }

// queued hands the pool one read of both repositories, each job by its run.
func (r *rig) queued(qs ...github.Queue) {
	for i := range qs {
		for k := range qs[i].Jobs {
			j := &qs[i].Jobs[k]
			j.Repo, j.Name, j.Profile = qs[i].Repo, "job", "small"
		}
	}
	r.p.queued(r.now, qs)
}

func runsOf(ago time.Duration, now time.Time, runs ...int64) []github.QueuedJob {
	var out []github.QueuedJob
	for _, run := range runs {
		out = append(out, github.QueuedJob{RunID: run, Created: now.Add(-ago)})
	}
	return out
}

func TestTheJobsOfAnOrganizationsRepositoriesAreReadAndRanked(t *testing.T) {
	t.Parallel()
	r := quietRig(t, twoRepos())
	r.queued(github.Queue{Repo: orgAPI, Complete: true, Jobs: runsOf(time.Minute, r.now, 1)}, github.Queue{Repo: orgCLI, Complete: true, Jobs: runsOf(time.Hour, r.now, 2)})
	snap := r.reg.Snapshot()
	var got []string
	for _, w := range snap.Waiting {
		got = append(got, w.Repo)
	}
	if !slices.Equal(got, []string{orgCLI, orgAPI}) {
		t.Errorf("waiting jobs of %v, want both, the older first", got)
	}
	if n := r.reg.Capacity(r.shared().ss, r.now); n != 3 {
		t.Errorf("capacity %d, want both jobs and a free place", n)
	}

	r.queued(github.Queue{Repo: orgAPI}, github.Queue{Repo: orgCLI, Complete: true, Jobs: runsOf(time.Hour, r.now, 2)})
	r.poll(r.shared(), github.Stats{})
	if n := r.reg.Capacity(r.shared().ss, r.now); n != 2 {
		t.Errorf("capacity %d with one repository that cannot be read, want the other's job and a free place: its own job can have run since", n)
	}
	r.queued(github.Queue{Repo: orgAPI}, github.Queue{Repo: orgCLI})
	r.poll(r.shared(), github.Stats{})
	if n := r.reg.Capacity(r.shared().ss, r.now); n != 0 {
		t.Errorf("capacity %d with no repository read whole, want 0", n)
	}
}

// What others have in an organization is looked at once manade's own scale sets stand there,
// and in no single repository, where Ensure sees all of them.
func TestAnOrganizationIsLookedAroundInOnceItsScaleSetsStand(t *testing.T) {
	t.Parallel()
	for name, tc := range map[string]struct {
		cfg  *config.Config
		want []string
	}{
		"an organization": {twoRepos(), []string{"orga/small"}},
		"a repository":    {oneHost(), nil},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			r := quietRig(t, tc.cfg)
			r.tick()
			r.gh.set(func(g *fakeGitHub) {
				if !slices.Equal(g.looked, tc.want) {
					t.Errorf("looked around for %q, want %q", g.looked, tc.want)
				}
			})
		})
	}
}

// Two free places nobody took say nothing of a job that came later, from
// another repository or the same.
func TestAJobIsNotCalledUnassignableForWhatWasBeforeIt(t *testing.T) {
	t.Parallel()
	ly := newLayout()
	first := github.QueuedJob{RunID: 1, Name: "job", Profile: "default", Created: ly.at.Add(-time.Hour)}
	ly.l.reread(ly.app, []github.QueuedJob{first}, ly.at)
	for range 2 {
		start := ly.at
		ly.capacity(ly.app)
		ly.advance(countedPoll)
		ly.polled(ly.app, start, nil)
	}
	late := github.QueuedJob{RunID: 2, Name: "job", Profile: "default", Created: ly.at.Add(-time.Second)}
	marked := ly.l.reread(ly.app, []github.QueuedJob{first, late}, ly.at)
	if len(marked) != 1 || marked[0].job.RunID != 1 {
		t.Errorf("marked %+v, want the job that waited through both polls alone", marked)
	}
}

func TestEachRepositoryOfAnOrganizationHasItsVariable(t *testing.T) {
	t.Parallel()
	r := quietRig(t, twoRepos())
	r.gh.takeOps()
	r.commit(func(cfg *config.Config) { turnOff(cfg, orgCLI) })
	if got := r.gh.takeOps(); !slices.Equal(got, []string{"delete orga/cli MANADE_RUNNER"}) {
		t.Errorf("variable writes %q, want the delete of the one that leaves", got)
	}
}

// Two repositories share a scale set, whose counts say nothing of whose jobs
// they are. The one that leaves waits for its own jobs, for those nobody can
// tell, and for no other's.
func TestARepositoryLeavesOnceItsOwnJobsHaveRun(t *testing.T) {
	t.Parallel()
	started := func(run int64, repo, runner string) github.Event {
		return github.Event{Kind: github.Started, Runner: runner, Name: "job", RunID: run, Repository: "the " + repo}
	}
	leave := func(t *testing.T) *rig {
		r := quietRig(t, twoRepos())
		r.commit(func(cfg *config.Config) { turnOff(cfg, orgCLI) })
		return r
	}
	for name, tc := range map[string]struct {
		arrange  func(r *rig)
		others   []int64
		assigned int
		ended    bool
	}{
		"nothing left": {func(r *rig) { r.poll(r.shared(), github.Stats{}) }, nil, 0, true},
		"another's job waits for its runner": {func(r *rig) {
			r.poll(r.shared(), github.Stats{Assigned: 1}, github.Event{Kind: github.Assigned, Name: "job", RunID: 1, Repository: "THE orga/api"})
		}, []int64{1}, 0, true},
		"another's job runs": {func(r *rig) {
			r.assign(r.shared(), 1, 0)
			r.poll(r.shared(), github.Stats{Assigned: 1, Running: 1}, started(1, orgAPI, r.hosts[0].running()[0]))
		}, nil, 0, true},
		"its own job runs": {func(r *rig) {
			r.assign(r.shared(), 1, 0)
			r.poll(r.shared(), github.Stats{Assigned: 1, Running: 1}, started(1, orgCLI, r.hosts[0].running()[0]))
		}, nil, 1, false},
		"a job from before a restart": {func(r *rig) { r.poll(r.shared(), github.Stats{Assigned: 1, Running: 1}) }, nil, 1, false},
		"a job of a name nobody knows": {func(r *rig) {
			r.poll(r.shared(), github.Stats{Assigned: 1}, github.Event{Kind: github.Assigned, Name: "job", RunID: 1, Repository: "orga/renamed"})
		}, []int64{1}, 1, false},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			r := leave(t)
			tc.arrange(r)
			snap := r.reg.Snapshot()
			if st := stopOf(t, &snap, orgCLI, "small"); st.Ended {
				t.Errorf("stop %+v ended before a read of its queue", st)
			}
			last := r.shared().asg.stats
			r.queued(github.Queue{Repo: orgAPI, Complete: true, Jobs: runsOf(time.Minute, r.now, tc.others...)}, github.Queue{Repo: orgCLI, Complete: true})
			snap = r.reg.Snapshot()
			if st := stopOf(t, &snap, orgCLI, "small"); st.Ended {
				t.Errorf("stop %+v ended before a poll that counts what started during the read", st)
			}
			r.now = r.now.Add(time.Second)
			r.poll(r.shared(), last)
			snap = r.reg.Snapshot()
			if st := stopOf(t, &snap, orgCLI, "small"); st.Assigned != tc.assigned || st.Ended != tc.ended {
				t.Errorf("stop %+v, want %d assigned, ended %v", st, tc.assigned, tc.ended)
			}
		})
	}
	t.Run("one of its jobs no read listed yet", func(t *testing.T) {
		t.Parallel()
		r := leave(t)
		// GitHub counts one job that waits; the other's in the read was
		// assigned since.
		r.poll(r.shared(), github.Stats{Available: 1, Assigned: 1}, github.Event{Kind: github.Assigned, Name: "job", RunID: 1, Repository: "the " + orgAPI})
		r.queued(github.Queue{Repo: orgAPI, Complete: true, Jobs: runsOf(time.Minute, r.now, 1)}, github.Queue{Repo: orgCLI, Complete: true})
		r.now = r.now.Add(time.Second)
		r.poll(r.shared(), github.Stats{Available: 1, Assigned: 1})
		snap := r.reg.Snapshot()
		if st := stopOf(t, &snap, orgCLI, "small"); st.Queued != 1 || st.Ended {
			t.Errorf("stop %+v, want the job nobody can place counted for it", st)
		}
	})
	t.Run("its own job waits in the queue", func(t *testing.T) {
		t.Parallel()
		r := leave(t)
		r.poll(r.shared(), github.Stats{})
		r.queued(github.Queue{Repo: orgAPI, Complete: true, Jobs: runsOf(time.Minute, r.now, 1)}, github.Queue{Repo: orgCLI, Complete: true, Jobs: runsOf(time.Minute, r.now, 2)})
		snap := r.reg.Snapshot()
		if st := stopOf(t, &snap, orgCLI, "small"); st.Queued != 1 || st.Ended || len(st.Jobs) != 1 || st.Jobs[0].RunID != 2 {
			t.Errorf("stop %+v, want its one job queued", st)
		}
	})
}

// numbered is twoRepos with GitHub's numbers, 11 and 12.
func numbered() *config.Config {
	cfg := twoRepos()
	cfg.Repos[0].Repository, cfg.Repos[1].Repository = 11, 12
	return cfg
}

func (r *rig) list() []int64 {
	r.gh.mu.Lock()
	defer r.gh.mu.Unlock()
	return slices.Clone(r.gh.lists["orga/small"])
}

// The list of the runner group follows the settings, and the scale set stays.
func TestTheRunnerGroupFollowsTheRepositories(t *testing.T) {
	t.Parallel()
	r := quietRig(t, numbered())
	made := r.shared().ss
	if got := r.storedSet("orga/small", "small"); got.Group != 7 || got.ID != made.ID || !slices.Equal(r.list(), []int64{11, 12}) {
		t.Fatalf("stored %+v, the group's list %v; want group 7 for 11 and 12", got, r.list())
	}
	check := func(when string, want []int64, edit func(*config.Config)) {
		t.Helper()
		r.commit(edit)
		r.pass()
		if got := r.list(); !slices.Equal(got, want) || r.shared().ss != made {
			t.Errorf("%s: the list is %v and the scale set %+v, want %v and %+v", when, got, r.shared().ss, want, made)
		}
		if n := r.reg.Capacity(made, r.now); n == 0 {
			t.Errorf("%s: no place is offered", when)
		}
	}
	check("one repository fewer", []int64{11}, func(cfg *config.Config) { cfg.Repos = cfg.Repos[:1] })
	check("another one", []int64{11, 13}, func(cfg *config.Config) {
		addRepo(cfg, "orga/new")
		cfg.Repos[1].Repository = 13
	})
}

// Somebody puts a repository of their own on the group's list. Nothing runs there
// until the list is right again, which the next pass sees to.
func TestAChangedRunnerGroupStopsItsPlaceUntilItIsRight(t *testing.T) {
	t.Parallel()
	r := quietRig(t, numbered())
	r.pass()
	r.assign(r.shared(), 1, 0)
	if got := len(r.hosts[0].running()); got != 1 {
		t.Fatalf("Setup: %d runners, want one waiting", got)
	}
	r.poll(r.shared(), github.Stats{})
	r.gh.set(func(g *fakeGitHub) { g.lists["orga/small"] = []int64{11, 12, 99} })
	r.now = r.now.Add(proofAge + time.Second)
	r.p.mu.Lock()
	r.p.wantProof(r.p.scopes["orga/small"])
	r.p.mu.Unlock()
	r.pass()
	if got := len(r.hosts[0].running()); got != 0 || r.reg.Capacity(r.shared().ss, r.now) != 0 {
		t.Fatalf("%d runners and capacity %d with a foreign repository on the list, want none", got, r.reg.Capacity(r.shared().ss, r.now))
	}
	r.pass()
	if got := r.list(); !slices.Equal(got, []int64{11, 12}) || r.reg.Capacity(r.shared().ss, r.now) == 0 {
		t.Errorf("the list %v and capacity %d after the next pass, want it right and a place", got, r.reg.Capacity(r.shared().ss, r.now))
	}
}

// A scale set somebody else made under a profile's name keeps that profile
// waiting and no other, until it is gone.
func TestATakenNameStopsItsProfileAlone(t *testing.T) {
	t.Parallel()
	r := quietRig(t, poolConfig([]hostSpec{{name: "default", cpus: 8, mem: 32}},
		[]profileSpec{{name: "small", hosts: []string{"default"}, cpus: 2, mem: 4}, {name: "big", hosts: []string{"default"}, cpus: 4, mem: 8}}, app))
	taken := func(on bool) {
		r.gh.set(func(g *fakeGitHub) {
			if delete(g.names, setKey{app, "small"}); on {
				g.names[setKey{app, "small"}] = github.Taken{ID: 9, Name: "small"}
			}
		})
	}
	taken(true)
	r.restart()
	r.listed(app, "small", 1)
	snap := r.reg.Snapshot()
	if got := scopeStatus(t, &snap, app); got.Detail != DetailNameTaken || r.small() != nil || r.book(app, "big") == nil {
		t.Errorf("status %+v, small %+v, big %+v; want small alone held back by the name", got, r.small(), r.book(app, "big"))
	}
	if w := waitingRun(t, &snap, 1); w.Reason != jobScopeNotServed || w.Detail != DetailNameTaken {
		t.Errorf("the waiting job %+v, want the taken name as its reason", w)
	}
	taken(false)
	r.pass()
	snap = r.reg.Snapshot()
	if got := scopeStatus(t, &snap, app); got.Detail != "" || r.small() == nil {
		t.Errorf("status %+v, small %+v once the name is free; want it served", got, r.small())
	}
}

// A job of a repository that is not served there, as after somebody changed the
// group: no runner starts for it and none waits, until GitHub has taken it back.
func TestAForeignJobStopsItsScaleSet(t *testing.T) {
	t.Parallel()
	assigned := func(request int64, repo string) github.Event {
		return github.Event{Kind: github.Assigned, Name: "job", RunID: request, ID: fmt.Sprint(request), Repository: repo}
	}
	setup := func(t *testing.T) *rig {
		r := quietRig(t, numbered())
		r.pass()
		r.rereads = 0
		r.assign(r.shared(), 1, 0)
		r.poll(r.shared(), github.Stats{Assigned: 1, Running: 0}, assigned(2, "orga/strange"))
		r.pass()
		if got := len(r.hosts[0].running()); got != 0 || r.reg.Capacity(r.shared().ss, r.now) != 0 || r.rereads != 1 {
			t.Fatalf("%d runners, capacity %d, %d readings asked for; want none, none and one", got, r.reg.Capacity(r.shared().ss, r.now), r.rereads)
		}
		snap := r.reg.Snapshot()
		if got := scopeStatus(t, &snap, "orga/small"); got.Detail != detailForeignJob {
			t.Errorf("status %+v, want the foreign job told", got)
		}
		return r
	}
	for name, end := range map[string]func(*rig){
		"taken back": func(r *rig) { r.poll(r.shared(), github.Stats{}) },
		"ended": func(r *rig) {
			r.poll(r.shared(), github.Stats{Assigned: 1}, github.Event{Kind: github.Completed, Name: "job", RunID: 2, ID: "2", Repository: "orga/strange"})
			r.poll(r.shared(), github.Stats{})
		},
		"never heard of again": func(r *rig) { r.now = r.now.Add(foreignFor + time.Second) },
		"it has another name now": func(r *rig) {
			r.commit(func(cfg *config.Config) { cfg.Repos[1].Name = "orga/strange" })
		},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			r := setup(t)
			end(r)
			r.pass()
			r.assign(r.shared(), 1, 0)
			if got := len(r.hosts[0].running()); got != 1 {
				t.Errorf("%d runners afterwards, want the next job served", got)
			}
		})
	}
}

// A new key keeps the scale set, and what is known of the jobs that wait for it.
func TestAForeignJobIsKnownUnderANewKey(t *testing.T) {
	t.Parallel()
	r := quietRig(t, numbered())
	r.pass()
	r.poll(r.shared(), github.Stats{Assigned: 1}, github.Event{Kind: github.Assigned, Name: "job", RunID: 2, ID: "2", Repository: "orga/strange"})
	before := r.shared().ss
	r.side = sideOf(r.gh)
	r.apply(cloneConfig(r.cfg))
	r.pass()
	if got := r.shared(); got == nil || got.ss != before || len(r.p.servedSets()) == 0 {
		t.Fatalf("under the new key %+v, sessions %v; want %+v found again", got, r.p.servedSets(), before)
	}
	r.assign(r.shared(), 1, 0)
	if got := len(r.hosts[0].running()); got != 0 {
		t.Errorf("%d runners for a job of a repository that is not served, want none", got)
	}
}

// GitHub gives the scale set a foreign job while a runner is being registered for
// another: that runner never starts, and its registration goes.
func TestAForeignJobStopsAStartUnderWay(t *testing.T) {
	t.Parallel()
	r := quietRig(t, numbered())
	r.pass()
	r.gh.set(func(g *fakeGitHub) {
		g.onJIT = func() {
			r.poll(r.shared(), github.Stats{Assigned: 2}, github.Event{Kind: github.Assigned, Name: "job", RunID: 2, ID: "2", Repository: "orga/strange"})
		}
	})
	r.assign(r.shared(), 1, 0)
	if got := r.hosts[0].running(); len(got) != 0 || len(r.gh.regs) != 0 {
		t.Errorf("runners %v and registrations %v, want none", got, r.gh.regs)
	}
}

// A job waits for its runner, and its repository turns public: its place goes, and
// no runner starts for that job although the group is right again.
func TestAnAssignedJobGoesWithItsRepository(t *testing.T) {
	t.Parallel()
	r := quietRig(t, numbered())
	r.pass()
	r.hosts[0].set(func(f *fakeHost) { f.section = "" }) // nothing starts yet
	r.pass()
	r.poll(r.shared(), github.Stats{Assigned: 1}, github.Event{Kind: github.Assigned, Name: "job", RunID: 1, ID: "1", Repository: "the " + orgCLI})
	r.commit(func(cfg *config.Config) { cfg.Repos = cfg.Repos[:1] })
	r.pass()
	r.pass()
	if got := r.hosts[0].running(); len(got) != 0 {
		t.Errorf("runners %v for the job of a repository that is served no more", got)
	}
	r.poll(r.shared(), github.Stats{})
	r.assign(r.shared(), 1, 0)
	if got := r.hosts[0].running(); len(got) != 1 {
		t.Errorf("runners %v once GitHub has taken the job back, want the next one served", got)
	}
}

// The pool changes over while a group is being put right: what comes after it does
// the rest.
func TestARepairOutlivesItsGeneration(t *testing.T) {
	t.Parallel()
	r := quietRig(t, numbered())
	r.pass()
	r.p.mu.Lock()
	r.p.repair(r.p.scopes["orga/small"])
	r.p.mu.Unlock()
	r.gh.set(func(g *fakeGitHub) { g.lists["orga/small"] = []int64{11} })
	r.commit(func(*config.Config) {})
	r.pass()
	if got := r.list(); !slices.Equal(got, []int64{11, 12}) {
		t.Errorf("the group's list is %v, want it put right", got)
	}
}

// Somebody has the pool work with what has the name, by its number, and nothing else.
func TestATakenNameIsTakenOver(t *testing.T) {
	t.Parallel()
	for name, tc := range map[string]struct {
		other github.Taken
		scope string
	}{
		"a scale set":    {github.Taken{ID: 9, Name: "small"}, app},
		"a runner group": {github.Taken{ID: 9, Name: "manade-small", Group: true}, "orga/small"},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			r := quietRig(t, oneHost())
			if tc.other.Group {
				r = quietRig(t, numbered())
			}
			r.gh.set(func(g *fakeGitHub) { g.names[setKey{tc.scope, "small"}] = tc.other })
			r.restart()
			taken := func() []TakenName {
				snap := r.reg.Snapshot()
				return scopeStatus(t, &snap, tc.scope).Taken
			}
			if got := taken(); len(got) != 1 || got[0].Taken != tc.other || got[0].Profile != "small" {
				t.Fatalf("in the way %+v, want %+v", got, tc.other)
			}
			for _, no := range []struct {
				scope string
				name  TakenName
			}{
				{tc.scope, TakenName{Profile: "small", ID: 8, Name: tc.other.Name, Group: tc.other.Group}},
				{tc.scope, TakenName{Profile: "small"}},
				{tc.scope, TakenName{Profile: "small", ID: 9, Name: tc.other.Name, Group: !tc.other.Group}},
				{tc.scope, TakenName{Profile: "big", Taken: tc.other}},
				{tc.scope, TakenName{Profile: "big"}},
				{"nobody", TakenName{Profile: "small", Taken: tc.other}},
			} {
				if ok, err := r.reg.TakeOver(no.scope, &no.name, nil); ok || err != nil {
					t.Errorf("%+v is taken over, %v", no, err)
				}
			}
			select {
			case <-r.p.reensure: // what the start left
			default:
			}
			name := &TakenName{Profile: "small", Taken: tc.other}
			full, kept := errors.New("test: the disk is full"), 0
			if ok, err := r.reg.TakeOver(tc.scope, name, func(int, int64) error { return full }); ok || !errors.Is(err, full) {
				t.Errorf("taken over %v, %v; want the store's error", ok, err)
			}
			if made, known := r.reg.made(tc.scope); !known || made["small"].ID == 9 || made["small"].Group == 9 || len(r.p.reensure) != 0 {
				t.Errorf("made %+v, known %v, although the store did not take it", made, known)
			}
			for range 2 {
				if ok, err := r.reg.TakeOver(tc.scope, name, func(id int, group int64) error {
					kept++
					if tc.other.Group != (group == 9) || tc.other.Group == (id == 9) {
						t.Errorf("scale set %d in group %d is kept", id, group)
					}
					return nil
				}); !ok || err != nil {
					t.Fatalf("not taken over: %v", err)
				}
			}
			if kept != 1 {
				t.Errorf("kept %d times, want once", kept)
			}
			if len(r.p.reensure) != 1 {
				t.Error("the place is not looked at again at once")
			}
			made, _ := r.reg.made(tc.scope)
			if tc.other.Group && made["small"].Group != 9 || !tc.other.Group && made["small"].ID != 9 {
				t.Errorf("made %+v, want number 9 as the pool's own", made)
			}
			r.pass()
			if got := taken(); len(got) != 0 {
				t.Errorf("in the way %+v after it", got)
			}
		})
	}
}

// A take-over that is asked for again leaves the scale set alone that the pool has made in
// the place of the one it took over, also while the look that made it has not ended well.
func TestATakeOverAskedForAgainLeavesThePoolsOwn(t *testing.T) {
	t.Parallel()
	r := quietRig(t, oneHost())
	other, k := github.Taken{ID: 9, Name: "small"}, setKey{app, "small"}
	r.gh.set(func(g *fakeGitHub) { g.names[k] = other })
	r.restart()
	name := &TakenName{Profile: "small", Taken: other}
	if ok, err := r.reg.TakeOver(app, name, func(int, int64) error { return nil }); !ok || err != nil {
		t.Fatalf("not taken over: %v", err)
	}
	r.gh.set(func(g *fakeGitHub) {
		delete(g.names, k)
		g.ids[k], g.ensureCut = 12, true
	})
	r.pass()
	if ok, err := r.reg.TakeOver(app, name, func(int, int64) error { return nil }); ok || err != nil {
		t.Errorf("taken over again %v, %v", ok, err)
	}
	if made, _ := r.reg.made(app); made["small"].ID != 12 {
		t.Errorf("made %+v, want number 12, which the pool has made", made)
	}
}

// What has a name at GitHub is known on when the settings change, as far as they still
// ask for the name.
func TestATakenNameOutlivesASave(t *testing.T) {
	t.Parallel()
	r := quietRig(t, oneHost())
	other := github.Taken{ID: 9, Name: "small"}
	r.gh.set(func(g *fakeGitHub) { g.names[setKey{app, "small"}] = other })
	r.restart()
	r.gh.set(func(g *fakeGitHub) { g.ensureFail = true }) // so that no look answers after it
	r.commit(func(cfg *config.Config) {
		cfg.Profiles = append(cfg.Profiles, cfg.Profiles[0])
		cfg.Profiles[1].Name = "big"
	})
	snap := r.reg.Snapshot()
	if got := scopeStatus(t, &snap, app).Taken; len(got) != 1 || got[0].Taken != other {
		t.Errorf("in the way after a save %+v, want %+v", got, other)
	}
	old, sc := r.p.scopes[app], &scope{cfg: &config.Scope{Key: app}}
	if old.ensureErr == nil {
		t.Error("the place counts as looked at, although GitHub did not answer")
	}
	if sc.carry(old); len(sc.taken) != 0 {
		t.Errorf("in the way of a profile that serves it no more: %+v", sc.taken)
	}
	if sc.ensureErr != old.ensureErr {
		t.Errorf("after a save GitHub's refusal is %v, want %v until it is asked again", sc.ensureErr, old.ensureErr)
	}
}

// A profile whose name is taken does not hide what another one of the repository waits for.
func TestATakenNameHidesNothing(t *testing.T) {
	t.Parallel()
	r := quietRig(t, oneHost())
	r.pass()
	r.p.mu.Lock()
	defer r.p.mu.Unlock()
	sc, s := r.p.scopes[app], r.p.sets[r.small()]
	sc.taken = map[string]github.Taken{"big": {ID: 9, Name: "big"}}
	if got := r.p.scopeDetail(sc); got != DetailNameTaken {
		t.Errorf("%q, want %q", got, DetailNameTaken)
	}
	if s.held = true; r.p.scopeDetail(sc) != DetailHeldByOtherPool {
		t.Errorf("%q, want %q", r.p.scopeDetail(sc), DetailHeldByOtherPool)
	}
}

// Two jobs that GitHub gives a scale set are two: the end of one of ours leaves the other
// one's repository a foreign one.
func TestAForeignJobBesideOneOfOurs(t *testing.T) {
	t.Parallel()
	r := newRig(t, numbered())
	r.pass()
	at := func(kind github.EventKind, id, repo string) github.Event {
		return github.Event{Kind: kind, ID: id, Name: id, RunID: 1, Repository: repo}
	}
	r.poll(r.shared(), github.Stats{Assigned: 2}, at(github.Assigned, "a", "orga/strange"), at(github.Assigned, "b", "the "+orgAPI))
	r.poll(r.shared(), github.Stats{Assigned: 1}, at(github.Completed, "b", "the "+orgAPI))
	if s := r.p.sets[r.shared()]; !s.strange(r.now) {
		t.Error("a runner may start for the job of a repository that is not served")
	}
}
