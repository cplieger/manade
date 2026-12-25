package main

import (
	"net/http"
	"slices"
	"sync/atomic"

	"github.com/cplieger/go/health/v2"
	"github.com/cplieger/go/httpserver/v3"
	"github.com/cplieger/manade/internal/pool"
)

// cpParts is what the control plane's checks read once its store has
// opened. Each signal holds its own lease.
type cpParts struct {
	store, hosts, recorder, housekeeper health.Signal
	// serving is /readyz's host listener signal and fails while the TLS
	// accept loop is held; hosts, /healthz's, passes it, since a restart
	// does not open the pool CA.
	serving health.Signal
	pool    func() pool.Health
}

// cpHealth answers the control plane's /healthz, one check per loop, and
// its /readyz, each check with its fixed reason. /healthz reads starting
// until the store opens and the first generation boots, and draining from
// beginDrain on; until the parts are set, every other check passes, so the
// starting reason stands alone.
type cpHealth struct {
	parts atomic.Pointer[cpParts]
	// failed is why the store cannot open, nil while it has not failed.
	failed   atomic.Pointer[httpserver.OutageClass]
	draining atomic.Bool
}

// ready hands the checks their parts.
func (h *cpHealth) ready(p *cpParts) { h.parts.Store(p) }

// outage holds the control plane in its store's outage, class the reason
// the file cannot open; the starting reason gives way to it.
func (h *cpHealth) outage(class httpserver.OutageClass) { h.failed.Store(&class) }

// outageReason is one stored outage class's fixed /healthz reason.
type outageReason struct {
	class  httpserver.OutageClass
	reason string
}

// outageReasons is the fixed reason of each class an open of the store
// fails with; any other class answers the unclassed reason.
var outageReasons = []outageReason{
	{httpserver.OutageDamaged, "the store cannot open: its file is damaged"},
	{httpserver.OutageFormat, "the store cannot open: its file was written by another version of manade, or is not manade's file"},
	{httpserver.OutageNewer, "the store cannot open: its file was written by a newer version of manade"},
	{httpserver.OutageUnreadable, "the store cannot open: its file cannot be read"},
	{httpserver.OutageUnwritable, "the store cannot open: its file cannot be written; free space on its disk"},
	{httpserver.OutageUpgradeBlocked, "the store cannot open: its file needs an upgrade step or a fix that this version of manade cannot apply"},
}

// beginDrain makes /healthz and /readyz answer 503 for good; call it when
// the shutdown begins, before the host listeners stop.
func (h *cpHealth) beginDrain() { h.draining.Store(true) }

// handler answers /healthz.
func (h *cpHealth) handler() http.Handler { return health.CheckHandler(h.checks()...) }

// readyz answers /readyz: ready once the store has opened and the hosts
// listener accepts, with the TLS host listener's accept loop too where it
// is on, not ready in the store's outage or from beginDrain on.
// It reads no pool loop, GitHub client or host link, so neither GitHub nor
// a runner host being unreachable takes the control plane out of service.
func (h *cpHealth) readyz() http.Handler {
	return health.CheckHandler(
		health.Check{Signal: health.SignalFunc(func() bool {
			return h.failed.Load() != nil || h.parts.Load() != nil
		}), Reason: "the control plane is starting: its store has not opened"},
		health.Check{Signal: health.SignalFunc(func() bool { return !h.draining.Load() }), Reason: "the control plane is shutting down"},
		health.Check{Signal: health.SignalFunc(func() bool { return h.failed.Load() == nil }), Reason: "the store cannot open"},
		health.Check{Signal: health.SignalFunc(func() bool {
			p := h.parts.Load()
			return p == nil || p.serving.Healthy()
		}), Reason: "the hosts listener or the TLS host listener is not accepting connections"},
	)
}

func (h *cpHealth) checks() []health.Check {
	// set passes until the parts are set; booted, until the pool has
	// booted too, since a pass loop or a reconcile lease means nothing
	// before the boot pass.
	set := func(read func(p *cpParts) bool) health.Signal {
		return health.SignalFunc(func() bool {
			p := h.parts.Load()
			return p == nil || read(p)
		})
	}
	booted := func(read func(ph pool.Health) bool) health.Signal {
		return set(func(p *cpParts) bool {
			ph := p.pool()
			return !ph.Booted || read(ph)
		})
	}
	outage := make([]health.Check, 0, len(outageReasons)+1)
	for _, o := range outageReasons {
		outage = append(outage, health.Check{Signal: health.SignalFunc(func() bool {
			c := h.failed.Load()
			return c == nil || *c != o.class
		}), Reason: o.reason})
	}
	// Fails closed: a class bolttable adds, or none, would otherwise pass
	// every check while the control plane serves nothing.
	outage = append(outage, health.Check{Signal: health.SignalFunc(func() bool {
		c := h.failed.Load()
		return c == nil || slices.ContainsFunc(outageReasons, func(o outageReason) bool { return o.class == *c })
	}), Reason: "the store cannot open"})
	return append([]health.Check{
		{Signal: health.SignalFunc(func() bool {
			if h.failed.Load() != nil {
				return true
			}
			p := h.parts.Load()
			return p != nil && p.pool().Booted
		}), Reason: "the control plane is starting: its store has not opened or its first pool generation has not booted"},
		{Signal: health.SignalFunc(func() bool { return !h.draining.Load() }), Reason: "the control plane is shutting down"},
		{Signal: set(func(p *cpParts) bool { return p.store.Healthy() }), Reason: "the store's writes have kept failing for 2 minutes"},
		{Signal: set(func(p *cpParts) bool { return p.hosts.Healthy() }), Reason: "the hosts listener has stopped accepting connections"},
		{Signal: booted(func(ph pool.Health) bool { return ph.Passing }), Reason: "the pool's pass loop has stalled"},
		{Signal: booted(func(ph pool.Health) bool { return ph.Reconciling }), Reason: "a host's reconcile loop has stalled"},
		{Signal: set(func(p *cpParts) bool { return p.pool().Applied }), Reason: "a settings change has been applying for more than 10 minutes"},
		{Signal: set(func(p *cpParts) bool { return p.recorder.Healthy() }), Reason: "the history has not written its queued messages for 2 minutes"},
		{Signal: set(func(p *cpParts) bool { return p.housekeeper.Healthy() }), Reason: "the housekeeper has not finished a run for 2 hours"},
	}, outage...)
}
