package main

import (
	"context"
	"errors"
	"maps"
	"net/http"
	"reflect"
	"sync/atomic"
	"time"

	"github.com/cplieger/forgeapi/v3"
	"github.com/cplieger/forgeapi/v3/creds"
	"github.com/cplieger/manade/internal/accounts"
	"github.com/cplieger/manade/internal/config"
	"github.com/cplieger/manade/internal/github"
	"github.com/cplieger/manade/internal/pool"
	"github.com/cplieger/manade/internal/serving"
	"github.com/cplieger/manade/internal/settings"
	"github.com/cplieger/manade/internal/store"
)

const (
	// readAccountsEvery is how often what the keys reach is read again, and
	// readAccountsRetry how soon where the store failed.
	readAccountsEvery, readAccountsRetry = 10 * time.Minute, time.Minute
	// custodyWait bounds the wait for the keys' last saves at the end.
	custodyWait = 10 * time.Second
)

// accountsSide keeps the pool's settings in step with GitHub: it reads what each
// key reaches, and works out whom the pool serves and under which key.
type accountsSide struct {
	r       *cpRun
	store   *store.Store
	set     *config.Settings
	custody *creds.Custody
	reader  *accounts.Reader
	tr      http.RoundTripper
	// places are those of the last reading. The pool asks for one also where
	// nothing it serves changed.
	places atomic.Pointer[serving.Places]
	// sides holds the pool's side of each key in use.
	sides map[keyText]*pool.GitHub
	last  *served
	again chan struct{}
	// stopped names the profiles a rule stops.
	stopped map[string]bool
	conn    forgeapi.Connection
	opts    []forgeapi.Option
}

// keyText is a key with one text: a new text has a new binding.
type keyText struct {
	key     string
	binding int64
}

// served is what the pool serves at GitHub, and the side of each account.
type served struct {
	sides  map[int64]*pool.GitHub
	scopes []config.Scope
	repos  []config.Repo
}

func newAccountsSide(r *cpRun, st *store.Store, secrets *settings.Secrets, set *config.Settings) (*accountsSide, error) {
	tr, err := github.NewTransport(r.cfg.Proxy)
	if err != nil {
		return nil, err
	}
	a := &accountsSide{
		r: r, store: st, set: set, custody: creds.NewCustody(accounts.Keeper{Store: st, Secrets: secrets}), tr: tr,
		sides: map[keyText]*pool.GitHub{}, again: make(chan struct{}, 1), stopped: stoppedBy(set, r.log),
	}
	a.conn, a.opts = connect(r.cfg.Proxy, r.log)
	a.reader = accounts.NewReader(&accounts.Options{Store: st, Custody: a.custody, Next: a.next, Log: r.log, Connection: a.conn, Options: a.opts})
	return a, nil
}

// next answers whom the pool serves, of the rows before and every repository
// known.
func (a *accountsSide) next(before []serving.Row, known []serving.Repository) []serving.Row {
	return serving.Next(before, a.set, known, time.Now().UTC().Truncate(time.Millisecond))
}

// first answers the pool's settings by what the store kept from the last start,
// before anything is read.
func (a *accountsSide) first(ctx context.Context) (*pool.Settings, error) {
	if err := a.store.Reserve(ctx, a.next); err != nil {
		return nil, err
	}
	s, _, err := a.settings(ctx)
	return s, err
}

// run reads GitHub at once, every readAccountsEvery and when readAgain asks, and
// hands apply the pool's settings where they changed, until ctx ends.
func (a *accountsSide) run(ctx context.Context, apply func(*pool.Settings)) {
	for ctx.Err() == nil {
		next := readAccountsEvery
		if err := a.read(ctx, apply); err != nil && ctx.Err() == nil {
			a.r.log.Error("The store failed while the accounts at GitHub were read, so they are read again in a minute", "error", err)
			next = readAccountsRetry
		}
		t := time.NewTimer(next)
		select {
		case <-ctx.Done():
		case <-t.C:
		case <-a.again:
		}
		t.Stop()
	}
}

// read reads each key, and what each changed goes to apply before the next.
func (a *accountsSide) read(ctx context.Context, apply func(*pool.Settings)) error {
	keys, err := a.store.Credentials(ctx)
	err = errors.Join(err, a.publish(ctx, apply))
	for i := range keys {
		err = errors.Join(err, a.reader.Read(ctx, &keys[i]), a.publish(ctx, apply))
	}
	return err
}

func (a *accountsSide) publish(ctx context.Context, apply func(*pool.Settings)) error {
	s, changed, err := a.settings(ctx)
	if err == nil && changed {
		a.r.log.Info("What the pool serves at GitHub changed", "accounts", len(s.Sides), "repositories", len(s.Config.Repos))
		apply(s)
	}
	return err
}

// readAgain asks for a reading now.
func (a *accountsSide) readAgain() {
	select {
	case a.again <- struct{}{}:
	default:
	}
}

// settings answers the pool's settings by what the store holds, and whether they
// differ from those it answered last.
func (a *accountsSide) settings(ctx context.Context) (s *pool.Settings, changed bool, err error) {
	known, err := a.store.GitHub(ctx)
	if err != nil {
		return nil, false, err
	}
	list := make([]serving.Account, len(known.Accounts))
	for i := range known.Accounts {
		list[i] = known.Accounts[i].Account
	}
	places := serving.NewPlaces(list, known.Repositories, a.set.Pool.Name)
	now := &served{}
	if now.sides, err = a.sidesOf(ctx, &known); err != nil {
		return nil, false, err
	}
	now.scopes, now.repos = places.Serve(known.Serves, a.set)
	a.places.Store(places)
	changed = a.last == nil || !maps.Equal(a.last.sides, now.sides) || !reflect.DeepEqual(a.last.scopes, now.scopes) || !reflect.DeepEqual(a.last.repos, now.repos)
	if s, err = poolSettings(a.set, now, 1, a.stopped); err != nil {
		return nil, false, err
	}
	a.last = now
	s.Place = func(key string) (config.Scope, bool) { return a.places.Load().Scope(key) }
	return s, changed, nil
}

// sidesOf answers the pool's side of each account, none for an account whose key
// is gone or has no text any more. The side of a key stays the same for as long
// as its text does, so the pool keeps its sessions.
func (a *accountsSide) sidesOf(ctx context.Context, known *store.GitHub) (map[int64]*pool.GitHub, error) {
	byKey, held := map[string]*pool.GitHub{}, map[keyText]*pool.GitHub{}
	for i := range known.Credentials {
		c := &known.Credentials[i]
		at := keyText{c.Key, c.Binding}
		side := a.sides[at]
		if side == nil {
			key, err := a.key(ctx, c)
			if accounts.NeedsReconnect(err) {
				continue // a reading writes that down
			}
			if err != nil {
				return nil, err
			}
			rest := github.NewREST(key, a.tr, a.r.metrics, a.r.log)
			side = &pool.GitHub{ScaleSets: github.NewScaleSets(key, a.tr, rest, version), REST: rest, Sweep: github.NewSweep(rest)}
		}
		byKey[c.Key], held[at] = side, side
	}
	a.sides = held
	out := map[int64]*pool.GitHub{}
	for i := range known.Accounts {
		if side := byKey[known.Accounts[i].Credential]; side != nil {
			out[known.Accounts[i].ID] = side
		}
	}
	return out, nil
}

// key is c for GitHub. It reads the store and sends nothing.
func (a *accountsSide) key(ctx context.Context, c *store.Credential) (*github.Key, error) {
	k := &github.Key{Connection: a.conn, Options: a.opts}
	var err error
	if c.Kind == store.CredentialApp {
		k.App, err = a.custody.AppKey(ctx, a.conn, c.Key, c.Binding, a.opts...)
		return k, err
	}
	src, err := a.custody.Source(a.conn, c.Key, c.Binding, a.opts...)
	if err != nil {
		return nil, err
	}
	_, _, err = src.StoredToken(ctx)
	k.Token = src
	return k, err
}

// close ends the keys' use of the store.
func (a *accountsSide) close(ctx context.Context) {
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), custodyWait)
	defer cancel()
	if err := a.custody.Shutdown(ctx); err != nil {
		a.r.log.Error("A key for GitHub was not saved to the end, so it may have to be connected again", "error", err)
	}
}
