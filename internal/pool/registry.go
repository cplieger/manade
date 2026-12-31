package pool

import (
	"cmp"
	"context"
	"errors"
	"log/slog"
	"maps"
	"slices"
	"sync"
	"sync/atomic"
	"time"

	"github.com/cplieger/manade/internal/config"
	"github.com/cplieger/manade/internal/github"
	"github.com/cplieger/manade/internal/hostapi"
	"github.com/cplieger/manade/internal/serving"
)

// HostAPI is one connected host's API.
type HostAPI interface {
	Status(ctx context.Context) (hostapi.Status, error)
	DeliverSection(ctx context.Context, sec *hostapi.Section) (hostapi.SectionAnswer, error)
	LaunchRunner(ctx context.Context, req *hostapi.RunnerRequest) (hostapi.RunnerAnswer, error)
	Runners(ctx context.Context) (hostapi.RunnerList, error)
	DeleteRunner(ctx context.Context, name string, diag bool) ([]byte, error)
	Logs(ctx context.Context, name string, tail int) ([]byte, error)
	PullImage(ctx context.Context, profile string) error
	Probe(ctx context.Context, deadline time.Duration) (hostapi.ProbeReport, error)
	Events(ctx context.Context, fn func(*hostapi.Event)) error
}

// Links answers the API of each connected host by its settings name, and
// false while the host has no open connection.
type Links interface {
	Host(name string) (HostAPI, bool)
	// LetGo ends the connection of a host that the settings hold no more, and returns
	// once it is closed.
	LetGo(ctx context.Context, name string)
}

// scaleSets is the scale-set side the pool drives, one per credential:
// every call names its scope.
type scaleSets interface {
	Ensure(ctx context.Context, cfg *config.Config, at *github.Stand, save func(github.ScaleSet) error) (sets []github.ScaleSet, taken map[string]github.Taken, err error)
	Private(ctx context.Context, at *github.Stand) (bool, error)
	LookAround(ctx context.Context, all []*github.Stand)
	Listen(ctx context.Context, scope *config.Scope, ss github.ScaleSet, owner string, h github.Handler)
	JIT(ctx context.Context, scope *config.Scope, ss github.ScaleSet, name string) (github.JIT, error)
	RemoveRunner(ctx context.Context, scope *config.Scope, id int64) error
	Delete(ctx context.Context, scope *config.Scope, ss github.ScaleSet) error
}

// restAPI is the REST reads the pool makes besides the queue's.
type restAPI interface {
	Runner(ctx context.Context, s *config.Place, id int64) (github.Runner, bool, error)
	Variable(ctx context.Context, s *config.Place, name string) (value string, found bool, err error)
	SetVariable(ctx context.Context, s *config.Place, name, value string) error
	DeleteVariable(ctx context.Context, s *config.Place, name string) error
	RunnerEnd(ctx context.Context, s *config.Place, version string) (time.Time, error)
}

// scaleSetRecords is the store's record of every scale set the pool
// ensured, which tells its own retired scale sets from another system's.
type scaleSetRecords interface {
	ScaleSets(ctx context.Context) ([]github.ScaleSet, error)
	// RecordScaleSets writes each of sets, replacing the record of the same
	// scope and profile, in one transaction.
	RecordScaleSets(ctx context.Context, sets []github.ScaleSet, at time.Time) error
	// DropScaleSet drops the record of ss, one GitHub no longer has, with
	// its journal row in one transaction, unless the record names another
	// ID.
	DropScaleSet(ctx context.Context, ss github.ScaleSet, at time.Time) error
}

// sweeper reads the queued jobs of cfg's repository scopes until ctx ends.
type sweeper interface {
	Run(ctx context.Context, cfg *config.Config, hot func() bool, sink func(ended time.Time, qs []github.Queue))
}

// GitHub is one key's GitHub side. A revision naming the same *GitHub for an
// account as the one before keeps its sessions open; a different one is another
// key, which closes each of its sessions before one opens under the new key.
type GitHub struct {
	ScaleSets scaleSets
	REST      restAPI
	Sweep     sweeper
}

// Settings is one settings revision as the pool reads it: the model, the GitHub
// side of each account and, by host name, the section the pool delivers that
// host for this revision. A host serves only while it runs that section.
type Settings struct {
	Config *config.Config
	// Sides are the GitHub sides by account, none for one with no key.
	Sides    map[int64]*GitHub
	Sections map[string]Section
	// Out are the repositories GitHub has to take out of a profile.
	Out []serving.Out
	// Identity tells each host from another one that had its name before.
	Identity map[string]string
	// ending names the hosts the settings hold no more, whose last jobs still run.
	ending map[string]bool
	// Place answers the scope a key names, also one that is no longer served,
	// and false for one GitHub's last readings do not know.
	Place    func(key string) (config.Scope, bool)
	Revision uint64
	// Turn counts what the pool was given, and Settle names it.
	Turn uint64
	// Unconfirmed says that Sides is empty because nobody has confirmed the settings.
	Unconfirmed bool
}

// Deps is what the pool drives; every field but Log, which may be nil for
// slog.Default, is required.
type Deps struct {
	Links   Links
	Metrics Recorder
	Runs    Runs
	Hosts   HostHistory
	Settle  settler
	Records scaleSetRecords
	Routes  routeRecords
	// Reread asks for the accounts to be read again, since GitHub answers
	// something else for a place than their last reading.
	Reread func()
	Log    *slog.Logger
}

// Registry holds what outlives a pool generation (the host links, the
// GitHub client and each scale set's session) and the generation that
// serves the current settings revision. Its methods are safe for
// concurrent use.
type Registry struct {
	before before
	d      Deps
	cur    *generation
	// spawn opens w's session; nil until Run.
	spawn   func(w want) *session
	pending *Settings
	// given is what take answered last.
	given *Settings
	// waiting closes once the pool runs by pending or a later one.
	waiting []chan struct{}
	// sessions holds each open scale-set session by scope and profile.
	sessions map[setKey]*session
	// loops holds each session whose loop has not ended, open or being closed, under loopMu.
	loops  map[*session]bool
	loopMu sync.Mutex
	// closing holds, by scale set, what closes once its last session is closed.
	closing map[setKey]<-chan struct{}
	// recorded holds the store's scale-set records once read, nil before;
	// unrecorded, each scale set an ensure answered that is not written yet,
	// the newest by scope and profile.
	recorded, unrecorded map[setKey]github.ScaleSet
	// routeRecs holds the store's route records by scope once
	// read, nil before.
	routeRecs map[string]Route
	// unsaved holds those of routeRecs a failed write left out of the store.
	unsaved map[string]Route
	// attempts holds, by repository, the last write of its variable that went
	// out.
	attempts map[string]Route
	// pulls is when somebody asked for a newer image of each profile last; rmu guards it.
	pulls map[string]time.Time
	// ends is what GitHub says of each version of its runner in use; rmu guards it.
	ends map[string]runnerEnd
	// undeleted holds the recorded scale sets that could not be deleted last, and whether that
	// was for jobs that wait there.
	undeleted map[setKey]bool
	// listed holds each host whose runners were listed in this process, which began
	// at began.
	listed  map[string]bool
	began   time.Time
	changed chan struct{}
	// syncing holds one element while a sync runs.
	syncing chan struct{}
	now     func() time.Time
	// applying is when the revision being installed began, zero while none
	// is; pmu guards it with pending.
	applying time.Time
	swg      sync.WaitGroup
	// forgets counts the calls of Lost and closeScope, which end sessions
	// outside sync.
	forgets int
	// mu guards cur: a handler call holds it for reading, so no call lands
	// in a generation after its successor copied it. smu guards spawn,
	// sessions and forgets, and is never held while a generation's lock is
	// taken or a session's close is waited on; syncing serializes sync across
	// that wait. rmu guards recorded, unrecorded and routeRecs and
	// serializes their writes.
	mu                 sync.RWMutex
	smu, pmu, rmu, lmu sync.Mutex
}

// setKey names a scale set by scope and profile.
type setKey struct{ scope, profile string }

// session is one scale set's open session: what it was opened with, what
// ends it and done, closed once its close is done.
type session struct {
	cancel context.CancelFunc
	done   chan struct{}
	// due is by when its loop is back from what it does, nil before it began.
	due atomic.Pointer[time.Time]
	want
}

// heard is the registry as the handler of s alone, so that one that is being closed
// says nothing for the one that takes its place.
type heard struct {
	*Registry
	s *session
}

func (h heard) Due(_ github.ScaleSet, by time.Time) { h.s.due.Store(&by) }

// sessionGrace is how long a session's loop may stay away past what it said.
const sessionGrace = time.Minute

// listening reports that the loop of every session is back in time, of one that is being
// closed too: what takes its place waits for it.
func (r *Registry) listening(now time.Time) bool {
	r.loopMu.Lock()
	defer r.loopMu.Unlock()
	for s := range r.loops {
		if by := s.due.Load(); by != nil && now.Sub(*by) > sessionGrace {
			return false
		}
	}
	return true
}

func (r *Registry) begin(s *session) {
	r.loopMu.Lock()
	defer r.loopMu.Unlock()
	r.loops[s] = true
}

func (r *Registry) over(s *session) {
	r.loopMu.Lock()
	defer r.loopMu.Unlock()
	delete(r.loops, s)
}

// want is a session a generation serves: its scale set, the scope's
// settings, the owner it opens under and the credential's GitHub side.
type want struct {
	gh    *GitHub
	scope *config.Scope
	owner string
	ss    github.ScaleSet
}

// with is s with hosts that it does not hold, but whose last jobs still run, each with
// its identity.
func (s *Settings) with(hosts []config.Host, identity map[string]string) *Settings {
	if len(hosts) == 0 {
		return s
	}
	cfg, out := *s.Config, *s
	out.ending, out.Identity = map[string]bool{}, maps.Clone(s.Identity)
	for i := range hosts {
		name := hosts[i].Name
		if out.ending[name] = true; identity[name] != "" {
			out.Identity[name] = identity[name]
		}
	}
	cfg.Hosts = slices.SortedFunc(slices.Values(slices.Concat(cfg.Hosts, hosts)), func(a, b config.Host) int { return cmp.Compare(a.Name, b.Name) })
	out.Config = &cfg
	return &out
}

// NewRegistry builds the pool for its first settings revision. It calls
// nothing until Run.
func NewRegistry(s *Settings, d *Deps) *Registry {
	r := &Registry{d: *d, sessions: map[setKey]*session{}, loops: map[*session]bool{}, closing: map[setKey]<-chan struct{}{}, unrecorded: map[setKey]github.ScaleSet{}, undeleted: map[setKey]bool{}, pulls: map[string]time.Time{}, unsaved: map[string]Route{}, attempts: map[string]Route{}, listed: map[string]bool{}, changed: make(chan struct{}, 1), syncing: make(chan struct{}, 1), now: time.Now}
	r.d.Log = cmp.Or(r.d.Log, slog.Default())
	r.pending = s
	return r
}

// firstList reports whether host's runners are listed for the first time
// in this process, and marks them listed.
func (r *Registry) firstList(host string) bool {
	r.lmu.Lock()
	defer r.lmu.Unlock()
	first := !r.listed[host]
	r.listed[host] = true
	return first
}

// Run serves the settings revisions Apply hands it until ctx ends, then
// shuts the pool down: no poll reports capacity, every session closes,
// idle runners are removed and busy ones keep running for the next start
// to adopt. It returns once the shutdown is done or gave up.
func (r *Registry) Run(ctx context.Context) {
	calls, endCalls := context.WithCancel(context.WithoutCancel(ctx))
	defer endCalls()
	sessions, endSessions := context.WithCancel(calls)
	defer endSessions()
	open, err := r.d.Runs.Open(calls)
	if err != nil {
		r.d.Log.Warn("pool.open_jobs.read_failed", "detail", "the jobs that wait since before this start have no name", "error", err)
	}
	r.before.read(open)
	r.listenUnder(sessions)
	_ = r.record(calls, nil)
	r.follow(calls)
	for {
		select {
		case <-ctx.Done():
			r.current().shutdown(func() {
				endSessions()
				r.swg.Wait()
			})
			return
		case <-r.changed:
			r.follow(calls)
		}
	}
}

// follow has the pool run by the settings handed over last, if there are any.
func (r *Registry) follow(ctx context.Context) {
	s, waiting := r.take()
	if s == nil {
		return
	}
	r.install(ctx, s).run(ctx)
	for _, w := range waiting {
		close(w)
	}
	r.sync()
}

// Apply hands the pool a committed settings revision. Changes are applied
// one at a time, and revisions handed over meanwhile are applied together
// from the latest. What it answers closes once the pool runs by s or a later one.
func (r *Registry) Apply(s *Settings) <-chan struct{} {
	running := make(chan struct{})
	r.pmu.Lock()
	r.pending, r.waiting = s, append(r.waiting, running)
	r.pmu.Unlock()
	wake(r.changed)
	return running
}

func (r *Registry) take() (next *Settings, told []chan struct{}) {
	r.pmu.Lock()
	defer r.pmu.Unlock()
	next, told = r.pending, r.waiting
	r.pending, r.waiting = nil, nil
	r.given = cmp.Or(next, r.given)
	return next, told
}

// leave has the pool built anew once the last runner is gone from a host that the
// settings hold no more, which then goes too.
func (r *Registry) leave(g *generation) {
	if !g.left() {
		return
	}
	r.pmu.Lock()
	r.pending = cmp.Or(r.pending, r.given)
	r.pmu.Unlock()
	wake(r.changed)
}

// listenUnder runs every session the registry opens under ctx.
func (r *Registry) listenUnder(ctx context.Context) {
	r.smu.Lock()
	defer r.smu.Unlock()
	r.spawn = func(w want) *session {
		sctx, cancel := context.WithCancel(ctx)
		s := &session{want: w, cancel: cancel, done: make(chan struct{})}
		r.begin(s)
		r.swg.Go(func() {
			defer close(s.done)
			defer r.over(s)
			w.gh.ScaleSets.Listen(sctx, w.scope, w.ss, w.owner, heard{r, s})
		})
		return s
	}
}

func (r *Registry) current() *generation {
	r.mu.RLock()
	defer r.mu.RUnlock()
	return r.cur
}

// install builds the generation for s and makes it current. Where an
// account's key is the same it keeps the current generation's scale sets that
// s still serves. The current one stops at a pass boundary, so that nothing
// starts by its settings any more, and the new one takes over its records and
// boots through the boot path. What it lacks at GitHub it asks for once it
// runs. The first of a process asks before, since the runners it finds belong to
// scale sets. The caller starts the new generation's loops.
func (r *Registry) install(ctx context.Context, s *Settings) *generation {
	r.pmu.Lock()
	r.applying = r.now()
	r.pmu.Unlock()
	defer func() {
		r.pmu.Lock()
		r.applying = time.Time{}
		r.pmu.Unlock()
	}()
	old := r.current()
	var g *generation
	if old == nil {
		r.lmu.Lock()
		r.began = r.now()
		r.lmu.Unlock()
		g = newGeneration(r, s)
		g.ensure(ctx)
	} else {
		old.stop()
		s = s.with(old.occupied(s.Config), old.identity)
		g = newGeneration(r, s)
		g.keepSets(old)
		wake(g.reensure)
	}
	var gone []string
	r.mu.Lock()
	if old != nil {
		old.mu.Lock()
		g.mu.Lock()
		gone = g.takeOver(old)
		g.mu.Unlock()
		old.mu.Unlock()
	}
	r.cur = g
	r.mu.Unlock()
	for _, name := range gone { // before g asks a new host of the same name anything
		r.d.Links.LetGo(ctx, name)
	}
	r.d.Metrics.Generation(s.Config, r.now())
	g.boot(ctx)
	return g
}

// sync opens a session for each scale set the current generation serves
// and closes the rest. Under a new key a session is closed, and its close
// done, before it opens again.
func (r *Registry) sync() {
	r.syncing <- struct{}{}
	defer func() { <-r.syncing }()
	for {
		if r.syncOnce() {
			return
		}
	}
}

// syncOnce is one sync from a read of the served scale sets. A session
// ended by Lost or closeScope after that read may still be in it, so then
// it opens none and reports false for a sync from a fresh read.
func (r *Registry) syncOnce() bool {
	r.smu.Lock()
	seen := r.forgets
	r.smu.Unlock()
	g := r.current()
	wants := g.servedSets()
	r.smu.Lock()
	var closing []*session
	for k, s := range r.sessions {
		if w, ok := wants[k]; !ok || w.ss != s.ss || w.owner != s.owner || w.gh != s.gh || w.scope.InstallationID != s.scope.InstallationID {
			r.end(k, s)
			closing = append(closing, s)
		}
	}
	r.smu.Unlock()
	for _, s := range closing {
		// GitHub lets a scale set have one session at a time.
		if w, again := wants[keyOf(s.ss)]; again && w.ss.ID == s.ss.ID || g.side(&s.scope.Place) != s.gh {
			<-s.done
		}
	}
	r.smu.Lock()
	defer r.smu.Unlock()
	if r.forgets != seen {
		return false
	}
	for k, w := range wants {
		if _, open := r.sessions[k]; open || r.spawn == nil {
			continue
		}
		r.sessions[k] = r.spawn(w)
	}
	return true
}

// closeScope closes every session of scope, which a public verdict needs
// at once.
func (r *Registry) closeScope(scope string) {
	r.smu.Lock()
	defer r.smu.Unlock()
	r.forgets++
	for k, s := range r.sessions {
		if k.scope == scope {
			r.end(k, s)
		}
	}
}

var _ github.Handler = heard{}

// Capacity answers the poll's maxCapacity from the current generation, 0
// for a scale set it does not hold.
func (r *Registry) Capacity(ss github.ScaleSet, start time.Time) int {
	r.mu.RLock()
	defer r.mu.RUnlock()
	return r.cur.capacity(ss, start)
}

// Opened hands a new session's statistics to the current generation.
func (r *Registry) Opened(ss github.ScaleSet, st github.Stats) {
	r.mu.RLock()
	defer r.mu.RUnlock()
	r.cur.opened(ss, st)
}

// Polled hands an answered poll to the current generation.
func (r *Registry) Polled(ss github.ScaleSet, p *github.Poll) {
	r.mu.RLock()
	defer r.mu.RUnlock()
	r.cur.polled(ss, p)
}

// Held records whether another process holds the scale set's session, and
// the holder GitHub named.
func (r *Registry) Held(ss github.ScaleSet, held bool, owner string) {
	r.mu.RLock()
	defer r.mu.RUnlock()
	r.cur.held(ss, held, owner)
}

// Lost records that GitHub no longer has the scale set and forgets its
// ended session, so the session reopens once the scope's ensure answers,
// under the same ID too.
func (r *Registry) Lost(ss github.ScaleSet) {
	// The session is forgotten before the loss wakes the ensure loop: an
	// ensure and sync run in between would see it still open, spawn none,
	// and nothing would reopen it.
	r.smu.Lock()
	r.forgets++
	k := setKey{ss.Scope, ss.Profile}
	if s := r.sessions[k]; s != nil && s.ss.ID == ss.ID {
		r.end(k, s)
	}
	r.smu.Unlock()
	r.mu.RLock()
	defer r.mu.RUnlock()
	r.cur.lost(ss)
}

// Health reads the pool's health now.
func (r *Registry) Health() Health {
	now := r.now()
	var h Health
	if g := r.current(); g != nil {
		h = g.health(now)
	}
	r.pmu.Lock()
	h.Applied = r.applying.IsZero() || now.Sub(r.applying) <= applyLease
	r.pmu.Unlock()
	h.Listening = r.listening(now)
	return h
}

// Snapshot is the current generation's state for the pool's read series
// and the API; empty before Run installs one.
func (r *Registry) Snapshot() Snapshot {
	g := r.current()
	if g == nil {
		return Snapshot{}
	}
	return g.snapshot()
}

// made answers what manade made at scope, by profile, and false while the store
// could not be read or did not take the last of it. Nothing is made then: a restart
// would find what is there under manade's names, and nobody to say whose it is.
func (r *Registry) made(scope string) (map[string]github.ScaleSet, bool) {
	r.rmu.Lock()
	defer r.rmu.Unlock()
	out := map[string]github.ScaleSet{}
	for k, ss := range r.recorded {
		if k.scope == scope {
			out[k.profile] = ss
		}
	}
	for k := range r.unrecorded {
		if k.scope == scope {
			return nil, false
		}
	}
	return out, r.recorded != nil
}

// record writes into the store's record the scale sets and groups an ensure
// made, with those an earlier call left unrecorded, reading the record
// first if no read has succeeded. A failed read or write leaves them for
// the next call, which the ensure loop makes every tick.
func (r *Registry) record(ctx context.Context, sets []github.ScaleSet) error {
	r.rmu.Lock()
	defer r.rmu.Unlock()
	for _, ss := range sets {
		r.unrecorded[keyOf(ss)] = ss
	}
	if r.recorded == nil {
		got, err := r.d.Records.ScaleSets(ctx)
		if err != nil {
			r.d.Log.Warn("pool.scale_set_records.read_failed", "detail", "none reads as orphaned and none is recorded until a read succeeds", "error", err)
			return err
		}
		r.recorded = map[setKey]github.ScaleSet{}
		for _, ss := range got {
			r.recorded[keyOf(ss)] = ss
		}
	}
	var fresh []github.ScaleSet
	for k, ss := range r.unrecorded {
		if had := r.recorded[k]; had.ID == ss.ID && had.Group == ss.Group {
			delete(r.unrecorded, k)
		} else {
			fresh = append(fresh, ss)
		}
	}
	if len(fresh) == 0 {
		return nil
	}
	if err := r.d.Records.RecordScaleSets(ctx, fresh, r.now()); err != nil {
		r.d.Log.Warn("pool.scale_set_records.save_failed", "detail", "the next pass records them", "error", err)
		return err
	}
	for _, ss := range fresh {
		r.recorded[keyOf(ss)] = ss
		delete(r.unrecorded, keyOf(ss))
	}
	return nil
}

// prune deletes each orphaned scale set at GitHub, once its session is closed and
// its last runner is gone, and drops its record. A failure is logged once while it
// lasts, and the next pass tries again.
func (r *Registry) prune(ctx context.Context, g *generation) {
	if !r.heard(g) {
		return
	}
	for _, ss := range r.orphaned(g.cfg) {
		scope := r.deletable(g, ss)
		if scope == nil {
			continue
		}
		ss.Name = scope.Name
		err := g.side(&scope.Place).ScaleSets.Delete(ctx, scope, ss)
		if ctx.Err() != nil {
			return
		}
		r.rmu.Lock()
		k := keyOf(ss)
		waits := errors.Is(err, github.ErrHasJobs)
		told, before := r.undeleted[k]
		switch {
		case err == nil || before && told == waits:
		case waits:
			r.d.Log.Info("pool.scale_set.still_needed", "detail", "nobody needs it any more, but it has jobs, so it stays until GitHub has taken them back", "scope", ss.Name, "profile", ss.Profile, "id", ss.ID)
		default:
			r.d.Log.Warn("pool.scale_set.delete_failed", "detail", "the pool tries again every minute", "scope", ss.Name, "profile", ss.Profile, "id", ss.ID, "error", err)
		}
		if r.undeleted[k] = waits; err == nil {
			delete(r.undeleted, k)
		}
		r.rmu.Unlock()
		if err == nil {
			r.drop(ctx, ss)
		}
	}
}

// end closes session s of k; r.smu is held.
func (r *Registry) end(k setKey, s *session) {
	s.cancel()
	delete(r.sessions, k)
	r.closing[k] = s.done
}

// deletable answers the scope ss is deleted at, nil while it is not. One that is
// still served waits, with its jobs, for a repair of its profile's settings.
func (r *Registry) deletable(g *generation, ss github.ScaleSet) *config.Scope {
	if sc := g.scopes[ss.Scope]; sc != nil && sc.cfg.Serves(ss.Profile) {
		return nil
	}
	scope := g.scopeConfig(ss.Scope)
	if scope == nil || !g.connected(&scope.Place) || r.opened(keyOf(ss)) || g.runs(ss) {
		return nil
	}
	return scope
}

// heard reports that the runners of every host are known, or that each had the time
// to say: until then nobody knows whose jobs still run.
func (r *Registry) heard(g *generation) bool {
	r.lmu.Lock()
	since := r.now().Sub(r.began)
	r.lmu.Unlock()
	g.mu.Lock()
	defer g.mu.Unlock()
	return since >= heardAfter || !slices.ContainsFunc(g.hosts, func(h *host) bool { return !h.settled })
}

// opened reports a session on the scale set k, also one whose close GitHub has not
// answered.
func (r *Registry) opened(k setKey) bool {
	r.smu.Lock()
	defer r.smu.Unlock()
	select {
	case <-r.closing[k]:
		delete(r.closing, k)
	default:
		if r.closing[k] != nil {
			return true
		}
	}
	return r.sessions[k] != nil
}

// standing answers the scale sets the store's record holds, and false before it was
// read.
func (r *Registry) standing() (map[setKey]bool, bool) {
	r.rmu.Lock()
	defer r.rmu.Unlock()
	out := map[setKey]bool{}
	for k := range r.recorded {
		out[k] = true
	}
	for k := range r.unrecorded {
		out[k] = true
	}
	return out, r.recorded != nil
}

// drop removes ss's record, with its journal row, unless an ensure has
// recorded another ID for it since it was read.
func (r *Registry) drop(ctx context.Context, ss github.ScaleSet) {
	r.rmu.Lock()
	defer r.rmu.Unlock()
	if r.recorded[keyOf(ss)].ID != ss.ID {
		return
	}
	if err := r.d.Records.DropScaleSet(ctx, ss, r.now()); err != nil {
		r.d.Log.Warn("pool.scale_set_records.drop_failed", "detail", "the next pass drops it", "scope", ss.Name, "profile", ss.Profile, "error", err)
		return
	}
	delete(r.recorded, keyOf(ss))
	r.d.Log.Info("pool.scale_set.deleted", "detail", "nobody needed it any more", "scope", ss.Name, "profile", ss.Profile, "id", ss.ID)
}

// orphaned answers the recorded scale sets cfg would not ensure, each
// under the ID of its newest ensure, sorted by scope and profile; none
// before the record is read.
func (r *Registry) orphaned(cfg *config.Config) []github.ScaleSet {
	r.rmu.Lock()
	defer r.rmu.Unlock()
	if r.recorded == nil {
		return nil
	}
	known := maps.Clone(r.recorded)
	maps.Copy(known, r.unrecorded)
	var out []github.ScaleSet
	for _, ss := range known {
		_, ok := cfg.Profile(ss.Profile)
		if !ok || !slices.ContainsFunc(cfg.Scopes, func(s config.Scope) bool { return s.Key == ss.Scope && s.Serves(ss.Profile) }) {
			out = append(out, ss)
		}
	}
	slices.SortFunc(out, func(a, b github.ScaleSet) int {
		return cmp.Or(cmp.Compare(a.Scope, b.Scope), cmp.Compare(a.Profile, b.Profile))
	})
	return out
}

func keyOf(ss github.ScaleSet) setKey { return setKey{ss.Scope, ss.Profile} }
