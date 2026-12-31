// Package api is manade's product API: what a person, their page and a program can do.
package api

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"log/slog"
	"slices"
	"strconv"
	"time"

	"github.com/cplieger/access"
	"github.com/cplieger/access/accesswire"
	"github.com/cplieger/go/httpserver/v3"
	"github.com/cplieger/go/httpwire"
	"github.com/cplieger/go/storewire/backupapi"
	"github.com/cplieger/go/storewire/settingsapi"
	"github.com/cplieger/manade/internal/codes"
	"github.com/cplieger/manade/internal/settings"
	"github.com/cplieger/manade/internal/signin"
	"github.com/cplieger/manade/internal/store"
)

// prefix is where the API stands on its ports.
const prefix = "/api"

// Options is what the calls act on.
type Options struct {
	People *signin.Service
	// Store may have a Fault. Every call that needs it answers that then, and nothing else
	// of what follows but Backups is asked.
	Store *store.Store
	// Secrets are those of the key file: a call sent again after a restart is known by
	// them.
	Secrets *settings.Secrets
	// GitHub is nil where Store has a Fault, and for a table that nobody calls.
	GitHub  GitHub
	Pool    Pool
	Joining Joining
	// Status is what is wrong now.
	Status  Status
	Backups *backupapi.Calls
	// Started is when this build, Version, has begun.
	Started time.Time
	Version string
	// Log is nil for slog.Default().
	Log *slog.Logger
	// seen is what New sets.
	seen *seen
	// KeyRate is how fast one key may call, zero for httpserver's own.
	KeyRate httpserver.KeyedRate
}

// Table answers the table of the calls, the options httpwire.New needs beside the
// document, and who admits. cmd/wiregen makes the document from the table.
func Table(o *Options) (*httpwire.Table, []httpwire.Binding, []httpwire.Option, *accesswire.Guard, error) {
	log := cmp.Or(o.Log, slog.Default())
	guard, err := accesswire.New(accesswire.Config{Accounts: o.People.Service, Audit: signin.Audit(log), Logger: o.Log})
	if err != nil {
		return nil, nil, nil, nil, fmt.Errorf("api: %w", err)
	}
	rate, err := httpserver.NewKeyedRateLimiter(o.KeyRate)
	if err != nil {
		return nil, nil, nil, nil, fmt.Errorf("api: %w", err)
	}
	people, err1 := guard.Routes(accesswire.RoutesConfig{Catalog: codes.Catalog, KeyRate: rate, Prefix: prefix})
	sections, err2 := settingsapi.Adapter(settingsSet(o))
	keys, err3 := connector(o)
	if err := errors.Join(err1, err2, err3); err != nil {
		return nil, nil, nil, nil, fmt.Errorf("api: %w", err)
	}
	self := httpwire.DescriptionAdapter()
	t := &httpwire.Table{
		Prefix: prefix, Catalog: codes.Catalog, Schemes: guard.Schemes(), Lists: scoped(access.RightView),
		Areas: []httpwire.Area{
			{Name: "hosts", Description: "The machines that run the jobs, and the codes that they join with."},
			{Name: "profiles", Description: "The kinds of job: what a job runs in, how much it gets, where it may run and for whom."},
			{Name: "accounts", Description: "The people and organizations at GitHub whose repositories manade serves, all of them or the chosen ones."},
			{Name: "repositories", Description: "The repositories at GitHub whose jobs manade runs or could run."},
			{Name: "status", Description: "What is wrong now, and what manade does."},
			{Name: "jobs", Description: "The jobs that run or wait, why they wait, and ending one."},
			{Name: "runs", Description: "The jobs that have ended, and what failed ones left."},
			{Name: "stats", Description: "The finished jobs counted: by day for charts, and by job."},
			{Name: "journal", Description: "Who did what to manade, and what it did by itself."},
			{Name: listConnections, Description: "The keys for GitHub, a GitHub App or a personal access token each, and the accounts they serve."},
		},
		Adapters: []httpwire.AdapterUse{use(people, true, waits), use(sections, false, nil), use(o.Backups.Adapter(), false, nil), use(keys, false, []string{"detect", "device"}), use(&self, false, nil)},
	}
	var bindings []httpwire.Binding
	for _, part := range []func(*Options) ([]httpwire.Endpoint, []httpwire.Binding){hosts, hostHistory, profiles, atGitHub, repositories, connections, appForms, jobs, runs, counted, state} {
		rows, own := part(o)
		t.Endpoints, bindings = append(t.Endpoints, rows...), append(bindings, own...)
	}
	return t, bindings, []httpwire.Option{
		httpwire.WithGuard(guard), httpwire.WithKeyRate(rate), httpwire.WithLogger(log),
		httpwire.WithCursorOwner(func(p httpwire.Principal) string { return cmp.Or(p.Hint(), p.Credential()) }),
	}, guard, nil
}

// bind is httpwire.Bind for a call that needs the store: without it none answers from
// what manade has in memory, since an empty list would say that there is nothing.
func bind[P, Q, B, H, R any](o *Options, name string, do httpwire.Handler[P, Q, B, H, R]) httpwire.Binding {
	return httpwire.Bind(name, func(ctx context.Context, c httpwire.Call[P, Q, B, H]) (R, error) {
		if err := o.Store.Fault(); err != nil {
			var none R
			return none, err
		}
		return do(ctx, c)
	})
}

// waits are the parts of the sign-in that need the address people reach manade at, or
// a login service. No setting holds either yet.
var waits = []string{"oidc", "sso", "passkey", "second_passkey", "set_passkey", "passkeys", "webauthn", "well_known"}

// use mounts every row of a but those that have one of skip among the words of their
// name.
func use(a *httpwire.Adapter, admits bool, skip []string) httpwire.AdapterUse {
	u := httpwire.AdapterUse{Adapter: a, Admits: admits}
	for i := range a.Endpoints {
		name := a.Endpoints[i].Name
		if slices.ContainsFunc(skip, func(word string) bool { return slices.Contains(words(name), word) }) {
			u.Skip = append(u.Skip, name)
		} else {
			u.Mount = append(u.Mount, name)
		}
	}
	return u
}

// fieldName is the field of a request, or of a row in a file, that names the thing.
const fieldName = "name"

// may reports whether whoever makes the call has right.
func may(ctx context.Context, right string) bool {
	p, ok := accesswire.Principal(ctx)
	return ok && p.May(right)
}

// who is what the history calls whoever makes the call.
func who(ctx context.Context) string {
	p, ok := accesswire.Principal(ctx)
	switch {
	case !ok || p.User == nil:
		return ""
	case p.IsAPIKey():
		return p.User.Username + " (" + cmp.Or(p.KeyLabel, "API key") + ")"
	}
	return p.User.Username
}

// actor is whoever makes the call, for the journal.
func actor(ctx context.Context) *store.Actor {
	p, ok := accesswire.Principal(ctx)
	if !ok || p.User == nil {
		return &store.Actor{}
	}
	a := &store.Actor{Kind: store.ActorPerson, ID: strconv.FormatInt(p.User.ID, 10), Name: who(ctx)}
	if p.IsAPIKey() {
		a.Kind = store.ActorKey
	}
	return a
}

// everybody are the ways to sign in that a call takes which people and programs may
// both make.
var everybody = []string{accesswire.SchemeSession, accesswire.SchemeKey}

func scoped(right string) httpwire.Access {
	return httpwire.Access{Class: httpwire.Scoped, Scope: right, Schemes: everybody}
}

// confirmed is for a key with right, and for the owner once they have just signed in in full.
func confirmed(right string) httpwire.Access {
	return httpwire.Access{Class: httpwire.Scoped, Scope: right, RecentAuth: httpwire.RecentFullSignIn, Schemes: everybody}
}

// byPerson is for the owner once they have just signed in in full, and for no key.
func byPerson(right string) httpwire.Access {
	return httpwire.Access{Class: httpwire.Session, Scope: right, PersonOnly: true, RecentAuth: httpwire.RecentFullSignIn, Schemes: []string{accesswire.SchemeSession}}
}
