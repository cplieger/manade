package pool

import (
	"errors"
	"slices"
	"time"

	"github.com/cplieger/manade/internal/github"
	"github.com/cplieger/manade/internal/hostapi"
)

// HostReason is why one host of a waiting job's profile gives it no runner
// now, a closed set.
type HostReason string

// The host reasons, in the order the first that holds is taken.
const (
	hostOtherArchitecture  HostReason = "other_architecture"
	hostTooSmall           HostReason = "too_small"
	HostDisconnected       HostReason = "disconnected"
	hostDraining           HostReason = "draining"
	hostSettingsNotApplied HostReason = "settings_not_applied"
	hostProving            HostReason = "proving"
	HostUnproved           HostReason = "unproved"
	HostNotReady           HostReason = "not_ready"
	hostImagePulling       HostReason = "image_pulling"
	hostHeld               HostReason = "held"
	hostFull               HostReason = "full"
)

// JobReason is why a job waits, a closed set: the first that applies,
// so it reads as close to running as any of its hosts lets it.
type JobReason string

// The job reasons.
const (
	JobStarting           JobReason = "starting"
	jobAwaitingAssignment JobReason = "awaiting_assignment"
	jobUnassignable       JobReason = "unassignable"
	jobScopeNotServed     JobReason = "scope_not_served"
	JobProfileLimit       JobReason = "profile_limit"
	jobHeldForOlder       JobReason = "held_for_older"
	JobWaitingForSlot     JobReason = "waiting_for_slot"
	jobImagePulling       JobReason = "image_pulling"
	jobProving            JobReason = "proving"
	jobHostNotReady       JobReason = "host_not_ready"
	JobNoHostServing      JobReason = "no_host_serving"
	jobTooLarge           JobReason = "too_large"
	jobOtherArchitecture  JobReason = "other_architecture"
	// The two of a job that no profile takes: none has its labels, or the one that has
	// them may not serve its repository.
	JobNoProfile      JobReason = "no_profile"
	JobProfileRefuses JobReason = "profile_refuses"
)

// JobReasons is every JobReason, nearest running first; a tie for the
// reason a job waited under longest goes to the one nearer running.
var JobReasons = []JobReason{
	JobStarting, jobAwaitingAssignment, jobUnassignable, jobScopeNotServed, JobProfileLimit, jobHeldForOlder,
	JobWaitingForSlot, jobImagePulling, jobProving, jobHostNotReady, JobNoHostServing, jobTooLarge, jobOtherArchitecture,
	JobProfileRefuses, JobNoProfile,
}

// The details beside a reason that names a cause of its own: a scope not
// served, and a host's own not_ready or settings_not_applied. A section
// state (hostapi.SectionState) or a profile's readiness reason
// (hostapi.Reason) is passed through as its own text.
const (
	detailEnsureFailed       = "ensure_failed"
	DetailNotConnected       = "github_not_connected"
	DetailUnconfirmed        = "settings_unconfirmed"
	DetailHeldByOtherPool    = "held_by_other_pool"
	detailScaleSetLost       = "scale_set_lost"
	DetailNameTaken          = "name_taken"
	detailForeignJob         = "foreign_job"
	detailPublic             = "public"
	DetailVisibilityUnproved = "visibility_unproved"
	detailQueueReadPartial   = "queue_read_partial"
	DetailPoolStopping       = "pool_stopping"
	detailAdopting           = "adopting"
	DetailCapacityOverLimits = "capacity_over_limits"
	detailProfileRefused     = "profile_refused"
)

// Waiting is one job waiting for a runner: an assignment GitHub made with
// no runner started (Assigned, which no read names) or a queued job the
// last read listed, its reason with the facts the client words it from,
// and each host of its profile with that host's own reason.
type Waiting struct {
	Created time.Time
	github.ScaleSet
	// Repo is the job's repository, "" for one GitHub has assigned.
	Repo, Name string
	Reason     JobReason
	// Detail names the cause beside scope_not_served, and HeldBy the
	// other pool's owner beside held_by_other_pool.
	Detail, HeldBy string
	Hosts          []HostWait
	// Labels are the job's, beside JobNoProfile.
	Labels []string
	RunID  int64
	// Runners and Limit are the profile's runners and slots and its
	// max_runners, beside JobProfileLimit.
	Runners, Limit int
	Assigned       bool
}

// HostWait is one host's reason for a waiting job, with its runners and
// max_runners (0 for none) beside full.
type HostWait struct {
	Host           string
	Reason         HostReason
	Detail         string
	Runners, Limit int
}

// waiting answers every waiting job with its reason from allocation a, the
// allocator's verdict at now; g.mu is held.
func (g *generation) waiting(now time.Time, a *allocation) []Waiting {
	var out []Waiting
	used := g.l.used()
	for bi, b := range g.l.books {
		st := b.asg.stats
		unstarted := max(0, st.Assigned-st.Running)
		starting := min(unstarted, g.l.covering(b)+sum(b.pend))
		for range starting {
			out = append(out, Waiting{ScaleSet: b.ss, Assigned: true, Reason: JobStarting})
		}
		for range unstarted - starting {
			w := Waiting{ScaleSet: b.ss, Assigned: true}
			g.slotReason(&w, bi, a, used, now)
			out = append(out, w)
		}
		rank := 0
		for _, j := range b.asg.waiting(b.jobs) {
			w := Waiting{ScaleSet: b.ss, Repo: j.Repo, Created: j.Created, Name: j.Name, RunID: j.RunID}
			switch {
			case now.Before(b.skipped[jobKey{j.Name, j.RunID}].until):
				w.Reason = jobUnassignable
			case !b.fundable:
				g.notServed(&w, b)
			case a.funded[[2]int{bi, rank}]:
				w.Reason = jobAwaitingAssignment
			default:
				g.slotReason(&w, bi, a, used, now)
			}
			if w.Reason != jobUnassignable && b.fundable {
				rank++
			}
			out = append(out, w)
		}
	}
	return slices.Concat(out, g.unensured(), g.unmatched())
}

// unmatched answers the queued jobs that no profile takes. A runner that is not ours can
// still take one of them.
func (g *generation) unmatched() (out []Waiting) {
	for i := range g.cfg.Repos {
		r := g.repos[g.cfg.Repos[i].Key]
		for _, j := range r.jobs {
			w := Waiting{Repo: r.cfg.Key, Profile: j.Profile, Created: j.Created, Name: j.Name, RunID: j.RunID, Labels: j.Labels}
			switch {
			case j.Profile == "":
				w.Reason = JobNoProfile
			case !r.cfg.Serves(j.Profile):
				w.Reason = JobProfileRefuses
			default:
				continue
			}
			out = append(out, w)
		}
	}
	return out
}

// takenBack answers the queued jobs that GitHub has taken back since the last poll, each
// of which it assigns again or lists as waiting by the next; g.mu is held.
func (g *generation) takenBack() (out []Waiting) {
	for _, b := range g.l.books {
		for _, j := range b.jobs {
			if _, kept := b.asg.kept[jobKey{j.Name, j.RunID}]; kept {
				out = append(out, Waiting{ScaleSet: b.ss, Repo: j.Repo, Created: j.Created, Name: j.Name, RunID: j.RunID, Reason: jobAwaitingAssignment})
			}
		}
	}
	return out
}

// slotReason fills w's reason for a job of book bi that a holds no slot
// for: the profile's cap, then the nearest any host comes to a slot.
func (g *generation) slotReason(w *Waiting, bi int, a *allocation, used []int, now time.Time) {
	b := g.l.books[bi]
	p := b.profile
	if !g.l.underCap(p, used) {
		w.Reason, w.Runners, w.Limit = JobProfileLimit, used[p], g.l.profiles[p].max
		return
	}
	for _, h := range g.l.profiles[p].hosts {
		w.Hosts = append(w.Hosts, g.hostWait(p, h, a, a.claimant[bi], now))
	}
	has := func(rs ...HostReason) bool {
		return slices.ContainsFunc(w.Hosts, func(hw HostWait) bool { return slices.Contains(rs, hw.Reason) })
	}
	switch {
	case has(hostHeld):
		w.Reason = jobHeldForOlder
	case has(hostFull):
		w.Reason = JobWaitingForSlot
	case has(hostImagePulling):
		w.Reason = jobImagePulling
	case has(hostProving):
		w.Reason = jobProving
	case has(hostSettingsNotApplied, HostNotReady):
		w.Reason = jobHostNotReady
	case has(HostDisconnected, hostDraining, HostUnproved):
		w.Reason = JobNoHostServing
	case has(hostOtherArchitecture) && !has(hostTooSmall):
		w.Reason = jobOtherArchitecture
	default:
		w.Reason = jobTooLarge
	}
}

// hostWait is host h's reason for a job of profile p that a holds no slot for. One whose
// processor is another one never will have one, whatever else it lacks.
func (g *generation) hostWait(p, h int, a *allocation, claimant bool, now time.Time) HostWait {
	if ho := g.hosts[h]; ho.st != nil && !g.cfg.Profiles[p].Architecture.Fits(ho.st.Architecture) {
		return HostWait{Host: ho.cfg.Name, Reason: hostOtherArchitecture}
	}
	return g.slotWait(p, h, a, claimant, now)
}

// slotWait is hostWait's for a host with the processor that p needs; claimant reports that
// a holds h for that job's book. A host whose budget waits on its first report is never too
// small.
func (g *generation) slotWait(p, h int, a *allocation, claimant bool, now time.Time) HostWait {
	ho, hb := g.hosts[h], &g.l.hosts[h]
	w := HostWait{Host: ho.cfg.Name}
	slot := g.l.slot(p, h)
	switch {
	case (!hb.reported || ho.st != nil) && !slot.within(hb.budget):
		w.Reason = hostTooSmall
	case !ho.reachable || !ho.cfg.Accepting || !ho.current || ho.proof(now) != proofHeld:
		w.Reason, w.Detail = unserved(ho, now)
	case !ho.settled:
		w.Reason, w.Detail = HostNotReady, detailAdopting
	case ho.admit != nil:
		w.Reason, w.Detail = HostNotReady, DetailCapacityOverLimits
	case !hb.ready[p]:
		w.Reason, w.Detail = profileWait(ho.st, g.cfg.Profiles[p].Name)
	case slot.within(a.left[h]) && a.held[h] && !claimant:
		w.Reason = hostHeld
	default:
		w.Reason, w.Runners = hostFull, g.runnersOn(h)
		if hb.budget.runners < unbounded {
			w.Limit = int(hb.budget.runners)
		}
	}
	return w
}

// unserved is why ho, connected or not, takes nothing before its own
// readiness counts: its connection, its drain, its section or its proof.
func unserved(ho *host, now time.Time) (reason HostReason, detail string) {
	switch {
	case !ho.reachable:
		return HostDisconnected, ""
	case !ho.cfg.Accepting:
		return hostDraining, ""
	case !ho.current:
		return hostSettingsNotApplied, sectionDetail(ho.st)
	case ho.proof(now) == proofPending:
		return hostProving, ""
	}
	return HostUnproved, ""
}

// sectionDetail names why a host does not run the section last delivered:
// its section state, or waiting for the section while it runs an older one.
func sectionDetail(st *hostapi.Status) string {
	if st == nil || st.Section.State == hostapi.SectionRunning {
		return string(hostapi.SectionWaiting)
	}
	return string(st.Section.State)
}

// profileWait reads why a host's status lists the profile not ready.
func profileWait(st *hostapi.Status, profile string) (reason HostReason, detail string) {
	i := slices.IndexFunc(st.Profiles, func(ps hostapi.ProfileStatus) bool { return ps.Name == profile })
	if i < 0 {
		return HostNotReady, detailProfileRefused
	}
	switch r := st.Profiles[i].Reason; r {
	case hostapi.ReasonPulling, hostapi.ReasonImageMissing:
		return hostImagePulling, ""
	case hostapi.ReasonEgressChangePending, hostapi.ReasonEgressChangeFailed, hostapi.ReasonRestartPending:
		return hostSettingsNotApplied, string(r)
	default:
		return HostNotReady, string(r)
	}
}

// runnersOn counts the runners and strays holding a reservation on host h.
func (g *generation) runnersOn(h int) int {
	n := 0
	for _, b := range g.l.books {
		for _, r := range b.runners {
			if r.host == h {
				n++
			}
		}
	}
	for _, st := range g.l.strays {
		if st.host == h {
			n++
		}
	}
	return n
}

// notServed gives w, a job of b, its scope_not_served reason: the detail
// and, beside held_by_other_pool, the holder; g.mu is held.
func (g *generation) notServed(w *Waiting, b *book) {
	w.Reason, w.Detail = jobScopeNotServed, g.unservedDetail(b)
	if w.Detail == DetailHeldByOtherPool {
		w.HeldBy = g.sets[b].holder
	}
}

// unservedDetail names why b funds nothing; g.mu is held.
func (g *generation) unservedDetail(b *book) string {
	s := g.sets[b]
	switch {
	case g.stopping:
		return DetailPoolStopping
	case !g.connected(&s.scope.cfg.Place):
		return g.noKey()
	case s.scope.public:
		return detailPublic
	case s.lost && s.scope.ensureErr != nil:
		return ensureDetail(s.scope.ensureErr)
	case s.lost:
		return detailScaleSetLost
	case s.held:
		return DetailHeldByOtherPool
	case !s.scope.private():
		return DetailVisibilityUnproved
	case s.strange(g.now()):
		return detailForeignJob
	}
	return detailQueueReadPartial
}

// unensured answers the queued jobs of each profile serving a scope that
// has no scale set of it yet: its ensure failed or has not answered.
func (g *generation) unensured() []Waiting {
	var out []Waiting
	for i := range g.cfg.Scopes {
		sc := g.scopes[g.cfg.Scopes[i].Key]
		for j := range g.cfg.Profiles {
			pr := &g.cfg.Profiles[j]
			if !sc.cfg.Serves(pr.Name) || g.bookOf(sc.cfg.Key, pr.Name) != nil {
				continue
			}
			detail := g.noKey()
			if g.connected(&sc.cfg.Place) {
				detail = sc.unensuredDetail(pr.Name)
			}
			jobs, unsure := sc.jobsOf(pr.Name)
			for _, job := range append(jobs, unsure...) {
				out = append(out, Waiting{
					Scope: sc.cfg.Key, Repo: job.Repo, Profile: pr.Name, Created: job.Created, Name: job.Name, RunID: job.RunID,
					Reason: jobScopeNotServed, Detail: detail,
				})
			}
		}
	}
	return out
}

// unensuredDetail names why sc has no scale set of profile.
func (sc *scope) unensuredDetail(profile string) string {
	if _, taken := sc.taken[profile]; taken && sc.ensureErr == nil {
		return DetailNameTaken
	}
	return ensureDetail(sc.ensureErr)
}

// ensureDetail names why a scope's scale sets were not ensured: no
// credential, no proof that it is private, or a failed call.
func ensureDetail(err error) string {
	switch {
	case errors.Is(err, errNoCredential):
		return DetailNotConnected
	case errors.Is(err, errUnproven):
		return DetailVisibilityUnproved
	}
	return detailEnsureFailed
}
