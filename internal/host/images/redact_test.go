package images

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/netip"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"testing/synctest"
	"time"

	"github.com/cplieger/manade/internal/config"
	"github.com/cplieger/manade/internal/docker"
	"github.com/cplieger/manade/internal/hostapi"
)

// canary is in every reference, registry, address, path, label and daemon
// text these cases give the manager.
const canary = "canary"

// canaryRef is an image on a registry the canary names.
const canaryRef = "registry.canary.lan:5000/canary/runner:1"

// logBuffer is a log the manager writes while the test reads it.
type logBuffer struct {
	b  bytes.Buffer
	mu sync.Mutex
}

func (l *logBuffer) Write(p []byte) (int, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.b.Write(p)
}

func (l *logBuffer) String() string {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.b.String()
}

// A profile's status and the manager's log name the failure's class, never
// the image's reference, its registry, a resolved address, an allow entry,
// a credentials path, an image's label or the daemon's own text.
func TestNoImageFailureNamesWhatItWasGiven(t *testing.T) {
	canaryHost := func() *config.Host {
		h := offlineHost()
		h.Name = "canaryhost"
		h.Egress.Allow[0].To = config.Destination{Prefix: netip.MustParsePrefix("10.99.0.0/16")}
		return h
	}
	cases := map[string]struct {
		host    func() *config.Host
		arrange func(t *testing.T, hs *harness)
	}{
		"a refused pull": {host: internetHost, arrange: func(_ *testing.T, hs *harness) {
			hs.d.pullErr[canaryRef] = errors.New("docker pull: pull access denied for registry.canary.lan/canary")
		}},
		"a failed digest ask": {host: internetHost, arrange: func(t *testing.T, hs *harness) {
			r := shipped("sha256:c1", "", digest(8))
			r.img.RepoDigests = []string{"registry.canary.lan:5000/canary/runner@" + digest(8)}
			hs.d.serve(canaryRef, r)
			_ = hs.d.PullImage(t.Context(), canaryRef, "")
			hs.d.digestErr[canaryRef] = errors.New("Get https://registry.canary.lan/v2/: canary unreachable")
		}},
		"labels the agent cannot use": {host: internetHost, arrange: func(_ *testing.T, hs *harness) {
			r := shipped("sha256:c2", "", digest(9))
			r.img.Config.Labels[docker.LabelAgentJobProcess] = "/canary/Runner.Worker"
			hs.d.serve(canaryRef, r)
		}},
		"a diagnostics label the agent cannot use": {host: internetHost, arrange: func(_ *testing.T, hs *harness) {
			r := shipped("sha256:c3", "", digest(10))
			r.img.Config.Labels[docker.LabelAgentDiagnostics] = "canary/_diag"
			hs.d.serve(canaryRef, r)
		}},
		"a registry outside the allow entries": {host: canaryHost, arrange: func(_ *testing.T, hs *harness) {
			hs.cfg.Lookup = func(context.Context, string) ([]netip.Addr, error) {
				return []netip.Addr{netip.MustParseAddr("192.168.99.99")}, nil
			}
		}},
		"a failed lookup": {host: canaryHost, arrange: func(_ *testing.T, hs *harness) {
			hs.cfg.Lookup = func(context.Context, string) ([]netip.Addr, error) {
				return nil, errors.New("lookup registry.canary.lan on 10.99.0.1:53: no such host")
			}
		}},
		"credentials the host cannot read": {host: internetHost, arrange: func(t *testing.T, hs *harness) {
			path := filepath.Join(t.TempDir(), canary, "auth.json")
			if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(path, []byte(`{"auths": {"registry.canary.lan:5000": {"auth": "canary"}}}`), 0o600); err != nil {
				t.Fatal(err)
			}
			hs.cfg.RegistryAuth = config.RegistryAuth{File: path}
		}},
		"credentials that are no client config": {host: internetHost, arrange: func(t *testing.T, hs *harness) {
			path := filepath.Join(t.TempDir(), canary+".json")
			if err := os.WriteFile(path, []byte("canary"), 0o600); err != nil {
				t.Fatal(err)
			}
			hs.cfg.RegistryAuth = config.RegistryAuth{File: path}
		}},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				hs := newHarness(t, tc.host(), &config.Profile{Name: "custom", Image: canaryRef})
				var logs logBuffer
				hs.cfg.Log = slog.New(slog.NewTextHandler(&logs, &slog.HandlerOptions{Level: slog.LevelDebug}))
				tc.arrange(t, hs)
				hs.start()
				defer hs.stop()
				time.Sleep(time.Minute)
				synctest.Wait()
				s := hs.status(t, "custom")
				if s.Failure == "" && s.Detail == "" {
					t.Fatalf("status = %+v, want a failure", s)
				}
				if s.Reason == hostapi.ReasonRefused && !strings.Contains(s.Detail, "192.168.99.99") {
					t.Errorf("detail %q, want the address outside the allow entries", s.Detail)
				}
				for field, text := range map[string]string{"failure": s.Failure, "detail": s.Detail, "log": logs.String()} {
					for _, leak := range []string{canary, "10.99.0.0/16"} {
						if strings.Contains(text, leak) {
							t.Errorf("the %s names %q: %s", field, leak, text)
						}
					}
				}
			})
		})
	}
}

// A profile whose image the daemon lost names neither the image nor its
// reference while it is pulled again.
func TestAMissingImageNamesNoReference(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		hs := newHarness(t, internetHost(), &config.Profile{Name: "custom", Image: canaryRef})
		var logs logBuffer
		hs.cfg.Log = slog.New(slog.NewTextHandler(&logs, &slog.HandlerOptions{Level: slog.LevelDebug}))
		r := shipped("sha256:c4", "", digest(11))
		r.img.RepoDigests = []string{"registry.canary.lan:5000/canary/runner@" + digest(11)}
		hs.d.serve(canaryRef, r)
		hs.start()
		defer hs.stop()
		hs.d.mu.Lock()
		hs.d.pullErr[canaryRef] = errors.New("canary down")
		hs.d.holdPull = make(chan struct{})
		hs.d.mu.Unlock()
		hs.d.forget("sha256:c4")
		hs.m.Missing("custom", "sha256:c4")
		synctest.Wait()
		s := hs.status(t, "custom")
		for field, text := range map[string]string{"failure": s.Failure, "detail": s.Detail, "log": logs.String()} {
			if strings.Contains(text, canary) {
				t.Errorf("the %s names the reference: %s", field, text)
			}
		}
		close(hs.d.holdPull)
		synctest.Wait()
	})
}

// Each pull failure the daemon reports reads as its own class.
func TestFailureOfNamesEachPullClass(t *testing.T) {
	seen := map[string]bool{}
	for _, cause := range []error{docker.ErrNoSpace, docker.ErrRegistryDenied, docker.ErrRateLimited, docker.ErrNoSuchImageAtRegistry, docker.ErrRegistryTimeout} {
		got := failureOf(fmt.Errorf("%w: %w", errPull, fmt.Errorf("docker pull: %w", cause)))
		if got == errPull.Error() || seen[got] {
			t.Errorf("failureOf(%v) = %q, want a class of its own", cause, got)
		}
		seen[got] = true
	}
}
