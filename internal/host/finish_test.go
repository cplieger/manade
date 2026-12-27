package host

import (
	"context"
	"errors"
	"testing"
	"testing/synctest"
	"time"

	"github.com/cplieger/manade/internal/docker"
	"github.com/cplieger/manade/internal/hostapi"
)

// finisher is a host that is up over a daemon of its own, and is told to
// finish by finish.
type finisher struct {
	*supervisor
	d    *fakeRunnerDaemon
	run  context.Context
	told chan struct{}
}

func newFinisher(t *testing.T, runners ...string) *finisher {
	t.Helper()
	s, _, run := upSupervisor(t, sectionOf(1, lanHost, smallJSON))
	f := &finisher{supervisor: s, d: newFakeRunnerDaemon(), run: run, told: make(chan struct{})}
	s.opts.Finish = f.told
	serving(t, s, f.d, &fakeImages{})
	for _, name := range runners {
		if _, err := s.runners.accept(t.Context(), request(name, "small")); err != nil {
			t.Fatal(err)
		}
	}
	synctest.Wait()
	return f
}

func (f *finisher) finish(t *testing.T) {
	t.Helper()
	go f.supervisor.finish(f.run, f.cancelRun)
	synctest.Wait()
	if f.run.Err() != nil {
		t.Fatal("the run ended before the host was told to stop")
	}
	close(f.told)
	synctest.Wait()
}

func (f *finisher) runs(t *testing.T, while time.Duration, why string) {
	t.Helper()
	time.Sleep(while)
	synctest.Wait()
	if f.run.Err() != nil {
		t.Fatalf("the host stopped %s", why)
	}
}

func (f *finisher) refuses(t *testing.T) {
	t.Helper()
	_, err := f.runners.accept(t.Context(), request("late", "small"))
	if nr, ok := errors.AsType[*hostapi.NotReadyError](err); !ok || nr.Reason != hostapi.ReasonStopping {
		t.Errorf("a start while the host finishes = %v, want it refused as stopping", err)
	}
}

func TestAHostToldToStopLetsItsJobsFinish(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		f := newFinisher(t, "r1", "r2")
		f.finish(t)
		f.refuses(t)
		f.d.exit("r1", 0, false)
		f.runs(t, time.Hour, "with a job running")
		f.d.exit("r2", 0, false)
		f.runs(t, finishGrace-time.Second, "before the last job's end could be read")
		time.Sleep(time.Second)
		awaitEnd(t, f.run)
		if err := ended(t.Context(), f.run); err != nil {
			t.Errorf("the run ended with %v, want none", err)
		}
	})
}

func TestAHostToldToStopWaitsThreeHoursAtMost(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		f := newFinisher(t, "r1")
		f.finish(t)
		f.runs(t, 3*time.Hour-time.Second, "before three hours")
		time.Sleep(time.Second)
		awaitEnd(t, f.run)
	})
}

func TestAnIdleHostToldToStopStopsAtOnce(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		f := newFinisher(t)
		at := time.Now()
		f.finish(t)
		awaitEnd(t, f.run)
		if waited := time.Since(at); waited != 0 {
			t.Errorf("an idle host waited %s", waited)
		}
	})
}

// A restart that waited for the same job is left to the next start: this one
// ends as the stop it was told.
func TestAHostToldToStopDoesNotRestartForASection(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		f := newFinisher(t, "r1")
		changing(t, f.supervisor, f.run)
		f.pend(t)
		f.finish(t)
		f.d.exit("r1", 0, false)
		time.Sleep(finishGrace)
		awaitEnd(t, f.run)
		if err := ended(t.Context(), f.run); err != nil {
			t.Errorf("the run ended with %v, want none", err)
		}
	})
}

// pend delivers a section that only a restart applies.
func (f *finisher) pend(t *testing.T) {
	t.Helper()
	put(t, f.supervisor, sectionOf(2, `{"egress": {"internet": true}, "dns": ["9.9.9.9"]}`, smallJSON))
	synctest.Wait()
	if f.sectionStatus().State != hostapi.SectionRestartPending || f.run.Err() != nil {
		t.Fatalf("the section is %+v, want it waiting for the job", f.sectionStatus())
	}
}

// A firewall that cannot be restored ends the wait at once.
func TestAHostToldToStopEndsWithItsFirewall(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		f := newFinisher(t, "r1")
		f.finish(t)
		broken := errors.New("the rules do not load")
		f.cancelRun(broken)
		awaitEnd(t, f.run)
		if err := ended(t.Context(), f.run); !errors.Is(err, broken) {
			t.Errorf("the run ended with %v, want the firewall's failure", err)
		}
	})
}

// A change of the network settings that waits for the same jobs ends its own
// hold, and none of that has the host take a job again.
func TestAHostToldToStopTakesNoJobAfterAPendingChange(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		f := newFinisher(t, "r1")
		f.runners.holdEgress(hostapi.ReasonEgressChangePending, "a change")
		f.finish(t)
		f.runners.releaseEgress()
		f.refuses(t)
	})
}

func TestAHostToldToStopBeforeItIsUpStopsAtOnce(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		f := newFinisher(t, "r1")
		f.phase.Store(phaseBooting)
		f.finish(t)
		awaitEnd(t, f.run)
	})
}

// A stop cuts what a start is doing, and that is no failure of the host; one
// that has come up tells its failures.
func TestAStopWhileStartingIsNoFailure(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		f := newFinisher(t)
		f.phase.Store(phaseBooting)
		cut := errors.New("reading the host daemon's info: context canceled")
		if err := f.cutShort(t.Context(), f.run, cut); !errors.Is(err, cut) {
			t.Errorf("a failed start = %v, want its failure", err)
		}
		f.finish(t)
		if err := f.cutShort(t.Context(), f.run, cut); err != nil {
			t.Errorf("a start cut by a stop = %v, want none", err)
		}
		f.phase.Store(phaseUp)
		if err := f.cutShort(t.Context(), f.run, cut); !errors.Is(err, cut) {
			t.Errorf("a failure of a host that was up = %v, want it told", err)
		}
	})
}

// A container created and never started ends no wait and holds none up: what
// would have started it is over.
func TestACreatedContainerWithNoWorkIsNotBusy(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		f := newFinisher(t)
		f.runners.mu.Lock()
		f.runners.ctrs["r1"] = &hostapi.Container{Name: "r1", State: docker.StateCreated}
		busy := f.runners.busy("r1")
		f.runners.mu.Unlock()
		if busy {
			t.Error("a created container with no work in flight counts as busy")
		}
	})
}
