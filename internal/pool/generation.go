package pool

import (
	"cmp"
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"log/slog"
	"maps"
	"reflect"
	"slices"
	"sync"
	"time"

	"github.com/cplieger/manade/internal/config"
	"github.com/cplieger/manade/internal/github"
	"github.com/cplieger/manade/internal/serving"
)

const (
	// ensureRetry spaces the rounds of scopes whose last ensure failed.
	ensureRetry = time.Minute
	// ensureLimit is how many scopes' ensures run at once.
	ensureLimit = 4
)

// ensureTimeout bounds one round of scale-set ensures, every scope's
// together, so a GitHub that never answers delays an install by it once
// whatever the scope count.
const ensureTimeout = time.Minute

// generation is the pool for one settings revision: its settings, its
// ledger and queue, its per-host loops and its start worker. Its records
// pass to the next generation, which boots through the same path.
type generation struct {
	// pruned is when the last look for scale sets nobody needs began.
	pruned time.Time
	// rechecked is when the last pass over every scope began; born, when
	// the generation was built; stepped, when the pass loop last ended a
	// pass, zero before one.
	rechecked, born, stepped time.Time
	reg                      *Registry
	d                        *Deps
	// sides are the GitHub sides by account.
	sides       map[int64]*GitHub
	unconfirmed bool
	cfg         *config.Config
	sections    map[string]Section
	ending      map[string]bool
	identity    map[string]string
	sets        map[*book]*set
	now         func() time.Time
	kick        chan struct{}
	verify      chan struct{}
	// reensure wakes the ensure loop for a lost scale set.
	reensure chan struct{}
	scopes   map[string]*scope
	repos    map[string]*repo
	l        *ledger
	log      *slog.Logger
	// stopLoops ends the loops at their next pass boundary; nil until start.
	stopLoops context.CancelFunc
	// settled holds each stop handed to the settler.
	settled map[serving.Out]bool
	// out are the repositories GitHub has to take out of a profile.
	out []serving.Out
	// departed holds, by scope key, the registration removals owed in
	// scopes the settings no longer hold.
	departed  map[string]map[string]int64
	place     func(key string) (config.Scope, bool)
	hosts     []*host
	wg        sync.WaitGroup
	rev, turn uint64
	mu        sync.Mutex
	// booting holds health at starting until the first generation's boot
	// pass has adopted every runner its hosts list.
	booting, stopping bool
}

func newGeneration(r *Registry, s *Settings) *generation {
	cfg := s.Config
	g := &generation{
		reg: r, d: &r.d, sides: s.Sides, unconfirmed: s.Unconfirmed, cfg: cfg, sections: s.Sections, ending: s.ending, identity: s.Identity, rev: s.Revision, place: s.Place, log: r.d.Log, now: r.now,
		l: newLedger(cfg), booting: true, kick: make(chan struct{}, 1), verify: make(chan struct{}, 1), reensure: make(chan struct{}, 1),
		scopes: map[string]*scope{}, repos: map[string]*repo{}, sets: map[*book]*set{}, settled: map[serving.Out]bool{}, out: s.Out, turn: s.Turn, departed: map[string]map[string]int64{}, born: r.now(),
	}
	for i := range cfg.Hosts {
		g.hosts = append(g.hosts, &host{cfg: &cfg.Hosts[i], want: make(chan struct{}, 1), wake: make(chan struct{}, 1)})
	}
	for i := range cfg.Repos {
		r := &repo{cfg: &cfg.Repos[i], waits: map[waitKey]*dwell{}, empty: map[string]time.Time{}}
		// One whose variable is not the pool's is routed from the start.
		if !r.cfg.WriteVariable {
			r.routed = g.born
		}
		g.repos[r.cfg.Key] = r
	}
	for i := range cfg.Scopes {
		// A scope this generation adds is read at once.
		sc := &scope{cfg: &cfg.Scopes[i], unregister: map[string]int64{}, wanted: true}
		for _, key := range sc.cfg.Repos {
			r := g.repos[key]
			sc.repos, r.scopes = append(sc.repos, r), append(r.scopes, sc)
		}
		g.scopes[sc.cfg.Key] = sc
	}
	return g
}

// side is the GitHub side p is asked under, noCredential for an account with no
// key.
func (g *generation) side(p *config.Place) *GitHub {
	if gh := g.sides[p.Account]; gh != nil {
		return gh
	}
	return noCredential
}

func (g *generation) connected(p *config.Place) bool { return g.sides[p.Account] != nil }

// noKey says why an account has no side.
func (g *generation) noKey() string {
	if g.unconfirmed {
		return DetailUnconfirmed
	}
	return DetailNotConnected
}

// distinct answers each GitHub side once.
func (g *generation) distinct() []*GitHub {
	var out []*GitHub
	for _, account := range slices.Sorted(maps.Keys(g.sides)) {
		if gh := g.sides[account]; gh != nil && !slices.Contains(out, gh) {
			out = append(out, gh)
		}
	}
	return out
}

// scope is one scope's records.
type scope struct {
	// proof is when a read last proved the scope private; read is when its
	// last visibility read began, and failed when its reads began failing,
	// zero while they succeed. above is when a poll last reported capacity
	// above its assignments, which keeps the proof refreshed.
	proof, read, failed, above time.Time
	// written is when this generation last put the list of an organization's runner
	// group right, and off when the first reading of it was in that says who is off
	// it (offFrom), zero until one is.
	written, off time.Time
	// ensureErr is why the scope's scale sets could not be ensured, nil
	// once they are; the ensure loop retries it.
	ensureErr error
	// taken holds, by profile, what stands at GitHub in the place of its scale
	// set or runner group, and that manade did not make.
	taken map[string]github.Taken
	cfg   *config.Scope
	// unregister holds, by runner name, the registrations of ended
	// runners whose removal GitHub has not yet taken.
	unregister map[string]int64
	// repos are the repositories whose jobs run here.
	repos []*repo
	// wanted reports that a read is due at once, and unsure, that the runner
	// group of an organization has to be put right.
	public, wanted, unsure bool
}

// repo is one repository's records.
type repo struct {
	// readAt is when the last complete read of its queued jobs ended, and
	// readDue when that read named the next.
	readAt, readDue time.Time
	// routed is when its routing variable settled in this generation, zero
	// until then; routeTry, when its last routing began.
	routed, routeTry time.Time
	route            RouteStatus
	cfg              *config.Repo
	// waits holds what each of jobs has waited under, for its assignment.
	waits map[waitKey]*dwell
	// jobs is the last complete read of its queued jobs.
	jobs []github.QueuedJob
	// scopes are where its jobs run: one, or one for each profile.
	scopes []*scope
	// empty is, by profile it leaves, when the first of the last reads since
	// routed ended that all listed no job of it.
	empty map[string]time.Time
	// partial reports that the last read was not complete, and unread since when none was.
	partial bool
	unread  time.Time
}

// take records a whole read of r's queued jobs that ended at ended.
func (r *repo) take(q *github.Queue, ended time.Time) {
	r.jobs, r.readAt, r.readDue = q.Jobs, ended, q.Next
	for _, profile := range r.cfg.Leaving {
		switch {
		case len(r.jobsOf(profile)) > 0:
			delete(r.empty, profile)
		case !r.empty[profile].After(r.routed):
			r.empty[profile] = ended
		}
	}
}

// at is the scope r's jobs of profile run at, nil for one it may not use.
func (r *repo) at(profile string) *scope {
	if !r.cfg.Serves(profile) {
		return nil
	}
	for _, sc := range r.scopes {
		if sc.cfg.Serves(profile) {
			return sc
		}
	}
	return nil
}

// private reports that sc's last visibility read proved it private.
func (sc *scope) private() bool { return !sc.public && sc.failed.IsZero() && !sc.proof.IsZero() }

// proven is private, by a read under proofAge before now. The wall clock counts
// too: the monotonic one stands still while the machine sleeps.
func (sc *scope) proven(now time.Time) bool {
	return sc.private() && max(now.Sub(sc.proof), now.Round(0).Sub(sc.proof.Round(0))) < proofAge
}

// refused reports that sc's last visibility read proved it public or failed, so
// no runner of it may wait for a job.
func (sc *scope) refused() bool { return sc.public || !sc.failed.IsZero() }

// jobsOf answers sc's queued jobs of profile, each of a repository that may
// use it. Those of a repository whose last read was not complete are unsure.
func (sc *scope) jobsOf(profile string) (jobs, unsure []github.QueuedJob) {
	for _, r := range sc.repos {
		if !r.cfg.Serves(profile) {
			continue
		}
		if r.partial {
			unsure = append(unsure, r.jobsOf(profile)...)
		} else {
			jobs = append(jobs, r.jobsOf(profile)...)
		}
	}
	return jobs, unsure
}

// whole reports that the last read of one of sc's repositories was complete.
func (sc *scope) whole() bool {
	return slices.ContainsFunc(sc.repos, func(r *repo) bool { return !r.partial })
}

func (r *repo) jobsOf(profile string) []github.QueuedJob {
	var out []github.QueuedJob
	for _, j := range r.jobs {
		if j.Profile == profile {
			out = append(out, j)
		}
	}
	return out
}

// set is what the pool keeps of one scale set beside its book.
type set struct {
	scope *scope
	// polled is when its last good poll ended; retryAt holds starts back
	// after a failed JIT config.
	polled, retryAt time.Time
	// assigned holds, by ID, the jobs that wait here for a runner, where an
	// organization's repositories share the scale set.
	assigned map[string]assignedJob
	// queued is when GitHub queued each assigned job that has not ended, by ID.
	queued map[string]time.Time
	// holder is the owner GitHub named for a held session.
	holder string
	// held reports a session another process holds; lost, a scale set
	// GitHub no longer has, which the scope's ensure finds or creates
	// again.
	held, lost bool
}

// keepSets records old's scale sets whose scope and profile g's settings
// still serve (config.Scope.Serves): a scale set is GitHub's record of a profile's name in a
// scope, which no other setting changes, so it needs no ensure again.
func (g *generation) keepSets(old *generation) {
	old.mu.Lock()
	defer old.mu.Unlock()
	for _, b := range old.l.books {
		_, ok := g.cfg.Profile(b.ss.Profile)
		sc, was := g.scopes[b.ss.Scope], old.sets[b].scope
		if ok && sc != nil && sc.cfg.Serves(b.ss.Profile) && g.connected(&sc.cfg.Place) {
			ss := b.ss
			ss.Name = sc.cfg.Name
			// Under another key it is looked for before a session opens.
			g.addSet(ss).lost = old.side(&was.cfg.Place) != g.side(&sc.cfg.Place)
			// Once old has ended, which would put the group right after its own
			// settings.
			if was.cfg.Name != sc.cfg.Name || was.cfg.RunnerGroup != sc.cfg.RunnerGroup || !slices.Equal(was.cfg.Repos, sc.cfg.Repos) {
				g.repair(sc)
			}
		}
	}
}

// ensure finds or creates the scale sets of every scope that lacks one of
// its profiles'. A scope whose ensure fails is not served, with its
// reason, and the ensure loop retries it: no failure stops a generation
// from booting.
func (g *generation) ensure(ctx context.Context) {
	var due []*scope
	for i := range g.cfg.Scopes {
		if sc := g.scopes[g.cfg.Scopes[i].Key]; g.lacksSets(sc) {
			due = append(due, sc)
		}
	}
	g.ensureAll(ctx, due)
}

// ensureAll ensures each of due, ensureLimit at a time, within one
// ensureTimeout; a scope unanswered by then fails with the deadline.
func (g *generation) ensureAll(ctx context.Context, due []*scope) {
	ectx, cancel := context.WithTimeout(ctx, ensureTimeout)
	defer cancel()
	slots := make(chan struct{}, ensureLimit)
	var wg sync.WaitGroup
	for _, sc := range due {
		slots <- struct{}{}
		wg.Go(func() {
			defer func() { <-slots }()
			g.ensureScope(ctx, ectx, sc)
		})
	}
	wg.Wait()
}

// lacksSets reports a profile serving sc with no scale set recorded, or
// one of sc's scale sets lost.
func (g *generation) lacksSets(sc *scope) bool {
	for i := range g.cfg.Profiles {
		if sc.cfg.Serves(g.cfg.Profiles[i].Name) && g.bookOf(sc.cfg.Key, g.cfg.Profiles[i].Name) == nil {
			return true
		}
	}
	for _, s := range g.sets {
		if s.scope == sc && s.lost {
			return true
		}
	}
	return false
}

// errUnproven is a scope whose scale sets are not looked for: they are found and
// made at its name, which another repository can have taken.
var errUnproven = errors.New("pool: the scope is not proven private")

// errUnknown is a scope whose scale sets are not made while the store does not say
// which ones manade has, or did not take the last one.
var errUnknown = errors.New("pool: the record of the scale sets cannot be read or written")

// stand is sc for GitHub, with what manade made there, and false while that is
// not known.
func (g *generation) stand(sc *scope) (*github.Stand, bool) {
	made, known := g.reg.made(sc.cfg.Key)
	at := &github.Stand{Scope: sc.cfg, Made: made}
	for _, r := range sc.repos {
		at.Repos = append(at.Repos, r.cfg.Repository)
	}
	return at, known
}

// ensureScope ensures sc's scale sets within ectx and records each under ctx as
// soon as it is made, or the failure.
func (g *generation) ensureScope(ctx, ectx context.Context, sc *scope) {
	var sets []github.ScaleSet
	var taken map[string]github.Taken
	at, known := g.stand(sc)
	var err error
	switch {
	case !known:
		err = errUnknown
	// A runner group lets no other repository in from its first moment.
	case !g.connected(&sc.cfg.Place) || sc.cfg.Kind == config.ScopeOrg || g.look(ectx, sc):
		sets, taken, err = g.side(&sc.cfg.Place).ScaleSets.Ensure(ectx, g.cfg, at, func(ss github.ScaleSet) error {
			// Before the record: a take-over asked for again would put the number of what
			// stood there in the place of this one's.
			g.mu.Lock()
			delete(sc.taken, ss.Profile)
			g.mu.Unlock()
			return g.reg.record(context.WithoutCancel(ctx), []github.ScaleSet{ss})
		})
	default:
		err = cmp.Or(ectx.Err(), errUnproven)
	}
	g.mu.Lock()
	defer g.mu.Unlock()
	if err != nil {
		if sc.ensureErr == nil && ctx.Err() == nil && !errors.Is(err, errNoCredential) && !errors.Is(err, errUnproven) {
			g.log.Warn("pool.scale_sets.ensure_failed", "detail", "the pool tries again every minute", "scope", sc.cfg.Name, "error", err)
		}
		sc.ensureErr = err
		return
	}
	g.heldBack(sc, taken)
	sc.ensureErr, sc.unsure, sc.written = nil, false, g.now()
	if sc.cfg.Kind == config.ScopeOrg && len(sets) > 0 {
		g.wantProof(sc)
	}
	for _, ss := range sets {
		if b := g.bookOf(ss.Scope, ss.Profile); b == nil {
			g.addSet(ss)
		} else {
			g.found(b, ss)
		}
	}
	g.gate()
}

// heldBack keeps what stands in the place of sc's scale sets, and tells each once;
// g.mu is held.
func (g *generation) heldBack(sc *scope, taken map[string]github.Taken) {
	for profile, other := range taken {
		if sc.taken[profile] != other {
			g.log.Error("pool.scale_set.name_taken", "detail", "something that manade did not make has the name of its scale set or runner group at GitHub, so the profile waits there",
				"scope", sc.cfg.Name, "profile", profile, "name", other.Name, "id", other.ID, "runner_group", other.Group)
		}
	}
	sc.taken = taken
}

// found takes an ensure's answer for a scale set g holds; g.mu is held. A
// new ID is a scale set GitHub created again: a runner registered on the
// old one takes no job, so each is marked stale.
func (g *generation) found(b *book, ss github.ScaleSet) {
	s := g.sets[b]
	if b.ss.ID != ss.ID {
		b.ss.ID = ss.ID
		for _, rr := range b.runners {
			rr.stale = true
		}
	}
	s.lost = false
}

// runEnsure runs ensureTick every ensureRetry, and when reensure signals,
// until ctx ends.
func (g *generation) runEnsure(ctx context.Context) {
	t := time.NewTicker(ensureRetry)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		case <-g.reensure:
		}
		g.ensureTick(ctx)
	}
}

// ensureTick records the scale sets left unrecorded, reading the record
// while no read has succeeded, then ensures again each scope whose ensure
// failed or that lost a scale set and opens the sessions they need. The look at
// what others have in an organization comes last, since nothing waits for it.
func (g *generation) ensureTick(ctx context.Context) {
	_ = g.reg.record(ctx, nil)
	g.retryEnsure(ctx)
	if ctx.Err() == nil {
		g.reg.sync()
	}
	for _, all := range g.organizations() {
		g.side(&all[0].Scope.Place).ScaleSets.LookAround(ctx, all)
	}
}

// organizations answers the scopes of each organization that has a key, whose scale sets
// all are made.
func (g *generation) organizations() map[int64][]*github.Stand {
	out, unready := map[int64][]*github.Stand{}, map[int64]bool{}
	for i := range g.cfg.Scopes {
		sc := g.scopes[g.cfg.Scopes[i].Key]
		if sc.cfg.Kind != config.ScopeOrg || !g.connected(&sc.cfg.Place) {
			continue
		}
		g.mu.Lock()
		failed := sc.ensureErr != nil
		g.mu.Unlock()
		at, known := g.stand(sc)
		if !known || failed || len(at.Made) == 0 {
			unready[sc.cfg.Account] = true
		}
		out[sc.cfg.Account] = append(out[sc.cfg.Account], at)
	}
	maps.DeleteFunc(out, func(account int64, _ []*github.Stand) bool { return unready[account] })
	return out
}

// retryEnsure ensures again each scope whose last ensure failed or that
// lost a scale set.
func (g *generation) retryEnsure(ctx context.Context) {
	g.mu.Lock()
	var due []*scope
	for i := range g.cfg.Scopes {
		if sc := g.scopes[g.cfg.Scopes[i].Key]; sc.ensureErr != nil || sc.unsure || g.lacksSets(sc) {
			due = append(due, sc)
		}
	}
	g.mu.Unlock()
	g.ensureAll(ctx, due)
}

// addSet records a scale set Ensure found or created; g.mu is held.
func (g *generation) addSet(ss github.ScaleSet) *set {
	s := &set{scope: g.scopes[ss.Scope], assigned: map[string]assignedJob{}, queued: map[string]time.Time{}}
	g.sets[g.l.addBook(ss)] = s
	return s
}

// book finds the scale set's records, nil for one this generation does
// not hold under ss's ID: a closing session's late call never lands on
// the scale set an ensure found again.
func (g *generation) book(ss github.ScaleSet) (*book, *set) {
	b := g.bookOf(ss.Scope, ss.Profile)
	if b == nil || b.ss.ID != ss.ID {
		return nil, nil
	}
	return b, g.sets[b]
}

// bookOf finds the scale set a runner's scope and profile name, nil for
// one the settings do not hold.
func (g *generation) bookOf(scope, profile string) *book {
	for _, b := range g.l.books {
		if b.ss.Scope == scope && b.ss.Profile == profile {
			return b
		}
	}
	return nil
}

// servedSets answers the sessions that should be open: one per scale set
// of a scope not proven public that GitHub still has, none without a
// credential.
func (g *generation) servedSets() map[setKey]want {
	g.mu.Lock()
	defer g.mu.Unlock()
	out := map[setKey]want{}
	for b, s := range g.sets {
		if at := &s.scope.cfg.Place; g.connected(at) && !s.scope.public && !s.lost {
			out[setKey{b.ss.Scope, b.ss.Profile}] = want{gh: g.side(at), scope: s.scope.cfg, owner: g.cfg.Pool.Name, ss: b.ss}
		}
	}
	return out
}

// occupied answers the hosts of g that cfg holds no more and that still have a
// runner, each to end its jobs. One that does not answer, or has lost its settings
// and its runners with them, is not among them: nobody could ask it when they end.
func (g *generation) occupied(cfg *config.Config) []config.Host {
	g.mu.Lock()
	defer g.mu.Unlock()
	var out []config.Host
	for i, h := range g.hosts {
		if h.tells() && g.runnersOn(i) > 0 && !slices.ContainsFunc(cfg.Hosts, func(c config.Host) bool { return c.Name == h.cfg.Name }) {
			c := *h.cfg
			c.Accepting = false
			out = append(out, c)
		}
	}
	return out
}

// left reports that a host stands in g only for its last jobs, and has none any
// more or cannot tell.
func (g *generation) left() bool {
	g.mu.Lock()
	defer g.mu.Unlock()
	for i, h := range g.hosts {
		if g.ending[h.cfg.Name] && (!h.tells() || g.runnersOn(i) == 0) {
			return true
		}
	}
	return false
}

// takeOver carries old's records into g, which holds the next revision;
// both locks are held and old's loops have stopped. Scopes, scale sets
// and hosts keep their state by name; a runner keeps its record where its
// scale set and host remain, marked stale when its profile's spec changed,
// and becomes a stray its next listing judges where its scale set went.
func (g *generation) takeOver(old *generation) (gone []string) {
	g.rechecked, g.pruned, g.booting = old.rechecked, old.pruned, old.booting
	for key, sc := range g.scopes {
		if o := old.scopes[key]; o != nil {
			sc.carry(o)
			sc.wanted = sc.wanted || old.side(&o.cfg.Place) != g.side(&sc.cfg.Place)
		}
	}
	for key, r := range g.repos {
		if o := old.repos[key]; o != nil {
			r.carry(o)
		}
	}
	g.takeRemovals(old)
	at, gone := g.takeHosts(old)
	for _, ob := range old.l.books {
		g.takeBook(old, ob, at)
	}
	for name, st := range old.l.strays {
		g.takeStray(old, name, &st, at)
	}
	for i := range g.hosts {
		if g.hosts[i].st != nil {
			g.judge(i)
		}
	}
	g.gate()
	return gone
}

// takeHosts carries the state of each host of old that g has too. It answers where in g
// each is, -1 for one that is not, and the names of those. A host that was taken away and
// one that was added under its name since are two; both locks are held.
func (g *generation) takeHosts(old *generation) (at []int, gone []string) {
	at = make([]int, len(old.hosts))
	for j, oh := range old.hosts {
		at[j] = slices.IndexFunc(g.hosts, func(h *host) bool { return h.cfg.Name == oh.cfg.Name })
		if at[j] >= 0 && g.identity[oh.cfg.Name] == old.identity[oh.cfg.Name] {
			g.hosts[at[j]].carry(oh)
			continue
		}
		at[j], gone = -1, append(gone, oh.cfg.Name)
		if oh.noted != "" {
			g.d.Hosts.State(oh.cfg.Name, g.now(), "", DetailHostRemoved)
		}
	}
	return at, gone
}

// takeRemovals carries the registration removals old owed: into the scope
// g still holds, or as departed for one it dropped; both locks are held.
func (g *generation) takeRemovals(old *generation) {
	for key, names := range old.departed {
		if sc := g.scopes[key]; sc != nil {
			maps.Copy(sc.unregister, names)
		} else {
			g.departed[key] = names
		}
	}
	for key, o := range old.scopes {
		if g.scopes[key] == nil && len(o.unregister) > 0 {
			g.departed[key] = o.unregister
		}
	}
}

// takeStray carries old's stray name into g where its host remains, its
// profile named by g's index; both locks are held.
func (g *generation) takeStray(old *generation, name string, st *stray, at []int) {
	h := at[st.host]
	if h < 0 {
		return
	}
	c := *st
	c.host, c.profile = h, -1
	if st.profile >= 0 {
		c.profile = g.profileIndex(old.cfg.Profiles[st.profile].Name)
	}
	g.l.hold(name, &c)
}

// takeBook carries old's scale set ob and its runners into g, with old's
// host indices moved by at; both locks are held.
func (g *generation) takeBook(old *generation, ob *book, at []int) {
	nb := g.bookOf(ob.ss.Scope, ob.ss.Profile)
	if nb != nil {
		nb.carry(ob, at, g.l.profiles[nb.profile].hosts)
		s, os := g.sets[nb], old.sets[ob]
		s.polled, s.retryAt, s.held, s.lost, s.holder, s.assigned, s.queued = os.polled, os.retryAt, os.held, s.lost || os.lost, os.holder, os.assigned, os.queued
		if s.lost {
			wake(g.reensure)
		}
	}
	same := nb != nil && sameSpec(&old.cfg.Profiles[ob.profile], &g.cfg.Profiles[nb.profile])
	for name, r := range ob.runners {
		h := at[r.host]
		switch {
		case h < 0:
		case nb == nil:
			g.l.hold(name, &stray{set: keyOf(ob.ss), created: r.created, res: r.res, host: h, profile: g.profileIndex(ob.ss.Profile), recheck: true, busy: r.state == busy, repository: r.repository, ending: r.closing == exitCancelled})
		default:
			c := *r
			c.host, c.stale = h, r.stale || !same || !g.stillFor(nb, h, &old.hosts[r.host].cfg.Network)
			nb.runners[name] = &c
		}
	}
}

// stillFor reports that a runner of b on host h, made while its network was was,
// would be made there today.
func (g *generation) stillFor(b *book, h int, was *config.Network) bool {
	return slices.Contains(g.cfg.Profiles[b.profile].Hosts, g.hosts[h].cfg.Name) && reflect.DeepEqual(*was, g.hosts[h].cfg.Network)
}

// profileIndex is the profile named name's index, -1 for none.
func (g *generation) profileIndex(name string) int {
	if i, ok := g.l.byName[name]; ok {
		return i
	}
	return -1
}

// sameSpec reports that a runner built for a would be built the same for
// b: they differ at most in where and how often the profile is served.
func sameSpec(a, b *config.Profile) bool {
	x, y := a.Container, b.Container
	for _, c := range []*config.Container{&x, &y} {
		c.MaxLifetime, c.IdleTimeout = 0, 0
	}
	return reflect.DeepEqual(x, y)
}

// carry takes old's state for the same scope key. The last read of one that has
// another name now says nothing of who has that name, nor of an organization's
// repositories that are others now.
func (sc *scope) carry(o *scope) {
	sc.proof, sc.read, sc.failed, sc.above = o.proof, o.read, o.failed, o.above
	sc.unregister, sc.public, sc.wanted = o.unregister, o.public, o.wanted
	sc.unsure, sc.ensureErr = sc.unsure || o.unsure, o.ensureErr
	sc.taken = maps.Clone(o.taken)
	maps.DeleteFunc(sc.taken, func(profile string, _ github.Taken) bool { return !sc.cfg.Serves(profile) })
	if o.cfg.Name != sc.cfg.Name || !slices.Equal(o.cfg.Repos, sc.cfg.Repos) {
		sc.proof, sc.wanted = time.Time{}, true
	}
}

// carry takes old's state for the same repository.
func (r *repo) carry(o *repo) {
	r.readAt, r.readDue, r.jobs, r.partial, r.unread, r.waits, r.route = o.readAt, o.readDue, o.jobs, o.partial, o.unread, o.waits, o.route
}

// carry takes old's GitHub-side state for the same scale set: its
// assignments, skipped jobs, poll in flight and slots. A slot moves to its
// host's new index by at, and only onto hosts, the profile's hosts now:
// the ledger's trim reads only those, so a slot elsewhere would be held
// for good.
func (b *book) carry(o *book, at, hosts []int) {
	b.unplacedSince, b.lastAssigned = o.unplacedSince, o.lastAssigned
	b.asg, b.skipped, b.misses, b.jobs, b.flight = o.asg, o.skipped, o.misses, o.jobs, o.flight
	for j, n := range o.pend {
		if h := at[j]; h >= 0 && slices.Contains(hosts, h) {
			b.pend[h] += n
		}
	}
}

// gate brings every gate the ledger reads to the generation's state and
// settles it; g.mu is held.
func (g *generation) gate() {
	now := g.now()
	for b, s := range g.sets {
		b.serve = g.connected(&s.scope.cfg.Place) && !g.stopping && !s.scope.public && !s.held && !s.lost && !s.strange(now)
		b.fundable = b.serve && s.scope.private() && s.scope.whole()
	}
	for i, h := range g.hosts {
		hb := &g.l.hosts[i]
		hb.reachable = h.reachable
		hb.serving = h.serving(now)
		for pr := range hb.ready {
			hb.ready[pr] = h.reachable && h.ready != nil && h.ready[pr]
		}
	}
	g.l.settle(now)
}

// poke wakes the start worker.
func (g *generation) poke() { wake(g.kick) }

// wake signals a coalescing channel of one.
func wake(c chan struct{}) {
	select {
	case c <- struct{}{}:
	default:
	}
}

// runnerName is a new runner's name, unique within its scale set, and its
// container's: the pool, the profile and 12 random hex digits, at most 60
// bytes, inside GitHub's 64.
func (g *generation) runnerName(b *book) string {
	for {
		var r [6]byte
		_, _ = rand.Read(r[:])
		name := g.cfg.Pool.Name + "-" + b.ss.Profile + "-" + hex.EncodeToString(r[:])
		if _, taken := b.runners[name]; !taken {
			return name
		}
	}
}

// hot reports whether the budget left after every holding fits one more
// runner of some profile on a host that takes it: the sweep then reads
// every started run's jobs.
func (g *generation) hot() bool {
	g.mu.Lock()
	defer g.mu.Unlock()
	free := g.l.free()
	for pr := range g.l.profiles {
		if _, ok := g.l.fit(pr, free, nil); ok {
			return true
		}
	}
	return false
}
