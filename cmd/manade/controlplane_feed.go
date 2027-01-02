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

	"github.com/cplieger/forgeapi/forgewire"
	"github.com/cplieger/forgeapi/v3"
	"github.com/cplieger/forgeapi/v3/creds"
	"github.com/cplieger/forgeapi/v3/github/apps"
	"github.com/cplieger/go/core/masked"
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
	// accountsLease is how long run may take for one step, far longer than the limits
	// of a step's requests allow: past it, run hangs.
	accountsLease = time.Hour
	// custodyWait bounds the wait for the keys' last saves at the end.
	custodyWait = 10 * time.Second
	// runWait bounds the wait for the pool to run by new settings, which can be as
	// long as the calls its hosts are answering.
	runWait = 10 * time.Second
	// takeWait bounds what a call waits for GitHub to show that a key reaches an
	// account.
	takeWait = 40 * time.Second
)

// feed keeps the pool in step with the settings and with GitHub: it reads what each
// key reaches, and works out whom the pool serves and under which key.
type feed struct {
	r       *cpRun
	store   *store.Store
	custody *creds.Custody
	keeper  accounts.Keeper
	// connector checks and saves a key that somebody connects.
	connector *forgewire.Connector
	reader    *accounts.Reader
	tr        http.RoundTripper
	// places are those of the last reading. The pool asks for one also where
	// nothing it serves changed.
	places atomic.Pointer[serving.Places]
	// beat is when run last went on, nil before it began.
	beat atomic.Pointer[time.Time]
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
	// readings are the readings of a key that somebody asked for, by key.
	readings map[string]reading
}

// reading is one that somebody asked for: when, and when it ended, zero before.
type reading struct{ asked, ended time.Time }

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
	// confirmed is false while nobody has looked at the settings: then the pool gets no key,
	// so it lets running jobs end, starts none and leaves GitHub as it is.
	confirmed bool
}

func newFeed(r *cpRun, st *store.Store, secrets *settings.Secrets) (*feed, error) {
	conn, opts, err := connect(r.cfg.Proxy, r.log)
	if err != nil {
		return nil, err
	}
	keeper := accounts.Keeper{Store: st, Secrets: secrets}
	a := &feed{
		r: r, store: st, keeper: keeper, custody: creds.NewCustody(keeper), tr: github.NewTransport(r.cfg.Proxy), conn: conn, opts: opts,
		readings: map[string]reading{}, sides: map[keyText]*pool.GitHub{}, again: make(chan struct{}, 1), settled: make(chan struct{}, 1),
	}
	if a.connector, err = forgewire.New(forgewire.Config{Custody: a.custody, ClientOptions: a.opts, Logger: r.log, Apps: true}); err != nil {
		return nil, err
	}
	a.reader = accounts.NewReader(&accounts.Options{Store: st, Custody: a.custody, Log: r.log, Connection: a.conn, Options: a.opts, Step: a.goesOn, Failed: func() { r.metrics.GitHubError(github.OpAccount) }})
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

// run reads GitHub at once, every readAccountsEvery and when signal asks, and
// gives the pool what changed, until ctx ends.
func (a *feed) run(ctx context.Context) {
	a.goesOn()
	for ctx.Err() == nil {
		next := readAccountsEvery
		if err := a.read(ctx); err != nil && ctx.Err() == nil {
			a.r.log.Error("accounts.reading.store_failed", "detail", "the accounts at GitHub are read again in a minute", "error", err)
			next = readAccountsRetry
		}
		a.wait(ctx, next)
	}
}

// named reports that a machine or a kind of job has that name.
func (a *feed) named(name string) bool {
	c := a.config.Load()
	return c != nil && (slices.ContainsFunc(c.Hosts, func(h config.Host) bool { return h.Name == name }) ||
		slices.ContainsFunc(c.Profiles, func(p config.Profile) bool { return p.Name == name }))
}

// goesOn renews run's lease.
func (a *feed) goesOn() {
	now := time.Now()
	a.beat.Store(&now)
}

// Healthy reports false once run has hung for longer than accountsLease.
func (a *feed) Healthy() bool {
	at := a.beat.Load()
	return at == nil || time.Since(*at) <= accountsLease
}

// wait returns once the next reading is due, and saves meanwhile what has ended.
func (a *feed) wait(ctx context.Context, next time.Duration) {
	due := time.NewTimer(next)
	defer due.Stop()
	for {
		var retry <-chan time.Time
		if err := a.settle(ctx); err != nil && ctx.Err() == nil {
			a.r.log.Error("repository.leaving.store_failed", "detail", "it is tried again in a minute", "error", err)
			retry = time.After(readAccountsRetry)
		}
		a.goesOn()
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
	if e.turn != a.turn || len(e.ran)+len(e.gone) == 0 || !a.last.confirmed { // without a key everything counts as gone
		return false, nil
	}
	if err := a.store.Settle(ctx, e.ran, e.gone, time.Now()); err != nil {
		return false, err
	}
	a.endedMu.Lock()
	a.ended = ended{}
	a.endedMu.Unlock()
	for _, o := range e.ran {
		a.r.log.Info("repository.leaving.jobs_ended", "detail", "GitHub takes the repository out of the profile now", "repository", a.nameOf(&o), "profile", o.Profile)
	}
	for _, o := range e.gone {
		a.r.log.Info("repository.leaving.finished", "repository", a.nameOf(&o), "profile", o.Profile)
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
		began := time.Now()
		if fault = a.readKey(ctx, keys[i].Key); fault == nil {
			a.noteReading(keys[i].Key, began)
		}
		_, late := a.publish(ctx)
		err = errors.Join(err, fault, late)
	}
	return err
}

// readKey reads the key named key as it is now: it can have another text since read
// listed them.
func (a *feed) readKey(ctx context.Context, key string) error {
	c, found, err := a.store.Credential(ctx, key)
	if err != nil || !found {
		return err
	}
	return a.reader.Read(ctx, &c)
}

// noteReading ends the reading of key that somebody asked for before began.
func (a *feed) noteReading(key string, began time.Time) {
	a.endedMu.Lock()
	defer a.endedMu.Unlock()
	if r, ok := a.readings[key]; ok && r.ended.IsZero() && !r.asked.After(began) {
		a.readings[key] = reading{asked: r.asked, ended: time.Now()}
	}
}

// Connection answers GitHub, with no credential.
func (a *feed) Connection() forgeapi.Connection { return a.conn }

// Connector answers what checks and saves a key that somebody connects.
func (a *feed) Connector() *forgewire.Connector { return a.connector }

// FetchApp turns code, which GitHub's form for an App has given, into the App and its key.
func (a *feed) FetchApp(ctx context.Context, code masked.Secret) (apps.Manifest, error) {
	conn := a.conn
	conn.Anonymous = true // the code is the credential
	c, err := forgeapi.Open(ctx, conn, a.opts...)
	if err != nil {
		return apps.Manifest{}, err
	}
	return apps.ConvertManifest(ctx, c, code)
}

// SaveConnection saves the key that s holds, called name, for by.
func (a *feed) SaveConnection(ctx context.Context, by *store.Actor, s *forgewire.Saving, name string) error {
	return a.keeper.SaveConnection(ctx, by, s, name)
}

// RemoveConnection removes the key that r names, for by, and the pool's side of it.
func (a *feed) RemoveConnection(ctx context.Context, by *store.Actor, r *forgewire.Removing) error {
	if err := a.keeper.RemoveConnection(ctx, by, r); err != nil {
		return err
	}
	a.endedMu.Lock()
	delete(a.readings, r.Key)
	a.endedMu.Unlock()
	a.signal() // the next reading publishes first
	return nil
}

// TakeAccount has the key named key serve account number in the place of another one, for
// by, and reports whether it reaches the account now, or the problem.
func (a *feed) TakeAccount(ctx context.Context, by *store.Actor, key string, number int64) (ok bool, problem string, err error) {
	ctx, cancel := context.WithTimeout(ctx, takeWait)
	defer cancel()
	c, found, err := a.store.Credential(ctx, key)
	if err != nil || !found {
		return false, "", err
	}
	ok, problem, err = a.reader.Take(ctx, by, &c, number)
	a.ReadAgain(key) // which gives the pool what changed first
	return ok, problem, err
}

// ReadAgain has what key reaches read now.
func (a *feed) ReadAgain(key string) {
	a.endedMu.Lock()
	a.readings[key] = reading{asked: time.Now()}
	a.endedMu.Unlock()
	a.signal()
}

// Reading answers when somebody asked for what key reaches last, and when that ended.
func (a *feed) Reading(key string) (asked, ended time.Time) {
	a.endedMu.Lock()
	defer a.endedMu.Unlock()
	r := a.readings[key]
	return r.asked, r.ended
}

// runs gives the pool the settings as they are now where it has them not yet, and
// reports whether it runs by them. It waits for that, but not for long.
func (a *feed) runs(ctx context.Context) bool {
	done, err := a.publish(ctx)
	if err != nil {
		a.signal() // which publishes again
		return false
	}
	ctx, cancel := context.WithTimeout(ctx, runWait)
	defer cancel()
	select {
	case <-done:
		return true
	case <-ctx.Done():
		return false
	}
}

// follow gives the pool each change of the settings that a call saves, until stop.
func (a *feed) follow(ctx context.Context) (stop func()) {
	return a.store.DB().OnSaved(func(changes []sqlitestore.Change) {
		if !slices.ContainsFunc(changes, func(c sqlitestore.Change) bool { return strings.HasPrefix(c.Kind, "settings.") }) {
			return
		}
		if _, err := a.publish(ctx); err != nil && ctx.Err() == nil {
			a.r.log.Error("pool.settings.read_failed", "detail", "the change is read again", "error", err)
			a.signal() // which publishes again
		}
	})
}

// publish gives the pool its settings where they changed, and answers what closes
// once it runs by them.
func (a *feed) publish(ctx context.Context) (<-chan struct{}, error) {
	a.mu.Lock()
	defer a.mu.Unlock()
	var was []config.Scope
	if a.last != nil {
		was = a.last.scopes
	}
	s, changed, err := a.settings(ctx)
	if err != nil {
		return nil, err
	}
	if changed {
		for _, sc := range reinstalled(was, s.Config.Scopes) {
			a.r.log.Info("connection.installation.changed", "detail", "the GitHub App was installed there anew, and manade goes on with that", "account", sc.Owner, "installation", sc.InstallationID)
		}
		a.turn++
		s.Turn = a.turn
		a.running = a.apply(s)
		a.r.log.Info("pool.settings.taken_over", "revision", s.Revision, "accounts", len(s.Sides), "repositories", len(s.Config.Repos))
	}
	return a.running, nil
}

// reinstalled answers one place of each account whose App has another installation in now
// than in was.
func reinstalled(was, now []config.Scope) (out []config.Scope) {
	before := map[int64]int64{}
	for i := range was {
		before[was[i].Account] = was[i].InstallationID
	}
	for i := range now {
		if sc := &now[i]; before[sc.Account] != 0 && sc.InstallationID != 0 && before[sc.Account] != sc.InstallationID {
			out = append(out, *sc)
			before[sc.Account] = 0 // once
		}
	}
	return out
}

// signal asks for a reading of every key now.
func (a *feed) signal() {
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
	now := &served{revision: known.Settings.Revision, confirmed: !known.Settings.Held}
	if now.sides, err = a.sidesOf(ctx, &known); err != nil {
		return nil, false, err
	}
	if !now.confirmed {
		now.sides = nil
	}
	now.scopes, now.repos = places.Serve(known.Serves, set)
	now.out = places.Out(known.Serves)
	a.places.Store(places)
	if a.last == nil || a.last.revision != now.revision {
		a.r.level.Set(set.Log.Level.Slog())
		a.r.form.Set(set.Log.Format.Slog())
		a.stopped = stoppedBy(known.Settings, a.r.log)
	}
	changed = a.last == nil || a.last.revision != now.revision || a.last.confirmed != now.confirmed || !maps.Equal(a.last.sides, now.sides) || !reflect.DeepEqual(a.last.scopes, now.scopes) || !reflect.DeepEqual(a.last.repos, now.repos) || !slices.Equal(a.last.out, now.out)
	if s, err = poolSettings(set, now, a.stopped); err != nil {
		return nil, false, err
	}
	a.last = now
	a.config.Store(s.Config)
	s.Identity = map[string]string{}
	for i := range s.Config.Hosts {
		name := s.Config.Hosts[i].Name
		s.Identity[name] = known.Born[store.Entry(config.HostPath(name))]
	}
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
	a.connector.Close()
	if err := a.custody.Shutdown(ctx); err != nil {
		a.r.log.Error("connection.key.save_failed", "detail", "the key may have to be connected again", "error", err)
	}
}
