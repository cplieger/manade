package main

import (
	"context"
	"net"
	"net/http"
	"time"

	"github.com/cplieger/go/health/v2"
	"github.com/cplieger/go/httpserver/v3"
	"github.com/cplieger/manade/internal/r5/obs"
	"github.com/cplieger/manade/internal/r5/pool"
)

// markerPath is a var so tests write the marker under their own directory.
var markerPath = health.MarkerPath("manade")

// markerEvery is how often keepMarker writes the pool's verdict, a test
// seam, and markerLease the probe's deadline for it: three missed writes
// read as a wedged health loop.
var markerEvery = 10 * time.Second

var markerLease = health.Lease{Interval: markerEvery, Cycles: 3}

// keepMarker writes s's verdict to st, and so to its marker, until ctx
// ends, then drains st, so the probe reads unhealthy through the shutdown.
func keepMarker(ctx context.Context, st *health.Status, s health.Signal) {
	t := time.NewTicker(markerEvery)
	defer t.Stop()
	for {
		st.Set(s.Healthy())
		select {
		case <-ctx.Done():
			st.BeginDrain()
			return
		case <-t.C:
		}
	}
}

// healthChecks is /healthz's verdict, the one the marker holds: one fixed
// reason per field of pool.Health, and one while running reports false.
func healthChecks(read func() pool.Health, running func() bool) []health.Check {
	return []health.Check{
		{Signal: health.SignalFunc(running), Reason: "the pool is shutting down"},
		{Signal: health.SignalFunc(func() bool { return read().Started }), Reason: "the pool is starting: its boot or a scale set's first session has not finished"},
		{Signal: health.SignalFunc(func() bool { return read().Listening }), Reason: "a scale set's listener has not polled GitHub within its lease"},
		{Signal: health.SignalFunc(func() bool { return read().Reconciling }), Reason: "the reconciler has not finished a good pass within its lease"},
	}
}

// serveHTTP serves /metrics and /healthz on ln until ctx ends.
func serveHTTP(ctx context.Context, ln net.Listener, m *obs.Metrics, checks []health.Check) error {
	mux := http.NewServeMux()
	mux.Handle("GET /metrics", m.Handler())
	mux.Handle("GET /healthz", health.CheckHandler(checks...))
	srv := httpserver.New(mux)
	// Neither route streams, so a whole request and its answer are bounded.
	srv.ReadTimeout = 10 * time.Second
	srv.WriteTimeout = 30 * time.Second
	return httpserver.Run(ctx, srv, ln)
}
