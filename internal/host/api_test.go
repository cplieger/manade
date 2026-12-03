package host

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/cplieger/manade/internal/docker"
	"github.com/cplieger/manade/internal/host/probe"
	"github.com/cplieger/manade/internal/hostapi"
	"github.com/cplieger/manade/internal/jobspec"
)

// listHeldDaemon is a host daemon whose container list waits for release,
// which holds a probe run in flight; it creates nothing.
type listHeldDaemon struct {
	listing, release chan struct{}
}

func (d *listHeldDaemon) ListContainers(context.Context) ([]docker.Summary, error) {
	close(d.listing)
	<-d.release
	return nil, errors.New("listing refused")
}

func (*listHeldDaemon) Create(context.Context, string, *docker.CreateRequest) docker.Result {
	return docker.Result{Outcome: docker.Failed, Err: errors.New("create refused")}
}

func (*listHeldDaemon) Start(context.Context, string) docker.Result {
	return docker.Result{Outcome: docker.Failed, Err: errors.New("start refused")}
}

func (*listHeldDaemon) InspectContainer(context.Context, string) (docker.Container, bool, error) {
	return docker.Container{}, false, nil
}

func (*listHeldDaemon) RemoveOwned(context.Context, string) error { return nil }

// Status reports a probe run in flight with its deadline, one run of the
// plan after its start, and none once the run has ended.
func TestStatusReportsARunningProbe(t *testing.T) {
	s, _, _ := upSupervisor(t, sectionOf(1, lanHost, smallJSON))
	d := &listHeldDaemon{listing: make(chan struct{}), release: make(chan struct{})}
	s.prober = probe.NewRunner(&probe.Config{
		Daemon: d, Image: s.images, Sets: &probeSets{rules: s.net.rules, guard: s.net.rulesGuard},
		Spec: func() *jobspec.Host { return s.served.Load().Spec }, Host: s.probeHost, Policy: s.policyHash,
		Log: s.log, Network: jobNetwork, Started: time.Now(),
	})
	before := time.Now()
	ran := make(chan error, 1)
	go func() {
		_, err := apiOf(s).Probe(t.Context(), s.prober.Deadline())
		ran <- err
	}()
	<-d.listing
	st := statusOf(t, s)
	run := st.ProbeDeadline.Duration() / 2
	if got := st.ProbeRunningUntil; got.Before(before.Add(run)) || got.After(time.Now().Add(run)) {
		t.Errorf("during the run, probe_running_until = %v, want one run (%s) after its start", got, run)
	}
	close(d.release)
	if err := <-ran; err != nil {
		t.Fatal(err)
	}
	if got := statusOf(t, s).ProbeRunningUntil; !got.IsZero() {
		t.Errorf("after the run, probe_running_until = %v, want zero", got)
	}
}

// ctxHeldDaemon's container list waits for its ctx, which holds a probe
// run in flight until the run is cancelled.
type ctxHeldDaemon struct{ listHeldDaemon }

func (d *ctxHeldDaemon) ListContainers(ctx context.Context) ([]docker.Summary, error) {
	close(d.listing)
	<-ctx.Done()
	return nil, ctx.Err()
}

// heldProbe starts a probe run on s that holds until it is cancelled and
// answers the channel its request's error arrives on.
func heldProbe(t *testing.T, s *supervisor) <-chan error {
	t.Helper()
	d := &ctxHeldDaemon{listHeldDaemon{listing: make(chan struct{})}}
	s.prober = probe.NewRunner(&probe.Config{
		Daemon: d, Image: s.images, Sets: &probeSets{rules: s.net.rules, guard: s.net.rulesGuard},
		Spec: func() *jobspec.Host { return s.served.Load().Spec }, Host: s.probeHost, Policy: s.policyHash,
		Log: s.log, Network: jobNetwork, Started: time.Now(),
	})
	ran := make(chan error, 1)
	go func() {
		_, err := apiOf(s).Probe(t.Context(), s.prober.Deadline())
		ran <- err
	}()
	<-d.listing
	return ran
}

func cancelledBy(t *testing.T, ran <-chan error, what string) {
	t.Helper()
	select {
	case err := <-ran:
		if !errors.Is(err, hostapi.ErrProbeCancelled) {
			t.Errorf("after %s, the probe answered %v, want ErrProbeCancelled", what, err)
		}
	case <-time.After(5 * time.Second):
		t.Errorf("the probe run outlived %s", what)
	}
}

// A change of the running policy hash cancels the probe run of the old
// one, and a change outside it keeps the run (§6.4).
func TestAPolicyChangeCancelsTheProbeRun(t *testing.T) {
	t.Run("aProfileChangeKeepsItAndAnAllowChangeCancelsIt", func(t *testing.T) {
		s, _, _ := upSupervisor(t, sectionOf(1, lanHost, smallJSON))
		ran := heldProbe(t, s)
		deliver(t, s, sectionOf(2, lanHost, smallJSON, largeJSON))
		select {
		case err := <-ran:
			t.Fatalf("a profile change ended the probe run: %v", err)
		case <-time.After(50 * time.Millisecond):
		}
		deliver(t, s, sectionOf(3, allowHost, smallJSON, largeJSON))
		cancelledBy(t, ran, "an allow change")
	})
	t.Run("aNewDialTargetCancelsIt", func(t *testing.T) {
		s, _, _ := upSupervisor(t, sectionOf(1, lanHost, smallJSON))
		id, _ := testIdentity(t, "lan", time.Now().AddDate(1, 0, 0))
		id.Newest, id.LastGood = "10.0.0.2:7464", "10.0.0.2:7464"
		s.link = linkOf(t, s.self, id)
		s.dialNet.Store(s.net)
		ran := heldProbe(t, s)
		s.dialsChanged()
		cancelledBy(t, ran, "a new dial target")
	})
}
