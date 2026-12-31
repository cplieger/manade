package pool

import (
	"context"
	"maps"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/cplieger/manade/internal/config"
	"github.com/cplieger/manade/internal/github"
	"github.com/cplieger/manade/internal/hostapi"
)

const app = "acme/app"

// oneHost is a host default of 8 CPUs serving profile small of 2.
func oneHost() *config.Config {
	return poolConfig([]hostSpec{{name: "default", cpus: 8, mem: 32}},
		[]profileSpec{{name: "small", hosts: []string{"default"}, cpus: 2, mem: 4}}, app)
}

func (r *rig) small() *book { return r.book(app, "small") }

// assign has GitHub report n jobs assigned to b, running of them running.
func (r *rig) assign(b *book, n, running int) {
	r.reg.Opened(b.ss, github.Stats{Assigned: n, Running: running})
	r.starts()
}

// record answers b's record of runner name under the pool's lock.
func (r *rig) record(b *book, name string) (runner, bool) {
	r.p.mu.Lock()
	defer r.p.mu.Unlock()
	rr, ok := b.runners[name]
	if !ok {
		return runner{}, false
	}
	return *rr, true
}

func (r *rig) runners(b *book) int {
	r.p.mu.Lock()
	defer r.p.mu.Unlock()
	return len(b.runners)
}

func TestAStartRunsOnTheHostItsSlotWasReservedOn(t *testing.T) {
	t.Parallel()
	cfg := poolConfig([]hostSpec{{name: "nas", cpus: 2, mem: 4}, {name: "default", cpus: 8, mem: 32}},
		[]profileSpec{{name: "small", hosts: []string{"nas", "default"}, cpus: 2, mem: 4}}, app)
	r := newRig(t, cfg)
	r.assign(r.small(), 2, 0)
	if got := len(r.hosts[0].running()); got != 1 {
		t.Errorf("nas runs %d runners, want the 1 its budget holds", got)
	}
	if got := len(r.hosts[1].running()); got != 1 {
		t.Errorf("default runs %d runners, want the 1 nas had no room for", got)
	}
	r.pass()
	if r.m.starts["true"] != 2 {
		t.Errorf("starts counted ok = %d, want 2", r.m.starts["true"])
	}
}

func TestAListBegunBeforeThePOSTWasAnsweredNeverJudgesTheRunner(t *testing.T) {
	t.Parallel()
	r := newRig(t, oneHost())
	h := r.p.hosts[0]
	r.p.mu.Lock()
	h.seq++
	begin := h.seq
	r.p.mu.Unlock()
	r.assign(r.small(), 1, 0)
	name := r.hosts[0].running()[0]
	r.p.mu.Lock()
	acts := r.p.plan(0, begin, &hostapi.RunnerList{InstanceID: "another"})
	r.p.mu.Unlock()
	if len(acts) != 0 {
		t.Fatalf("a list begun before the POST's answer acts on the runner: %+v", acts)
	}
	if _, ok := r.record(r.small(), name); !ok {
		t.Fatal("the record is gone after a list begun before the POST's answer")
	}
	r.p.mu.Lock()
	h.seq++
	acts = r.p.plan(0, h.seq, &hostapi.RunnerList{InstanceID: "another"})
	r.p.mu.Unlock()
	if len(acts) != 1 || acts[0].kind != actGone {
		t.Errorf("a later list from another supervisor without the runner gives %+v, want it gone", acts)
	}
}

func TestARunnerAbsentUnderAnotherInstanceIsLost(t *testing.T) {
	t.Parallel()
	r := newRig(t, oneHost())
	r.assign(r.small(), 1, 0)
	r.pass()
	name := r.hosts[0].running()[0]
	rec, _ := r.record(r.small(), name)
	r.hosts[0].set(func(f *fakeHost) { delete(f.runs, name) })
	r.hosts[0].restart(255)
	r.pass()
	if _, ok := r.record(r.small(), name); ok {
		t.Error("a runner absent from a new supervisor's list keeps its record")
	}
	if !r.gh.wasRemoved(rec.id) {
		t.Error("the registration of a runner a new supervisor does not hold stays")
	}
	if r.m.exits[ExitLost] != 1 {
		t.Errorf("lost exits = %d, want 1", r.m.exits[ExitLost])
	}
}

func TestAHostClockSkewChangesNoVerdict(t *testing.T) {
	t.Parallel()
	t.Run("adopted", func(t *testing.T) {
		t.Parallel()
		r := newRig(t, oneHost())
		r.assign(r.small(), 1, 0)
		name := r.hosts[0].running()[0]
		r.gh.set(func(g *fakeGitHub) { g.busy[1] = true })
		r.hosts[0].set(func(f *fakeHost) { f.runs[name].StartedAt = epoch.Add(-365 * 24 * time.Hour) })
		r.restart()
		r.pass()
		if got := r.hosts[0].running(); len(got) != 1 {
			t.Errorf("a busy runner whose host's clock is a year behind passed its lifetime at adoption: %v", got)
		}
	})
	t.Run("idle", func(t *testing.T) {
		t.Parallel()
		r := newRig(t, oneHost())
		r.assign(r.small(), 1, 0)
		name := r.hosts[0].running()[0]
		r.hosts[0].set(func(f *fakeHost) { f.runs[name].StartedAt = epoch.Add(365 * 24 * time.Hour) })
		r.now = r.now.Add(idleFor + time.Second)
		r.pass()
		if got := r.hosts[0].running(); slices.Contains(got, name) {
			t.Errorf("an idle runner past idle_timeout on this clock stays, its host's clock a year ahead: %v", got)
		}
	})
}

func TestAnAdoptedRunnerStillStartingStaysWhileItsScopeIsPrivate(t *testing.T) {
	t.Parallel()
	cfg := oneHost()
	r := newRig(t, cfg)
	id := int64(77)
	r.gh.set(func(g *fakeGitHub) { g.regs[id] = true })
	r.hosts[0].set(func(f *fakeHost) {
		f.runs["manade-small-1"] = &hostapi.Runner{
			Name: "manade-small-1", Scope: app, Profile: "small", RunnerID: hostapi.RunnerID(id), State: hostapi.StateCreating,
			Limits: hostapi.Limits{MilliCPUs: 2000, Memory: 4 * gib},
		}
	})
	r.restart()
	r.pass()
	rec, ok := r.record(r.small(), "manade-small-1")
	if !ok || rec.state != starting {
		t.Fatalf("a runner the host lists creating is adopted as %+v, %v; want starting", rec, ok)
	}
	if r.gh.wasRemoved(id) || len(r.hosts[0].deleted) != 0 {
		t.Error("an adopted runner still being started was removed")
	}
	r.gh.set(func(g *fakeGitHub) { g.privateFail = true })
	r.p.wantProof(r.p.scopes[app])
	r.pass()
	if !r.gh.wasRemoved(id) {
		t.Error("a runner still being started stays once GitHub could not be asked")
	}
}

func TestAStartSendsTheAgentGitHubsRegistrationDescribes(t *testing.T) {
	t.Parallel()
	r := newRig(t, oneHost())
	r.assign(r.small(), 1, 0)
	r.hosts[0].mu.Lock()
	agents := slices.Clone(r.hosts[0].agents)
	r.hosts[0].mu.Unlock()
	want := github.JIT{Config: "jit-config-1", RunnerID: 1}.Agent()
	if len(agents) == 0 || !slices.Equal(agents[0].Env, want.Env) {
		t.Errorf("agents POSTed = %+v, want %+v", agents, want)
	}
}

func TestARefusedPOSTFreesItsSlotAtOnce(t *testing.T) {
	t.Parallel()
	for name, refusal := range map[string]error{
		"the profile is not ready":       nil,
		"a code only a newer host knows": hostapi.ErrRefused,
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			r := newRig(t, oneHost())
			r.hosts[0].set(func(f *fakeHost) { f.refuse, f.refusal = true, refusal })
			r.assign(r.small(), 1, 0)
			if n := r.runners(r.small()); n != 0 {
				t.Errorf("records after a refusal = %d, want 0", n)
			}
			if !r.gh.wasRemoved(1) {
				t.Error("the registration of a start the host refused stays")
			}
			if r.m.starts["false"] != 1 {
				t.Errorf("failed starts = %d, want 1", r.m.starts["false"])
			}
			if posts := r.hosts[0].posts; posts != 1 {
				t.Errorf("POSTs = %d, want 1: the profile is not ready until the host's next status", posts)
			}
		})
	}
}

func TestAnUnansweredPOSTIsSentAgainByName(t *testing.T) {
	t.Parallel()
	t.Run("recorded", func(t *testing.T) {
		t.Parallel()
		r := newRig(t, oneHost())
		r.hosts[0].set(func(f *fakeHost) { f.timeouts = 1 })
		r.assign(r.small(), 1, 0)
		r.pass()
		if posts := r.hosts[0].posts; posts != 1 {
			t.Errorf("POSTs = %d, want 1: the host lists the runner it recorded", posts)
		}
		if got := r.hosts[0].running(); len(got) != 1 || r.gh.wasRemoved(1) {
			t.Errorf("running %v, registration removed %v; want one runner kept", got, r.gh.wasRemoved(1))
		}
	})
	t.Run("repeated", func(t *testing.T) {
		t.Parallel()
		r := newRig(t, oneHost())
		r.reg.Opened(r.small().ss, github.Stats{Assigned: 1})
		r.hosts[0].set(func(f *fakeHost) { f.down = true })
		r.starts()
		r.hosts[0].set(func(f *fakeHost) { f.down = false })
		r.pass()
		if posts := r.hosts[0].posts; posts != 2 {
			t.Errorf("POSTs = %d, want the first and its repeat", posts)
		}
		if got := r.hosts[0].running(); len(got) != 1 {
			t.Errorf("running %v, want one runner", got)
		}
		if r.gh.wasRemoved(1) {
			t.Error("an unanswered POST removed its registration")
		}
	})
	// The host may never have got it, and starts nothing by settings that have
	// changed since.
	t.Run("underOldSettings", func(t *testing.T) {
		t.Parallel()
		r := newRig(t, oneHost())
		r.reg.Opened(r.small().ss, github.Stats{Assigned: 1})
		r.hosts[0].set(func(f *fakeHost) { f.down = true })
		r.starts()
		r.hosts[0].set(func(f *fakeHost) { f.down = false })
		first := slices.Collect(maps.Keys(r.small().runners))
		cfg := cloneConfig(r.cfg)
		cfg.Hosts[0].Egress.Internet = !cfg.Hosts[0].Egress.Internet
		r.apply(cfg, "default")
		r.pass()
		if got := r.hosts[0].running(); len(first) != 1 || len(got) != 1 || got[0] == first[0] || !r.gh.wasRemoved(1) {
			t.Errorf("running %v after %v, whose registration is removed: %v; want another one in its place", got, first, r.gh.wasRemoved(1))
		}
		if posts := r.hosts[0].posts; posts != 2 {
			t.Errorf("POSTs = %d, want the first and the new one's alone", posts)
		}
	})
}

func TestASlotFreesAtItsExitReportNotItsJobCompleted(t *testing.T) {
	t.Parallel()
	cfg := poolConfig([]hostSpec{{name: "default", cpus: 2, mem: 4}},
		[]profileSpec{{name: "small", hosts: []string{"default"}, cpus: 2, mem: 4}}, app)
	r := newRig(t, cfg)
	b := r.small()
	r.assign(b, 1, 0)
	first := r.hosts[0].running()[0]
	r.pass()
	r.poll(b, github.Stats{Assigned: 1, Running: 1}, github.Event{Kind: github.Started, Runner: first, Name: "a", RunID: 1})
	r.poll(b, github.Stats{Assigned: 1, Running: 0},
		github.Event{Kind: github.Completed, Runner: first, Name: "a", RunID: 1, Result: "succeeded"},
		github.Event{Kind: github.Assigned, Name: "b", RunID: 2})
	r.starts()
	if posts := r.hosts[0].posts; posts != 1 {
		t.Fatalf("POSTs = %d before the first runner's exit, want 1", posts)
	}
	r.hosts[0].exit(first, 0)
	r.pass()
	if posts := r.hosts[0].posts; posts != 2 {
		t.Errorf("POSTs = %d after the exit report, want 2", posts)
	}
	if r.m.exits[ExitCompleted] != 1 {
		t.Errorf("completed exits = %d, want 1", r.m.exits[ExitCompleted])
	}
	if r.gh.wasRemoved(1) {
		t.Error("a runner a JobCompleted named had its registration removed")
	}
}

func TestALostRunnerHoldsItsJobsSlotAndItsRemovalIsRetried(t *testing.T) {
	t.Parallel()
	r := newRig(t, oneHost())
	b := r.small()
	r.assign(b, 1, 0)
	name := r.hosts[0].running()[0]
	r.pass()
	r.poll(b, github.Stats{Assigned: 1, Running: 1}, github.Event{Kind: github.Started, Runner: name, Name: "a", RunID: 1})
	r.gh.set(func(g *fakeGitHub) { g.busy[1] = true })
	r.hosts[0].restart(255)
	r.pass()
	r.poll(b, github.Stats{Assigned: 1, Running: 1})
	r.pass()
	if r.m.exits[ExitLost] != 1 {
		t.Errorf("lost exits = %d, want 1", r.m.exits[ExitLost])
	}
	if posts := r.hosts[0].posts; posts != 1 {
		t.Errorf("POSTs = %d, want 1: the dead job is no demand", posts)
	}
	if figure := r.reg.Capacity(b.ss, r.now); figure < 1 {
		t.Errorf("capacity = %d, want the lost runner's slot", figure)
	}
	if r.gh.wasRemoved(1) {
		t.Fatal("a registration GitHub refused as running a job counts as removed")
	}
	r.gh.set(func(g *fakeGitHub) { g.busy[1] = false })
	r.pass()
	if !r.gh.wasRemoved(1) {
		t.Error("the lost runner's removal is not retried once GitHub takes it")
	}
}

func TestAPoolRemovalClosesWithItsReason(t *testing.T) {
	t.Parallel()
	t.Run("idle", func(t *testing.T) {
		t.Parallel()
		r := newRig(t, oneHost())
		r.assign(r.small(), 1, 0)
		r.pass()
		r.now = r.now.Add(idleFor + time.Second)
		r.reg.Opened(r.small().ss, github.Stats{})
		r.pass()
		if r.m.exits[exitIdle] != 1 || r.m.exits[ExitFailed] != 0 {
			t.Errorf("exits = %v, want one idle and no failure", r.m.exits)
		}
		if len(r.hosts[0].running()) != 0 {
			t.Error("the idle runner is still running")
		}
	})
	t.Run("lifetime", func(t *testing.T) {
		t.Parallel()
		r := newRig(t, oneHost())
		b := r.small()
		r.assign(b, 1, 0)
		name := r.hosts[0].running()[0]
		r.pass()
		r.poll(b, github.Stats{Assigned: 1, Running: 1}, github.Event{Kind: github.Started, Runner: name, Name: "a", RunID: 1})
		r.now = r.now.Add(3 * time.Hour)
		r.pass()
		if r.m.exits[exitLifetime] != 1 {
			t.Errorf("exits = %v, want one lifetime", r.m.exits)
		}
	})
}

func TestAFailedStartRemovesItsRegistrationAndEntry(t *testing.T) {
	t.Parallel()
	r := newRig(t, oneHost())
	r.hosts[0].set(func(f *fakeHost) { f.failStart = true })
	r.assign(r.small(), 1, 0)
	r.hosts[0].set(func(f *fakeHost) { f.failStart = false })
	r.pass()
	if !r.gh.wasRemoved(1) {
		t.Error("a failed start's registration stays")
	}
	if len(r.hosts[0].deleted) != 1 {
		t.Errorf("DELETEs = %v, want the failed entry's", r.hosts[0].deleted)
	}
	if r.m.starts["false"] != 1 {
		t.Errorf("failed starts = %d, want 1", r.m.starts["false"])
	}
	if posts := r.hosts[0].posts; posts != 2 {
		t.Errorf("POSTs = %d, want a second start once the slot freed", posts)
	}
}

func TestAFailedJITConfigFreesTheSlotAndWaits(t *testing.T) {
	t.Parallel()
	r := newRig(t, oneHost())
	r.gh.set(func(g *fakeGitHub) { g.jitFail = true })
	r.assign(r.small(), 1, 0)
	r.gh.set(func(g *fakeGitHub) { g.jitFail = false })
	if n := r.runners(r.small()); n != 0 {
		t.Fatalf("records after a failed JIT config = %d, want 0", n)
	}
	r.starts()
	if r.hosts[0].posts != 0 {
		t.Fatal("a start ran inside the retry wait")
	}
	r.now = r.now.Add(startRetry)
	r.starts()
	if r.hosts[0].posts != 1 {
		t.Errorf("POSTs = %d after the retry wait, want 1", r.hosts[0].posts)
	}
}

func TestAnUnreachableHostKeepsItsReservations(t *testing.T) {
	t.Parallel()
	r := newRig(t, oneHost())
	r.assign(r.small(), 1, 0)
	name := r.hosts[0].running()[0]
	r.hosts[0].set(func(f *fakeHost) { f.down = true })
	r.pass()
	if _, ok := r.record(r.small(), name); !ok {
		t.Fatal("an unreachable host's runner lost its record")
	}
	if r.serving("default") {
		t.Error("an unreachable host serves")
	}
	r.hosts[0].set(func(f *fakeHost) { f.down = false })
	r.pass()
	if !r.serving("default") {
		t.Error("the host does not serve once it answers and proves again")
	}
}

func TestANotReadyProfileIsNotFunded(t *testing.T) {
	t.Parallel()
	r := newRig(t, oneHost())
	r.hosts[0].set(func(f *fakeHost) { f.notReady["small"] = true })
	r.pass()
	r.assign(r.small(), 1, 0)
	if r.hosts[0].posts != 0 {
		t.Fatal("a profile its host reports not ready was funded")
	}
	r.hosts[0].set(func(f *fakeHost) { f.notReady["small"] = false })
	r.pass()
	if r.hosts[0].posts != 1 {
		t.Errorf("POSTs = %d once the profile is ready, want 1", r.hosts[0].posts)
	}
}

func TestBootStartsTheAssignmentsLessTheAdoptedBusyRunners(t *testing.T) {
	t.Parallel()
	r := newRig(t, oneHost())
	r.assign(r.small(), 1, 0)
	old := r.hosts[0].running()[0]
	r.gh.set(func(g *fakeGitHub) { g.busy[1] = true })
	r.restart()
	r.assign(r.small(), 2, 1)
	if rec, ok := r.record(r.small(), old); !ok || rec.state != busy {
		t.Fatalf("the busy runner is adopted as %+v, %v; want busy", rec, ok)
	}
	if got := len(r.hosts[0].running()); got != 2 {
		t.Errorf("running %d, want the adopted runner and one start", got)
	}
}

func TestBootRemovesAnIdleRunnerOfAPreviousProcess(t *testing.T) {
	t.Parallel()
	r := newRig(t, oneHost())
	r.assign(r.small(), 1, 0)
	r.restart()
	if got := r.hosts[0].running(); len(got) != 0 {
		t.Errorf("running %v after boot, want the idle runner removed", got)
	}
	if !r.gh.wasRemoved(1) {
		t.Error("the idle runner's registration stays")
	}
}

func TestBootCountsAnExitedRunnerNoRecordHoldsByItsExitCode(t *testing.T) {
	t.Parallel()
	r := newRig(t, oneHost())
	crash, done := hostapi.ExitCode(255), hostapi.ExitCode(0)
	r.gh.set(func(g *fakeGitHub) { g.regs[77], g.regs[78] = true, true })
	r.hosts[0].set(func(f *fakeHost) {
		for name, rn := range map[string]*hostapi.Runner{
			"manade-small-1": {RunnerID: 77, ExitCode: &crash},
			"manade-small-2": {RunnerID: 78, ExitCode: &done},
		} {
			rn.Name, rn.Scope, rn.Profile, rn.State = name, app, "small", hostapi.StateExited
			rn.Limits = hostapi.Limits{MilliCPUs: 2000, Memory: 4 * gib}
			f.runs[name] = rn
		}
	})
	r.restart()
	r.m.mu.Lock()
	exits := maps.Clone(r.m.exits)
	r.m.mu.Unlock()
	if len(exits) != 2 || exits[ExitLost] != 1 || exits[ExitCompleted] != 1 {
		t.Errorf("exits = %v, want one lost for the crash and one completed", exits)
	}
	if !r.gh.wasRemoved(77) {
		t.Error("the crashed runner's registration stays")
	}
	var left int
	r.hosts[0].set(func(f *fakeHost) { left = len(f.runs) })
	if left != 0 {
		t.Errorf("%d exited runners stay on the host, want both removed", left)
	}
}

func TestAStrayHoldsItsReservationUntilItEnds(t *testing.T) {
	t.Parallel()
	cfg := poolConfig([]hostSpec{{name: "default", cpus: 2, mem: 4}},
		[]profileSpec{{name: "small", hosts: []string{"default"}, cpus: 2, mem: 4}}, app)
	r := newRig(t, cfg)
	r.hosts[0].set(func(f *fakeHost) {
		f.runs["manade-gone-1"] = &hostapi.Runner{
			Name: "manade-gone-1", Scope: "acme/old", Profile: "gone", RunnerID: 9, State: hostapi.StateRunning,
			Limits: hostapi.Limits{MilliCPUs: 2000, Memory: 4 * gib},
		}
	})
	r.gh.set(func(g *fakeGitHub) { g.regs[9], g.busy[9] = true, true })
	r.restart()
	r.assign(r.small(), 1, 0)
	if r.hosts[0].posts != 0 {
		t.Fatal("a start took the budget a stray holds")
	}
	r.hosts[0].exit("manade-gone-1", 0)
	r.pass()
	if r.hosts[0].posts != 1 {
		t.Errorf("POSTs = %d once the stray ended, want 1", r.hosts[0].posts)
	}
}

func TestAStrayPastTheDefaultLifetimeIsRemoved(t *testing.T) {
	t.Parallel()
	r := newRig(t, oneHost())
	r.hosts[0].set(func(f *fakeHost) {
		f.runs["manade-gone-1"] = &hostapi.Runner{Name: "manade-gone-1", Scope: "acme/old", Profile: "gone", RunnerID: 9, State: hostapi.StateRunning}
	})
	r.gh.set(func(g *fakeGitHub) { g.regs[9], g.busy[9] = true, true })
	r.restart()
	r.now = r.now.Add(config.DefaultMaxLifetime)
	r.pass()
	if len(r.hosts[0].deleted) != 0 {
		t.Fatal("a stray was removed at its lifetime, not past it")
	}
	r.now = r.now.Add(time.Second)
	r.pass()
	if !slices.Contains(r.hosts[0].deleted, "manade-gone-1") {
		t.Error("a stray past the default max_lifetime stays")
	}
}

func TestShutdownLeavesARunnerStillStarting(t *testing.T) {
	t.Parallel()
	r := newRig(t, oneHost())
	r.hosts[0].set(func(f *fakeHost) { f.timeouts = 1 })
	r.assign(r.small(), 1, 0)
	name := r.hosts[0].running()[0]
	r.hosts[0].set(func(f *fakeHost) { f.runs[name].State = hostapi.StateStarting })
	r.p.mu.Lock()
	r.p.stopping = true
	r.p.mu.Unlock()
	r.pass()
	if len(r.hosts[0].deleted) != 0 || r.gh.wasRemoved(1) {
		t.Errorf("shutdown removed a runner still starting: DELETEs %v", r.hosts[0].deleted)
	}
}

func TestTheProofGatesTheHost(t *testing.T) {
	t.Parallel()
	cases := []struct {
		host *fakeHost
		name string
		want string
	}{
		{name: "section"},
		{name: "check", want: "job-gateway"},
		{name: "timeout", want: "unproven"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			r := newRig(t, oneHost())
			h := r.hosts[0]
			switch c.name {
			case "section":
				h.section = "another"
			case "check":
				h.probe = func(context.Context) (hostapi.ProbeReport, error) {
					return hostapi.ProbeReport{Checks: []hostapi.ProbeCheck{{Name: "job-gateway", Leg: "job", Target: "172.18.0.1:7464", Required: true, Reason: "connected"}}}, nil
				}
			default:
				h.probe = func(context.Context) (hostapi.ProbeReport, error) {
					return hostapi.ProbeReport{}, hostapi.ErrProbeTimeout
				}
			}
			r.restart()
			r.assign(r.small(), 1, 0)
			if h.posts != 0 {
				t.Error("a host whose proof failed, or that runs another section, got a start")
			}
			if c.want != "" && !strings.Contains(r.log.String(), c.want) {
				t.Errorf("the log does not name %q:\n%s", c.want, r.log.String())
			}
		})
	}
}

func TestANewInstanceIsProvedBeforeItServes(t *testing.T) {
	t.Parallel()
	r := newRig(t, oneHost())
	r.hosts[0].restart(143)
	r.p.pass(t.Context())
	r.assign(r.small(), 1, 0)
	if r.hosts[0].posts != 0 {
		t.Fatal("a new supervisor got a start before its proof")
	}
	r.prove()
	r.starts()
	if r.hosts[0].posts != 1 || r.hosts[0].probes != 2 {
		t.Errorf("POSTs %d, probes %d; want 1 and 2", r.hosts[0].posts, r.hosts[0].probes)
	}
}

// A dial-target change that only removes targets re-keys a passing proof;
// any other policy change needs a new one.
func TestARemovalOnlyPolicyChangeKeepsTheProof(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name, narrowed string
		serves         bool
	}{
		{name: "narrowedFromTheProved", narrowed: "policy", serves: true},
		{name: "narrowedFromAnother", narrowed: "older"},
		{name: "notNarrowed"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			r := newRig(t, oneHost())
			h := r.hosts[0]
			probes := h.probes
			h.set(func(f *fakeHost) { f.policy, f.narrowed = "policy-2", tc.narrowed })
			r.p.passHost(t.Context(), 0)
			r.assign(r.small(), 1, 0)
			if got := h.posts == 1; got != tc.serves {
				t.Errorf("served = %t before a probe, want %t", got, tc.serves)
			}
			if h.probes != probes {
				t.Errorf("probes = %d, want no new probe run by the status read", h.probes)
			}
		})
	}
}

// A probe of a fingerprint the host's status has left decides nothing: the
// request in flight is cancelled once the new status is read, a cancelled
// answer records no proof, and a probe of the new fingerprint follows at
// once.
func TestAProbeOfAnOldPolicyDecidesNothing(t *testing.T) {
	t.Parallel()
	proofs := func(r *rig) int {
		r.hostLog.mu.Lock()
		defer r.hostLog.mu.Unlock()
		return len(r.hostLog.proofs)
	}
	t.Run("a status of a new policy cancels the request in flight", func(t *testing.T) {
		t.Parallel()
		r := newRig(t, oneHost())
		h, before := r.hosts[0], proofs(r)
		entered := make(chan struct{})
		h.set(func(f *fakeHost) {
			f.probe = func(ctx context.Context) (hostapi.ProbeReport, error) {
				close(entered)
				<-ctx.Done()
				return hostapi.ProbeReport{}, ctx.Err()
			}
		})
		done := make(chan struct{})
		go func() { r.p.proveHost(t.Context(), 0); close(done) }()
		<-entered
		h.set(func(f *fakeHost) { f.policy, f.probe = "policy-2", nil })
		r.p.passHost(t.Context(), 0)
		select {
		case <-done:
		case <-time.After(5 * time.Second):
			t.Fatal("the probe of the old policy was not cancelled")
		}
		if got := proofs(r); got != before {
			t.Errorf("%d proofs recorded, want %d: a cancelled probe decides nothing", got, before)
		}
		r.prove()
		r.assign(r.small(), 1, 0)
		if h.posts != 1 {
			t.Errorf("POSTs %d, want the host serving once the new policy is proved", h.posts)
		}
	})
	t.Run("the host's cancelled answer records no proof", func(t *testing.T) {
		t.Parallel()
		r := newRig(t, oneHost())
		h, before := r.hosts[0], proofs(r)
		cancelled := false
		h.set(func(f *fakeHost) {
			f.policy = "policy-2"
			f.probe = func(context.Context) (hostapi.ProbeReport, error) {
				if cancelled {
					return hostapi.ProbeReport{Proven: true}, nil
				}
				cancelled = true
				return hostapi.ProbeReport{}, hostapi.ErrProbeCancelled
			}
		})
		r.p.passHost(t.Context(), 0)
		r.prove()
		if got := proofs(r); got != before {
			t.Errorf("%d proofs recorded, want %d", got, before)
		}
		if strings.Contains(r.log.String(), "pool.host.proof_failed") {
			t.Errorf("the log names a failed proof:\n%s", r.log.String())
		}
		r.p.passHost(t.Context(), 0)
		r.prove()
		r.assign(r.small(), 1, 0)
		if h.posts != 1 || !cancelled {
			t.Errorf("POSTs %d, want the follow-up probe to prove the host", h.posts)
		}
	})
}

func TestTriggersDuringAProofFoldIntoOneFollowUp(t *testing.T) {
	t.Parallel()
	r := newRig(t, oneHost())
	entered, release := make(chan struct{}), make(chan struct{})
	r.hosts[0].set(func(f *fakeHost) {
		f.probe = func(context.Context) (hostapi.ProbeReport, error) {
			entered <- struct{}{}
			<-release
			return hostapi.ProbeReport{Proven: true}, nil
		}
	})
	ctx, cancel := context.WithCancel(t.Context())
	var wg sync.WaitGroup
	wg.Go(func() { r.p.runProver(ctx, 0) })
	wake(r.p.hosts[0].want)
	<-entered
	for range 3 {
		wake(r.p.hosts[0].want)
	}
	release <- struct{}{}
	<-entered
	release <- struct{}{}
	cancel()
	wg.Wait()
	if got := r.hosts[0].probes; got != 3 {
		t.Errorf("probes = %d, want boot's, the run and one follow-up", got)
	}
}

func TestAPublicScopeIsNotServedAtBootOrAtRunTime(t *testing.T) {
	t.Parallel()
	r := newRig(t, oneHost())
	r.assign(r.small(), 1, 0)
	r.pass()
	r.p.mu.Lock()
	r.p.verdict(r.p.scopes[app], false, nil, r.now)
	r.p.mu.Unlock()
	r.pass()
	if got := r.hosts[0].running(); len(got) != 0 {
		t.Errorf("running %v after the scope turned public, want its idle runner removed", got)
	}
	if figure := r.reg.Capacity(r.small().ss, r.now); figure != 0 {
		t.Errorf("capacity %d for a public scope, want 0", figure)
	}
	r.gh.set(func(g *fakeGitHub) { g.public[app] = true })
	ss := r.small().ss
	r.restart()
	if r.small() != nil {
		t.Error("a scale set was looked for in a scope a boot read as public")
	}
	if figure := r.reg.Capacity(ss, r.now); figure != 0 {
		t.Errorf("capacity %d for a scope a boot read as public, want 0", figure)
	}
	if _, open := r.p.servedSets()[setKey{app, "small"}]; open {
		t.Error("a scope a boot read as public keeps a session to open")
	}
}

// A job GitHub has assigned already gets no runner on an old proof: the
// repository can have turned public since, or while manade was down.
func TestARunnerStartsOnlyAfterAFreshReading(t *testing.T) {
	t.Parallel()
	t.Run("a fresh proof is enough", func(t *testing.T) {
		t.Parallel()
		r := quietRig(t, oneHost())
		r.p.visibility(t.Context())
		before := r.gh.privateReads
		r.assign(r.small(), 1, 0)
		if got := r.hosts[0].running(); len(got) != 1 || r.gh.privateReads != before {
			t.Errorf("running %v after %d reads, want one runner and no read", got, r.gh.privateReads-before)
		}
	})
	t.Run("an old proof is read again, once", func(t *testing.T) {
		t.Parallel()
		r := quietRig(t, oneHost())
		r.now = r.now.Add(proofAge)
		before := r.gh.privateReads
		r.assign(r.small(), 1, 0)
		if got := r.hosts[0].running(); len(got) != 1 || r.gh.privateReads != before+1 {
			t.Errorf("running %v after %d reads, want one runner after one", got, r.gh.privateReads-before)
		}
	})
	t.Run("a repository that turned public", func(t *testing.T) {
		t.Parallel()
		r := quietRig(t, oneHost())
		r.gh.set(func(g *fakeGitHub) { g.public[app] = true })
		r.now = r.now.Add(proofAge)
		r.assign(r.small(), 1, 0)
		if got := r.hosts[0].running(); len(got) != 0 || !r.gh.wasRemoved(1) || r.runners(r.small()) != 0 {
			t.Errorf("running %v, registration removed %v, %d records; want nothing kept", got, r.gh.wasRemoved(1), r.runners(r.small()))
		}
	})
	t.Run("GitHub cannot be asked", func(t *testing.T) {
		t.Parallel()
		r := quietRig(t, oneHost())
		r.gh.set(func(g *fakeGitHub) { g.privateFail = true })
		r.now = r.now.Add(proofAge)
		before := r.gh.privateReads
		r.assign(r.small(), 1, 0)
		r.starts()
		if got := r.hosts[0].running(); len(got) != 0 || r.gh.privateReads != before+1 {
			t.Errorf("running %v after %d reads, want none and one read: the next is a minute later", got, r.gh.privateReads-before)
		}
		r.gh.set(func(g *fakeGitHub) { g.privateFail = false })
		r.now = r.now.Add(proofRetry)
		r.p.visibility(t.Context())
		r.starts()
		if got := r.hosts[0].running(); len(got) != 1 {
			t.Errorf("running %v once a read succeeded, want the job's runner", got)
		}
	})
	t.Run("a start sent again for a repository that turned public", func(t *testing.T) {
		t.Parallel()
		r := quietRig(t, oneHost())
		r.hosts[0].set(func(f *fakeHost) { f.down = true })
		r.assign(r.small(), 1, 0)
		r.hosts[0].set(func(f *fakeHost) { f.down = false })
		r.gh.set(func(g *fakeGitHub) { g.public[app] = true })
		r.now = r.now.Add(recheckEvery)
		posts := r.hosts[0].posts
		r.pass()
		if got := r.hosts[0].running(); r.hosts[0].posts != posts || len(got) != 0 || !r.gh.wasRemoved(1) {
			t.Errorf("%d POSTs, running %v, registration removed %v; want none and the registration gone",
				r.hosts[0].posts-posts, got, r.gh.wasRemoved(1))
		}
	})
}

func TestAPublicRepositorysAssignedJobHoldsNoRoom(t *testing.T) {
	t.Parallel()
	r := quietRig(t, poolConfig([]hostSpec{{name: "default", cpus: 2, mem: 4}},
		[]profileSpec{{name: "small", hosts: []string{"default"}, cpus: 2, mem: 4}}, app, "acme/web"))
	r.gh.set(func(g *fakeGitHub) { g.public[app] = true })
	r.now = r.now.Add(proofAge)
	r.assign(r.small(), 1, 0)
	r.assign(r.book("acme/web", "small"), 1, 0)
	if got := r.hosts[0].running(); len(got) != 1 {
		t.Errorf("running %v, want the other repository's job on the one slot", got)
	}
}

func TestAnIdleRunnerGoesOnceAReadingFails(t *testing.T) {
	t.Parallel()
	r := quietRig(t, oneHost())
	r.assign(r.small(), 1, 0)
	r.pass()
	if got := r.hosts[0].running(); len(got) != 1 {
		t.Fatalf("running %v, want one idle runner", got)
	}
	r.gh.set(func(g *fakeGitHub) { g.privateFail = true })
	r.p.wantProof(r.p.scopes[app])
	r.pass()
	if got := r.hosts[0].running(); len(got) != 0 {
		t.Errorf("running %v once GitHub could not be asked, want none", got)
	}
}

// slowReads takes a while for each reading.
type slowReads struct {
	scaleSets
	slow func()
}

func (s slowReads) Private(ctx context.Context, at *github.Stand) (bool, error) {
	private, err := s.scaleSets.Private(ctx, at)
	s.slow()
	return private, err
}

func TestEachReadingIsAsOldAsItsOwnRequest(t *testing.T) {
	t.Parallel()
	r := quietRig(t, poolConfig([]hostSpec{{name: "default", cpus: 8, mem: 32}},
		[]profileSpec{{name: "small", hosts: []string{"default"}, cpus: 2, mem: 4}}, app, "acme/web"))
	r.p.sides[0].ScaleSets = slowReads{r.p.sides[0].ScaleSets, func() { r.now = r.now.Add(proofAge - time.Second) }}
	r.now = r.now.Add(recheckEvery)
	select {
	case <-r.p.kick:
	default:
	}
	r.p.visibility(t.Context())
	last := r.p.scopes[r.p.cfg.Scopes[len(r.p.cfg.Scopes)-1].Key]
	if len(r.p.cfg.Scopes) < 2 || !last.proven(r.now) {
		t.Error("the last scope of a slow pass was read just now and counts as stale")
	}
	select {
	case <-r.p.kick:
	default:
		t.Error("no start is looked for after a good reading")
	}
}

func TestHealthIgnoresWhetherAnyHostServes(t *testing.T) {
	t.Parallel()
	r := newRig(t, oneHost())
	r.reg.Opened(r.small().ss, github.Stats{})
	r.pass()
	if h := r.reg.Health(); h != (Health{Booted: true, Passing: true, Reconciling: true, Applied: true, Listening: true}) {
		t.Fatalf("health %+v after a pass, want healthy", h)
	}
	r.hosts[0].set(func(f *fakeHost) { f.down = true })
	r.pass()
	if h := r.reg.Health(); h != (Health{Booted: true, Passing: true, Reconciling: true, Applied: true, Listening: true}) {
		t.Errorf("health %+v after a pass with no host serving, want healthy", h)
	}
	if r.serving("default") {
		t.Error("the unreachable host reads as serving")
	}
}

func TestABusyRunnerPastIdleTimeoutIsNotRetired(t *testing.T) {
	t.Parallel()
	r := newRig(t, oneHost())
	b := r.small()
	r.assign(b, 1, 0)
	name := r.hosts[0].running()[0]
	r.pass()
	r.poll(b, github.Stats{Assigned: 1, Running: 1}, github.Event{Kind: github.Started, Runner: name, Name: "a", RunID: 1})
	r.now = r.now.Add(idleFor + time.Second)
	r.pass()
	if r.gh.wasRemoved(1) || len(r.hosts[0].running()) != 1 {
		t.Errorf("a runner on a job was retired as idle: removed %v, running %v", r.gh.wasRemoved(1), r.hosts[0].running())
	}
}

func TestAJobCompletedEndsAPendingRegistrationRemoval(t *testing.T) {
	t.Parallel()
	r := newRig(t, oneHost())
	b := r.small()
	r.assign(b, 1, 0)
	name := r.hosts[0].running()[0]
	r.pass()
	r.poll(b, github.Stats{Assigned: 1, Running: 1}, github.Event{Kind: github.Started, Runner: name, Name: "a", RunID: 1})
	r.gh.set(func(g *fakeGitHub) { g.busy[1] = true })
	r.hosts[0].restart(255)
	r.pass()
	r.poll(b, github.Stats{}, github.Event{Kind: github.Completed, Runner: name, Name: "a", RunID: 1, Result: "failed"})
	r.gh.set(func(g *fakeGitHub) { g.busy[1] = false })
	r.pass()
	if r.gh.wasRemoved(1) {
		t.Error("a registration GitHub deleted with its JobCompleted is removed again")
	}
}

func TestAnAdoptedRunnerReservesItsCPUs(t *testing.T) {
	t.Parallel()
	cfg := poolConfig([]hostSpec{{name: "default", cpus: 4, mem: 32}},
		[]profileSpec{{name: "small", hosts: []string{"default"}, cpus: 2, mem: 4}}, app)
	r := newRig(t, cfg)
	r.gh.set(func(g *fakeGitHub) { g.regs[50], g.busy[50] = true, true })
	r.hosts[0].set(func(f *fakeHost) {
		f.runs["manade-small-1"] = &hostapi.Runner{
			Name: "manade-small-1", Scope: app, Profile: "small", RunnerID: 50, State: hostapi.StateRunning,
			Limits: hostapi.Limits{MilliCPUs: 4000, Memory: 4 * gib},
		}
	})
	r.restart()
	r.assign(r.small(), 2, 1)
	if r.hosts[0].posts != 0 {
		t.Errorf("POSTs = %d beside a runner holding all 4 CPUs, want 0", r.hosts[0].posts)
	}
}

func TestAPartialReadFundsNothingNew(t *testing.T) {
	t.Parallel()
	r := newRig(t, oneHost())
	b := r.small()
	r.reg.Opened(b.ss, github.Stats{})
	jobs := []github.QueuedJob{job(1, "small", r.now), job(2, "small", r.now)}
	r.p.queued(r.now, []github.Queue{{Repo: app, Jobs: jobs, Complete: true}})
	if got := r.reg.Capacity(b.ss, r.now); got < 2 {
		t.Fatalf("capacity after a whole read of 2 jobs = %d, want them funded", got)
	}
	r.p.queued(r.now, []github.Queue{{Repo: app, Jobs: jobs[:1]}})
	if got := r.reg.Capacity(b.ss, r.now); got != 0 {
		t.Errorf("capacity after a partial read = %d, want 0", got)
	}
}

func TestShutdownEndsTheSessionsBeforeItsLastPass(t *testing.T) {
	t.Parallel()
	r := newRig(t, oneHost())
	r.assign(r.small(), 1, 0)
	r.pass()
	var idleAtEnd []string
	r.p.shutdown(func() { idleAtEnd = r.hosts[0].running() })
	if len(idleAtEnd) != 1 {
		t.Errorf("running %v when the sessions ended, want the idle runner still there", idleAtEnd)
	}
	if got := r.hosts[0].running(); len(got) != 0 {
		t.Errorf("running %v after the shutdown, want the idle runner removed", got)
	}
	if figure := r.reg.Capacity(r.small().ss, r.now); figure != 0 {
		t.Errorf("capacity %d after the shutdown, want 0", figure)
	}
}
