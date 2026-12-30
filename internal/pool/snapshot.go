package pool

import (
	"maps"
	"slices"
	"strings"
	"time"

	"github.com/cplieger/manade/internal/github"
	"github.com/cplieger/manade/internal/hostapi"
)

// Snapshot is the pool's state at one moment, At, the source of its read
// series and of the API's live reads. The zero Snapshot is a pool with no
// generation yet.
type Snapshot struct {
	// HeadSince is when the oldest claim on the queue began waiting, zero
	// with none.
	HeadSince, At time.Time
	Sets          []SetCounts
	Hosts         []HostView
	// Profiles is the settings' profile names, in settings order.
	Profiles []string
	// Waiting is every waiting job with its reason.
	Waiting []Waiting
	// Stops is every stopping state of the settings.
	Stops []Stop
	// Orphaned is every recorded scale set the settings would not ensure,
	// sorted by scope and profile.
	Orphaned []Orphan
	// Scopes is every scope's row, in settings order.
	Scopes []ScopeStatus
	// Repos is every repository's row, in settings order.
	Repos []RepoStatus
	// Pulls is when somebody asked for a newer image of a profile last, by profile.
	Pulls map[string]time.Time
	// Ends is when GitHub sends a version of its runner no more jobs, for those in use of
	// which it has set the day.
	Ends map[string]time.Time
	// Busy is each runner with a job, sorted by name.
	Busy []BusyRunner
	// Revision is the settings revision the generation serves.
	Revision uint64
	// Booted reports that the first generation's boot pass has run.
	Booted bool
}

// SetCounts is one scale set's assignments with no runner started, its
// queued jobs the last read listed and when its last good
// poll ended, zero before one. A profile with no scale set in a scope has
// ID 0: one not serving the scope, or one whose ensure has not succeeded.
type SetCounts struct {
	Polled time.Time
	github.ScaleSet
	AssignedUnstarted, Queued int
	// Served says that jobs of it should come and start.
	Served bool
}

// Orphan is a recorded scale set the settings would not ensure, with the
// queued jobs of its profile the last read of its scope listed: none once
// the settings hold no such scope, whose jobs no read sees.
type Orphan struct {
	github.ScaleSet
	Queued int
}

// ScopeStatus is one scope's row: served, or the scope_not_served detail
// that keeps it from being served, with each scale set another pool holds
// and the owner GitHub named for it.
type ScopeStatus struct {
	Scope, Name string
	Detail      string
	Held        []HeldSet
	// Taken are the profiles whose name something manade did not make has there.
	Taken   []TakenName
	Serving bool
	// Pending says that GitHub has not answered yet whether it can be served.
	Pending bool
}

// RepoStatus is one repository of the settings: ReadAt is when the last whole
// read of its queued jobs ended and ReadDue when that read named the next, both
// zero before one. Route has no State where the variable is not the pool's.
type RepoStatus struct {
	ReadAt, ReadDue time.Time
	Repo, Name      string
	Route           RouteStatus
	// UnreadSince is when the reads of its queue began to fail, zero while they do not.
	UnreadSince time.Time
	// Served says that some of its jobs should come and start.
	Served bool
}

// TakenName is the scale set or runner group that has a profile's name.
type TakenName struct {
	Profile string
	github.Taken
}

// HeldSet is a profile's scale set whose session another pool holds.
type HeldSet struct{ Profile, Owner string }

// BusyRunner is a runner with a job, which is Ending once somebody has asked for its end
// or the pool has. Registry.Stop can end one that is Endable.
type BusyRunner struct {
	Name            string
	Ending, Endable bool
}

// Resources is a reservation in the settings' units.
type Resources struct{ MilliCPUs, Memory, Disk int64 }

// HostView is one host of the settings as the pool sees it.
type HostView struct {
	// ProvedAt is when the passing proof of the status's fingerprint
	// passed, zero while none holds; ProbeUntil is the deadline of a probe
	// in flight, zero while none runs.
	ProvedAt, ProbeUntil time.Time
	// CheckAsked is when somebody asked for a check last, and CheckEnded when one that
	// began after that ended, both zero before.
	CheckAsked, CheckEnded time.Time
	// StateSince is when State and Detail came to be what they are.
	StateSince time.Time
	// Reconciled is when the host's reconcile loop last ended a pass, and
	// ReconcileDue the deadline of its lease, which time inside a host or
	// GitHub call does not count against; both are zero before its first.
	Reconciled, ReconcileDue time.Time
	// Status is the last status read while the host answers, nil while it
	// does not; Seen is the last any pass read, nil before one.
	Status, Seen *hostapi.Status
	// Probe is the last probe's report, nil before one answered.
	Probe *hostapi.ProbeReport
	// Capacity is the budget the pool funds the host to, nil while a host
	// whose settings set none has reported none; Disk is 0 with no
	// capacity.disk.
	Capacity *Resources
	Host     string
	// State is HostReady or why the host takes no job, with its Detail.
	State  HostState
	Detail string
	// Profiles is the settings' profiles that list the host.
	Profiles []string
	Runners  []RunnerCounts
	Reserved Resources
	// ImageRefresh is how often the host looks for newer images.
	ImageRefresh time.Duration
	// WaitedFor is how many jobs a change of the host's settings waits for, and ToEnd how
	// many of them Registry.StopWaitedFor would end.
	WaitedFor, ToEnd int
	// Connected reports an open connection; Current, Status running the
	// section the generation delivers the host; ProbeFailed, that the last
	// completed probe of the status's fingerprint failed and none passed
	// since; Checkable, that Registry.Check can have it checked.
	Connected, Serving, Accepting, EgressOpen, Current, ProbeFailed, Checkable bool
}

// RunnerCounts counts one scale set's runners on a host by state.
type RunnerCounts struct {
	github.ScaleSet
	Starting, Idle, Busy int
}

// snapshot reads the generation's state now.
func (g *generation) snapshot() Snapshot {
	// orphaned waits on a record write's store I/O, so it is read before
	// g.mu is taken: holding g.mu there stalls the passes and Health.
	orph := g.reg.orphaned(g.cfg)
	g.reg.rmu.Lock()
	pulls, ends := maps.Clone(g.reg.pulls), g.reg.endsSet()
	g.reg.rmu.Unlock()
	g.mu.Lock()
	defer g.mu.Unlock()
	now := g.now()
	snap := Snapshot{
		At: now, Revision: g.rev, Booted: !g.booting, Stops: g.stops(), Orphaned: g.orphans(orph),
		Scopes: g.scopeStatuses(), Repos: g.repoStatuses(), Pulls: pulls, Ends: ends,
	}
	for i := range g.cfg.Profiles {
		snap.Profiles = append(snap.Profiles, g.cfg.Profiles[i].Name)
	}
	a := g.l.allocate(now)
	if a.headFound {
		snap.HeadSince = a.headSince
	}
	snap.Waiting = append(g.waiting(now, &a), g.takenBack()...)
	for _, b := range g.l.books {
		st := b.asg.stats
		snap.Sets = append(snap.Sets, SetCounts{ScaleSet: b.ss, AssignedUnstarted: max(0, st.Assigned-st.Running), Queued: len(b.asg.waiting(b.jobs)), Polled: g.sets[b].polled, Served: g.expects(b)})
	}
	jobs := g.atWork()
	for i := range jobs {
		snap.Busy = append(snap.Busy, BusyRunner{Name: jobs[i].name, Ending: jobs[i].ending, Endable: jobs[i].endable})
	}
	slices.SortFunc(snap.Busy, func(a, b BusyRunner) int { return strings.Compare(a.Name, b.Name) })
	snap.Sets = append(snap.Sets, g.unserved()...)
	free := g.l.free()
	for h := range g.hosts {
		held := g.l.hosts[h].budget.minus(free[h])
		v := g.hostView(h, now)
		v.Reserved, v.Runners = Resources{MilliCPUs: held.cpu, Memory: held.mem, Disk: held.disk}, g.l.runnerCounts(h)
		snap.Hosts = append(snap.Hosts, v)
	}
	return snap
}

// hostView is host i's view at now, its reservation and runners aside;
// g.mu is held.
func (g *generation) hostView(i int, now time.Time) HostView {
	h, hb := g.hosts[i], &g.l.hosts[i]
	_, connected := g.d.Links.Host(h.cfg.Name)
	v := HostView{
		Host: h.cfg.Name, Seen: h.st, Probe: h.report, Reconciled: h.passed, ReconcileDue: h.beat.Add(reconcileLease),
		ImageRefresh: g.cfg.Pool.ImageRefresh.Duration(), Connected: connected, CheckAsked: h.asked, CheckEnded: h.answered, Serving: h.serving(now), Accepting: h.cfg.Accepting,
		EgressOpen: h.cfg.Egress.Open, ProbeFailed: h.fprint != "" && h.failed == h.fprint, Checkable: h.reachable && h.up,
		StateSince: h.notedAt,
	}
	names := g.waitsFor(h)
	v.WaitedFor, v.ToEnd = counted(g.atWork(), func(w *working) bool { return slices.Contains(names, w.name) })
	v.State, v.Detail = stateOf(h, now)
	switch {
	case h.waiting:
		v.ReconcileDue = now.Add(reconcileLease)
	case h.beat.IsZero():
		v.ReconcileDue = time.Time{}
	}
	if h.reachable {
		v.Status, v.Current = h.st, h.current
	}
	if h.proved != "" && h.proved == h.fprint {
		v.ProvedAt = h.provedAt
	}
	if h.probing != "" {
		v.ProbeUntil = h.probeUntil
	}
	if !hb.reported || h.st != nil {
		c := Resources{MilliCPUs: hb.budget.cpu, Memory: hb.budget.mem}
		if hb.disk {
			c.Disk = hb.budget.disk
		}
		v.Capacity = &c
	}
	for j := range g.cfg.Profiles {
		if slices.Contains(g.cfg.Profiles[j].Hosts, h.cfg.Name) {
			v.Profiles = append(v.Profiles, g.cfg.Profiles[j].Name)
		}
	}
	return v
}

// expects says that jobs of b should come and start; g.mu is held.
func (g *generation) expects(b *book) bool { return b.serve && g.sets[b].scope.private() }

func (g *generation) repoStatuses() []RepoStatus {
	out := make([]RepoStatus, 0, len(g.cfg.Repos))
	for i := range g.cfg.Repos {
		r := g.repos[g.cfg.Repos[i].Key]
		st := RepoStatus{Repo: r.cfg.Key, Name: r.cfg.Name, ReadAt: r.readAt, ReadDue: r.readDue, UnreadSince: r.unread}
		st.Served = slices.ContainsFunc(g.l.books, func(b *book) bool { return g.expects(b) && slices.Contains(r.scopes, g.sets[b].scope) })
		if r.cfg.WriteVariable {
			st.Route = r.route
			if st.Route.State == "" {
				st.Route = RouteStatus{Variable: g.cfg.Pool.RunnerVariable, State: routePending}
			}
		}
		out = append(out, st)
	}
	return out
}

// scopeStatuses answers every scope's row; g.mu is held.
func (g *generation) scopeStatuses() []ScopeStatus {
	out := make([]ScopeStatus, 0, len(g.cfg.Scopes))
	for i := range g.cfg.Scopes {
		sc := g.scopes[g.cfg.Scopes[i].Key]
		st := ScopeStatus{Scope: sc.cfg.Key, Name: sc.cfg.Name, Detail: g.scopeDetail(sc)}
		st.Serving = st.Detail == ""
		for _, profile := range slices.Sorted(maps.Keys(sc.taken)) {
			st.Taken = append(st.Taken, TakenName{Profile: profile, Taken: sc.taken[profile]})
		}
		st.Pending = !st.Serving && !sc.public && sc.failed.IsZero() && sc.proof.IsZero() && sc.ensureErr == nil && g.connected(&sc.cfg.Place)
		for _, b := range g.l.books {
			if s := g.sets[b]; s.scope == sc && s.held {
				st.Held = append(st.Held, HeldSet{Profile: b.ss.Profile, Owner: s.holder})
			}
		}
		out = append(out, st)
	}
	return out
}

// runnerCounts counts, by state, the runners of each scale set whose
// profile lists host h, or that runs there.
func (l *ledger) runnerCounts(h int) []RunnerCounts {
	var out []RunnerCounts
	for _, b := range l.books {
		c := RunnerCounts{ScaleSet: b.ss}
		listed := slices.Contains(l.profiles[b.profile].hosts, h)
		for _, r := range b.runners {
			if r.host != h {
				continue
			}
			listed = true
			switch r.state {
			case starting:
				c.Starting++
			case idle:
				c.Idle++
			case busy:
				c.Busy++
			}
		}
		if listed {
			out = append(out, c)
		}
	}
	return out
}

// orphans counts the queued jobs of each orphaned scale set the scope's
// last read lists; g.mu is held.
func (g *generation) orphans(sets []github.ScaleSet) []Orphan {
	out := make([]Orphan, 0, len(sets))
	for _, ss := range sets {
		if sc := g.scopeConfig(ss.Scope); sc != nil {
			ss.Name = sc.Name
		}
		o := Orphan{ScaleSet: ss}
		if sc := g.scopes[ss.Scope]; sc != nil {
			for _, r := range sc.repos {
				o.Queued += len(r.jobsOf(ss.Profile))
			}
		}
		out = append(out, o)
	}
	return out
}

// unserved counts, for each repository, the queued jobs of profiles with no
// scale set for it; g.mu is held.
func (g *generation) unserved() []SetCounts {
	var out []SetCounts
	for i := range g.cfg.Repos {
		r := g.repos[g.cfg.Repos[i].Key]
		for j := range g.cfg.Profiles {
			name := g.cfg.Profiles[j].Name
			sc := r.at(name)
			if n := len(r.jobsOf(name)); n > 0 && (sc == nil || g.bookOf(sc.cfg.Key, name) == nil) {
				out = append(out, SetCounts{Scope: r.cfg.Key, Name: r.cfg.Name, Profile: name, Queued: n})
			}
		}
	}
	return out
}
