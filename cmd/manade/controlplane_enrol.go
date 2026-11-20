package main

import (
	"context"
	"errors"
	"log/slog"
	"strings"
	"sync/atomic"
	"time"

	"github.com/cplieger/go/keylock"
	"github.com/cplieger/go/sealed"
	"github.com/cplieger/manade/internal/enrol"
	"github.com/cplieger/manade/internal/hostlink"
	"github.com/cplieger/manade/internal/settings"
	"github.com/cplieger/manade/internal/store"
)

// keyFileWait bounds the wait for the key file's lease, which another
// process holds only while it runs on the same file.
const keyFileWait = 10 * time.Second

// openKeys opens the key file at path, creating it at a first start, one
// whose store holds no sealed value. Every other failure leaves the
// control plane running with no key, sealed's missing-key state: a nil
// KeyFile, whose Sealer answers sealed.ErrNoKey.
func openKeys(ctx context.Context, path string, st *store.Store, log *slog.Logger) *sealed.KeyFile {
	ctx, cancel := context.WithTimeout(ctx, keyFileWait)
	defer cancel()
	kf, err := sealed.OpenKeyFile(ctx, path)
	if err != nil {
		log.Error("The key file is refused, so nothing sealed opens until it is fixed and the control plane restarts", "KEY_PATH", path, "error", err)
		return nil
	}
	if kf.Sealer().KeyIDs().Current != "" {
		return kf
	}
	holds, err := st.HoldsSealedValue(ctx)
	switch {
	case err != nil:
		log.Error("The store could not be read for sealed values, so no key file is made and nothing sealed opens until the control plane restarts", "KEY_PATH", path, "error", err)
	case holds:
		log.Error("There is no key file beside the store's sealed values, so no new key is made and nothing sealed opens until the key file is restored and the control plane restarts", "KEY_PATH", path)
	default:
		if err := kf.Create(ctx); err != nil {
			log.Error("The key file could not be created, so nothing can be sealed until the control plane restarts", "KEY_PATH", path, "error", err)
		} else {
			log.Info("The control plane created its key file; back it up apart from the store", "KEY_PATH", path)
		}
	}
	return kf
}

// closeKeys closes kf, the last of what uses its Sealer.
func closeKeys(kf *sealed.KeyFile, log *slog.Logger) {
	if kf == nil {
		return
	}
	if err := kf.Close(); err != nil {
		log.Warn("The key file did not close cleanly", "error", err)
	}
}

// cpHosts is the control plane's host channel: both listeners' server and
// the enrolment behind the TLS one.
type cpHosts struct {
	srv   *hostlink.Server
	enrol *enrol.Enrol
	// tlsFailed reports a TLS host listener whose accept loop stopped on a
	// failure.
	tlsFailed atomic.Bool
}

// accepting is the host listeners' health: the socket's accept loop runs,
// and the TLS one has not stopped on a failure, held or not.
func (h *cpHosts) accepting() bool { return h.srv.Accepting() && !h.tlsFailed.Load() }

// startHosts builds the host channel's server and the enrolment over st,
// sealing under keys, and loads the pool CA. A CA that does not open is
// logged and holds the TLS host listener's accept loop; it never fails the
// start. Its limiter prunes until after ends.
func startHosts(ctx, after context.Context, r *cpRun, st *store.Store, keys *sealed.KeyFile) (*cpHosts, error) {
	h := &cpHosts{}
	h.srv = hostlink.NewServer(&hostlink.ServerOptions{
		Log:         r.log,
		AdmitSocket: func(ctx context.Context, name string) *hostlink.Refusal { return h.enrol.AdmitSocket(ctx, name) },
	})
	lim, err := enrol.NewLimiter(after)
	if err != nil {
		return nil, err
	}
	var sealer *sealed.Sealer
	if keys != nil {
		sealer = keys.Sealer()
	}
	o := &enrol.Options{
		Store: st, Secrets: settings.NewSecrets(sealer), Locks: keylock.New(strings.Compare), Limiter: lim,
		Record: r.metrics, CloseHost: h.srv.CloseHost, Log: r.log,
	}
	held := "no host on another machine can enrol"
	if r.tls != nil {
		o.TLSServing = h.srv.AcceptingTLS
		held = "the TLS host listener holds its accept loop and no host on another machine connects"
	}
	if h.enrol, err = enrol.New(o); err != nil {
		return nil, err
	}
	if err := h.enrol.Start(ctx); err != nil {
		r.log.Error("The pool CA does not open, so "+held+" until the key file is restored at KEY_PATH or the CA is reset",
			"KEY_PATH", r.cfg.KeyPath, "cause", caCause(err), "error", err)
	}
	return h, nil
}

// caCause names why the pool CA did not open, for the operator's log.
func caCause(err error) string {
	switch {
	case errors.Is(err, sealed.ErrNoKey):
		return "no key is open"
	case errors.Is(err, sealed.ErrInvalid):
		return "the key file holds another key than the one that sealed the CA's key"
	}
	return "the store could not be read or written"
}
