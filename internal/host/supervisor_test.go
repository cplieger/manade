package host

import (
	"context"
	"errors"
	"log/slog"
	"net"
	"os"
	"path/filepath"
	"sync/atomic"
	"syscall"
	"testing"
	"testing/synctest"
	"time"

	"github.com/cplieger/go/core/filesafe"
	"github.com/cplieger/go/core/filesafe/filesafetest"
	"github.com/cplieger/go/health/v2"
	"github.com/cplieger/manade/internal/config"
	"github.com/cplieger/manade/internal/docker"
	"github.com/cplieger/manade/internal/hostapi"
	"github.com/cplieger/manade/internal/hostlink"
)

func TestHealthFollowsTheGuardsCheck(t *testing.T) {
	marker := filepath.Join(t.TempDir(), "manade-host.healthy")
	st := health.NewStatus(health.WithMarker(marker), health.WithLogger(slog.New(slog.DiscardHandler)))
	var pingErr error
	s := &supervisor{opts: &Options{Health: st}, ping: func(context.Context) error { return pingErr }}
	exists := func() bool { _, err := os.Stat(marker); return err == nil }
	t.Run("unhealthy before the host serves its section", func(t *testing.T) {
		s.onChecked()
		if st.Healthy() || exists() {
			t.Error("healthy before the host serves its section")
		}
	})
	s.serving.Store(true)
	t.Run("healthy once a check passes with the host serving and the daemon answering", func(t *testing.T) {
		s.onChecked()
		if !st.Healthy() || !exists() {
			t.Error("unhealthy after a passing check")
		}
	})
	t.Run("unhealthy while the daemon does not answer", func(t *testing.T) {
		pingErr = errors.New("dockerd gone")
		s.onChecked()
		if st.Healthy() || exists() {
			t.Error("healthy with the daemon gone")
		}
	})
	t.Run("each passing check refreshes a marker the lease would call stale", func(t *testing.T) {
		pingErr = nil
		s.onChecked()
		old := time.Now().Add(-2 * HealthLease.Duration())
		if err := os.Chtimes(marker, old, old); err != nil {
			t.Fatal(err)
		}
		s.onChecked()
		st, err := os.Stat(marker)
		if err != nil || time.Since(st.ModTime()) > HealthLease.Duration() {
			t.Errorf("marker %v, %v: a check left it stale", st, err)
		}
	})
	t.Run("the lease is three checks and one slow check", func(t *testing.T) {
		if got := HealthLease.Duration(); got != 3*checkInterval+30*time.Second {
			t.Errorf("lease = %s", got)
		}
	})
}

func TestLatencies(t *testing.T) {
	l := newLatencies()
	l.observe("create", 40*time.Millisecond, false)
	l.observe("create", 3*time.Second, false)
	l.observe("start", 45*time.Second, false)
	l.observe("inspect", time.Second, true)
	got := l.snapshot()
	if len(got) != 2 || got[0].Call != "create" || got[1].Call != "start" {
		t.Fatalf("snapshot = %+v, want create and start only", got)
	}
	t.Run("cumulative buckets", func(t *testing.T) {
		c := got[0]
		// 0.05 holds the 40 ms call; 5 and up hold both.
		if c.Count != 2 || c.Buckets[0] != 1 || c.Buckets[5] != 1 || c.Buckets[6] != 2 || c.Buckets[len(c.Buckets)-1] != 2 {
			t.Errorf("create = %+v", c)
		}
		if s := got[1]; s.Count != 1 || s.Buckets[8] != 0 || s.Buckets[9] != 1 || s.Sum != 45 {
			t.Errorf("start = %+v", s)
		}
	})
	t.Run("each call has its errors, from none on", func(t *testing.T) {
		all := l.errors()
		for _, e := range all {
			if want := map[string]hostapi.Count{"inspect": 1}[e.Call]; e.Count != want {
				t.Errorf("%s failed %d times, want %d", e.Call, e.Count, want)
			}
		}
		if len(all) != len(docker.Ops) {
			t.Errorf("%d calls, want all %d", len(all), len(docker.Ops))
		}
	})
	t.Run("a snapshot is a copy", func(t *testing.T) {
		got[0].Buckets[0] = 99
		if l.snapshot()[0].Buckets[0] != 1 {
			t.Error("the snapshot shares the histogram")
		}
	})
	if len(hostapi.LatencyBuckets) != len(got[0].Buckets) {
		t.Error("a bucket per bound")
	}
}

// The host dials the control plane's socket and serves its API over the
// connection from before its first section until its run ends.
func TestRunServesItsAPIOverTheChannel(t *testing.T) {
	sock := filepath.Join(t.TempDir(), "hosts.sock")
	ln, err := hostlink.ListenSocket(sock)
	if err != nil {
		t.Fatal(err)
	}
	srvCtx, stopSrv := context.WithCancel(t.Context())
	srv := hostlink.NewServer(&hostlink.ServerOptions{Log: slog.New(slog.DiscardHandler)})
	served := make(chan error, 1)
	go func() { served <- srv.Serve(srvCtx, ln) }()
	t.Cleanup(func() {
		stopSrv()
		<-served
	})
	s := waitingAs(t, &config.Self{Name: "lan"})
	s.opts.Version = "v-test"
	ctx, cancel := context.WithCancel(t.Context())
	ran := make(chan error, 1)
	go func() { ran <- s.runLinked(ctx, hostlink.One(sock, dialSocket(sock, os.Geteuid()))) }()
	var l *hostlink.Link
	for deadline := time.Now().Add(10 * time.Second); l == nil; {
		if time.Now().After(deadline) {
			t.Fatal("the host did not connect")
		}
		l, _ = srv.Link("lan")
		time.Sleep(10 * time.Millisecond)
	}
	if want := (hostlink.Hello{Name: "lan", Build: "v-test", Instance: s.instance}); l.Hello != want {
		t.Errorf("hello = %+v, want %+v", l.Hello, want)
	}
	st, err := l.API.Status(t.Context())
	if err != nil || st.Version != "v-test" || st.Section.State != hostapi.SectionWaiting || st.InstanceID != s.instance {
		t.Errorf("status = %+v, %v; want the waiting host's", st, err)
	}
	if _, err := l.API.Runners(t.Context()); !errors.Is(err, hostapi.ErrWaitingForSection) {
		t.Errorf("runners = %v, want ErrWaitingForSection", err)
	}
	cancel()
	if err := <-ran; err != nil {
		t.Errorf("runLinked = %v, want nil after ctx ended", err)
	}
	select {
	case <-l.Done():
	case <-time.After(10 * time.Second):
		t.Error("the host's connection stayed open after its run ended")
	}
}

// A run saves its state again while the last save failed: a refusal
// carried from the last start leaves the file once saves succeed.
func TestARunSavesItsStateAgain(t *testing.T) {
	s := waitingAs(t, &config.Self{Name: "lan"})
	refused := &hostapi.SectionRefusal{Hash: "a1", Errors: []hostapi.SectionProblem{{Path: "network.dns", Message: "no answer"}}}
	if err := writeState(t.Context(), s.sectionPath, &hostState{Refused: refused}); err != nil {
		t.Fatal(err)
	}
	var failing atomic.Bool
	failing.Store(true)
	inner, retry := writeFile, saveRetry
	writeFile = func(ctx context.Context, path string, b []byte, opts ...filesafe.WriteOption) (filesafe.Result, error) {
		if failing.Load() {
			return filesafe.Result{}, filesafetest.WriteError(filesafe.PhaseRename, syscall.EROFS)
		}
		return inner(ctx, path, b, opts...)
	}
	saveRetry = 10 * time.Millisecond
	t.Cleanup(func() { writeFile, saveRetry = inner, retry })
	ctx, cancel := context.WithCancel(t.Context())
	ran := make(chan error, 1)
	go func() {
		ran <- s.runLinked(ctx, hostlink.One("cp", func(context.Context) (net.Conn, error) { return nil, errors.New("no control plane") }))
	}()
	waitFor(t, "a failed save", func() bool { return s.sectionStatus().SaveFailures > 0 })
	failing.Store(false)
	waitFor(t, "the refusal out of the file", func() bool {
		st, _, err := readState(t.Context(), s.sectionPath)
		return err == nil && st.Refused == nil
	})
	select {
	case err := <-ran:
		t.Fatalf("runLinked = %v once its state was saved, want it waiting", err)
	case <-time.After(200 * time.Millisecond):
	}
	cancel()
	if err := <-ran; err != nil {
		t.Errorf("runLinked = %v", err)
	}
}

// A run waiting with a boot refusal's restart owed, its state unsaved,
// ends with ErrRestart once a retry puts that state at its path, durable
// or not, as bootRefused restarts on either.
func TestARunTakesTheRestartItsStateOwed(t *testing.T) {
	for _, durable := range []bool{true, false} {
		t.Run(map[bool]string{true: "a durable save", false: "a save whose directory sync fails"}[durable], func(t *testing.T) {
			s := waitingAs(t, &config.Self{Name: "lan"})
			refused := &hostapi.SectionRefusal{Hash: "a1", Errors: []hostapi.SectionProblem{{Path: "network.dns", Message: "no answer"}}}
			s.state, s.unsaved, s.restartOwed = hostState{Refused: refused}, true, true
			inner, retry := writeFile, saveRetry
			writeFile = func(ctx context.Context, path string, b []byte, opts ...filesafe.WriteOption) (filesafe.Result, error) {
				res, err := inner(ctx, path, b, opts...)
				res.Durable = res.Durable && durable
				return res, err
			}
			saveRetry = 10 * time.Millisecond
			t.Cleanup(func() { writeFile, saveRetry = inner, retry })
			ran := make(chan error, 1)
			go func() {
				ran <- s.runLinked(t.Context(), hostlink.One("cp", func(context.Context) (net.Conn, error) { return nil, errors.New("no control plane") }))
			}()
			select {
			case err := <-ran:
				if !errors.Is(err, ErrRestart) || !closed(s.restarting) {
					t.Errorf("runLinked = %v, announced %v; want ErrRestart announced", err, closed(s.restarting))
				}
			case <-time.After(10 * time.Second):
				t.Fatal("the run still waits after its state was saved")
			}
			if st, _, err := readState(t.Context(), s.sectionPath); err != nil || st.Refused == nil {
				t.Errorf("saved %+v, %v; want the refusal", st, err)
			}
		})
	}
}

// A first section that reaches a waiting host after its run was cancelled
// to restart is never booted: the boot and the run answer the restart.
func TestASectionDeliveredAfterTheRestartBootsNothing(t *testing.T) {
	s := waitingOn(t, lanSelf(), newUpFixture(t).platform())
	next, err := check(s.self, sectionOf(1, lanHost, smallJSON))
	if err != nil {
		t.Fatal(err)
	}
	rctx, cancel := context.WithCancelCause(t.Context())
	defer cancel(nil)
	s.cancelRun = cancel
	cancel(ErrRestart)
	for range 20 {
		s.arrived <- next
		if n, err := s.boot(rctx); n != nil || err != nil {
			t.Fatalf("boot = %v, %v; want nil, nil", n, err)
		}
		select {
		case <-s.arrived:
		default:
		}
	}
	s.arrived <- next
	if err := s.run(t.Context(), rctx, cancel); !errors.Is(err, ErrRestart) {
		t.Errorf("run = %v, want ErrRestart", err)
	}
}

func TestHelloNamesTheRunningSection(t *testing.T) {
	s := waitingAs(t, &config.Self{Name: "lan"})
	if h := s.hello(); h.Section != "" {
		t.Errorf("hello before a section = %+v, want no revision", h)
	}
	if err := writeSection(t.Context(), s.sectionPath, sectionOf(7, lanHost, smallJSON)); err != nil {
		t.Fatal(err)
	}
	s.bootSaved(t.Context())
	if h := s.hello(); h.Section != "7" || h.Name != "lan" || h.Instance != s.instance {
		t.Errorf("hello after booting on the saved section = %+v, want revision 7 of host lan", h)
	}
}

// streamWaiter is an AwaitStreams that returns once released.
type streamWaiter struct {
	release chan struct{}
	called  bool
}

func (w *streamWaiter) AwaitStreams(context.Context) {
	w.called = true
	<-w.release
}

// A host that announced its restart stops its uplink only once its open
// events streams have returned; any other run's end stops it at once.
func TestTheUplinkStopsAfterTheRestartsStreams(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		restarting := make(chan struct{})
		close(restarting)
		w := &streamWaiter{release: make(chan struct{})}
		stopped := make(chan struct{})
		go stopAfterStreams(t.Context(), restarting, w, func() { close(stopped) })
		synctest.Wait()
		select {
		case <-stopped:
			t.Fatal("the uplink stopped while a stream was open")
		default:
		}
		close(w.release)
		synctest.Wait()
		select {
		case <-stopped:
		default:
			t.Error("the uplink did not stop once the streams returned")
		}
	})
	w := &streamWaiter{release: make(chan struct{})}
	stopped := false
	stopAfterStreams(t.Context(), make(chan struct{}), w, func() { stopped = true })
	if w.called || !stopped {
		t.Errorf("with no restart, AwaitStreams called %v and stopped %v; want the stop alone", w.called, stopped)
	}
}
