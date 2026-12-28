package main

import (
	"context"
	"errors"
	"maps"
	"net/http"
	"reflect"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/cplieger/forgeapi/v3"
	"github.com/cplieger/forgeapi/v3/creds"
	"github.com/cplieger/go/sqlitestore"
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
	// saveWait bounds the wait of a save for the pool to run by it, which can be
	// as long as the calls its hosts are answering.
	saveWait = 10 * time.Second
)

// feed keeps the pool in step with the settings and with GitHub: it reads what each
// key reaches, and works out whom the pool serves and under which key.
type feed struct {
	r       *cpRun
	store   *store.Store
	custody *creds.Custody
	reader  *accounts.Reader
	tr      http.RoundTripper
	// places are those of the last reading. The pool asks for one also where
	// nothing it serves changed.
	places atomic.Pointer[serving.Places]
	// apply hands the pool its settings and answers what closes once it runs by
	// them; set before run and save.
	apply func(*pool.Settings) <-chan struct{}
	// config is what the pool was given last.
	config atomic.Pointer[config.Config]
	again  chan struct{}
	// settled asks for ended to be saved.
	settled chan struct{}
	conn    forgeapi.Connection
	opts    []forgeapi.Option
	// mu guards the rest: a save publishes beside a reading. endedMu guards ended,
	// which the pool hands over while a publish waits for the store.
	mu, endedMu sync.Mutex
	// sides holds the pool's side of each key in use.
	sides map[keyText]*pool.GitHub
	last  *served
	// running closes once the pool runs by last.
	running <-chan struct{}
	// stopped is what the settings of last's revision stop.
	stopped stops
	// turn counts what the pool was given, and ended is what it has read since of
	// repositories that leave.
	turn  uint64
	ended ended
}

// ended is what the pool hands to Settle.
type ended struct {
	ran, gone []serving.Out
	turn      uint64
}

// keyText is a key with one text: a new text has a new binding.
type keyText struct {
	key     string
	binding int64
}

// served is what the pool serves at GitHub, and the side of each account, under
// one revision of the settings.
type served struct {
	sides    map[int64]*pool.GitHub
	scopes   []config.Scope
	repos    []config.Repo
	out      []serving.Out
	revision uint64
}

func newFeed(r *cpRun, st *store.Store, secrets *settings.Secrets) (*feed, error) {
	tr, err := github.NewTransport(r.cfg.Proxy)
	if err != nil {
		return nil, err
	}
	a := &feed{
		r: r, store: st, custody: creds.NewCustody(accounts.Keeper{Store: st, Secrets: secrets}), tr: tr,
		sides: map[keyText]*pool.GitHub{}, again: make(chan struct{}, 1), settled: make(chan struct{}, 1),
	}
	a.conn, a.opts = connect(r.cfg.Proxy, r.log)
	a.reader = accounts.NewReader(&accounts.Options{Store: st, Custody: a.custody, Log: r.log, Connection: a.conn, Options: a.opts})
	return a, nil
}

// first answers the pool's settings by what the store kept from the last start,
// before anything is read.
func (a *feed) first(ctx context.Context) (*pool.Settings, error) {
	if err := a.store.Serve(ctx); err != nil {
		return nil, err
	}
	begun := make(chan struct{})
	close(begun)
	a.running = begun
	s, _, err := a.settings(ctx)
	return s, err
}

// run reads GitHub at once, every readAccountsEvery and when readAgain asks, and
// gives the pool what changed, until ctx ends.
func (a *feed) run(ctx context.Context) {
	for ctx.Err() == nil {
		next := readAccountsEvery
		if err := a.read(ctx); err != nil && ctx.Err() == nil {
			a.r.log.Error("The store failed while the accounts at GitHub were read, so they are read again in a minute", "error", err)
			next = readAccountsRetry
		}
		a.wait(ctx, next)
	}
}

// wait returns once the next reading is due, and saves meanwhile what has ended.
func (a *feed) wait(ctx context.Context, next time.Duration) {
	due := time.NewTimer(next)
	defer due.Stop()
	for {
		var retry <-chan time.Time
		if err := a.settle(ctx); err != nil && ctx.Err() == nil {
			a.r.log.Error("The store failed while the end of a repository's jobs was saved, so it is saved again in a minute", "error", err)
			retry = time.After(readAccountsRetry)
		}
		select {
		case <-ctx.Done():
			return
		case <-due.C:
			return
		case <-a.again:
			return
		case <-a.settled:
		case <-retry:
		}
	}
}

// Settle takes what the pool has read, and returns at once: run saves it.
func (a *feed) Settle(turn uint64, ran, gone []serving.Out) {
	a.endedMu.Lock()
	if a.ended.turn != turn {
		a.ended = ended{turn: turn}
	}
	a.ended.ran, a.ended.gone = append(a.ended.ran, ran...), append(a.ended.gone, gone...)
	a.endedMu.Unlock()
	select {
	case a.settled <- struct{}{}:
	default:
	}
}

// settle saves what the pool has read under what it was given last, and gives it
// what follows.
func (a *feed) settle(ctx context.Context) error {
	saved, err := a.saveEnded(ctx)
	if saved {
		_, err = a.publish(ctx)
	}
	return err
}

func (a *feed) saveEnded(ctx context.Context) (saved bool, err error) {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.endedMu.Lock()
	e := a.ended
	a.endedMu.Unlock()
	if e.turn != a.turn || len(e.ran)+len(e.gone) == 0 {
		return false, nil
	}
	if err := a.store.Settle(ctx, e.ran, e.gone, time.Now()); err != nil {
		return false, err
	}
	a.endedMu.Lock()
	a.ended = ended{}
	a.endedMu.Unlock()
	for _, o := range e.ran {
		a.r.log.Info("The last job of a repository that leaves a profile has ended, so GitHub takes it out now", "repository", a.nameOf(&o), "profile", o.Profile)
	}
	for _, o := range e.gone {
		a.r.log.Info("A repository has left a profile", "repository", a.nameOf(&o), "profile", o.Profile)
	}
	return true, nil
}

// nameOf is what a person calls o's repository, or its key where the readings do not
// know it.
func (a *feed) nameOf(o *serving.Out) string {
	key := serving.RepoKey(o.Account, o.Repository)
	if at, ok := a.places.Load().Scope(key); ok {
		return at.Name
	}
	return key
}

// read reads each key, and what each changed goes to the pool before the next.
func (a *feed) read(ctx context.Context) error {
	keys, err := a.store.Credentials(ctx)
	_, fault := a.publish(ctx)
	err = errors.Join(err, fault)
	for i := range keys {
		fault = a.reader.Read(ctx, &keys[i])
		_, late := a.publish(ctx)
		err = errors.Join(err, fault, late)
	}
	return err
}

// save saves c and gives it to the pool. It reports whether the pool runs by it
// already; one that does not yet takes it as soon as it can.
func (a *feed) save(ctx context.Context, c *settings.Change) (running bool, err error) {
	if err := a.store.SaveSettings(ctx, c); err != nil {
		return false, err
	}
	done, fault := a.publish(ctx)
	if fault != nil {
		a.readAgain() // which publishes again
		return false, nil
	}
	ctx, cancel := context.WithTimeout(ctx, saveWait)
	defer cancel()
	select {
	case <-done:
		return true, nil
	case <-ctx.Done():
		return false, nil
	}
}

// follow gives the pool each change of the settings that a call saves, until stop.
func (a *feed) follow(ctx context.Context) (stop func()) {
	return a.store.DB().OnSaved(func(changes []sqlitestore.Change) {
		if !slices.ContainsFunc(changes, func(c sqlitestore.Change) bool { return strings.HasPrefix(c.Kind, "settings.") }) {
			return
		}
		running, err := a.publish(ctx)
		if err != nil {
			if ctx.Err() == nil {
				a.r.log.Error("The store failed while the pool took over a change of the settings, so it is read again", "error", err)
				a.readAgain() // which publishes again
			}
			return
		}
		wait := time.NewTimer(saveWait)
		defer wait.Stop()
		select {
		case <-running:
			a.mu.Lock()
			revision := a.last.revision
			a.mu.Unlock()
			a.r.log.Info("The pool runs by the changed settings", "revision", revision)
		case <-wait.C:
		case <-ctx.Done():
		}
	})
}

// publish gives the pool its settings where they changed, and answers what closes
// once it runs by them.
func (a *feed) publish(ctx context.Context) (<-chan struct{}, error) {
	a.mu.Lock()
	defer a.mu.Unlock()
	s, changed, err := a.settings(ctx)
	if err != nil {
		return nil, err
	}
	if changed {
		a.turn++
		s.Turn = a.turn
		a.r.log.Info("The pool takes over what changed", "revision", s.Revision, "accounts", len(s.Sides), "repositories", len(s.Config.Repos))
		a.running = a.apply(s)
	}
	return a.running, nil
}

// readAgain asks for a reading now.
func (a *feed) readAgain() {
	select {
	case a.again <- struct{}{}:
	default:
	}
}

// settings answers the pool's settings by what the store holds, and whether they
// differ from those it answered last; a.mu is held once run has begun.
func (a *feed) settings(ctx context.Context) (s *pool.Settings, changed bool, err error) {
	known, err := a.store.GitHub(ctx)
	if err != nil {
		return nil, false, err
	}
	list := make([]serving.Account, len(known.Accounts))
	for i := range known.Accounts {
		list[i] = known.Accounts[i].Account
	}
	set := known.Settings.Settings
	places := serving.NewPlaces(list, known.Repositories, set.Pool.Name)
	now := &served{revision: known.Settings.Revision}
	if now.sides, err = a.sidesOf(ctx, &known); err != nil {
		return nil, false, err
	}
	now.scopes, now.repos = places.Serve(known.Serves, set)
	now.out = places.Out(known.Serves)
	a.places.Store(places)
	if a.last == nil || a.last.revision != now.revision {
		a.r.level.Set(set.Log.Level.Slog())
		a.stopped = stoppedBy(known.Settings, a.r.log)
	}
	changed = a.last == nil || a.last.revision != now.revision || !maps.Equal(a.last.sides, now.sides) || !reflect.DeepEqual(a.last.scopes, now.scopes) || !reflect.DeepEqual(a.last.repos, now.repos) || !slices.Equal(a.last.out, now.out)
	if s, err = poolSettings(set, now, a.stopped); err != nil {
		return nil, false, err
	}
	a.last = now
	a.config.Store(s.Config)
	s.Place = func(key string) (config.Scope, bool) { return a.places.Load().Scope(key) }
	return s, changed, nil
}

// sidesOf answers the pool's side of each account, none for an account whose key
// is gone, has no text any more or reaches nothing there. The side of a key stays the same for as long
// as its text does, so the pool keeps its sessions.
func (a *feed) sidesOf(ctx context.Context, known *store.GitHub) (map[int64]*pool.GitHub, error) {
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
		if side := byKey[known.Accounts[i].Credential]; side != nil && known.Accounts[i].Problem != accounts.ProblemNotInstalled {
			out[known.Accounts[i].ID] = side
		}
	}
	return out, nil
}

// key is c for GitHub. It reads the store and sends nothing.
func (a *feed) key(ctx context.Context, c *store.Credential) (*github.Key, error) {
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
func (a *feed) close(ctx context.Context) {
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), custodyWait)
	defer cancel()
	if err := a.custody.Shutdown(ctx); err != nil {
		a.r.log.Error("A key for GitHub was not saved to the end, so it may have to be connected again", "error", err)
	}
}
