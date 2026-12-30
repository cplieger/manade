package pool

import (
	"errors"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/cplieger/manade/internal/config"
	"github.com/cplieger/manade/internal/github"
	"github.com/cplieger/manade/internal/serving"
)

// outOf is repository 12, which has left profile small at scope.
func outOf(scope string) serving.Out {
	return serving.Out{Profile: "small", Scope: scope, Repository: 12}
}

// minute lets the next look for scale sets nobody needs be due, and makes it.
func (r *rig) minute() {
	for range 1000 { // a session's close takes its time
		if r.reg.closed() {
			break
		}
		time.Sleep(closeDelay)
	}
	r.now = r.now.Add(pruneEvery)
	r.pass()
	r.pass() // what it changed is read by the next step
}

func (r *Registry) closed() bool {
	r.smu.Lock()
	defer r.smu.Unlock()
	for _, done := range r.closing {
		select {
		case <-done:
		default:
			return false
		}
	}
	return true
}

func (r *rig) deletions() []github.ScaleSet {
	r.gh.mu.Lock()
	defer r.gh.mu.Unlock()
	return slices.Clone(r.gh.deleted)
}

// takeGone answers what the pool has handed over as gone, each time it did.
func (r *rig) takeGone() (gone []serving.Out) {
	for _, c := range r.settler.take() {
		gone = append(gone, c.gone...)
	}
	return gone
}

// An organization whose groups get no jobs any more goes on with a place for each of its
// repositories at once. What stood in its group is taken away as soon as no job waits there,
// so that none is lost.
func TestAnOrganizationGoesOnWithoutGroups(t *testing.T) {
	t.Parallel()
	r := newRig(t, twoRepos())
	old := r.shared().ss
	cfg := cloneConfig(r.cfg)
	cfg.Scopes = nil
	for i := range cfg.Repos {
		cfg.Scopes = append(cfg.Scopes, config.Scope{Place: cfg.Repos[i].Place, Profiles: []string{"small"}, Repos: []string{cfg.Repos[i].Key}})
	}
	r.gh.set(func(g *fakeGitHub) { g.deleteErr[old.Scope] = github.ErrHasJobs })
	r.apply(cfg)
	r.pass()
	for _, repo := range []string{orgAPI, orgCLI} {
		if made := r.book(repo, "small").ss; made.ID == 0 || made.Group != 0 || r.storedSet(repo, "small") != made {
			t.Errorf("%s has the scale set %+v, want one of its own, outside every group", repo, made)
		}
	}
	r.minute()
	r.minute()
	if r.storedSet(old.Scope, "small").ID != old.ID {
		t.Error("the group's scale set is forgotten under jobs that wait")
	}
	if n := strings.Count(r.log.String(), "it stays until GitHub has taken them back"); n != 1 || strings.Contains(r.log.String(), "nobody needs any more failed") {
		t.Errorf("the log says %d times that it stays, want once and no failure:\n%s", n, r.log)
	}
	r.gh.set(func(g *fakeGitHub) { g.deleteErr[old.Scope] = errors.New("test: refused") })
	r.minute()
	r.minute()
	if n := strings.Count(r.log.String(), "nobody needs any more failed"); n != 1 {
		t.Errorf("the log says %d times that the deletion fails now, want once:\n%s", n, r.log)
	}
	r.gh.set(func(g *fakeGitHub) { delete(g.deleteErr, old.Scope) })
	r.minute()
	if got := r.deletions(); len(got) == 0 || got[len(got)-1].Scope != old.Scope || got[len(got)-1].Group != old.Group || r.storedSet(old.Scope, "small") != (github.ScaleSet{}) {
		t.Errorf("deletions %+v, want %+v at last", got, old)
	}
}

// A person's repository has scale sets of its own. Once it is out, its set is
// deleted at GitHub and its record goes, and only then is it gone.
func TestAScaleSetNobodyNeedsIsDeleted(t *testing.T) {
	t.Parallel()
	r := quietRig(t, oneHost())
	made := r.small().ss
	r.out = []serving.Out{outOf(app)}
	r.commit(func(cfg *config.Config) { cfg.Repos = nil })
	r.gh.set(func(g *fakeGitHub) { g.deleteErr[app] = errors.New("test: refused") })
	r.minute()
	r.minute()
	if got := r.takeGone(); len(r.deletions()) != 2 || got != nil || r.storedSet(app, "small").ID != made.ID {
		t.Errorf("%d tries, gone %+v, record %+v; want two tries that failed and all of it kept", len(r.deletions()), got, r.storedSet(app, "small"))
	}
	if n := strings.Count(r.log.String(), "Deleting a scale set that nobody needs any more failed"); n > 1 {
		t.Errorf("the failure is logged %d times while it lasts, want once", n)
	}
	r.gh.set(func(g *fakeGitHub) { delete(g.deleteErr, app) })
	r.minute()
	if got := r.deletions(); len(got) != 3 || got[2] != made || r.storedSet(app, "small") != (github.ScaleSet{}) {
		t.Errorf("deletions %+v, record %+v; want %+v deleted and its record gone", got, r.storedSet(app, "small"), made)
	}
	if got := r.takeGone(); !slices.Equal(got, r.out) {
		t.Errorf("gone %+v, want %+v once", got, r.out)
	}
	r.minute()
	if got := r.takeGone(); got != nil || len(r.deletions()) != 3 {
		t.Errorf("gone %+v again, %d deletions; want it told once", got, len(r.deletions()))
	}
}

// The last job of a repository that turned public goes on, so its scale set stays
// until that has ended.
func TestAScaleSetStaysForItsLastRunner(t *testing.T) {
	t.Parallel()
	r := quietRig(t, oneHost())
	r.busy(r.small())
	r.pass()
	name := r.hosts[0].running()[0]
	r.gh.set(func(g *fakeGitHub) { g.busy[int64(r.hosts[0].runs[name].RunnerID)] = true })
	r.commit(func(cfg *config.Config) { cfg.Repos = nil })
	r.minute()
	if got := r.deletions(); len(got) != 0 {
		t.Fatalf("deleted %+v under a job that runs", got)
	}
	r.hosts[0].exit(name, 0)
	r.pass()
	r.minute()
	if got := r.deletions(); len(got) != 1 {
		t.Errorf("deletions %+v once the job has ended, want one", got)
	}
}

// Where other repositories of an organization go on, one is gone once the group's
// list was read without it, a minute after it was last written, and a question for
// new jobs that began after that has come back.
func TestARepositoryIsReadOffItsRunnerGroup(t *testing.T) {
	t.Parallel()
	setup := func(t *testing.T) *rig {
		r := quietRig(t, numbered())
		r.pass()
		r.out = []serving.Out{outOf("orga/small")}
		r.commit(func(cfg *config.Config) { takeAway(cfg, "small", orgCLI); cfg.Repos = cfg.Repos[:1]; seat(cfg) })
		r.pass()
		if got := r.list(); !slices.Equal(got, []int64{11}) {
			t.Fatalf("the group's list is %v, want 11 alone", got)
		}
		return r
	}
	ask := func(r *rig) {
		r.now = r.now.Add(time.Second)
		r.poll(r.shared(), github.Stats{})
		r.pass()
	}
	t.Run("in its turn", func(t *testing.T) {
		t.Parallel()
		r := setup(t)
		r.now = r.now.Add(outAfter - 5*time.Second)
		ask(r)
		if got := r.takeGone(); got != nil {
			t.Fatalf("gone %+v before the minute is over", got)
		}
		r.now = r.now.Add(10 * time.Second)
		r.pass()
		if got := r.takeGone(); got != nil {
			t.Fatalf("gone %+v with no question asked since the list was read", got)
		}
		ask(r)
		if got := r.takeGone(); !slices.Equal(got, r.out) || len(r.deletions()) != 0 {
			t.Errorf("gone %+v, deleted %+v; want the repository gone and the set kept", got, r.deletions())
		}
	})
	// An idle set's proof is renewed about as often as its questions come back.
	t.Run("while the list is read again and again", func(t *testing.T) {
		t.Parallel()
		r := setup(t)
		r.now = r.now.Add(outAfter + time.Second)
		r.pass()
		began := r.now.Add(time.Second)
		r.now = began.Add(40 * time.Second)
		r.p.mu.Lock()
		r.p.wantProof(r.p.scopes["orga/small"])
		r.p.mu.Unlock()
		r.pass()
		r.now = r.now.Add(10 * time.Second)
		r.reg.Polled(r.shared().ss, &github.Poll{Started: began, Ended: r.now, Stats: &github.Stats{}, Idle: true})
		r.pass()
		if got := r.takeGone(); !slices.Equal(got, r.out) {
			t.Errorf("gone %+v, want %+v by the question that began after the first right reading", got, r.out)
		}
	})
	t.Run("a question that began while the list was read", func(t *testing.T) {
		t.Parallel()
		r := setup(t)
		r.now = r.now.Add(outAfter + time.Second)
		began := r.now
		r.now = r.now.Add(4 * time.Second)
		r.p.mu.Lock()
		r.p.verdict(r.p.scopes["orga/small"], true, nil, began)
		r.p.mu.Unlock()
		answer := func(from time.Time) []serving.Out {
			r.reg.Polled(r.shared().ss, &github.Poll{Started: from, Ended: r.now, Stats: &github.Stats{}, Idle: true})
			r.p.settle()
			return r.takeGone()
		}
		if got := answer(began.Add(time.Second)); got != nil {
			t.Fatalf("gone %+v by a question that a job can have come before", got)
		}
		r.now = r.now.Add(10 * time.Second)
		if got := answer(r.now.Add(-5 * time.Second)); !slices.Equal(got, r.out) {
			t.Errorf("gone %+v by a question that began after the reading, want %+v", got, r.out)
		}
	})
	t.Run("a job of it still came", func(t *testing.T) {
		t.Parallel()
		r := setup(t)
		r.now = r.now.Add(outAfter + 5*time.Second)
		r.pass()
		r.now = r.now.Add(time.Second)
		r.poll(r.shared(), github.Stats{Assigned: 1}, github.Event{Kind: github.Assigned, Name: "job", RunID: 2, ID: "2", Repository: "the " + orgCLI})
		r.pass()
		if got := r.takeGone(); got != nil {
			t.Fatalf("gone %+v while a job of it waits there", got)
		}
		r.now = r.now.Add(outAfter)
		r.pass()
		r.now = r.now.Add(time.Second)
		r.poll(r.shared(), github.Stats{Assigned: 1})
		r.pass()
		if got := r.takeGone(); got != nil {
			t.Fatalf("gone %+v while the job still waits there", got)
		}
		ask(r)
		if got := r.takeGone(); !slices.Equal(got, r.out) {
			t.Errorf("gone %+v once GitHub has taken the job back, want it", got)
		}
	})
	// The names of the jobs given before a start are not known after it.
	t.Run("a job nobody can name", func(t *testing.T) {
		t.Parallel()
		r := setup(t)
		r.restart()
		for range 2 { // the first of them puts the group right again
			r.now = r.now.Add(outAfter + time.Second)
			r.pass()
		}
		r.now = r.now.Add(time.Second)
		r.poll(r.shared(), github.Stats{Assigned: 1})
		r.pass()
		if got := r.takeGone(); got != nil {
			t.Fatalf("gone %+v while a job may be its own", got)
		}
		ask(r)
		ask(r)
		if got := r.takeGone(); !slices.Equal(got, r.out) {
			t.Errorf("gone %+v once no job is left, want %+v", got, r.out)
		}
	})
	t.Run("the minute begins anew with other settings", func(t *testing.T) {
		t.Parallel()
		r := setup(t)
		r.now = r.now.Add(outAfter - 5*time.Second)
		r.commit(func(cfg *config.Config) { cfg.Profiles[0].MaxRunners = 5 })
		r.now = r.now.Add(10 * time.Second)
		r.pass()
		ask(r) // which has the list read again
		ask(r)
		if got := r.takeGone(); got != nil {
			t.Errorf("gone %+v ten seconds after the pool was built anew, want the minute counted from it", got)
		}
	})
	t.Run("the minute begins with the writing", func(t *testing.T) {
		t.Parallel()
		r := quietRig(t, numbered())
		r.pass()
		r.gh.set(func(g *fakeGitHub) { g.ensureFail = true })
		r.out = []serving.Out{outOf("orga/small")}
		r.commit(func(cfg *config.Config) { takeAway(cfg, "small", orgCLI); cfg.Repos = cfg.Repos[:1]; seat(cfg) })
		r.now = r.now.Add(2 * outAfter)
		r.pass()
		r.gh.set(func(g *fakeGitHub) { g.ensureFail = false })
		r.pass()
		if got := r.list(); !slices.Equal(got, []int64{11}) {
			t.Fatalf("the group's list is %v once GitHub answers, want 11 alone", got)
		}
		r.p.mu.Lock()
		r.p.wantProof(r.p.scopes["orga/small"]) // it is read at once
		r.p.mu.Unlock()
		r.now = r.now.Add(10 * time.Second)
		r.pass()
		ask(r)
		if got := r.takeGone(); got != nil {
			t.Fatalf("gone %+v ten seconds after the list was written, want the minute counted from it", got)
		}
		r.now = r.now.Add(outAfter)
		r.pass()
		ask(r)
		if got := r.takeGone(); !slices.Equal(got, r.out) {
			t.Errorf("gone %+v after the minute, want %+v", got, r.out)
		}
	})
	t.Run("the minute begins anew with a start", func(t *testing.T) {
		t.Parallel()
		r := setup(t)
		r.now = r.now.Add(outAfter - 5*time.Second)
		r.restart()
		r.now = r.now.Add(10 * time.Second)
		r.pass()
		ask(r)
		if got := r.takeGone(); got != nil {
			t.Errorf("gone %+v ten seconds after a start, want the minute counted from it", got)
		}
	})
}

// A scale set is not deleted under a session whose close GitHub has not answered.
func TestAScaleSetStaysForItsSession(t *testing.T) {
	t.Parallel()
	r := quietRig(t, oneHost())
	r.commit(func(cfg *config.Config) { cfg.Repos = nil })
	k, done := setKey{app, "small"}, make(chan struct{})
	r.reg.smu.Lock()
	r.reg.closing[k] = done
	r.reg.smu.Unlock()
	r.now = r.now.Add(pruneEvery)
	r.pass()
	if got := r.deletions(); len(got) != 0 {
		t.Fatalf("deleted %+v while its session closes", got)
	}
	close(done)
	r.minute()
	if got := r.deletions(); len(got) != 1 {
		t.Errorf("deletions %+v once it is closed, want one", got)
	}
}

// Where somebody else has the name of a scale set, no job ever came to one of ours,
// so a repository leaves there at once.
func TestARepositoryLeavesWhereTheNameIsTaken(t *testing.T) {
	t.Parallel()
	r := quietRig(t, oneHost())
	r.gh.set(func(g *fakeGitHub) {
		g.gone[goneKey(app, r.small().ss.ID)] = true
		g.names[setKey{app, "small"}] = github.Taken{Name: "small", ID: 9}
	})
	r.reg.Lost(r.small().ss)
	r.restart()
	r.commit(func(cfg *config.Config) { turnOff(cfg, app) })
	r.pass()
	r.pass()
	var ran []serving.Out
	for _, c := range r.settler.take() {
		ran = append(ran, c.ran...)
	}
	if r.small() != nil || len(ran) != 1 || ran[0].Scope != app {
		t.Errorf("ended %+v with the scale set %+v, want the repository's leaving ended", ran, r.small())
	}
}

// Somebody deletes the scale set and makes one of their own with its name: what
// still runs on ours ends, and then the repository has left.
func TestARepositoryLeavesAReplacedScaleSet(t *testing.T) {
	t.Parallel()
	r := quietRig(t, oneHost())
	r.busy(r.small())
	r.pass()
	name := r.hosts[0].running()[0]
	r.gh.set(func(g *fakeGitHub) {
		g.busy[int64(r.hosts[0].runs[name].RunnerID)] = true
		g.gone[goneKey(app, r.small().ss.ID)] = true
		g.names[setKey{app, "small"}] = github.Taken{Name: "small", ID: 9}
	})
	r.commit(func(cfg *config.Config) { turnOff(cfg, app) })
	r.reg.Lost(r.small().ss)
	r.pass()
	r.pass()
	if got := r.settler.take(); len(got) != 0 {
		t.Fatalf("ended %+v while its last job runs", got)
	}
	r.hosts[0].exit(name, 0)
	r.pass()
	r.pass()
	if got := r.settler.take(); len(got) != 1 || len(got[0].ran) != 1 {
		t.Errorf("ended %+v once that has ended, want the repository's leaving", got)
	}
}

// A repository that leaves when its account's key goes has left too.
func TestARepositoryLeavesWithItsKey(t *testing.T) {
	t.Parallel()
	r := quietRig(t, oneHost())
	r.listed(app, "small", 1)
	r.commit(func(cfg *config.Config) { turnOff(cfg, app) })
	r.pass()
	if got := r.settler.take(); len(got) != 0 {
		t.Fatalf("ended %+v with a job that waits", got)
	}
	r.sides = map[int64]*GitHub{}
	r.apply(cloneConfig(r.cfg))
	r.pass()
	if got := r.settler.take(); len(got) != 1 || len(got[0].ran) != 1 {
		t.Errorf("ended %+v without a key, want the repository's leaving", got)
	}
}

// A profile a rule stops waits for somebody to repair it, and so do its jobs at
// GitHub.
func TestAStoppedProfileKeepsItsScaleSet(t *testing.T) {
	t.Parallel()
	r := quietRig(t, twoProfiles())
	r.commit(func(cfg *config.Config) {
		cfg.Profiles = slices.DeleteFunc(slices.Clone(cfg.Profiles), func(p config.Profile) bool { return p.Name == "small" })
	})
	r.minute()
	if got := r.deletions(); len(got) != 0 || r.storedSet(app, "small").ID == 0 {
		t.Errorf("deleted %+v, want the scale set kept", got)
	}
}

// After a start nobody knows whose jobs run on a host that has not answered yet, so
// nothing is deleted until it does or has had its time.
func TestNothingIsDeletedBeforeTheHostsAreHeard(t *testing.T) {
	t.Parallel()
	for name, tc := range map[string]struct {
		then func(*rig)
	}{
		"it answers":    {func(r *rig) { r.hosts[0].set(func(f *fakeHost) { f.down = false }) }},
		"it stays away": {func(r *rig) { r.now = r.now.Add(heardAfter) }},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			r := quietRig(t, oneHost())
			r.hosts[0].set(func(f *fakeHost) { f.down = true })
			r.commit(func(cfg *config.Config) { cfg.Repos = nil })
			r.restart()
			r.minute()
			r.reg.firstList(r.hosts[0].name) // its list is in, its runners are not taken over yet
			r.reg.prune(t.Context(), r.p)
			if got := r.deletions(); len(got) != 0 {
				t.Fatalf("deleted %+v before the host was heard", got)
			}
			tc.then(r)
			r.pass()
			r.minute()
			if got := r.deletions(); len(got) != 1 {
				t.Errorf("deletions %+v then, want one", got)
			}
		})
	}
}

// Where the name of the runner group is somebody else's, nothing of ours is there.
func TestARepositoryIsGoneWhereTheGroupIsTaken(t *testing.T) {
	t.Parallel()
	r := quietRig(t, numbered())
	r.gh.set(func(g *fakeGitHub) {
		g.gone[goneKey("orga/small", r.shared().ss.ID)] = true
		g.names[setKey{"orga/small", "small"}] = github.Taken{Name: "manade-small", ID: 9, Group: true}
	})
	r.reg.Lost(r.shared().ss)
	r.restart()
	r.out = []serving.Out{outOf("orga/small")}
	r.commit(func(cfg *config.Config) { takeAway(cfg, "small", orgCLI); cfg.Repos = cfg.Repos[:1]; seat(cfg) })
	r.pass()
	r.pass()
	if got := r.takeGone(); r.shared() != nil || !slices.Equal(got, r.out) {
		t.Errorf("gone %+v with the scale set %+v, want %+v", got, r.shared(), r.out)
	}
}

// Where nobody can ask GitHub, no job can run here either.
func TestARepositoryNobodyCanAskAboutIsGone(t *testing.T) {
	t.Parallel()
	for name, change := range map[string]func(*rig){
		"no key":         func(r *rig) { r.sides = map[int64]*GitHub{} },
		"not to be seen": func(r *rig) { r.unseen = app },
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			r := quietRig(t, oneHost())
			r.out = []serving.Out{outOf(app)}
			change(r)
			r.commit(func(cfg *config.Config) { cfg.Repos = nil })
			r.pass()
			if got := r.takeGone(); !slices.Equal(got, r.out) || len(r.deletions()) != 0 || r.storedSet(app, "small").ID == 0 {
				t.Errorf("gone %+v, deleted %+v, record %+v; want it gone and the record kept", got, r.deletions(), r.storedSet(app, "small"))
			}
		})
	}
}
