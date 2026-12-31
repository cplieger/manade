package accounts

import (
	"context"
	"errors"
	"log/slog"
	"slices"
	"strings"
	"time"

	"github.com/cplieger/forgeapi/v3"
	"github.com/cplieger/forgeapi/v3/creds"
	"github.com/cplieger/forgeapi/v3/github/actions"
	"github.com/cplieger/forgeapi/v3/github/apps"
	"github.com/cplieger/forgeapi/v3/github/owners"
	"github.com/cplieger/manade/internal/github"
	"github.com/cplieger/manade/internal/serving"
	"github.com/cplieger/manade/internal/store"
)

// The problems of a key or an account that are manade's own; any other is
// forgeapi's code for the refusal.
const (
	// problemReconnect is a key with no text: it came out of a backup, or its
	// key file is another.
	problemReconnect = store.ProblemNoText
	// problemSuspended is an installation somebody suspended at GitHub.
	problemSuspended = "installation_suspended"
	// ProblemNotInstalled is an account the App is no longer installed at, so its key
	// reaches nothing there.
	ProblemNotInstalled = "not_installed"
	// problemNotReached is an account of which the token reaches no repository any more.
	problemNotReached = "not_reached"
	// problemNobody is a key that reaches no account.
	problemNobody = "reaches_nobody"
	// problemUnread is a reading that failed with no code.
	problemUnread = "unread"
)

// listWait bounds one whole list, so that one slow answer does not hold the other
// keys up for good.
const listWait = 2 * time.Minute

// Reader reads what the keys reach into the store.
type Reader struct {
	store   *store.Store
	custody *creds.Custody
	log     *slog.Logger
	now     func() time.Time
	step    func()
	failed  func()
	conn    forgeapi.Connection
	opts    []forgeapi.Option
}

// Options are what a Reader works with.
type Options struct {
	Store   *store.Store
	Custody *creds.Custody
	Log     *slog.Logger
	// Connection is GitHub, with no credential, and Options how it is reached.
	Connection forgeapi.Connection
	Options    []forgeapi.Option
	// Step is called when Read begins and before each account, so that its caller sees a
	// long reading go on. It may be nil.
	Step func()
	// Failed is called when what a key reaches could not be read. It may be nil.
	Failed func()
}

// NewReader answers a Reader over o. It reads nothing.
func NewReader(o *Options) *Reader {
	step := o.Step
	if step == nil {
		step = func() {}
	}
	failed := o.Failed
	if failed == nil {
		failed = func() {}
	}
	return &Reader{failed: failed, store: o.Store, custody: o.Custody, log: o.Log, now: time.Now, step: step, conn: o.Connection, opts: o.Options}
}

// Read reads the accounts of key, and saves every one it read whole by itself.
// An account keeps the key it has. A key or an account that cannot be read keeps
// what was read before, with the reason. It answers an error only where the store
// fails or ctx ends.
func (r *Reader) Read(ctx context.Context, key *store.Credential) error {
	r.step()
	began, err := r.begin(ctx)
	if err != nil {
		return err
	}
	found, err := r.reach(ctx, key, began)
	if ctx.Err() != nil {
		return ctx.Err()
	}
	var problem string
	if err != nil {
		r.failed()
		problem = ProblemOf(err)
		err = r.store.NoteCredential(ctx, key.Key, key.Binding, problem)
	} else {
		problem, err = r.save(ctx, key, found, began)
	}
	if err == nil && problem != key.Problem {
		r.log.Info("connection.key.read", "key", key.Name, "problem", problem)
	}
	return err
}

// beginning is what stood when a reading began.
type beginning struct {
	at    time.Time
	taken int64
}

func (r *Reader) begin(ctx context.Context) (b beginning, err error) {
	b.at = r.now().UTC().Truncate(time.Millisecond) // as the store keeps it
	b.taken, err = r.store.Taken(ctx)
	return b, err
}

// save saves what key was found to reach by the reading that began, and answers why it
// serves nobody, "" where it does.
func (r *Reader) save(ctx context.Context, key *store.Credential, found []reached, began beginning) (problem string, err error) {
	seen, owns := map[int64]bool{}, false
	var also []store.Account
	for i := range found {
		r.step()
		a := &found[i].Account
		own, err := r.saveAccount(ctx, &found[i])
		if err != nil {
			return "", err
		}
		if seen[a.ID], owns = true, owns || own; !own {
			also = append(also, *a)
		}
	}
	if err := r.absent(ctx, key, seen, began); err != nil {
		return "", err
	}
	switch {
	case len(seen) == 0:
		problem = problemNobody
	case !owns:
		problem = store.ProblemOthers
	}
	return problem, r.store.NoteReached(ctx, key.Key, key.Binding, problem, also)
}

func (r *Reader) saveAccount(ctx context.Context, f *reached) (own bool, err error) {
	var repos []serving.Repository
	if f.Problem == "" {
		if repos, err = f.read(ctx); err != nil {
			f.Problem = ProblemOf(err)
		}
	}
	switch {
	case ctx.Err() != nil:
		return false, ctx.Err()
	case f.Problem != "":
		return r.store.NoteAccount(ctx, &f.Account)
	}
	return r.store.SaveReading(ctx, &f.Account, repos)
}

// Take has key serve account number, with the repositories that it reaches there now,
// in the place of the key that served it, as by asks for. It reports whether key reaches the account,
// with the problem where GitHub does not let it say so.
func (r *Reader) Take(ctx context.Context, by *store.Actor, key *store.Credential, number int64) (ok bool, problem string, err error) {
	began, err := r.begin(ctx)
	if err != nil {
		return false, "", err
	}
	found, err := r.reach(ctx, key, began)
	i := slices.IndexFunc(found, func(f reached) bool { return f.ID == number })
	var repos []serving.Repository
	if err == nil && i >= 0 && found[i].Problem == "" {
		repos, err = found[i].read(ctx)
	}
	switch {
	case err != nil:
		r.log.Warn("connection.key.read_failed", "detail", "the key was to serve an account and could not be read", "key", key.Name, "error", err)
		return false, ProblemOf(err), nil
	case i < 0:
		return false, "", nil
	case found[i].Problem != "":
		return false, found[i].Problem, nil
	}
	ok, err = r.store.TakeAccount(ctx, by, &found[i].Account, repos)
	return ok, "", err
}

// reached is an account that a key reaches, and the way to its repositories.
type reached struct {
	repositories func(context.Context) ([]serving.Repository, error)
	// groups answers whether runner groups serve an organization, nil for a person.
	groups func(context.Context) (serving.GroupUse, error)
	// held are the rights of an App there, nil for a token.
	held map[string]string
	store.Account
}

// read reads f whole.
func (f *reached) read(ctx context.Context) (repos []serving.Repository, err error) {
	if f.groups != nil {
		if f.Groups, err = f.groups(ctx); err != nil {
			return nil, err
		}
	}
	if f.held != nil {
		f.Missing = missing(f.Groups, f.held)
	}
	return f.repositories(ctx)
}

// missing are the rights that an App with held lacks to serve an account by use. One that
// has what groups need, and not what else serves an organization, lacks the plan alone.
func missing(use serving.GroupUse, held map[string]string) []string {
	if use == serving.GroupsUnknown && github.Holds(held, github.RunnersRight, "write") {
		by := github.Missing(true, held)
		if !github.Holds(held, github.PlanRight, "read") {
			by = append([]string{github.PlanRight + ":read"}, by...)
		}
		if other := github.Missing(false, held); len(by) <= len(other) {
			return by
		}
	}
	return github.Missing(use == serving.GroupsUsed, held)
}

// reach answers the accounts that key reaches now, for the reading that began.
func (r *Reader) reach(ctx context.Context, key *store.Credential, began beginning) ([]reached, error) {
	if key.Kind == store.CredentialApp {
		return r.installations(ctx, key, began)
	}
	return r.owners(ctx, key, began)
}

// installations are the App's, each an account, whose repositories are read under a
// token of that installation alone.
func (r *Reader) installations(ctx context.Context, key *store.Credential, began beginning) ([]reached, error) {
	app, err := r.custody.AppKey(ctx, r.conn, key.Key, key.Binding, r.opts...)
	if err != nil {
		return nil, err
	}
	src, err := creds.NewAppJWTSource(r.conn, app, r.opts...)
	if err != nil {
		return nil, err
	}
	all, err := list(ctx, r, src, apps.ListInstallations, func(in apps.Installation) int64 { return in.ID })
	if err != nil {
		return nil, err
	}
	var out []reached
	for i := range all {
		in := &all[i]
		if in.Enterprise || in.Owner.ForgeID == 0 { // manade serves people and organizations
			continue
		}
		a := accountOf(key, &in.Owner, began)
		if a.Installation, a.Missing = in.ID, missing(serving.GroupsUnknown, in.Permissions); !in.SuspendedAt.IsZero() {
			a.Problem = problemSuspended
		}
		at := &installation{r: r, app: app, Installation: in}
		f := reached{Account: a, held: in.Permissions, repositories: at.repositories}
		if a.Organization {
			f.groups = at.groups
		}
		out = append(out, f)
	}
	return out, nil
}

// installation is where an App is installed.
type installation struct {
	r   *Reader
	app *creds.AppKey
	*apps.Installation
}

// source has right to read, and no other.
func (i *installation) source(right string) (forgeapi.CredentialSource, error) {
	return creds.NewAppSource(i.r.conn, i.app, creds.AppSourceConfig{
		Installation: creds.InstallationByID(i.ID), Grant: creds.AppGrant{Permissions: map[string]string{right: "read"}},
	}, i.r.opts...)
}

func (i *installation) repositories(ctx context.Context) ([]serving.Repository, error) {
	src, err := i.source("metadata")
	if err != nil {
		return nil, err
	}
	repos, err := list(ctx, i.r, src, apps.ListInstallationRepos, repositoryID)
	return repositoriesOf(repos), err
}

func (i *installation) groups(ctx context.Context) (serving.GroupUse, error) {
	if !github.Holds(i.Permissions, github.PlanRight, "read") {
		return serving.GroupsUnknown, nil
	}
	src, err := i.source(github.PlanRight)
	if err != nil {
		return "", err
	}
	return i.r.groups(ctx, src, i.Owner.Login, func(context.Context, *forgeapi.Client) (bool, error) {
		return github.Holds(i.Permissions, github.RunnersRight, "write"), nil
	})
}

// owners are those of the repositories that the token reaches.
func (r *Reader) owners(ctx context.Context, key *store.Credential, began beginning) ([]reached, error) {
	src, err := r.custody.Source(r.conn, key.Key, key.Binding, r.opts...)
	if err != nil {
		return nil, err
	}
	all, err := list(ctx, r, src, func(ctx context.Context, c *forgeapi.Client, opts ...forgeapi.ListOption) (forgeapi.Page[forgeapi.Repository], error) {
		return c.ListRepos(ctx, opts...)
	}, repositoryID)
	if err != nil {
		return nil, err
	}
	repos := map[int64][]forgeapi.Repository{}
	for _, repo := range all {
		repos[repo.Owner.ForgeID] = append(repos[repo.Owner.ForgeID], repo)
	}
	var out []reached
	for _, its := range repos {
		f := reached{Account: accountOf(key, &its[0].Owner, began), repositories: func(context.Context) ([]serving.Repository, error) {
			return repositoriesOf(its), nil
		}}
		if name := f.Name; f.Organization {
			f.groups = func(ctx context.Context) (serving.GroupUse, error) {
				return r.groups(ctx, src, name, func(ctx context.Context, c *forgeapi.Client) (bool, error) {
					_, err := actions.ListRunnerGroups(ctx, c, name)
					return err == nil, notAllowed(err)
				})
			}
		}
		out = append(out, f)
	}
	return out, nil
}

// groups answers whether manade serves organization by runner groups with the key of src.
// manages reports whether the key may manage its runners.
func (r *Reader) groups(ctx context.Context, src forgeapi.CredentialSource, organization string, manages func(context.Context, *forgeapi.Client) (bool, error)) (serving.GroupUse, error) {
	var use serving.GroupUse
	err := r.ask(ctx, src, func(ctx context.Context, c *forgeapi.Client) error {
		plan, err := owners.ReadPlan(ctx, c, organization)
		switch {
		case err != nil:
			use = serving.GroupsUnknown
			return notAllowed(err)
		case plan.Name == "free":
			use = serving.GroupsNotInPlan
			return nil
		}
		may, err := manages(ctx, c)
		if use = serving.GroupsNoRight; may {
			use = serving.GroupsUsed
		}
		return err
	})
	return use, err
}

// notAllowed is err, and nil where it says that the key may not ask.
func notAllowed(err error) error {
	if fe, ok := errors.AsType[*forgeapi.Error](err); ok && (fe.Kind == forgeapi.KindForbidden || fe.Kind == forgeapi.KindNotFound) {
		return nil
	}
	return err
}

func accountOf(key *store.Credential, owner *forgeapi.Owner, began beginning) store.Account {
	return store.Account{
		Credential: key.Key, Binding: key.Binding, Taken: began.taken, ReadAt: began.at,
		ID: owner.ForgeID, Name: owner.Login, Organization: owner.Kind == forgeapi.OwnerOrg,
	}
}

// absent goes through the accounts that key served before and does not reach any more.
// One that an App is not installed at keeps what it had, and one of a token has no
// repository now. Each has its problem.
func (r *Reader) absent(ctx context.Context, key *store.Credential, seen map[int64]bool, began beginning) error {
	known, err := r.store.Accounts(ctx)
	if err != nil {
		return err
	}
	for i := range known {
		a := &known[i]
		if a.Credential != key.Key || seen[a.ID] {
			continue
		}
		a.Binding, a.Taken, a.ReadAt = key.Binding, began.taken, began.at
		if key.Kind == store.CredentialApp {
			a.Problem = ProblemNotInstalled
			_, err = r.store.NoteAccount(ctx, a)
		} else {
			a.Problem = problemNotReached
			_, err = r.store.SaveReading(ctx, a, nil)
		}
		if err != nil {
			return err
		}
	}
	return nil
}

// list answers every row of call under src, or none: a list that broke off is an
// error.
func list[T any, K comparable](ctx context.Context, r *Reader, src forgeapi.CredentialSource, call func(context.Context, *forgeapi.Client, ...forgeapi.ListOption) (forgeapi.Page[T], error), key func(T) K) (all []T, err error) {
	err = r.ask(ctx, src, func(ctx context.Context, c *forgeapi.Client) (err error) {
		all, err = forgeapi.ListAll(ctx, func(ctx context.Context, opts ...forgeapi.ListOption) (forgeapi.Page[T], error) {
			return call(ctx, c, opts...)
		}, key)
		return err
	})
	return all, err
}

// ask runs do with a client under src, for listWait at most.
func (r *Reader) ask(ctx context.Context, src forgeapi.CredentialSource, do func(context.Context, *forgeapi.Client) error) error {
	ctx, cancel := context.WithTimeout(ctx, listWait)
	defer cancel()
	conn := r.conn
	conn.Credential = src
	c, err := forgeapi.Open(ctx, conn, r.opts...)
	if err != nil {
		return err
	}
	defer c.Close()
	return do(ctx, c)
}

func repositoryID(repo forgeapi.Repository) int64 { return repo.ForgeID }

func repositoriesOf(found []forgeapi.Repository) []serving.Repository {
	out := make([]serving.Repository, 0, len(found))
	for i := range found {
		r := &found[i]
		_, name, _ := strings.Cut(r.Ref.Selector, "/")
		// GitHub calls an enterprise's internal repository private too.
		private := r.Visibility == forgeapi.VisibilityPrivate || r.Visibility == forgeapi.VisibilityInternal
		out = append(out, serving.Repository{ID: r.ForgeID, Account: r.Owner.ForgeID, Name: name, Private: private, Archived: r.Archived})
	}
	return out
}

// NeedsReconnect reports whether err says that a key has no text to work with.
func NeedsReconnect(err error) bool { return err != nil && ProblemOf(err) == problemReconnect }

// ProblemOf is the code of a refusal.
func ProblemOf(err error) string {
	fe, ok := errors.AsType[*forgeapi.Error](err)
	switch {
	case errors.Is(err, creds.ErrRecordInvalid) || ok && fe.Code == forgeapi.CodeReconnectRequired:
		return problemReconnect
	case ok && fe.Code != "":
		return fe.Code
	}
	return problemUnread
}
