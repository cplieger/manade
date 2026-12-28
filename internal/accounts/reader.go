package accounts

import (
	"context"
	"errors"
	"log/slog"
	"strings"
	"time"

	"github.com/cplieger/forgeapi/v3"
	"github.com/cplieger/forgeapi/v3/creds"
	"github.com/cplieger/forgeapi/v3/github/apps"
	"github.com/cplieger/manade/internal/serving"
	"github.com/cplieger/manade/internal/store"
)

// The problems of a key or an account that are manade's own; any other is
// forgeapi's code for the refusal.
const (
	// problemReconnect is a key with no text: it came out of a backup, or its
	// key file is another.
	problemReconnect = "reconnect"
	// problemSuspended is an installation somebody suspended at GitHub.
	problemSuspended = "installation_suspended"
	// problemNotInstalled is an account the App is no longer installed at.
	problemNotInstalled = "not_installed"
	// problemOthers is a key all of whose accounts have another key.
	problemOthers = "accounts_have_a_key"
	// problemUnread is a reading that failed with no code.
	problemUnread = "unread"
)

// Reader reads what the keys reach into the store.
type Reader struct {
	store   *store.Store
	custody *creds.Custody
	next    func([]serving.Row, []serving.Repository) []serving.Row
	log     *slog.Logger
	now     func() time.Time
	conn    forgeapi.Connection
	opts    []forgeapi.Option
}

// Options are what a Reader works with.
type Options struct {
	Store   *store.Store
	Custody *creds.Custody
	// Next answers whom the pool serves, of the rows before and every
	// repository known.
	Next func([]serving.Row, []serving.Repository) []serving.Row
	Log  *slog.Logger
	// Connection is GitHub, with no credential, and Options how it is reached.
	Connection forgeapi.Connection
	Options    []forgeapi.Option
}

// NewReader answers a Reader over o. It reads nothing.
func NewReader(o *Options) *Reader {
	return &Reader{store: o.Store, custody: o.Custody, next: o.Next, log: o.Log, now: time.Now, conn: o.Connection, opts: o.Options}
}

// Read reads each key's accounts in turn, and saves every account it read whole
// by itself. An account keeps the key it has. A key or an account that cannot be read keeps what was read
// before, with the reason. It answers an error only where the store fails.
func (r *Reader) Read(ctx context.Context) error {
	keys, err := r.store.Credentials(ctx)
	if err != nil {
		return err
	}
	for i := range keys {
		if err := r.readKey(ctx, &keys[i]); err != nil {
			return err
		}
	}
	return ctx.Err()
}

func (r *Reader) readKey(ctx context.Context, key *store.Credential) error {
	read := r.readToken
	if key.Kind == store.CredentialApp {
		read = r.readApp
	}
	problem, err := read(ctx, key)
	if err != nil || ctx.Err() != nil {
		return err
	}
	if problem != key.Problem {
		r.log.Info("What a key for GitHub reaches was read", "key", key.Name, "problem", problem)
	}
	return r.store.NoteCredential(ctx, key.Key, problem)
}

// readApp reads the App's installations, each an account, and the repositories
// of each under a token of that installation alone.
func (r *Reader) readApp(ctx context.Context, key *store.Credential) (problem string, err error) {
	app, err := r.custody.AppKey(ctx, r.conn, key.Key, key.Binding, r.opts...)
	if err != nil {
		return problemOf(err), nil
	}
	src, err := creds.NewAppJWTSource(r.conn, app, r.opts...)
	if err != nil {
		return problemOf(err), nil
	}
	began := r.began()
	installations, err := list(ctx, r, src, apps.ListInstallations, func(in apps.Installation) int64 { return in.ID })
	if err != nil {
		return problemOf(err), nil
	}
	seen, owns := map[int64]bool{}, false
	for i := range installations {
		in := &installations[i]
		a := &store.Account{Credential: key.Key, ReadAt: began, ID: in.Owner.ForgeID, Name: in.Owner.Login, Organization: in.Owner.Kind == forgeapi.OwnerOrg, Installation: in.ID}
		if in.Enterprise || a.ID == 0 { // manade serves people and organizations
			continue
		}
		seen[a.ID] = true
		var own bool
		if in.SuspendedAt.IsZero() {
			own, err = r.readInstallation(ctx, app, a)
		} else {
			a.Problem = problemSuspended
			own, err = r.store.NoteAccount(ctx, a)
		}
		if err != nil {
			return "", err
		}
		owns = owns || own
	}
	return none(seen, owns), r.absent(ctx, key, seen, problemNotInstalled)
}

// none is the problem of a key that reaches accounts and has none of them.
func none(seen map[int64]bool, owns bool) string {
	if len(seen) > 0 && !owns {
		return problemOthers
	}
	return ""
}

func (r *Reader) readInstallation(ctx context.Context, app *creds.AppKey, a *store.Account) (own bool, err error) {
	a.ReadAt = r.began()
	src, err := creds.NewAppSource(r.conn, app, creds.AppSourceConfig{
		Installation: creds.InstallationByID(a.Installation), Grant: creds.AppGrant{Permissions: map[string]string{"metadata": "read"}},
	}, r.opts...)
	var found []forgeapi.Repository
	if err == nil {
		found, err = list(ctx, r, src, apps.ListInstallationRepos, repositoryID)
	}
	if err != nil {
		if a.Problem = problemOf(err); ctx.Err() != nil {
			return false, ctx.Err()
		}
		return r.store.NoteAccount(ctx, a)
	}
	return r.store.SaveReading(ctx, a, repositoriesOf(found), r.next)
}

// readToken reads the repositories the token reaches, whose owners are its
// accounts.
func (r *Reader) readToken(ctx context.Context, key *store.Credential) (problem string, err error) {
	src, err := r.custody.Source(r.conn, key.Key, key.Binding, r.opts...)
	if err != nil {
		return problemOf(err), nil
	}
	began := r.began()
	found, err := list(ctx, r, src, func(ctx context.Context, c *forgeapi.Client, opts ...forgeapi.ListOption) (forgeapi.Page[forgeapi.Repository], error) {
		return c.ListRepos(ctx, opts...)
	}, repositoryID)
	if err != nil {
		return problemOf(err), nil
	}
	owners, seen, owns := map[int64][]forgeapi.Repository{}, map[int64]bool{}, false
	for _, repo := range found {
		owners[repo.Owner.ForgeID] = append(owners[repo.Owner.ForgeID], repo)
	}
	for id, repos := range owners {
		seen[id] = true
		owner := &repos[0].Owner
		a := &store.Account{Credential: key.Key, ReadAt: began, ID: id, Name: owner.Login, Organization: owner.Kind == forgeapi.OwnerOrg}
		own, err := r.store.SaveReading(ctx, a, repositoriesOf(repos), r.next)
		if err != nil {
			return "", err
		}
		owns = owns || own
	}
	return none(seen, owns), r.absent(ctx, key, seen, "")
}

// absent goes through the accounts key reached before and not in this reading.
// Where that has a problem of its own the account keeps what it had, and else
// it has no repository any more.
func (r *Reader) absent(ctx context.Context, key *store.Credential, seen map[int64]bool, problem string) error {
	known, err := r.store.Accounts(ctx)
	if err != nil {
		return err
	}
	for i := range known {
		a := &known[i]
		if a.Credential != key.Key || seen[a.ID] {
			continue
		}
		if a.Problem = problem; problem != "" {
			_, err = r.store.NoteAccount(ctx, a)
		} else {
			a.ReadAt = r.began()
			_, err = r.store.SaveReading(ctx, a, nil, r.next)
		}
		if err != nil {
			return err
		}
	}
	return nil
}

// began is now as the store keeps it.
func (r *Reader) began() time.Time { return r.now().UTC().Truncate(time.Millisecond) }

// list answers every row of call under src, or none: a list that broke off is an
// error.
func list[T any, K comparable](ctx context.Context, r *Reader, src forgeapi.CredentialSource, call func(context.Context, *forgeapi.Client, ...forgeapi.ListOption) (forgeapi.Page[T], error), key func(T) K) ([]T, error) {
	conn := r.conn
	conn.Credential = src
	c, err := forgeapi.Open(ctx, conn, r.opts...)
	if err != nil {
		return nil, err
	}
	defer c.Close()
	return forgeapi.ListAll(ctx, func(ctx context.Context, opts ...forgeapi.ListOption) (forgeapi.Page[T], error) {
		return call(ctx, c, opts...)
	}, key)
}

func repositoryID(repo forgeapi.Repository) int64 { return repo.ForgeID } //nolint:gocritic // hugeParam: ListAll hands rows by value

func repositoriesOf(found []forgeapi.Repository) []serving.Repository {
	out := make([]serving.Repository, 0, len(found))
	for i := range found {
		r := &found[i]
		_, name, _ := strings.Cut(r.Ref.Selector, "/")
		// GitHub calls an enterprise's internal repository private too.
		private := r.Visibility == forgeapi.VisibilityPrivate || r.Visibility == forgeapi.VisibilityInternal
		out = append(out, serving.Repository{ID: r.ForgeID, Account: r.Owner.ForgeID, Name: name, Private: private})
	}
	return out
}

// NeedsReconnect reports whether err says that a key has no text to work with.
func NeedsReconnect(err error) bool { return err != nil && problemOf(err) == problemReconnect }

// problemOf is the code of a refusal.
func problemOf(err error) string {
	fe, ok := errors.AsType[*forgeapi.Error](err)
	switch {
	case errors.Is(err, creds.ErrRecordInvalid) || ok && fe.Code == forgeapi.CodeReconnectRequired:
		return problemReconnect
	case ok && fe.Code != "":
		return fe.Code
	}
	return problemUnread
}
