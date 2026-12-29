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
	return len(x) == 1 && x[0].Reason == exitStopped && r.m.exits[exitStopped] == 1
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
		"one no message named": {"", true, 0},
		"one that stays":       {"the " + app, false, 0},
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
