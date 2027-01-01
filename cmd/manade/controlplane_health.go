package main

import (
	"errors"
	"net/http"
	"sync/atomic"

	"github.com/cplieger/go/health/v2"
	"github.com/cplieger/go/sqlitestore"
	"github.com/cplieger/manade/internal/pool"
)

// cpParts is what the control plane's checks read once its store has
// opened. Each signal holds its own lease.
type cpParts struct {
	store, hosts, recorder, housekeeper, accounts health.Signal
	// serving is /readyz's host listener signal and fails while the TLS
	// accept loop is held; hosts, /healthz's, passes it, since a restart
	// does not open the pool CA.
	serving health.Signal
	// api is /readyz's alone: a restart repairs none of what closes the API.
	api  health.Signal
	pool func() pool.Health
}

// cpHealth answers the control plane's /healthz, one check per loop, and
// its /readyz, each check with its fixed reason. /healthz reads starting
// until the store opens and the first generation boots, and draining from
// beginDrain on; until the parts are set, every other check passes, so the
// starting reason stands alone.
type cpHealth struct {
	parts atomic.Pointer[cpParts]
	// failed is why the store cannot open, one of outageReasons, nil while
	// it has not failed.
	failed   atomic.Pointer[string]
	draining atomic.Bool
	// key is the code of why nothing sealed opens, "" while the key file is the right one.
	key atomic.Pointer[string]
}

// keyAway holds what code says is wrong with the key file, "" for nothing.
func (h *cpHealth) keyAway(code string) { h.key.Store(&code) }

// keyIs passes unless the key file has the condition code.
func (h *cpHealth) keyIs(code string) health.Signal {
	return health.SignalFunc(func() bool { k := h.key.Load(); return k == nil || *k != code })
}

// ready hands the checks their parts.
func (h *cpHealth) ready(p *cpParts) { h.parts.Store(p) }

// booted reports that the first look at the hosts has ended, or that it never will, since
// the store cannot open.
func (h *cpHealth) booted() (yes, never bool) {
	p := h.parts.Load()
	return p != nil && p.pool().Booted, h.failed.Load() != nil
}

// outage holds the control plane in its store's outage, err why the store
// cannot open; the starting reason gives way to it.
func (h *cpHealth) outage(err error) {
	reason := outageReasons[len(outageReasons)-1].reason
	for _, o := range outageReasons {
		if o.err != nil && errors.Is(err, o.err) {
			reason = o.reason
			break
		}
	}
	h.failed.Store(&reason)
}

// outageReasons is the fixed /healthz reason of each error an open of the
// store fails with; the last stands for any other.
var outageReasons = []struct {
	err    error
	reason string
}{
	{sqlitestore.ErrDamaged, "the store cannot open: its file is damaged, so a backup has to take its place"},
	{sqlitestore.ErrNewer, "the store cannot open: its file was written by a newer version of manade"},
	{sqlitestore.ErrNetworkFolder, "the store cannot open: its folder is on a network share, so it has to move to a local disk"},
	{sqlitestore.ErrMissing, "the store cannot open: one of its files is missing"},
	{sqlitestore.ErrLost, "the store is gone, and a backup or the key is still there, so somebody has to say how it goes on"},
	{sqlitestore.ErrCopied, "the store cannot open: its file was copied while manade ran, so a backup has to take its place"},
	{sqlitestore.ErrLogMissing, "the store cannot open: manade.db-wal, which holds its newest saves, is missing or empty"},
	{sqlitestore.ErrNoRoom, "the store cannot open: the disk has too little room for its update"},
	{nil, "the store cannot open: the log says why"},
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
		health.Check{Signal: health.SignalFunc(func() bool {
			p := h.parts.Load()
			return p == nil || p.api.Healthy()
		}), Reason: "the API is closed: its certificates or the file of its accounts do not open, and the log says why"},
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
	outage := make([]health.Check, 0, len(outageReasons))
	for _, o := range outageReasons {
		outage = append(outage, health.Check{Signal: health.SignalFunc(func() bool {
			why := h.failed.Load()
			return why == nil || *why != o.reason
		}), Reason: o.reason})
	}
	return append([]health.Check{
		{Signal: health.SignalFunc(func() bool {
			if h.failed.Load() != nil {
				return true
			}
			p := h.parts.Load()
			return p != nil && p.pool().Booted
		}), Reason: "the control plane is starting: its store has not opened or its first pool generation has not booted"},
		{Signal: health.SignalFunc(func() bool { return !h.draining.Load() }), Reason: "the control plane is shutting down"},
		{Signal: h.keyIs(health.KeyFileMissing().Name), Reason: "the key file is missing, so nothing opens that is stored sealed"},
		{Signal: h.keyIs(health.KeyFileForeign().Name), Reason: "the key file is that of another installation, so nothing opens that is stored sealed"},
		{Signal: h.keyIs(health.KeyFileOlder().Name), Reason: "the key file is one from before the key was changed, so nothing opens that is stored sealed"},
		{Signal: h.keyIs(health.KeyFileUnusable().Name), Reason: "the key file is there and manade cannot read a key out of it, so nothing opens that is stored sealed"},
		{Signal: set(func(p *cpParts) bool { return p.store.Healthy() }), Reason: "nothing can be saved: the disk has refused every save for 2 minutes, or the store is no longer in its place"},
		{Signal: set(func(p *cpParts) bool { return p.hosts.Healthy() }), Reason: "the hosts listener has stopped accepting connections"},
		{Signal: booted(func(ph pool.Health) bool { return ph.Passing }), Reason: "the pool's pass loop has stalled"},
		{Signal: booted(func(ph pool.Health) bool { return ph.Reconciling }), Reason: "a host's reconcile loop has stalled"},
		{Signal: set(func(p *cpParts) bool { return p.pool().Listening }), Reason: "a loop that waits for GitHub's messages has hung"},
		{Signal: set(func(p *cpParts) bool { return p.pool().Applied }), Reason: "a settings change has been applying for more than 10 minutes"},
		{Signal: set(func(p *cpParts) bool { return p.recorder.Healthy() }), Reason: "the history has not written its queued messages for 2 minutes"},
		{Signal: set(func(p *cpParts) bool { return p.housekeeper.Healthy() }), Reason: "the housekeeper has not finished a run for 2 hours"},
		{Signal: set(func(p *cpParts) bool { return p.accounts.Healthy() }), Reason: "the loop that reads the accounts at GitHub has made no step for an hour"},
	}, outage...)
}
