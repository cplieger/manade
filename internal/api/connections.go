package api

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"reflect"
	"slices"
	"strconv"
	"time"

	"github.com/cplieger/access"
	"github.com/cplieger/access/accesswire"
	"github.com/cplieger/forgeapi/forgewire"
	"github.com/cplieger/forgeapi/v3"
	"github.com/cplieger/forgeapi/v3/creds"
	"github.com/cplieger/forgeapi/v3/github/apps"
	"github.com/cplieger/go/core/errcode"
	"github.com/cplieger/go/core/masked"
	"github.com/cplieger/go/health/v2"
	"github.com/cplieger/go/httpwire"
	"github.com/cplieger/go/storewire"
	"github.com/cplieger/manade/internal/accounts"
	"github.com/cplieger/manade/internal/codes"
	"github.com/cplieger/manade/internal/pool"
	"github.com/cplieger/manade/internal/status"
	"github.com/cplieger/manade/internal/store"
	"github.com/cplieger/manade/internal/wire"
)

// GitHub is the way to GitHub that the pool works with.
type GitHub interface {
	// Connection is GitHub, with no credential.
	Connection() forgeapi.Connection
	// Connector checks a key and saves it.
	Connector() *forgewire.Connector
	SaveConnection(ctx context.Context, by *store.Actor, s *forgewire.Saving, name string) error
	// FetchApp turns the code from GitHub's form into the App and its key.
	FetchApp(ctx context.Context, code masked.Secret) (apps.Manifest, error)
	RemoveConnection(ctx context.Context, by *store.Actor, r *forgewire.Removing) error
	// TakeAccount has the key named key serve account number in the place of another one,
	// and reports whether GitHub lets it reach the account now, or the problem.
	TakeAccount(ctx context.Context, by *store.Actor, key string, number int64) (ok bool, problem string, err error)
	// ReadAgain has what the key named key reaches read soon, and Reading answers when
	// somebody asked for that last, and when it ended, zero while it goes on.
	ReadAgain(key string)
	Reading(key string) (asked, ended time.Time)
}

// caller is who calls, by their number and what they signed in with.
func caller(ctx context.Context) (forgewire.Caller, error) {
	p, ok := accesswire.Principal(ctx)
	if !ok || p.User == nil {
		return forgewire.Caller{}, errors.New("api: nobody is signed in")
	}
	return forgewire.Caller{Principal: strconv.FormatInt(p.User.ID, 10), Session: httpwire.PrincipalOf(ctx).Credential()}, nil
}

// connector is the calls that check, save and remove a key for GitHub. manade names no
// OAuth application, so nobody signs in from a device, and GitHub needs no detecting.
func connector(o *Options) (*httpwire.Adapter, error) {
	c, err := connectorOf(o)
	if err != nil {
		return nil, err
	}
	return forgewire.Adapter(c, forgewire.Rows[wire.Connection]{
		Access: scoped(access.RightConnections), Change: scoped(access.RightConnections),
		Caller: caller, DraftCodes: []errcode.Code{codes.KeyFileMissing},
		Draft: func(_ context.Context, key string, c *wire.Connection) (*forgewire.Draft, error) {
			if o.GitHub == nil {
				return nil, errNoStore
			}
			if err := sealable(o); err != nil {
				return nil, err
			}
			if !health.ValidID(key) { // status.get names it by this
				return nil, fmt.Errorf("%w: a key for GitHub is named by at most 128 small letters, digits, dots, colons, dashes and underscores", forgewire.ErrDraftInvalid)
			}
			return &forgewire.Draft{Connection: o.GitHub.Connection(), Keep: forgewire.Keep{Credential: c.Keep}}, nil
		},
		Save: func(ctx context.Context, s *forgewire.Saving, c *wire.Connection) error {
			err := o.GitHub.SaveConnection(ctx, actor(ctx), s, string(c.Name))
			if err == nil { // also after a new name: this can be the repeat of a new text
				o.GitHub.ReadAgain(s.Key)
			}
			return err
		},
		Remove: func(ctx context.Context, r *forgewire.Removing) error {
			r.Connection = o.GitHub.Connection()
			return o.GitHub.RemoveConnection(ctx, actor(ctx), r)
		},
	})
}

// sealable refuses to take a key for GitHub that nothing could seal.
func sealable(o *Options) error {
	if o.Secrets.Sealer().KeyIDs().Current == "" {
		return &httpwire.Error{Code: codes.KeyFileMissing, Message: "the right key file is not there, so no key for GitHub can be kept"}
	}
	return nil
}

// errNoStore answers a call of forgewire's while the store is not open.
var errNoStore = &httpwire.Error{Code: httpwire.CodeStoreUnavailable, Message: "the store of manade is not open, so no key can be read or saved"}

// connectorOf is what checks and saves a key. Without GitHub it still reads the store, whose
// Fault it answers.
func connectorOf(o *Options) (*forgewire.Connector, error) {
	if o.GitHub != nil {
		return o.GitHub.Connector(), nil
	}
	return forgewire.New(forgewire.Config{Custody: creds.NewCustody(accounts.Keeper{Store: o.Store, Secrets: o.Secrets}), Apps: true})
}

// connections are manade's own calls for its keys for GitHub.
func connections(o *Options) ([]httpwire.Endpoint, []httpwire.Binding) {
	params, view, owners := reflect.TypeFor[wire.ConnectionParams](), reflect.TypeFor[wire.ConnectionView](), []*httpwire.Owner{storewire.Owner()}
	unknown := []errcode.Code{codes.ConnectionUnknown}
	return []httpwire.Endpoint{
		{
			Name: "connections.list", Method: http.MethodGet, Path: "/connections", Access: scoped(access.RightView), Owners: owners, List: true, Searches: []string{fieldName, fieldAccounts}, Changes: []string{listConnections},
			Summary: "List the keys for GitHub", Description: "Answers each key by name, never its text: what is wrong with it, the accounts it serves, and those it reaches too.",
			Query: reflect.TypeFor[wire.ConnectionsQuery](), Response: reflect.TypeFor[httpwire.List[wire.ConnectionView]](),
		},
		{
			Name: "connections.get", Method: http.MethodGet, Path: "/connections/{key}", Access: scoped(access.RightView), Owners: owners, Changes: []string{listConnections},
			Summary: "Read a key for GitHub", Description: "Answers one key as connections.list does.",
			Params: params, Response: view, Codes: unknown,
		},
		{
			Name: "connections.refresh", Method: http.MethodPost, Path: "/connections/{key}/refresh", Access: scoped(access.RightConnections), Owners: owners, Status: http.StatusAccepted,
			Summary: "Read what a key reaches", Description: "Has the accounts and repositories that the key reaches read again now. The answer comes at once, and reading in connections.get says when it ended. A repeat asks once more.",
			Params: params, Codes: unknown,
		},
		{
			Name: "connections.take_account", Method: http.MethodPost, Path: "/connections/{key}/take-account", Access: scoped(access.RightConnections), Owners: owners,
			Summary: "Serve an account with this key", Description: "Gives the key an account that another key serves, once GitHub has answered that the key reaches it, with the repositories that it reaches there. The other key keeps its other accounts. Where the key serves the account already it stays so. A call that is sent again after somebody gave the account to another key takes it back.",
			Params: params, Request: reflect.TypeFor[wire.TakeAccount](), Response: view, Codes: []errcode.Code{codes.ConnectionUnknown, codes.AccountNotReached},
		},
		{
			Name: "connections.take_over", Method: http.MethodPost, Path: "/connections/take-over", Access: scoped(access.RightConnections), Owners: owners, Status: http.StatusAccepted,
			Summary: "Work with a scale set that manade did not make", Description: "Has manade work from now on with a scale set or a runner group at GitHub that has the name of one of its kinds of job and that it did not make, such as one of an earlier installation. status.get names each under name_taken. manade changes it as if it were its own: a runner group then lets in the repositories that manade serves and no others, a scale set that takes jobs by other words is made anew, and what no kind of job needs any more is deleted. The answer comes at once, and the condition is gone once manade works with it.",
			Request: reflect.TypeFor[wire.TakeOver](), Codes: []errcode.Code{httpwire.CodeInvalidBody, codes.NameNotTaken},
		},
		{
			Name: "connections.take_over_all", Method: http.MethodPost, Path: "/connections/take-over-all", Access: scoped(access.RightConnections), Owners: owners, Status: http.StatusAccepted,
			Summary: "Work with everything that is in the way", Description: "Does what connections.take_over does with each scale set and runner group that status.get names under name_taken now, as after an update from an older manade or with a new store. Take it only where all of them are yours. A runner group that is taken over can hold scale sets that are in the way next, and a call that fails has taken over what came before it, so ask again while status.get names some.",
			Response: reflect.TypeFor[wire.TakenOver](),
		},
	}, []httpwire.Binding{
		bind(o, "connections.take_over_all", func(ctx context.Context, _ httpwire.Call[httpwire.None, httpwire.None, httpwire.None, httpwire.None]) (wire.TakenOver, error) {
			return takeOverAll(ctx, o)
		}),
		bind(o, "connections.take_over", func(ctx context.Context, c httpwire.Call[httpwire.None, httpwire.None, wire.TakeOver, httpwire.None]) (httpwire.None, error) {
			return httpwire.None{}, takeOver(ctx, o, &c.Body)
		}),
		bind(o, "connections.list", func(ctx context.Context, c httpwire.Call[httpwire.None, wire.ConnectionsQuery, httpwire.None, httpwire.None]) (httpwire.List[wire.ConnectionView], error) {
			all, err := views(ctx, o)
			if err != nil {
				return httpwire.List[wire.ConnectionView]{}, err
			}
			all = slices.DeleteFunc(all, func(v wire.ConnectionView) bool {
				return !c.Query.Q.Finds(append([]string{v.Name}, reachedBy(&v)...)...)
			})
			return page(c, "connections.list", all, func(v *wire.ConnectionView) string { return v.Name + "\x00" + string(v.Key) })
		}),
		bind(o, "connections.get", func(ctx context.Context, c httpwire.Call[wire.ConnectionParams, httpwire.None, httpwire.None, httpwire.None]) (wire.ConnectionView, error) {
			return viewOf(ctx, o, c.Params.Key)
		}),
		bind(o, "connections.refresh", func(ctx context.Context, c httpwire.Call[wire.ConnectionParams, httpwire.None, httpwire.None, httpwire.None]) (httpwire.None, error) {
			if _, err := viewOf(ctx, o, c.Params.Key); err != nil {
				return httpwire.None{}, err
			}
			o.GitHub.ReadAgain(string(c.Params.Key))
			return httpwire.None{}, nil
		}),
		bind(o, "connections.take_account", func(ctx context.Context, c httpwire.Call[wire.ConnectionParams, httpwire.None, wire.TakeAccount, httpwire.None]) (wire.ConnectionView, error) {
			if v, err := viewOf(ctx, o, c.Params.Key); err != nil {
				return v, err
			}
			ok, problem, err := o.GitHub.TakeAccount(ctx, actor(ctx), string(c.Params.Key), int64(c.Body.Account))
			if err != nil {
				return wire.ConnectionView{}, err
			}
			if !ok {
				return wire.ConnectionView{}, &httpwire.Error{Code: codes.AccountNotReached, Message: "the key does not reach this account", Detail: codes.NotReached{Problem: problem}}
			}
			return viewOf(ctx, o, c.Params.Key)
		}),
	}
}

// takeOver has the pool work with what t names, and the journal say who asked for it.
func takeOver(ctx context.Context, o *Options, t *wire.TakeOver) error {
	snap := o.Pool.Snapshot()
	for i := range snap.Scopes {
		sc := &snap.Scopes[i]
		at := slices.IndexFunc(sc.Taken, func(n pool.TakenName) bool {
			return n.Profile == string(t.Profile) && n.ID == int64(t.Number) && status.KindOf(&n) == string(t.Kind)
		})
		if at < 0 || status.PlaceOf(sc.Scope) != string(t.Place) {
			continue
		}
		if ok, err := takeIt(ctx, o, sc, &sc.Taken[at]); err != nil || ok {
			return err
		}
	}
	return &httpwire.Error{Code: codes.NameNotTaken, Message: "nothing of this number is in the way there"}
}

// takeOverAll does it with everything that is in the way now, and counts it.
func takeOverAll(ctx context.Context, o *Options) (out wire.TakenOver, err error) {
	snap := o.Pool.Snapshot()
	for i := range snap.Scopes {
		sc := &snap.Scopes[i]
		for _, n := range slices.Clone(sc.Taken) {
			ok, err := takeIt(ctx, o, sc, &n)
			if err != nil {
				return out, err
			}
			if ok {
				out.Count++
			}
		}
	}
	return out, nil
}

// takeIt has the pool work with n, which is in the way at sc, and reports whether it does.
func takeIt(ctx context.Context, o *Options, sc *pool.ScopeStatus, n *pool.TakenName) (bool, error) {
	return o.Pool.TakeOver(sc.Scope, n, func(id int, group int64) error {
		return o.Store.TakeOver(ctx, actor(ctx), &store.ScaleSet{EnsuredAt: time.Now(), Scope: sc.Scope, Profile: n.Profile, ID: id, Group: group}, sc.Name)
	})
}

// reachedBy are the accounts that a key serves or reaches, by name.
func reachedBy(v *wire.ConnectionView) (names []string) {
	for i := range v.Accounts {
		names = append(names, v.Accounts[i].Name)
	}
	for i := range v.AlsoReaches {
		names = append(names, v.AlsoReaches[i].Name)
	}
	return names
}

func viewOf(ctx context.Context, o *Options, key wire.ConnectionKey) (wire.ConnectionView, error) {
	all, err := views(ctx, o)
	if err != nil {
		return wire.ConnectionView{}, err
	}
	i := slices.IndexFunc(all, func(v wire.ConnectionView) bool { return v.Key == key })
	if i < 0 {
		return wire.ConnectionView{}, &httpwire.Error{Code: codes.ConnectionUnknown, Message: "there is no key for GitHub of this name"}
	}
	return all[i], nil
}

func views(ctx context.Context, o *Options) ([]wire.ConnectionView, error) {
	known, err := o.Store.Connections(ctx)
	if err != nil {
		return nil, err
	}
	out, serves := make([]wire.ConnectionView, len(known.Credentials)), map[int64]string{}
	for _, a := range known.Accounts {
		serves[a.ID] = a.Credential
	}
	for i := range known.Credentials {
		out[i] = view(&known.Credentials[i], &known, serves)
		if asked, ended := o.GitHub.Reading(known.Credentials[i].Key); !asked.IsZero() {
			out[i].Reading = &wire.Reading{AskedAt: asked, EndedAt: ended}
		}
	}
	return saw(o, listConnections, out), nil
}

func view(c *store.Credential, known *store.Connections, serves map[int64]string) wire.ConnectionView {
	v := wire.ConnectionView{
		Key: wire.ConnectionKey(c.Key), Name: c.Name, Kind: wire.ConnectionKind(c.Kind), Version: forgewire.VersionOf(c.Binding).String(), Problem: c.Problem,
		Accounts: []wire.ConnectionAccount{}, AlsoReaches: []wire.ReachedAccount{},
	}
	for i := range known.Accounts {
		if a := &known.Accounts[i]; a.Credential == c.Key {
			v.Accounts = append(v.Accounts, wire.ConnectionAccount{ID: wire.GitHubID(a.ID), Name: a.Name, Organization: a.Organization, Missing: a.Missing, Problem: a.Problem, ReadAt: a.ReadAt})
		}
	}
	for i := range known.Also {
		if a := &known.Also[i]; a.Credential == c.Key {
			v.AlsoReaches = append(v.AlsoReaches, wire.ReachedAccount{ID: wire.GitHubID(a.ID), Name: a.Name, Organization: a.Organization, Missing: a.Missing, Problem: a.Problem, Connection: wire.ConnectionKey(serves[a.ID])})
		}
	}
	return v
}
