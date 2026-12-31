package main

import (
	"context"
	"errors"
	"log/slog"
	"strings"
	"sync/atomic"
	"time"

	"github.com/cplieger/go/core/keylock"
	"github.com/cplieger/go/core/sealed"
	"github.com/cplieger/go/httpwire"
	"github.com/cplieger/manade/internal/enrol"
	"github.com/cplieger/manade/internal/hostlink"
	"github.com/cplieger/manade/internal/settings"
	"github.com/cplieger/manade/internal/store"
)

// keyFileWait bounds the wait for the key file's lease, which another
// process holds only while it runs on the same file.
const keyFileWait = 10 * time.Second

// openKeys opens the key file at path, creating it at a first start, one
// whose store holds no sealed value. Every other failure, and the key file of
// another installation, leaves the control plane running with no key, sealed's
// missing-key state: a nil KeyFile, whose Sealer answers sealed.ErrNoKey.
func openKeys(ctx context.Context, path string, st *store.Store, log *slog.Logger) *sealed.KeyFile {
	ctx, cancel := context.WithTimeout(ctx, keyFileWait)
	defer cancel()
	kf, err := sealed.OpenKeyFile(ctx, path, sealed.WithLogger(log))
	if err != nil {
		log.Error("store.key_file.refused", keyFileAttrs(err, "detail", "nothing sealed opens until the key file at KEY_PATH is fixed and the control plane restarts")...)
		return nil
	}
	key, err := st.CheckKey(ctx, kf.Sealer())
	there := kf.Sealer().KeyIDs().Current != ""
	switch {
	case err != nil && there: // such as beside a damaged file, where the owner still has to sign in
		log.Warn("store.key_file.unchecked", "detail", "the store could not be read for sealed values, so nobody knows whether the key file is the right one, and manade works with it", "error", err)
	case err != nil:
		log.Error("store.key_file.unchecked", "detail", "the store could not be read for sealed values, so no key file is made and nothing sealed opens until the control plane restarts", "error", err)
	case key.Foreign:
		log.Error("store.key_file.foreign", "detail", "the key file at KEY_PATH is that of another installation, so nothing sealed opens and nothing new is sealed until the right one is back and the control plane restarts")
		closeKeys(kf, log)
		return nil
	case there:
	case key.Sealed > 0:
		log.Error("store.key_file.missing", "detail", "the store has sealed values and there is no key file at KEY_PATH, so no new key is made and nothing sealed opens until the key file is restored and the control plane restarts")
	default:
		makeKey(ctx, kf, st, log)
	}
	return kf
}

// makeKey makes the key file kf and has st note its name.
func makeKey(ctx context.Context, kf *sealed.KeyFile, st *store.Store, log *slog.Logger) {
	if err := kf.Create(ctx); err != nil {
		log.Error("store.key_file.create_failed", keyFileAttrs(err, "detail", "nothing can be sealed until the control plane restarts")...)
		return
	}
	log.Info("store.key_file.created", "detail", "it is at KEY_PATH; a backup holding it opens every sealed value, so encrypt it as you would an export")
	if err := st.NewKey(ctx, kf.Sealer()); err != nil {
		log.Warn("store.key_file.not_noted", "detail", "the store could not keep the name of its key, so until the next start nobody can tell the key file of another installation from this one", "error", err)
	}
}

// secretsOf is what seals under keys, which are nil with no key file.
func secretsOf(keys *sealed.KeyFile) *settings.Secrets {
	if keys == nil {
		return settings.NewSecrets(nil)
	}
	return settings.NewSecrets(keys.Sealer())
}

// closeKeys closes kf, the last of what uses its Sealer.
func closeKeys(kf *sealed.KeyFile, log *slog.Logger) {
	if kf == nil {
		return
	}
	if err := kf.Close(); err != nil {
		log.Warn("store.key_file.close_failed", keyFileAttrs(err)...)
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
// sealing with secrets, and loads the pool CA. A CA that does not open is
// logged and holds the TLS host listener's accept loop; it never fails the
// start.
func startHosts(ctx context.Context, r *cpRun, st *store.Store, secrets *settings.Secrets) (*cpHosts, error) {
	h := &cpHosts{tls: r.tls != nil}
	h.srv = hostlink.NewServer(&hostlink.ServerOptions{
		Log:         r.log,
		AdmitSocket: func(ctx context.Context, name string) *httpwire.Error { return h.enrol.AdmitSocket(ctx, name) },
	})
	o := &enrol.Options{
		Store: st, Secrets: secrets, Locks: keylock.New(strings.Compare),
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
		r.log.Error("enrol.authority.open_failed", "detail", held+" until the key file that it was made with is back at KEY_PATH",
			"cause", caCause(err))
	}
	return h, nil
}

// keyFileAttrs is the log attributes of a key file failure: sealed's fixed
// file kind and, when it has one, its class, never the error's text. A
// *sealed.Error with no class, a cancelled lock wait included, logs only its
// file; an error that is not a *sealed.Error logs neither.
func keyFileAttrs(err error, attrs ...any) []any {
	e, ok := errors.AsType[*sealed.Error](err)
	if !ok {
		return attrs
	}
	attrs = append(attrs, "file", e.File)
	if e.Class != nil {
		attrs = append(attrs, "class", e.Class.Error())
	}
	return attrs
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
