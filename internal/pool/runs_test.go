package pool

import (
	"bytes"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/cplieger/manade/internal/github"
)

// Each job message reaches the run history with the host holding its
// runner, and none for a message no record's runner is named in.
func TestRunsTakeEachJobMessageWithItsRunnersHost(t *testing.T) {
	t.Parallel()
	r := newRig(t, oneHost())
	b := r.small()
	r.assign(b, 1, 0)
	name := r.hosts[0].running()[0]
	r.pass()
	r.poll(b, github.Stats{Assigned: 1}, github.Event{Kind: github.Assigned, ID: "7", Name: "a", RunID: 1})
	r.poll(b, github.Stats{Assigned: 1, Running: 1}, github.Event{Kind: github.Started, ID: "7", Runner: name, Name: "a", RunID: 1})
	r.poll(b, github.Stats{}, github.Event{Kind: github.Completed, ID: "8", Runner: "elsewhere", Name: "b", RunID: 2, Result: "failed"})
	got := r.runs.jobs
	if len(got) != 3 {
		t.Fatalf("jobs = %+v, want the 3 messages", got)
	}
	for i, want := range []string{"", "default", ""} {
		if got[i].host != want || got[i].ss != b.ss {
			t.Errorf("message %d went with host %q of %v, want %q of %v", i, got[i].host, got[i].ss, want, b.ss)
		}
	}
	if got[1].e.ID != "7" || got[1].e.Runner != name {
		t.Errorf("started = %+v, want request 7 on %s", got[1].e, name)
	}
}

// An end that somebody has to look into hands its run the log tail and the _diag tar
// its removal answered, and a clean one does so where the settings keep them of every job.
// An idle runner's retirement hands nothing, since it held no job. Each says its image.
func TestARunnersExitReachesTheRunHistory(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name     string
		reason   ExitReason
		log      string
		diag     string
		code     int
		evidence bool
		ofAll    bool
	}{
		{name: "failed", code: 1, reason: ExitFailed, evidence: true},
		{name: "completed", code: 0, reason: ExitCompleted},
		{name: "completedWithEveryOneKept", code: 0, reason: ExitCompleted, evidence: true, ofAll: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			cfg := oneHost()
			cfg.History.EvidenceOfAll = tc.ofAll
			r := newRig(t, cfg)
			b := r.small()
			r.assign(b, 1, 0)
			name := r.hosts[0].running()[0]
			r.pass()
			r.poll(b, github.Stats{Assigned: 1, Running: 1}, github.Event{Kind: github.Started, ID: "7", Runner: name, Name: "a", RunID: 1})
			r.hosts[0].exit(name, tc.code)
			r.pass()
			got := r.runs.exitOf(name)
			if len(got) != 1 {
				t.Fatalf("exits of %s = %+v, want one", name, got)
			}
			x := got[0]
			if x.Reason != tc.reason || x.Host != "default" || x.Code == nil || *x.Code != tc.code || !x.At.Equal(r.now) {
				t.Errorf("exit = %+v, want %s with code %d on default now", x, tc.reason, tc.code)
			}
			wantLog, wantDiag := "", ""
			if tc.evidence {
				wantLog, wantDiag = "the last 200 lines of "+name, "diag of "+name
			}
			if string(x.Log) != wantLog || string(x.Diag) != wantDiag {
				t.Errorf("evidence = %q and %q, want %q and %q", x.Log, x.Diag, wantLog, wantDiag)
			}
			if !slices.Equal(x.Blocked, exitBlocked) {
				t.Errorf("blocked = %q, want the host's %q", x.Blocked, exitBlocked)
			}
			if x.Usage == nil || *x.Usage != exitUsage {
				t.Errorf("usage = %+v, want the host's report %+v", x.Usage, exitUsage)
			}
			if x.Image != "sha256:of-small" {
				t.Errorf("the image is %q, want the host's", x.Image)
			}
			for _, line := range []string{"pool.runner.started", "pool.runner.ended"} {
				if said := r.logged(line); !strings.Contains(said, "runner="+name) || !strings.Contains(said, "image=sha256:of-small") {
					t.Errorf("%s is %q, want it once with the runner and its image", line, said)
				}
			}
			if said := strings.Contains(r.logged("pool.runner.ended"), `tail="the last 200 lines of `+name); said != (tc.reason == ExitFailed) {
				t.Errorf("the log has the runner's last words: %t, want them of the failed one alone", said)
			}
		})
	}
	t.Run("idle", func(t *testing.T) {
		t.Parallel()
		r := newRig(t, oneHost())
		r.assign(r.small(), 1, 0)
		r.pass()
		old := r.hosts[0].running()[0]
		cfg := cloneConfig(r.cfg)
		cfg.Profiles[0].MilliCPUs = 1000
		r.apply(cfg)
		r.pass()
		if slices.Contains(r.hosts[0].running(), old) {
			t.Fatal("the idle runner was not retired")
		}
		if got := r.runs.exitOf(old); len(got) != 0 {
			t.Errorf("exits of the retired idle runner = %+v, want none", got)
		}
	})
}

// The run history gets each host's first runner list of a process once,
// and again after a restart, which is when it closes the runs the new
// process holds no record of.
func TestRunsTakeEachHostsFirstListOncePerProcess(t *testing.T) {
	t.Parallel()
	r := newRig(t, oneHost())
	r.assign(r.small(), 1, 0)
	name := r.hosts[0].running()[0]
	r.pass()
	r.pass()
	r.restart()
	r.pass()
	r.pass()
	got := r.runs.listed["default"]
	if len(got) != 2 || len(got[0]) != 0 || !slices.Equal(got[1], []string{name}) {
		t.Errorf("lists = %q, want the boot's empty one and the restart's naming %s", got, name)
	}
}

// A runner that exited while no process held its record hands its end to
// the run history when the next one finds it, with its evidence.
func TestAnExitNoRecordHeldReachesTheRunHistory(t *testing.T) {
	t.Parallel()
	r := newRig(t, oneHost())
	b := r.small()
	r.assign(b, 1, 0)
	name := r.hosts[0].running()[0]
	r.pass()
	r.poll(b, github.Stats{Assigned: 1, Running: 1}, github.Event{Kind: github.Started, ID: "7", Runner: name, Name: "a", RunID: 1})
	r.hosts[0].exit(name, 137)
	r.restart()
	r.pass()
	got := r.runs.exitOf(name)
	if len(got) != 1 || got[0].Reason != ExitFailed || got[0].Code == nil || *got[0].Code != 137 || string(got[0].Diag) != "diag of "+name ||
		got[0].Usage == nil || *got[0].Usage != exitUsage {
		t.Errorf("exits of %s = %+v, want one failed with code 137, its _diag tar and its usage", name, got)
	}
	if said := r.logged("pool.runner.ended"); !strings.Contains(said, "runner="+name) || !strings.Contains(said, "exit_code=137") || !strings.Contains(said, "image=sha256:of-small") || !strings.Contains(said, "tail=\"the last 200 lines of "+name) {
		t.Errorf("the log says %q, want its end as that of any other", said)
	}
}

// logged is the line of the log that has the event, "" for none.
func (r *rig) logged(event string) string {
	if r.log.discard {
		r.t.Fatal("this rig keeps no log")
	}
	for line := range strings.Lines(r.log.String()) {
		if strings.Contains(line, "msg="+event+" ") {
			return line
		}
	}
	return ""
}

// A job that ran too long leaves its log and archive too, and how long it may run counts
// from its container's start, over a restart of the control plane.
func TestARunnerThatRanTooLongLeavesWhatItWrote(t *testing.T) {
	t.Parallel()
	for name, restarts := range map[string]bool{"in one run": false, "over a restart": true} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			r := newRig(t, oneHost())
			b := r.small()
			r.assign(b, 1, 0)
			runner := r.hosts[0].running()[0]
			r.pass()
			r.poll(b, github.Stats{Assigned: 1, Running: 1}, github.Event{Kind: github.Started, ID: "7", Runner: runner, Name: "a", RunID: 1})
			most := r.cfg.Profiles[0].MaxLifetime.Duration()
			r.now = r.now.Add(most - time.Minute)
			r.hosts[0].ran(runner, most-time.Minute)
			if restarts {
				r.gh.set(func(g *fakeGitHub) { g.busy[1] = true })
				r.restart()
			}
			r.pass()
			if !slices.Contains(r.hosts[0].running(), runner) {
				t.Fatal("it was ended before its time was over")
			}
			r.now = r.now.Add(2 * time.Minute)
			r.hosts[0].ran(runner, most+time.Minute)
			r.pass()
			x := r.runs.exitOf(runner)
			if len(x) != 1 || x[0].Reason != exitLifetime || string(x[0].Log) != "the last 200 lines of "+runner || string(x[0].Diag) != "diag of "+runner {
				t.Errorf("it ended as %+v, want lifetime with its log and its archive", x)
			}
			if said := r.logged("pool.runner.outlived"); !strings.Contains(said, "runner="+runner) || !strings.Contains(said, "tail=") {
				t.Errorf("the log says %q, want the runner and its last words", said)
			}
		})
	}
}

// A machine whose clock jumps ahead says of a job that has just begun that it ran for hours,
// and one whose clock jumps back that a job of hours has just begun.
func TestAClockThatJumpsMovesNoEnd(t *testing.T) {
	t.Parallel()
	r := newRig(t, oneHost())
	b := r.small()
	r.assign(b, 1, 0)
	runner := r.hosts[0].running()[0]
	r.pass()
	r.poll(b, github.Stats{Assigned: 1, Running: 1}, github.Event{Kind: github.Started, ID: "7", Runner: runner, Name: "a", RunID: 1})
	most := r.cfg.Profiles[0].MaxLifetime.Duration()
	r.now = r.now.Add(time.Minute)
	r.hosts[0].ran(runner, 2*most)
	r.pass()
	if !slices.Contains(r.hosts[0].running(), runner) {
		t.Fatal("the job was ended a minute after it began")
	}
	r.now = r.now.Add(most)
	r.hosts[0].ran(runner, time.Minute)
	r.pass()
	if x := r.runs.exitOf(runner); len(x) != 1 || x[0].Reason != exitLifetime {
		t.Errorf("a minute past the longest time it ended as %+v, want lifetime", x)
	}
}

// The log has the last lines alone, without what a terminal would obey.
func TestLastWords(t *testing.T) {
	t.Parallel()
	var all []byte
	for i := range 60 {
		all = append(all, "line "+strconv.Itoa(i)+"\x1b[31m\n"...)
	}
	got := lastWords(all)
	if n := strings.Count(got, "line "); n != 50 || strings.Contains(got, "line 9\n") || strings.ContainsRune(got, 0x1b) || !strings.HasPrefix(got, "line 10") {
		t.Errorf("%d lines from %.20q, want the last 50 without the escapes", n, got)
	}
	if got := lastWords(bytes.Repeat([]byte("x"), 1<<20)); len(got) > wordBytes {
		t.Errorf("%d bytes, want at most %d", len(got), wordBytes)
	}
	if got := lastWords(nil); got != "" {
		t.Errorf("of nothing %q", got)
	}
}
