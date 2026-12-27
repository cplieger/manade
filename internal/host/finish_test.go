package host

import (
	"context"
	"errors"
	"testing"
	"testing/synctest"
	"time"

	"github.com/cplieger/manade/internal/hostapi"
)

// finishing has s told to finish under run and waits until it has begun.
func finishing(t *testing.T, s *supervisor, run context.Context) {
	t.Helper()
	told := make(chan struct{})
	s.opts.Finish = told
	go s.finish(run, s.cancelRun)
	synctest.Wait()
	if run.Err() != nil {
		t.Fatal("the run ended before the host was told to stop")
	}
	close(told)
	synctest.Wait()
}

func TestAHostToldToStopLetsItsJobsFinish(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		s, _, run := upSupervisor(t, sectionOf(1, lanHost, smallJSON))
		running(s, "r1")
		running(s, "r2")
		finishing(t, s, run)
		if _, err := s.runners.accept(t.Context(), request("r3", "small")); !stopping(err) {
			t.Errorf("a start while the host finishes = %v, want it refused as stopping", err)
		}
		exit(s, "r1")
		time.Sleep(time.Hour)
		synctest.Wait()
		if run.Err() != nil {
			t.Fatal("the host stopped with a job running")
		}
		exit(s, "r2")
		awaitEnd(t, run)
		if err := ended(t.Context(), run); err != nil {
			t.Errorf("the run ended with %v, want none", err)
		}
	})
}

func stopping(err error) bool {
	nr, ok := errors.AsType[*hostapi.NotReadyError](err)
	return ok && nr.Reason == hostapi.ReasonStopping
}

func TestAHostToldToStopWaitsThreeHoursAtMost(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		s, _, run := upSupervisor(t, sectionOf(1, lanHost, smallJSON))
		running(s, "r1")
		finishing(t, s, run)
		time.Sleep(3*time.Hour - time.Second)
		synctest.Wait()
		if run.Err() != nil {
			t.Error("the host stopped before three hours")
		}
		time.Sleep(time.Second)
		awaitEnd(t, run)
	})
}

// A change of the network settings that waits for the same jobs ends its own
// hold, and none of that has the host take a job again.
func TestAHostToldToStopTakesNoJobAfterAPendingChange(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		s, _, run := upSupervisor(t, sectionOf(1, lanHost, smallJSON))
		running(s, "r1")
		s.runners.holdEgress(hostapi.ReasonEgressChangePending, "a change")
		finishing(t, s, run)
		s.runners.releaseEgress()
		if _, err := s.runners.accept(t.Context(), request("r3", "small")); !stopping(err) {
			t.Errorf("a start after the change = %v, want it refused as stopping", err)
		}
	})
}

func TestAHostToldToStopBeforeItIsUpStopsAtOnce(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		s, _, run := upSupervisor(t, sectionOf(1, lanHost, smallJSON))
		s.phase.Store(phaseBooting)
		running(s, "r1")
		finishing(t, s, run)
		awaitEnd(t, run)
	})
}
