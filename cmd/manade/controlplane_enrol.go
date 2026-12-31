package main

import (
	"context"
	"errors"
	"io/fs"
	"log/slog"
	"os"
	"strings"
	"sync/atomic"
	"time"

	"github.com/cplieger/access/accessadmin"
	"github.com/cplieger/go/core/keylock"
	"github.com/cplieger/go/core/sealed"
	"github.com/cplieger/go/health/v2"
	"github.com/cplieger/go/httpwire"
	"github.com/cplieger/manade/internal/enrol"
	"github.com/cplieger/manade/internal/hostlink"
	"github.com/cplieger/manade/internal/settings"
	"github.com/cplieger/manade/internal/store"
)

// keyFileWait bounds the wait for the key file's lease, which another
// process holds only while it runs on the same file.
const keyFileWait = 10 * time.Second

// keyFile is the key file, and why nothing sealed opens where it is not the right one.
type keyFile struct {
	*sealed.KeyFile
	// at is its path, and away the code of the condition, "" while the right key is there.
	at, away string
	// made says that newKey has made it, and that the store may not have noted it yet.
	made atomic.Bool
	// unsure says that nobody could tell whether it is the right one.
	unsure bool
}

// there reports that the file is in its place, also where nobody can look.
func (k *keyFile) there() bool {
	_, err := os.Lstat(k.at)
	return !errors.Is(err, fs.ErrNotExist)
}

// wrong is the code of what is wrong with the file now, "" for nothing. One that goes away
// while manade runs leaves the key in memory, so all goes on until the next start.
func (k *keyFile) wrong() string {
	if k.away == "" && !k.there() {
		return health.KeyFileGone().Name
	}
	return k.away
}

// sealer is what everything is sealed with, one without a key while that is away.
func (k *keyFile) sealer() *sealed.Sealer {
	if k.away != "" {
		return &sealed.Sealer{}
	}
	return k.Sealer()
}

func (k *keyFile) secrets() *settings.Secrets {
	s := settings.NewSecrets(k.sealer()).In(k.there)
	if k.unsure {
		return s.Unsure()
	}
	return s
}

// openKeys opens the key file at path. It makes one only at a first start, whose store
// holds nothing sealed: the disk with the old one may only be late, and a new key would
// cost every sealed value. While it is missing, or that of another installation, the
// control plane goes on without a key.
func openKeys(ctx context.Context, path string, st *store.Store, log *slog.Logger) (*keyFile, error) {
	ctx, cancel := context.WithTimeout(ctx, keyFileWait)
	defer cancel()
	kf, err := sealed.OpenKeyFile(ctx, path, sealed.WithLogger(log))
	if err != nil {
		log.Error("store.key_file.refused", keyFileAttrs(err, "detail", "nothing sealed opens and no job starts until the key file at KEY_PATH is repaired and manade restarted")...)
		return nil, err
	}
	key, err := st.CheckKey(ctx, kf.Sealer())
	there := kf.Sealer().KeyIDs().Current != ""
	switch {
	case err != nil && there: // such as beside a damaged file, where the owner still has to sign in
		log.Warn("store.key_file.unchecked", "detail", "the store could not be read for sealed values, so nobody knows whether the key file is the right one, and manade works with it", "error", err)
		return &keyFile{KeyFile: kf, at: path, unsure: true}, nil
	case key.Foreign:
		log.Error("store.key_file.foreign", "detail", "the key file at KEY_PATH is that of another installation, so nothing sealed opens: put the right one in its place and restart manade", "sealed", key.Sealed)
		return &keyFile{KeyFile: kf, at: path, away: health.KeyFileForeign().Name}, nil
	case there:
	case err != nil || key.Sealed > 0:
		said := []any{"detail", "there is no key file at KEY_PATH, and what is stored sealed needs it: put it back and restart manade. If it is lost for good, manade admin new-key makes another one", "sealed", key.Sealed}
		if err != nil {
			said = append(said, "error", err)
		}
		log.Error("store.key_file.missing", said...)
		return &keyFile{KeyFile: kf, at: path, away: health.KeyFileMissing().Name}, nil
	default:
		if err := makeKey(ctx, kf, st); err != nil {
			log.Error("store.key_file.create_failed", keyFileAttrs(err, "detail", "manade does not start without a key file")...)
			return nil, errors.Join(err, kf.Close())
		}
		log.Info("store.key_file.created", "detail", "it is at KEY_PATH; a backup holding it opens every sealed value, so encrypt it as you would an export")
	}
	return &keyFile{KeyFile: kf, at: path}, nil
}

// makeKey makes the key file kf and has st note its name.
func makeKey(ctx context.Context, kf *sealed.KeyFile, st *store.Store) error {
	if err := kf.Create(ctx); err != nil {
		return err
	}
	return st.NewKey(ctx, kf.Sealer())
}

// newKey makes a key file in the place of one that is lost for good, and answers how many
// stored values no longer open. They stay, for the day on which the old file turns up. manade
// goes by the new one from its next start.
func (k *keyFile) newKey(ctx context.Context, st *store.Store) (lost int, err error) {
	key, err := st.CheckKey(ctx, k.Sealer())
	if err != nil {
		return 0, err
	}
	switch err := k.Create(ctx); {
	case errors.Is(err, sealed.ErrKeyExists) && k.made.Load(): // the last try could not note it
	case errors.Is(err, sealed.ErrKeyExists):
		return 0, accessadmin.ErrKeyThere
	case err != nil:
		return 0, err
	}
	k.made.Store(true)
	if err := st.NewKey(ctx, k.Sealer()); err != nil {
		return 0, err
	}
	k.made.Store(false)
	return key.Sealed, nil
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
