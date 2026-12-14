package main

import (
	"context"
	"errors"
	"log/slog"
	"strings"
	"sync/atomic"
	"time"

	"github.com/cplieger/go/httpwire"
	"github.com/cplieger/go/keylock"
	"github.com/cplieger/go/sealed/v2"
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
		log.Error("The key file at KEY_PATH is refused, so nothing sealed opens until it is fixed and the control plane restarts", "cause", keyFileCause(err))
		return nil
	}
	if kf.Sealer().KeyIDs().Current != "" {
		return kf
	}
	holds, err := st.HoldsSealedValue(ctx)
	switch {
	case err != nil:
		log.Error("The store could not be read for sealed values, so no key file is made and nothing sealed opens until the control plane restarts")
	case holds:
		log.Error("There is no key file at KEY_PATH beside the store's sealed values, so no new key is made and nothing sealed opens until the key file is restored and the control plane restarts")
	default:
		if err := kf.Create(ctx); err != nil {
			log.Error("The key file at KEY_PATH could not be created, so nothing can be sealed until the control plane restarts", "cause", keyFileCause(err))
		} else {
			log.Info("The control plane created its key file at KEY_PATH; a backup holding it opens every sealed value, so encrypt it as you would an export")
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
		log.Warn("The key file did not close cleanly", "cause", keyFileCause(err))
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
	tls       bool
}

// accepting is the host listeners' health: the socket's accept loop runs,
// and the TLS one has not stopped on a failure, held or not.
func (h *cpHosts) accepting() bool { return h.srv.Accepting() && !h.tlsFailed.Load() }

// serving is the host listeners' readiness: the socket's accept loop runs
// and, with a TLS host listener, its accept loop runs too, so a held one
// reads not ready.
func (h *cpHosts) serving() bool { return h.srv.Accepting() && (!h.tls || h.srv.AcceptingTLS()) }

// startHosts builds the host channel's server and the enrolment over st,
// sealing under keys, and loads the pool CA. A CA that does not open is
// logged and holds the TLS host listener's accept loop; it never fails the
// start.
func startHosts(ctx context.Context, r *cpRun, st *store.Store, keys *sealed.KeyFile) (*cpHosts, error) {
	h := &cpHosts{tls: r.tls != nil}
	h.srv = hostlink.NewServer(&hostlink.ServerOptions{
		Log:         r.log,
		AdmitSocket: func(ctx context.Context, name string) *httpwire.Error { return h.enrol.AdmitSocket(ctx, name) },
	})
	var sealer *sealed.Sealer
	if keys != nil {
		sealer = keys.Sealer()
	}
	o := &enrol.Options{
		Store: st, Secrets: settings.NewSecrets(sealer), Locks: keylock.New(strings.Compare),
		Record: r.metrics, CloseHost: h.srv.CloseHost, Log: r.log,
	}
	held := "no host on another machine can enrol"
	if r.tls != nil {
		o.TLSServing = h.srv.AcceptingTLS
		held = "the TLS host listener holds its accept loop and no host on another machine connects"
	}
	var err error
	if h.enrol, err = enrol.New(o); err != nil {
		return nil, err
	}
	if err := h.enrol.Start(ctx); err != nil {
		r.log.Error("The pool CA does not open, so "+held+" until the key file is restored at KEY_PATH or the CA is reset",
			"cause", caCause(err))
	}
	return h, nil
}

// keyFileCause names the class of a key file failure as manade's own fixed
// sentence, logged beside KEY_PATH, so the log holds no text from outside
// manade.
func keyFileCause(err error) string {
	switch {
	case errors.Is(err, sealed.ErrUnsafeKeyFile):
		return "the key file or its directory is not private to this user"
	case errors.Is(err, sealed.ErrKeyFileFormat):
		return "the file is not a key file this release reads"
	case errors.Is(err, sealed.ErrKeyFileInUse):
		return "another process holds the key file"
	case errors.Is(err, sealed.ErrKeyFileChanged):
		return "the key file changed while it was read"
	case errors.Is(err, sealed.ErrNotDurable):
		return "the key file write was not made durable"
	}
	return "the key file could not be read or written"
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
