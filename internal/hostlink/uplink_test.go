package hostlink

import (
	"context"
	"errors"
	"net"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

// waitState polls u until ok holds of its state, failing after 5 seconds.
func waitState(t *testing.T, u *Uplink, what string, ok func(UplinkState) bool) UplinkState {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		if st := u.State(); ok(st) {
			return st
		}
		time.Sleep(5 * time.Millisecond)
	}
	t.Fatalf("the uplink never %s: %+v", what, u.State())
	return UplinkState{}
}

// A redial tries its targets in order: a failed first target leaves its
// failure in the state while the second connects, and the next redial tries
// the first again.
func TestARedialTriesItsTargetsInOrder(t *testing.T) {
	r := newRig(t, nil)
	var firstUp atomic.Bool
	first := func(ctx context.Context) (net.Conn, error) {
		if !firstUp.Load() {
			return nil, errors.New("connection refused")
		}
		return r.dial(ctx)
	}
	var mu sync.Mutex
	var upgraded []string
	u := NewUplink(&UplinkOptions{
		Targets: func() []Target {
			return []Target{{Addr: "newest:7464", Dial: first}, {Addr: "last:7464", Dial: r.dial}}
		},
		Upgraded: func(tg Target) {
			mu.Lock()
			upgraded = append(upgraded, tg.Addr)
			mu.Unlock()
		},
		Hello:   func() Hello { return Hello{Name: "nas", Build: "v1.0.0-dev.1", Instance: "i1"} },
		Handler: newBackendHandler(),
	})
	u.wait = backoff{min: 10 * time.Millisecond, max: 40 * time.Millisecond, reset: time.Minute}
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() { u.Run(ctx); close(done) }()
	t.Cleanup(func() { cancel(); <-done })

	st := waitState(t, u, "connected over the last good target", func(s UplinkState) bool { return s.Over == "last:7464" })
	if f, ok := st.Failures["newest:7464"]; !ok || f.Err == nil || f.At.IsZero() {
		t.Errorf("failures = %+v, want the newest target's", st.Failures)
	}
	if _, ok := st.Failures["last:7464"]; ok {
		t.Errorf("failures = %+v hold the target connected over", st.Failures)
	}

	firstUp.Store(true)
	u.Reconnect()
	st = waitState(t, u, "came back over the newest target", func(s UplinkState) bool { return s.Over == "newest:7464" })
	if len(st.Failures) != 0 {
		t.Errorf("failures = %+v once the newest upgraded, want none", st.Failures)
	}
	mu.Lock()
	defer mu.Unlock()
	if len(upgraded) != 2 || upgraded[0] != "last:7464" || upgraded[1] != "newest:7464" {
		t.Errorf("upgraded over %q, want the last good target, then the newest", upgraded)
	}
}

func TestARedialWithNoTargetFails(t *testing.T) {
	u := NewUplink(&UplinkOptions{Targets: func() []Target { return nil }, Hello: func() Hello { return Hello{} }, Handler: newBackendHandler()})
	if _, err := u.connect(t.Context()); !errors.Is(err, errNoTarget) {
		t.Errorf("connect = %v, want errNoTarget", err)
	}
}

// A Reconnect made while a connection is being set up, before the uplink
// holds it, still closes it and dials again.
func TestAReconnectDuringTheUpgradeIsKept(t *testing.T) {
	r := newRig(t, nil)
	var u *Uplink
	var upgrades atomic.Int32
	u = NewUplink(&UplinkOptions{
		Targets: func() []Target { return []Target{{Addr: "cp:7464", Dial: r.dial}} },
		Upgraded: func(Target) {
			if upgrades.Add(1) == 1 {
				u.Reconnect()
			}
		},
		Hello:   func() Hello { return Hello{Name: "nas", Build: "v1.0.0-dev.1", Instance: "i1"} },
		Handler: newBackendHandler(),
	})
	u.wait = backoff{min: 10 * time.Millisecond, max: 40 * time.Millisecond, reset: time.Minute}
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() { u.Run(ctx); close(done) }()
	t.Cleanup(func() { cancel(); <-done })
	deadline := time.Now().Add(5 * time.Second)
	for upgrades.Load() < 2 && time.Now().Before(deadline) {
		time.Sleep(5 * time.Millisecond)
	}
	if n := upgrades.Load(); n < 2 {
		t.Errorf("upgraded %d times, want a second upgrade after the Reconnect", n)
	}
}
