package pool

import (
	"context"
	"maps"
	"slices"
	"testing"
	"time"

	"github.com/cplieger/manade/internal/github"
	"github.com/cplieger/manade/internal/hostapi"
)

// withJobs is a pool on one host with a runner at work, a job of repository, and one that
// waits for a job. It answers the first one's name.
func withJobs(t *testing.T, repository string) (r *rig, name string) {
	t.Helper()
	r = newRig(t, oneHost())
	b := r.small()
	r.assign(b, 1, 0)
	r.pass()
	name = r.hosts[0].running()[0]
	r.gh.set(func(g *fakeGitHub) { g.busy[int64(r.hosts[0].runs[name].RunnerID)] = true })
	r.poll(b, github.Stats{Assigned: 1, Running: 1}, github.Event{Kind: github.Started, Runner: name, Name: "a", RunID: 1, Repository: repository})
	r.assign(b, 2, 1)
	r.pass()
	if n := len(r.hosts[0].running()); n != 2 {
		t.Fatalf("%d runners, want one at work and one waiting", n)
	}
	return r, name
}

// ended reports whether the job on runner name was ended as somebody asked, and that the
// other runner is still there.
func (r *rig) ended(t *testing.T, name string) bool {
	t.Helper()
	r.pass()
	x := r.runs.exitOf(name)
	if left := len(r.hosts[0].running()); left != 2-len(x) {
		t.Errorf("%d runners left after %d exits, want the other one untouched", left, len(x))
	}
	return len(x) == 1 && x[0].Reason == exitCancelled && r.m.exits[exitCancelled] == 1
}

// Somebody ends one job. A runner that has none is no job to end.
func TestAJobIsEnded(t *testing.T) {
	t.Parallel()
	r, name := withJobs(t, app)
	for _, other := range r.hosts[0].running() {
		if runs, _ := r.reg.Stop(other); other != name && runs {
			t.Error("a runner with no job was ended")
		}
	}
	r, name = withJobs(t, app)
	if runs, _ := r.reg.Stop("nobody"); runs {
		t.Error("a runner that is not there was ended")
	}
	if got := r.reg.Snapshot().Busy; !slices.Equal(got, []BusyRunner{{Name: name, Endable: true}}) {
		t.Errorf("at work %+v, want the one with a job", got)
	}
	for _, want := range []bool{true, false} {
		if runs, first := r.reg.Stop(name); !runs || first != want {
			t.Errorf("runs %v, for the first time %v; want it known both times, and the first told apart", runs, first)
		}
	}
	if got := r.reg.Snapshot().Busy; !slices.Equal(got, []BusyRunner{{Name: name, Ending: true, Endable: true}}) {
		t.Errorf("at work %+v, want it ending", got)
	}
	if !r.ended(t, name) {
		t.Errorf("exits %+v, want the job stopped", r.runs.exitOf(name))
	}
}

// A job that ends for a reason of the pool's own keeps it.
func TestAnEndingJobKeepsItsReason(t *testing.T) {
	t.Parallel()
	r, name := withJobs(t, app)
	rr := r.small().runners[name]
	rr.closing = exitLifetime
	if _, first := r.reg.Stop(name); first || rr.closing != exitLifetime {
		t.Errorf("it ends as %q, want %q", rr.closing, exitLifetime)
	}
}

// A job that GitHub has called over, or whose host does not answer, is none to end.
func TestAJobThatCannotBeEnded(t *testing.T) {
	t.Parallel()
	for name, do := range map[string]func(*rig, string){
		"over":    func(r *rig, runner string) { r.small().runners[runner].completed = true },
		"no host": func(r *rig, _ string) { r.hosts[0].set(func(f *fakeHost) { f.disconnected = true }); r.pass() },
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			r, runner := withJobs(t, app)
			do(r, runner)
			if runs, _ := r.reg.Stop(runner); runs {
				t.Error("it was ended")
			}
			if got := r.reg.Snapshot().Busy; len(got) != 1 || got[0].Endable {
				t.Errorf("at work %+v, want one that cannot be ended", got)
			}
		})
	}
}

// The jobs that a change of a host's settings waits for are those the host names.
func TestTheJobsThatAChangeWaitsForAreEnded(t *testing.T) {
	t.Parallel()
	r, name := withJobs(t, app)
	if n := r.reg.StopWaitedFor("default"); n != 0 {
		t.Errorf("%d jobs ended while no change waits", n)
	}
	wait := func(section string) {
		r.hosts[0].set(func(f *fakeHost) { f.pending, f.waitingFor = section, slices.Collect(maps.Keys(f.runs)) })
		r.pass()
	}
	wait("older")
	if n := r.reg.StopWaitedFor("default"); n != 0 || r.view("default").WaitedFor != 0 {
		t.Errorf("%d jobs ended for settings that the host should not have any more", n)
	}
	wait(r.p.sections["default"].Hash)
	if h := r.view("default"); h.WaitedFor != 1 || h.ToEnd != 1 {
		t.Errorf("waits for %d jobs of which %d can be ended, want the runner with a job alone", h.WaitedFor, h.ToEnd)
	}
	if n := r.reg.StopWaitedFor("nas"); n != 0 {
		t.Errorf("%d jobs ended for a host that is not there", n)
	}
	if first, again := r.reg.StopWaitedFor("default"), r.reg.StopWaitedFor("default"); first != 1 || again != 0 {
		t.Errorf("%d jobs ended and then %d, want the one waited for, once", first, again)
	}
	if h := r.view("default"); h.WaitedFor != 1 || h.ToEnd != 0 {
		t.Errorf("waits for %d jobs of which %d can be ended, want it ending", h.WaitedFor, h.ToEnd)
	}
	if !r.ended(t, name) {
		t.Errorf("exits %+v, want the job stopped", r.runs.exitOf(name))
	}
}

// The jobs of a repository that leaves a profile are ended there, and no other's.
func TestTheJobsOfALeavingRepositoryAreEnded(t *testing.T) {
	t.Parallel()
	for name, tc := range map[string]struct {
		repository string
		leaves     bool
		want       int
	}{
		"its own":              {"the " + app, true, 1},
		"another repository's": {"acme/other", true, 0},
		"one nobody named, on a scale set of its own": {"", true, 1},
		"one that stays": {"the " + app, false, 0},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			r, runner := withJobs(t, tc.repository)
			if tc.leaves {
				cfg := cloneConfig(r.cfg)
				cfg.Repos[0].Profiles, cfg.Repos[0].Leaving = nil, []string{"small"}
				r.apply(cfg)
				r.pass()
			}
			if tc.leaves {
				if got := r.reg.Snapshot().Stops; len(got) != 1 || got[0].Running != tc.want {
					t.Errorf("leaving %+v, want %d jobs that can be ended", got, tc.want)
				}
			}
			if n := r.reg.StopLeaving(r.cfg.Repos[0].Key); n != tc.want {
				t.Fatalf("%d jobs ended, want %d", n, tc.want)
			}
			if got := r.reg.Snapshot().Stops; tc.leaves && got[0].Running != 0 {
				t.Errorf("leaving %+v after it, want none left to end", got)
			}
			r.pass()
			if got := len(r.runs.exitOf(runner)); got != tc.want {
				t.Errorf("%d exits, want %d", got, tc.want)
			}
		})
	}
	r, _ := withJobs(t, "the "+app)
	if n := r.reg.StopLeaving("nobody"); n != 0 {
		t.Errorf("%d jobs of a repository that is not there ended", n)
	}
}

// A check that somebody asks for has ended once one that began after that has.
func TestAHostIsCheckedWhenAsked(t *testing.T) {
	t.Parallel()
	r := newRig(t, oneHost())
	r.pass()
	probes := func() (n int) {
		r.hosts[0].set(func(f *fakeHost) { n = f.probes })
		return n
	}
	before := probes()
	if !r.view("default").CheckAsked.IsZero() || r.reg.Check("nobody") {
		t.Error("a check was asked for before anybody did, or of a host that is not there")
	}
	r.now = r.now.Add(time.Minute)
	if !r.reg.Check("default") {
		t.Fatal("a host that answers cannot be checked")
	}
	if h := r.view("default"); h.CheckAsked != r.now || !h.CheckEnded.IsZero() || !h.Serving {
		t.Errorf("asked %+v, want the check open, and the host at work meanwhile", h)
	}
	r.now = r.now.Add(time.Second)
	r.prove()
	if h := r.view("default"); h.CheckEnded != r.now || probes() != before+1 {
		t.Errorf("ended at %v after %d checks, want it ended by one more", h.CheckEnded, probes()-before)
	}
	r.hosts[0].set(func(f *fakeHost) { f.notUp = hostapi.ErrWaitingForSection })
	r.pass()
	if r.reg.Check("default") {
		t.Error("a host with no settings was checked")
	}
}

// Each host that the profile runs on and that answers looks for a newer image.
func TestAnImageIsLookedFor(t *testing.T) {
	t.Parallel()
	r := newRig(t, poolConfig([]hostSpec{{name: "a", cpus: 8, mem: 32}, {name: "b", cpus: 8, mem: 32}, {name: "c", cpus: 8, mem: 32}},
		[]profileSpec{{name: "small", hosts: []string{"a", "b"}, cpus: 2, mem: 4}, {name: "big", hosts: []string{"c"}, cpus: 2, mem: 4}}, app))
	r.pass()
	r.hosts[1].set(func(f *fakeHost) { f.down = true })
	if n := r.reg.PullImage(t.Context(), "small"); n != 1 {
		t.Errorf("%d hosts look, want the one that answers", n)
	}
	for i, want := range [][]string{{"small"}, nil, nil} {
		r.hosts[i].set(func(f *fakeHost) {
			if !slices.Equal(f.pulled, want) {
				t.Errorf("host %d looked for %q, want %q", i, f.pulled, want)
			}
		})
	}
	if at := r.reg.Snapshot().Pulls["small"]; at != r.now {
		t.Errorf("asked for at %v, want %v", at, r.now)
	}
	asked := r.now
	r.now = r.now.Add(time.Minute)
	r.hosts[0].set(func(f *fakeHost) { f.down = true })
	if n := r.reg.PullImage(t.Context(), "small"); n != 0 || r.reg.Snapshot().Pulls["small"] != asked {
		t.Errorf("%d hosts look, asked for at %v; want none, and the time of the last that some did", n, r.reg.Snapshot().Pulls["small"])
	}
	if n := r.reg.PullImage(t.Context(), "nobody"); n != 0 || len(r.reg.Snapshot().Pulls) != 1 {
		t.Errorf("%d hosts look for the image of a profile that is not there", n)
	}
}

// A check that somebody asks for while one runs is the next one.
func TestAHostIsCheckedAnewWhileOneRuns(t *testing.T) {
	t.Parallel()
	r := newRig(t, oneHost())
	r.pass()
	if h := r.view("default"); !h.CheckEnded.IsZero() {
		t.Errorf("ended at %v before anybody asked", h.CheckEnded)
	}
	asked := false
	r.reg.Check("default")
	r.hosts[0].set(func(f *fakeHost) {
		f.probe = func(context.Context) (hostapi.ProbeReport, error) {
			if r.now = r.now.Add(time.Second); !asked {
				asked = r.reg.Check("default")
			}
			return hostapi.ProbeReport{Proven: true}, nil
		}
	})
	r.prove()
	if h := r.view("default"); !asked || !h.CheckEnded.IsZero() {
		t.Errorf("asked %v, ended at %v; want the running one not counted", asked, h.CheckEnded)
	}
	r.prove()
	if h := r.view("default"); h.CheckEnded != r.now {
		t.Errorf("ended at %v, want %v by the next one", h.CheckEnded, r.now)
	}
}

// Before the first settings are in force there is nothing to act on.
func TestNoActBeforeTheFirstSettings(t *testing.T) {
	t.Parallel()
	r := NewRegistry(&Settings{}, &Deps{})
	runs, _ := r.Stop("r1")
	over, err := r.TakeOver(app, &TakenName{Profile: "small", ID: 1}, nil)
	if over || err != nil || r.PullImage(t.Context(), "small") != 0 || runs || r.StopWaitedFor("default") != 0 || r.StopLeaving(app) != 0 || r.Check("default") {
		t.Error("something was done")
	}
}

// A job whose scale set the settings hold no more, since its key is gone, can still be
// ended.
func TestAJobWithoutItsScaleSetIsEnded(t *testing.T) {
	t.Parallel()
	r, name := withJobs(t, "the "+app)
	cfg := cloneConfig(r.cfg)
	cfg.Repos, cfg.Scopes = nil, nil
	r.apply(cfg)
	if _, stray := r.p.l.strays[name]; !stray {
		t.Fatal("the runner is no stray")
	}
	if got := r.reg.Snapshot().Busy; !slices.Contains(got, BusyRunner{Name: name, Endable: true}) {
		t.Errorf("at work %+v, want the job", got)
	}
	for _, want := range []bool{true, false} {
		if runs, first := r.reg.Stop(name); !runs || first != want {
			t.Errorf("runs %v, first %v; want it ended, once", runs, first)
		}
	}
	r.pass()
	if x := r.runs.exitOf(name); len(x) != 1 || x[0].Reason != exitCancelled || slices.Contains(r.hosts[0].running(), name) {
		t.Errorf("exits %+v, want the job stopped", x)
	}
}

// A removal that stops the container and then fails is tried again, and the job ends for the
// reason that the pool had.
func TestAStopThatFailedHalfWayKeepsItsReason(t *testing.T) {
	t.Parallel()
	r, name := withJobs(t, "the "+app)
	cfg := cloneConfig(r.cfg)
	cfg.Repos, cfg.Scopes = nil, nil
	r.apply(cfg)
	r.reg.Stop(name)
	r.hosts[0].set(func(f *fakeHost) { f.stopOnly = 1 })
	r.pass()
	if x := r.runs.exitOf(name); len(x) != 0 {
		t.Fatalf("exits %+v while its container is there", x)
	}
	r.pass()
	if x := r.runs.exitOf(name); len(x) != 1 || x[0].Reason != exitCancelled {
		t.Errorf("exits %+v, want it stopped and not failed", x)
	}
}

// Somebody ends the job that a runner gets while the pool retires it.
func TestAStopOutlivesARetirement(t *testing.T) {
	t.Parallel()
	r, name := withJobs(t, app)
	rr := r.small().runners[name]
	for was, want := range map[ExitReason]ExitReason{exitCancelled: exitCancelled, exitIdle: ""} {
		rr.closing = was
		r.gh.set(func(g *fakeGitHub) { g.busy = map[int64]bool{rr.id: true} })
		r.p.retire(t.Context(), &action{b: r.small(), r: rr})
		if rr.closing != want || rr.state != busy {
			t.Errorf("after %q it ends as %q, want %q", was, rr.closing, want)
		}
	}
}

// After a restart the pool knows from the history whose jobs run, which of them wait and
// since when, which GitHub does not say again.
func TestWhatTheHistoryKnowsAtAStart(t *testing.T) {
	t.Parallel()
	r := newRig(t, numbered())
	r.pass()
	b := r.shared()
	r.assign(b, 1, 0)
	r.pass()
	name := r.hosts[0].running()[0]
	r.gh.set(func(g *fakeGitHub) { g.busy[int64(r.hosts[0].runs[name].RunnerID)] = true })
	queued := r.now.Add(-time.Hour)
	r.runs.open = []OpenJob{
		{ID: "gone", Scope: b.ss.Name, Profile: "small", Name: "stale", RunID: 7},
		{ID: "j1", Scope: b.ss.Name, Profile: "small", Name: "job", RunID: 1, Repository: "the " + orgAPI, Queued: queued},
		{ID: "j2", Scope: b.ss.Name, Profile: "small", Runner: name, Name: "job", RunID: 2, Repository: "the " + orgCLI},
	}
	r.restart()
	r.reg.Opened(r.shared().ss, github.Stats{Assigned: 2, Running: 1})
	r.listed(orgAPI, "small", 1, 3)
	r.pass()
	var waiting []int64
	snap := r.reg.Snapshot()
	for i := range snap.Waiting {
		if !snap.Waiting[i].Assigned {
			waiting = append(waiting, snap.Waiting[i].RunID)
		}
	}
	if !slices.Equal(waiting, []int64{3}) {
		t.Errorf("runs %v wait at GitHub, want 3 alone: 1 is assigned", waiting)
	}
	if got := r.shared().runners[name]; got == nil || got.repository != "the "+orgCLI {
		t.Errorf("the adopted runner %+v, want its repository", got)
	}
	r.poll(r.shared(), github.Stats{Assigned: 2, Running: 2}, github.Event{Kind: github.Started, ID: "j1", Runner: "r", Name: "job", RunID: 1})
	if jobs := r.runs.jobs; !jobs[len(jobs)-1].e.Queued.Equal(queued) {
		t.Errorf("queued at %v, want %v", jobs[len(jobs)-1].e.Queued, queued)
	}
}

// A job that GitHub takes back is shown until GitHub gives it again or lists it.
func TestAJobThatIsTakenBackIsShown(t *testing.T) {
	t.Parallel()
	r := quietRig(t, oneHost())
	r.pass()
	r.listed(app, "small", 1)
	r.assigned(r.small(), 1, 11)
	r.poll(r.small(), github.Stats{}, github.Event{Kind: github.Completed, ID: "11", Name: "job", RunID: 1, Result: "canceled"})
	snap := r.reg.Snapshot()
	if w := waitingRun(t, &snap, 1); w.Reason != jobAwaitingAssignment {
		t.Errorf("%+v, want it waiting to be assigned", w)
	}
}

// A queue is unread since the first read that failed, until one is whole.
func TestSinceWhenAQueueIsUnread(t *testing.T) {
	t.Parallel()
	r := quietRig(t, oneHost())
	first := r.now
	for _, x := range []struct {
		whole bool
		want  time.Time
	}{{false, first}, {false, first}, {true, time.Time{}}} {
		r.p.queued(r.now, []github.Queue{{Repo: app, Complete: x.whole}})
		if got := r.reg.Snapshot().Repos[0].UnreadSince; got != x.want {
			t.Errorf("unread since %v, want %v", got, x.want)
		}
		r.now = r.now.Add(time.Minute)
	}
}

// A place that GitHub has not answered for is none that failed.
func TestAPlaceThatIsNotTriedYet(t *testing.T) {
	t.Parallel()
	r := quietRig(t, oneHost())
	r.pass()
	sc := r.p.scopes[app]
	pending := func() bool { snap := r.reg.Snapshot(); return scopeStatus(t, &snap, app).Pending }
	if pending() {
		t.Error("a place that is served is not tried yet")
	}
	sc.proof = time.Time{}
	if !pending() {
		t.Error("a place with no answer has failed")
	}
	sc.failed = r.now
	if pending() {
		t.Error("a place that failed is not tried yet")
	}
}
