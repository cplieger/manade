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
	d   *fakeRunnerDaemon
	run context.Context
}

func newFinisher(t *testing.T, runners ...string) *finisher {
	t.Helper()
	s, _, run := upSupervisor(t, sectionOf(1, lanHost, smallJSON))
	f := &finisher{supervisor: s, d: newFakeRunnerDaemon(), run: run}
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
	told := make(chan struct{})
	f.opts.Finish = told
	go f.supervisor.finish(f.run, f.cancelRun)
	synctest.Wait()
	if f.run.Err() != nil {
		t.Fatal("the run ended before the host was told to stop")
	}
	close(told)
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

// A start can have ended before any list has shown its container.
func TestAHostToldToStopFindsAJobNoListHasShown(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		f := newFinisher(t, "r1")
		f.runners.mu.Lock()
		delete(f.runners.ctrs, "r1")
		f.runners.mu.Unlock()
		f.finish(t)
		f.runs(t, time.Hour, "with a job running that no list had shown")
		f.d.exit("r1", 0, false)
		time.Sleep(finishGrace)
		awaitEnd(t, f.run)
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
