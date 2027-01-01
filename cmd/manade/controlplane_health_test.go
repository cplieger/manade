package main

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"

	"github.com/cplieger/go/health/v2"
	"github.com/cplieger/go/sqlitestore"
	"github.com/cplieger/manade/internal/pool"
	"github.com/cplieger/manade/internal/status"
)

// The checks' fixed reasons.
const (
	reasonStarting    = "the control plane is starting: its store has not opened or its first pool generation has not booted"
	reasonDraining    = "the control plane is shutting down"
	reasonHosts       = "the hosts listener has stopped accepting connections"
	reasonPool        = "the pool's pass loop has stalled"
	reasonReconcile   = "a host's reconcile loop has stalled"
	reasonApplier     = "a settings change has been applying for more than 10 minutes"
	reasonRecorder    = "the history has not written its queued messages for 2 minutes"
	reasonHousekeeper = "the housekeeper has not finished a run for 2 hours"
	reasonAccounts    = "the loop that reads the accounts at GitHub has made no step for an hour"
	reasonLooks       = "manade does not know how it is: no look at its own state has ended in the last 2 minutes"
)

// The readiness checks' fixed reasons.
const (
	readyStarting = "the control plane is starting: its store has not opened"
	readyOutage   = "the store cannot open"
	readyHosts    = "the hosts listener or the TLS host listener is not accepting connections"
)

// healthz answers h's /healthz status and reasons.
func healthz(t *testing.T, h *cpHealth) (int, []string) {
	t.Helper()
	return answer(t, h.handler(), "/healthz")
}

// readyz answers h's /readyz status and reasons.
func readyz(t *testing.T, h *cpHealth) (int, []string) {
	t.Helper()
	return answer(t, h.readyz(), "/readyz")
}

// answer reads one check handler's status and reasons.
func answer(t *testing.T, handler http.Handler, path string) (int, []string) {
	t.Helper()
	w := httptest.NewRecorder()
	handler.ServeHTTP(w, httptest.NewRequest(http.MethodGet, path, http.NoBody))
	var body struct{ Reasons []string }
	if err := json.NewDecoder(w.Body).Decode(&body); err != nil {
		t.Fatal(err)
	}
	return w.Code, body.Reasons
}

// healthyParts is every part healthy over a booted pool.
func healthyParts() *cpParts {
	ok := health.SignalFunc(func() bool { return true })
	return &cpParts{
		hosts: ok, serving: ok, api: ok, recorder: ok, housekeeper: ok, accounts: ok, looks: ok,
		pool: func() pool.Health {
			return pool.Health{Booted: true, Passing: true, Reconciling: true, Applied: true, Listening: true}
		},
	}
}

func TestControlPlaneHealth(t *testing.T) {
	failing := health.SignalFunc(func() bool { return false })
	for _, tc := range []struct {
		set  func(p *cpParts)
		name string
		want string
	}{
		{name: "accounts", want: reasonAccounts, set: func(p *cpParts) { p.accounts = failing }},
		{name: "looks", want: reasonLooks, set: func(p *cpParts) { p.looks = failing }},
		{name: "hostListener", want: reasonHosts, set: func(p *cpParts) { p.hosts = failing }},
		{name: "pool", want: reasonPool, set: func(p *cpParts) {
			p.pool = func() pool.Health {
				return pool.Health{Booted: true, Reconciling: true, Applied: true, Listening: true}
			}
		}},
		{name: "reconcile", want: reasonReconcile, set: func(p *cpParts) {
			p.pool = func() pool.Health { return pool.Health{Booted: true, Passing: true, Applied: true, Listening: true} }
		}},
		{name: "applier", want: reasonApplier, set: func(p *cpParts) {
			p.pool = func() pool.Health {
				return pool.Health{Booted: true, Passing: true, Reconciling: true, Listening: true}
			}
		}},
		{name: "session", want: "a loop that waits for GitHub's messages has hung", set: func(p *cpParts) {
			p.pool = func() pool.Health { return pool.Health{Booted: true, Passing: true, Reconciling: true, Applied: true} }
		}},
		{name: "recorder", want: reasonRecorder, set: func(p *cpParts) { p.recorder = failing }},
		{name: "housekeeper", want: reasonHousekeeper, set: func(p *cpParts) { p.housekeeper = failing }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			p := healthyParts()
			tc.set(p)
			var h cpHealth
			h.ready(p)
			if code, reasons := healthz(t, &h); code != http.StatusServiceUnavailable || !slices.Equal(reasons, []string{tc.want}) {
				t.Errorf("/healthz = %d %q, want 503 with only %q", code, reasons, tc.want)
			}
		})
	}
	t.Run("healthy", func(t *testing.T) {
		var h cpHealth
		h.ready(healthyParts())
		if code, reasons := healthz(t, &h); code != http.StatusOK || len(reasons) != 0 {
			t.Errorf("/healthz = %d %q, want 200", code, reasons)
		}
	})
}

// Starting stands alone: before the store opens every part is unknown, and
// before the boot pass the pool's loops have no lease to keep.
func TestControlPlaneHealthWhileStarting(t *testing.T) {
	var h cpHealth
	if code, reasons := healthz(t, &h); code != http.StatusServiceUnavailable || !slices.Equal(reasons, []string{reasonStarting}) {
		t.Errorf("/healthz before the store opened = %d %q, want 503 starting", code, reasons)
	}
	p := healthyParts()
	p.pool = func() pool.Health { return pool.Health{Applied: true, Listening: true} }
	h.ready(p)
	if code, reasons := healthz(t, &h); code != http.StatusServiceUnavailable || !slices.Equal(reasons, []string{reasonStarting}) {
		t.Errorf("/healthz before the boot pass = %d %q, want 503 starting", code, reasons)
	}
	said := status.NewLog(slog.New(slog.DiscardHandler))
	h.said = said.Checks()
	said.Record([]health.Condition{{Code: sqlitestore.CondFailing, ID: "manade", Unhealthy: true}})
	if _, reasons := healthz(t, &h); len(reasons) != 2 || reasons[0] != reasonStarting || !strings.HasPrefix(reasons[1], sqlitestore.CondFailing+": ") {
		t.Errorf("reasons with the store failing at boot = %q, want starting and the store's", reasons)
	}
}

// A store that cannot open answers its class's reason alone, in place of
// starting, and with draining once the shutdown begins.
func TestControlPlaneHealthInTheStoresOutage(t *testing.T) {
	for _, tc := range []struct {
		name string
		err  error
		want string
	}{
		{"damaged", sqlitestore.ErrDamaged, "the store cannot open: its file is damaged, so a backup has to take its place"},
		{"newer", sqlitestore.ErrNewer, "the store cannot open: its file was written by a newer version of manade"},
		{"on a share", sqlitestore.ErrNetworkFolder, "the store cannot open: its folder is on a network share, so it has to move to a local disk"},
		{"missing", sqlitestore.ErrMissing, "the store cannot open: one of its files is missing"},
		{"copied", sqlitestore.ErrCopied, "the store cannot open: its file was copied while manade ran, so a backup has to take its place"},
		{"without its log", sqlitestore.ErrLogMissing, "the store cannot open: manade.db-wal, which holds its newest saves, is missing or empty"},
		{"no room", sqlitestore.ErrNoRoom, "the store cannot open: the disk has too little room for its update"},
		{"any other", errors.New("test: a disk that fails"), "the store cannot open: the log says why"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var h cpHealth
			h.outage(fmt.Errorf("manade.db: %w", tc.err))
			if code, reasons := healthz(t, &h); code != http.StatusServiceUnavailable || !slices.Equal(reasons, []string{tc.want}) {
				t.Errorf("/healthz = %d %q, want 503 with only %q", code, reasons, tc.want)
			}
			h.beginDrain()
			if _, reasons := healthz(t, &h); !slices.Equal(reasons, []string{reasonDraining, tc.want}) {
				t.Errorf("reasons through the drain = %q, want draining and %q", reasons, tc.want)
			}
		})
	}
}

func TestControlPlaneHealthDrains(t *testing.T) {
	var h cpHealth
	h.ready(healthyParts())
	h.beginDrain()
	if code, reasons := healthz(t, &h); code != http.StatusServiceUnavailable || !slices.Equal(reasons, []string{reasonDraining}) {
		t.Errorf("/healthz after beginDrain = %d %q, want 503 draining", code, reasons)
	}
}

// /readyz waits on the store's open and the host listeners alone: the
// pool's boot and loops track GitHub and the runner hosts, and the store's,
// the history's and the housekeeper's loops are /healthz's, so none of them
// leaves it unready.
func TestControlPlaneReadiness(t *testing.T) {
	failing := health.SignalFunc(func() bool { return false })
	var h cpHealth
	if code, reasons := readyz(t, &h); code != http.StatusServiceUnavailable || !slices.Equal(reasons, []string{readyStarting}) {
		t.Errorf("/readyz before the store opened = %d %q, want 503 starting", code, reasons)
	}
	for _, tc := range []struct {
		set  func(p *cpParts)
		name string
	}{
		{name: "healthy", set: func(*cpParts) {}},
		{name: "unbooted", set: func(p *cpParts) { p.pool = func() pool.Health { return pool.Health{} } }},
		{name: "stalledPool", set: func(p *cpParts) {
			p.pool = func() pool.Health { return pool.Health{Booted: true} }
		}},
		{name: "failingLoops", set: func(p *cpParts) { p.recorder, p.housekeeper = failing, failing }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			p := healthyParts()
			tc.set(p)
			var h cpHealth
			h.ready(p)
			if code, reasons := readyz(t, &h); code != http.StatusOK || len(reasons) != 0 {
				t.Errorf("/readyz = %d %q, want 200", code, reasons)
			}
		})
	}
	// A TLS host listener held on a pool CA that did not open still passes
	// /healthz's hosts signal, and must fail readiness.
	t.Run("hostsNotServing", func(t *testing.T) {
		p := healthyParts()
		p.serving = failing
		var h cpHealth
		h.ready(p)
		if code, reasons := readyz(t, &h); code != http.StatusServiceUnavailable || !slices.Equal(reasons, []string{readyHosts}) {
			t.Errorf("/readyz = %d %q, want 503 with only %q", code, reasons, readyHosts)
		}
	})
	// The API is closed until somebody repairs something, so /healthz passes: a new
	// start would not help.
	t.Run("apiClosed", func(t *testing.T) {
		p := healthyParts()
		p.api = failing
		var h cpHealth
		h.ready(p)
		if code, reasons := readyz(t, &h); code != http.StatusServiceUnavailable || len(reasons) != 1 || !strings.HasPrefix(reasons[0], "the API is closed") {
			t.Errorf("/readyz = %d %q, want 503 with the API alone", code, reasons)
		}
		if code, reasons := healthz(t, &h); code != http.StatusOK {
			t.Errorf("/healthz = %d %q, want 200", code, reasons)
		}
	})
	t.Run("outage", func(t *testing.T) {
		var h cpHealth
		h.outage(sqlitestore.ErrDamaged)
		if code, reasons := readyz(t, &h); code != http.StatusServiceUnavailable || !slices.Equal(reasons, []string{readyOutage}) {
			t.Errorf("/readyz = %d %q, want 503 with only %q", code, reasons, readyOutage)
		}
		h.beginDrain()
		if _, reasons := readyz(t, &h); !slices.Equal(reasons, []string{reasonDraining, readyOutage}) {
			t.Errorf("reasons through the drain = %q, want draining and %q", reasons, readyOutage)
		}
	})
	t.Run("drain", func(t *testing.T) {
		var h cpHealth
		h.ready(healthyParts())
		h.beginDrain()
		if code, reasons := readyz(t, &h); code != http.StatusServiceUnavailable || !slices.Equal(reasons, []string{reasonDraining}) {
			t.Errorf("/readyz after beginDrain = %d %q, want 503 draining", code, reasons)
		}
	})
}

// The container's healthcheck asks the running control plane, and says no where none runs.
func TestTheHealthcheckOfAControlPlane(t *testing.T) {
	t.Setenv("DATA_DIR", t.TempDir())
	useSocket(t)
	out, stop := startControlPlane(t)
	awaitHealthy(t, out)
	m := opsRe.FindStringSubmatch(out.String())
	if m == nil {
		t.Fatalf("the running line names no ops port; log:\n%s", out)
	}
	t.Setenv("OPS_LISTEN_ADDR", m[1])
	var said bytes.Buffer
	if code := runControlPlane([]string{"health"}, &said); code != 0 || said.Len() != 0 {
		t.Errorf("beside a running one: %d, %s; want 0 and nothing said", code, &said)
	}
	stop()
	if code := runControlPlane([]string{"health"}, &said); code != 1 || !strings.Contains(said.String(), "OPS_LISTEN_ADDR") {
		t.Errorf("with none: %d, %s; want 1 and the setting named", code, &said)
	}
}
