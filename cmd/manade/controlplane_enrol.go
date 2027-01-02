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
	"github.com/cplieger/manade/internal/status"
	"github.com/cplieger/manade/internal/store"
)

// keyFileWait bounds the wait for the key file's lease, which another
// process holds only while it runs on the same file.
const keyFileWait = 10 * time.Second

// keyFile is the key file, and why nothing sealed opens where it is not the right one.
type keyFile struct {
	*sealed.KeyFile
	// away is why nothing opens, without a code while the right key is there.
	away status.KeyFile
	// seen is the file when it was last found to hold the key of this manade, nil while it
	// does not.
	seen atomic.Pointer[os.FileInfo]
	// made says that newKey has made it, and that the store may not have noted it yet.
	made atomic.Bool
	// unsure says that nobody could tell whether it is the right one.
	unsure bool
}

// there reports that the file is in its place, also where nobody can look. One that went away,
// or that somebody has written anew, counts once it holds the key of this manade: with another
// one there the next start would lose it.
func (k *keyFile) there() bool {
	at, err := os.Stat(k.away.Path)
	if none := errors.Is(err, fs.ErrNotExist); none || k.away.Code != "" {
		k.seen.Store(nil)
		return !none
	}
	was := k.seen.Load()
	if was != nil && (err != nil || os.SameFile(*was, at) && at.ModTime().Equal((*was).ModTime()) && at.Size() == (*was).Size()) {
		return true
	}
	ctx, cancel := context.WithTimeout(context.Background(), keyFileWait)
	defer cancel()
	lies, err := sealed.OpenKeyFileReadOnly(ctx, k.away.Path, sealed.WithLogger(slog.New(slog.DiscardHandler))) // the start has said who can read it
	if err != nil || lies.KeyIDs() != k.Sealer().KeyIDs() {
		k.seen.Store(nil)
		return false
	}
	k.seen.Store(&at)
	return true
}

// known is k with the file there as the one that holds its key.
func (k *keyFile) known() *keyFile {
	if at, err := os.Stat(k.away.Path); err == nil {
		k.seen.Store(&at)
	}
	return k
}

// wrong is what is wrong with the file now. One that goes away while manade runs leaves the
// key in memory, so all goes on until the next start.
func (k *keyFile) wrong() status.KeyFile {
	if k.away.Code == "" && !k.there() {
		return status.KeyFile{Code: health.KeyFileGone().Name, Path: k.away.Path}
	}
	return k.away
}

// sealer is what everything is sealed with, one without a key while that is away.
func (k *keyFile) sealer() *sealed.Sealer {
	if k.away.Code != "" {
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

// helps is what a person does about a key file that cannot be used, by the reason. Only one
// that is damaged may be given up: in the other cases the stored values open again.
var helps = map[string]string{
	"damaged":     "stop manade, put a good copy in its place, and start manade. Without a good copy, take the file away, start manade and use manade admin new-key",
	"wrong_owner": "stop manade, give the file, its folder and all in that to the user that manade runs as, and start manade",
	"no_access":   "stop manade, let the user that manade runs as read the file and write in its folder, and start manade",
	"other":       "look whether the disk is in order and no other program holds the file, and start manade anew",
}

// unusable is a key file at path that is there and gives no key, for the reason why.
func unusable(path, why string) *keyFile {
	return &keyFile{KeyFile: &sealed.KeyFile{}, away: status.KeyFile{Code: health.KeyFileUnusable().Name, Path: path, Reason: why}}
}

// foundKey is the file at path as it lay there before the store was open, and why it did not
// open.
type foundKey struct {
	*sealed.KeyFile
	path string
	err  error
	// late says that it did not open in time.
	late bool
}

// findKey opens the key file before the store, whose settings of the sign-in take the sealer
// when they are made. Whether it is the right one only the store can say, in openKeys.
func findKey(ctx context.Context, path string, log *slog.Logger) *foundKey {
	within, cancel := context.WithTimeout(ctx, keyFileWait)
	defer cancel()
	f := &foundKey{path: path}
	f.KeyFile, f.err = sealed.OpenKeyFile(within, path, sealed.WithLogger(log))
	f.late = within.Err() != nil
	return f
}

// openKeys judges the key file by st. It makes one only at a first start, whose store
// holds nothing sealed: the disk with the old one may only be late, and a new key would
// cost every sealed value. While the right one is not there, the control plane goes on
// without a key. Another program that holds the file ends the start, since it may let go.
func openKeys(ctx context.Context, found *foundKey, st *store.Store, log *slog.Logger) (*keyFile, error) {
	within, cancel := context.WithTimeout(ctx, keyFileWait)
	defer cancel()
	kf, path, err := found.KeyFile, found.path, found.err
	if why := sealed.UnusableReason(err); why != "" && !found.late {
		log.Error("store.key_file.unusable", keyFileAttrs(err, "detail", "the key file at KEY_PATH is there and manade cannot read a key out of it, so nothing sealed opens and no job starts: "+helps[why], "reason", why)...)
		return unusable(path, why), nil
	}
	if err != nil {
		if ctx.Err() == nil { // no stop
			log.Error("store.key_file.refused", keyFileAttrs(err, "detail", "the key file at KEY_PATH did not open in time, such as while another program holds it, and no job starts without it", "seconds", keyFileWait.Seconds())...)
		}
		return nil, err
	}
	key, err := st.CheckKey(within, kf.Sealer())
	if ctx.Err() != nil { // a stop says nothing about the key
		return nil, errors.Join(ctx.Err(), kf.Close())
	}
	there := kf.Sealer().KeyIDs().Current != ""
	away := func(code health.Code) (*keyFile, error) {
		return &keyFile{KeyFile: kf, away: status.KeyFile{Code: code.Name, Path: path, Later: key.Newer}}, nil
	}
	switch {
	case key.Foreign:
		log.Error("store.key_file.foreign", "detail", "the key file at KEY_PATH is that of another installation, so nothing sealed opens: stop manade, put the right one in its place and start manade", "sealed", key.Sealed)
		return away(health.KeyFileForeign())
	case !key.Newer.IsZero():
		log.Error("store.key_file.older", "detail", "the key file at KEY_PATH is one from before the key was changed, so nothing sealed opens: stop manade, put the newer one in its place and start manade. To go on with this one, use manade admin new-key", "later_key_at", key.Newer)
		return away(health.KeyFileOlder())
	case err != nil && there: // such as beside a damaged file, where the owner still has to sign in
		log.Warn("store.key_file.unchecked", "detail", "the store could not be read for sealed values, so nobody knows whether the key file is the right one, and manade works with it", "error", err)
		return (&keyFile{KeyFile: kf, away: status.KeyFile{Path: path}, unsure: true}).known(), nil
	case there:
	case err != nil || key.Sealed > 0:
		said := []any{"detail", "there is no key file at KEY_PATH, and what is stored sealed needs it: stop manade, put it back and start manade. If it is lost for good, manade admin new-key makes another one", "sealed", key.Sealed}
		if err != nil {
			said = append(said, "error", err)
		}
		log.Error("store.key_file.missing", said...)
		return away(health.KeyFileMissing())
	default:
		if err := makeKey(within, kf, st); err != nil {
			log.Error("store.key_file.create_failed", keyFileAttrs(err, "detail", "manade does not start without a key file")...)
			return nil, errors.Join(err, kf.Close())
		}
		log.Info("store.key_file.created", "detail", "it is at KEY_PATH; a backup holding it opens every sealed value, so encrypt it as you would an export")
	}
	return (&keyFile{KeyFile: kf, away: status.KeyFile{Path: path}}).known(), nil
}

// makeKey makes the key file kf and has st note its name.
func makeKey(ctx context.Context, kf *sealed.KeyFile, st *store.Store) error {
	if err := kf.Create(ctx); err != nil {
		return err
	}
	return st.NewKey(ctx, kf.Sealer())
}

// newKey makes a key file in the place of one that is lost for good, and answers how many
// stored values no longer open. They stay, for the day on which the old file turns up. An
// older file counts as the right one after it, and nobody knows then how many still open.
// manade goes by the new one from its next start.
func (k *keyFile) newKey(ctx context.Context, st *store.Store) (lost int, err error) {
	if k.away.Code == health.KeyFileUnusable().Name {
		return 0, accessadmin.ErrKeyThere
	}
	key, err := st.CheckKey(ctx, k.Sealer())
	if err != nil {
		return 0, err
	}
	if k.away.Code == health.KeyFileOlder().Name {
		lies, err := sealed.OpenKeyFileReadOnly(ctx, k.away.Path)
		if err == nil && lies.KeyIDs() != k.Sealer().KeyIDs() {
			err = sealed.ErrKeyFileChanged
		}
		if err != nil { // only a start finds out what lies there now
			return 0, err
		}
		return key.Sealed, st.NewKey(ctx, k.Sealer())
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
