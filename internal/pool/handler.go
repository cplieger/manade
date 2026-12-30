package pool

import (
	"slices"
	"time"

	"github.com/cplieger/go/core/textsafe"
	"github.com/cplieger/go/core/urlform"
	"github.com/cplieger/manade/internal/config"
	"github.com/cplieger/manade/internal/github"
)

// capacity answers the poll's maxCapacity (ledger.capacity owns the
// figure), 0 at shutdown, for a scope proven public and for a scale set
// the generation does not hold. A figure above the slots its assignments
// hold needs a visibility proof under proofAge old; without one it is cut
// to those slots, and the visibility loop reads again at once.
func (g *generation) capacity(ss github.ScaleSet, start time.Time) int {
	g.mu.Lock()
	defer g.mu.Unlock()
	b, s := g.book(ss)
	if b == nil {
		return 0
	}
	g.gate()
	sc := s.scope
	fresh := sc.proven(start)
	figure, above := g.l.capacity(b, start, fresh)
	if above {
		sc.above = start
		if !fresh && sc.private() {
			g.wantProof(sc)
		}
	}
	for _, o := range g.l.due {
		if next := g.sets[o].scope; !next.proven(start) && next.private() {
			g.wantProof(next) // so that its poll finds it proven
		}
	}
	g.poke()
	return figure
}

// opened takes a new session's statistics: its assignments get slots as
// far as the budget covers them, and the rest are funded first as it
// frees, since GitHub never cancels an assignment of a scale set that
// keeps polling.
func (g *generation) opened(ss github.ScaleSet, st github.Stats) {
	g.mu.Lock()
	b, s := g.book(ss)
	if b == nil {
		g.mu.Unlock()
		return
	}
	s.held, s.holder = false, "" // a new key's session says nothing of an old one's
	g.gate()
	g.l.opened(b, st, g.now())
	g.nameLeft(b, s)
	g.mu.Unlock()
	g.poke()
}

// nameLeft names the assignments of b that a process before this one was told of: GitHub
// says only how many there are. The newest are left where there are more names; g.mu is
// held.
func (g *generation) nameLeft(b *book, s *set) {
	left := g.reg.before.take(b.ss)
	n := b.asg.stats.Assigned - b.asg.stats.Running - len(b.asg.named)
	for _, j := range slices.Backward(left) {
		if n <= 0 {
			return
		}
		n--
		b.asg.named[jobKey{j.Name, j.RunID}], s.queued[j.ID] = j.Repository, j.Queued
		if s.scope.cfg.Kind == config.ScopeOrg {
			s.assigned[j.ID] = assignedJob{repo: j.Repository, until: g.now().Add(foreignFor)}
		}
	}
}

// polled takes an answered poll: its assignments and its runners' job
// messages.
func (g *generation) polled(ss github.ScaleSet, poll *github.Poll) {
	g.mu.Lock()
	b, s := g.book(ss)
	if b == nil {
		g.mu.Unlock()
		return
	}
	g.admit(s, ss, poll)
	g.gate()
	g.watch(g.now())
	s.polled = poll.Ended
	g.l.polled(b, poll)
	for i := range poll.Events {
		g.job(b, s, &poll.Events[i])
	}
	if poll.Stats != nil && poll.Stats.Assigned == 0 {
		clear(s.queued)
	}
	g.mu.Unlock()
	g.poke()
}

// job hands job message e of s to the history, the metrics and the log; g.mu is held.
func (g *generation) job(b *book, s *set, e *github.Event) {
	ss := b.ss
	waited := s.times(ss.Profile, e)
	g.d.Runs.Job(ss, g.runnerHost(b, e.Runner), e, waited)
	switch e.Kind {
	case github.Assigned:
	case github.Started:
		if !e.Queued.IsZero() && !e.RunnerAssigned.IsZero() {
			g.d.Metrics.JobAssigned(ss.Profile, e.RunnerAssigned.Sub(e.Queued))
		}
		g.log.Info("job.run.started", "scope", ss.Name, "profile", ss.Profile, "runner", textsafe.SanitizeSingleLineBounded(e.Runner, 64),
			"run_id", e.RunID, "job", textsafe.SanitizeSingleLineBounded(e.Name, 128))
	case github.Completed:
		if e.Runner == "" {
			return
		}
		delete(s.scope.unregister, e.Runner)
		if !e.RunnerAssigned.IsZero() && !e.Finished.IsZero() {
			g.d.Metrics.JobFinished(ss.Profile, jobResult(e.Result), e.Finished.Sub(e.RunnerAssigned))
		}
		g.log.Info("job.run.finished", "scope", ss.Name, "profile", ss.Profile, "runner", textsafe.SanitizeSingleLineBounded(e.Runner, 64),
			"run_id", e.RunID, "job", textsafe.SanitizeSingleLineBounded(e.Name, 128), "result", textsafe.SanitizeSingleLineBounded(e.Result, 32))
	}
}

// runnerHost names the host holding runner name of b, or a stray's, empty
// when no record holds it; g.mu is held.
func (g *generation) runnerHost(b *book, name string) string {
	if r, ok := b.runners[name]; ok {
		return g.hosts[r.host].cfg.Name
	}
	if st, ok := g.l.strays[name]; ok {
		return g.hosts[st.host].cfg.Name
	}
	return ""
}

// held records whether another process holds the scale set's session, and
// the holder GitHub named. A held scale set reports nothing, so its last
// figure no longer reserves.
func (g *generation) held(ss github.ScaleSet, held bool, owner string) {
	g.mu.Lock()
	defer g.mu.Unlock()
	b, s := g.book(ss)
	if b == nil {
		return
	}
	s.held, s.holder = held, owner
	g.gate()
	if held {
		g.l.dropFlight(b, g.now())
	}
}

// lost records that GitHub no longer has the scale set: it reports
// nothing, so its last figure no longer reserves, and the scope's ensure
// runs at once.
func (g *generation) lost(ss github.ScaleSet) {
	g.mu.Lock()
	defer g.mu.Unlock()
	b, s := g.book(ss)
	if b == nil {
		return
	}
	s.lost, s.held, s.holder = true, false, ""
	g.gate()
	g.l.dropFlight(b, g.now())
	wake(g.reensure)
}

// scopeDetail names why sc is not served, the first that holds, or none;
// g.mu is held.
func (g *generation) scopeDetail(sc *scope) string {
	anySet := func(f func(*set) bool) bool {
		for _, s := range g.sets {
			if s.scope == sc && f(s) {
				return true
			}
		}
		return false
	}
	switch {
	case g.stopping:
		return DetailPoolStopping
	case !g.connected(&sc.cfg.Place):
		return DetailNotConnected
	case sc.public:
		return detailPublic
	case sc.ensureErr != nil:
		return ensureDetail(sc.ensureErr)
	case anySet(func(s *set) bool { return s.lost }):
		return detailScaleSetLost
	case anySet(func(s *set) bool { return s.held }):
		return detailHeldByOtherPool
	case anySet(func(s *set) bool { return s.strange(g.now()) }):
		return detailForeignJob
	case len(sc.taken) > 0: // which has its own condition, so what others wait for is before it
		return DetailNameTaken
	case !sc.private():
		return DetailVisibilityUnproved
	}
	return ""
}

// queued takes one sweep's reads, the sweep ending at ended. A repository read
// in part keeps its last whole read, which funds nothing: its jobs may have
// started since.
func (g *generation) queued(ended time.Time, qs []github.Queue) {
	g.mu.Lock()
	defer g.mu.Unlock()
	fresh := map[*scope]bool{}
	for _, q := range qs {
		r := g.repos[q.Repo]
		if r == nil {
			continue
		}
		if r.partial = !q.Complete; r.partial {
			if r.unread.IsZero() {
				r.unread = ended
			}
			continue
		}
		r.unread = time.Time{}
		r.take(&q, ended)
		for _, sc := range r.scopes {
			fresh[sc] = true
		}
	}
	for _, b := range g.l.books {
		sc := g.sets[b].scope
		if !fresh[sc] {
			continue
		}
		jobs, unsure := sc.jobsOf(b.ss.Profile)
		for _, sk := range g.l.reread(b, jobs, ended, unsure...) {
			g.log.Warn("job.run.not_assigned", "detail", "GitHub did not assign the queued job, so the pool skips it until its retry time",
				"scope", b.ss.Name, "profile", b.ss.Profile, "run_id", sk.job.RunID,
				"job", textsafe.SanitizeSingleLineBounded(sk.job.Name, 128), "retry", sk.until.UTC().Format(time.RFC3339))
		}
	}
	g.gate()
	g.watch(g.now())
}

// jobResult maps a JobCompleted's result to the pool's vocabulary.
func jobResult(r string) JobResult {
	switch urlform.FoldHostASCII(r) {
	case "succeeded":
		return JobSucceeded
	case "failed":
		return JobFailed
	case "canceled":
		return jobCanceled
	}
	return jobOther
}
