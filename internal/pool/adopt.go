package pool

import (
	"cmp"
	"context"
	"errors"
	"time"

	"github.com/cplieger/manade/internal/config"
	"github.com/cplieger/manade/internal/github"
	"github.com/cplieger/manade/internal/hostapi"
)

// adopt takes a runner host i lists that no record holds: a previous
// process's, one whose scale set or scope the settings no longer hold, or
// a stray a generation change left to be judged. An ended or failed one is
// removed, and so is one of a repository that is not to be seen any more, one still being started is held as starting, and a running one
// is judged by adoptRunning. It reports false while a runner that may
// hold a job is left with no reservation.
func (g *generation) adopt(ctx context.Context, i int, a *action) bool {
	lr := &a.lr
	sc := g.scopeConfig(lr.Scope)
	if sc == nil && lr.State != hostapi.StateExited && lr.State != hostapi.StateFailed {
		// GitHub cannot be asked whether it has a job, and its next would be a
		// stranger's.
		g.log.Warn("pool.runner.repository_gone", "detail", "the repository is not to be seen any more, so the runner is removed",
			"host", g.hosts[i].cfg.Name, "scope", lr.Scope, "profile", lr.Profile, "runner", lr.Name)
		return g.remove(ctx, i, lr.Name)
	}
	switch lr.State {
	case hostapi.StateExited, hostapi.StateFailed:
		if !g.endListed(ctx, i, lr, recordlessExit(lr)) {
			return true
		}
		if a.b != nil && lr.State == hostapi.StateExited {
			g.d.Metrics.RunnerExited(g.hosts[i].cfg.Name, a.b.ss, recordlessExit(lr))
		}
		if sc != nil {
			g.unregister(ctx, lr.Scope, lr.Name, int64(lr.RunnerID))
		}
		return true
	case hostapi.StateCreating, hostapi.StateStarting:
		g.hold(i, a, starting)
		return true
	default:
		return g.adoptRunning(ctx, i, a, sc)
	}
}

// adoptRunning judges a running runner no record holds, in scope sc: busy
// is held with the limits its host built it with, and idle is deregistered
// and removed, since a scale set with no session gets it no job. One GitHub does
// not answer for keeps its reservation until it does, or the runner ends or
// passes its lifetime, so no host waits on a scope it cannot read. With no
// credential to ask with, one that waited for a job when the credential went is
// removed: nobody can tell any more whose job it would get.
func (g *generation) adoptRunning(ctx context.Context, i int, a *action, sc *config.Scope) bool {
	lr := &a.lr
	dropped := g.scopes[lr.Scope] == nil
	gr, found, err := g.side(&sc.Place).REST.Runner(ctx, &sc.Place, int64(lr.RunnerID))
	switch {
	case errors.Is(err, errNoCredential) && g.waited(lr.Name):
		return g.remove(ctx, i, lr.Name)
	case err != nil && (dropped || errors.Is(err, errNoCredential)):
		g.hold(i, a, busy)
		return true
	case err != nil:
		return g.holdUnread(ctx, i, a, err)
	case !found:
		return g.remove(ctx, i, lr.Name)
	case gr.Busy:
		g.hold(i, a, busy)
		return true
	}
	switch err := g.side(&sc.Place).ScaleSets.RemoveRunner(ctx, sc, int64(lr.RunnerID)); {
	case err == nil:
		return g.remove(ctx, i, lr.Name)
	case errors.Is(err, github.ErrRunnerBusy):
		g.hold(i, a, busy)
		return true
	case dropped:
		g.hold(i, a, busy)
		return true
	default:
		return g.holdUnread(ctx, i, a, err)
	}
}

// waited reports a runner that a generation change left waiting for a job.
func (g *generation) waited(name string) bool {
	g.mu.Lock()
	defer g.mu.Unlock()
	st, held := g.l.strays[name]
	return held && st.recheck && !st.busy
}

// holdUnread keeps the room of a runner that GitHub did not answer for, and has
// the next pass ask again; it reports false once ctx ended.
func (g *generation) holdUnread(ctx context.Context, i int, a *action, err error) bool {
	if ctx.Err() != nil {
		return false
	}
	g.mu.Lock()
	defer g.mu.Unlock()
	if _, held := g.l.strays[a.lr.Name]; !held {
		g.log.Warn("pool.runner.unknown", "detail", "GitHub did not answer for a runner that no record holds, so its room is kept and each pass asks again",
			"host", g.hosts[i].cfg.Name, "scope", g.nameOf(a.lr.Scope), "runner", a.lr.Name, "error", err)
	}
	g.holdStray(i, &a.lr, true)
	return true
}

// hold gives an adopted runner its record, or a stray's reservation when
// no scale set of the settings holds it, with the limits its host reports.
func (g *generation) hold(i int, a *action, state runnerState) {
	lr := &a.lr
	g.mu.Lock()
	defer g.mu.Unlock()
	if a.b == nil {
		g.holdStray(i, lr, false)
		return
	}
	delete(g.l.strays, lr.Name)
	if _, taken := a.b.runners[lr.Name]; taken {
		return
	}
	rr := a.b.adopt(lr.Name, i, g.limits(i, &lr.Limits), state)
	// The lifetime counts from the container's start, over restarts of both sides:
	// the host says how long ago that was, and no clock is compared with another.
	rr.id, rr.instance, rr.answered, rr.counted, rr.created = int64(lr.RunnerID), a.inst, a.begin, state == busy, g.now().Add(-ranFor(lr))
	rr.image = lr.Image
	rr.repository = g.reg.before.of(lr.Name)
	g.l.settle(g.now())
	g.log.Info("pool.runner.adopted", "host", g.hosts[i].cfg.Name, "scope", g.nameOf(lr.Scope), "profile", lr.Profile, "runner", lr.Name, "state", string(lr.State))
}

// holdStray gives a runner no scale set holds its reservation, and with recheck
// has the next pass judge it again. One nobody knew to be waiting can have a job;
// g.mu is held.
func (g *generation) holdStray(i int, lr *hostapi.Runner, recheck bool) {
	st, held := g.l.strays[lr.Name]
	if !held {
		st.created, st.busy = g.now().Add(-ranFor(lr)), true
	}
	g.l.hold(lr.Name, &stray{
		set: setKey{lr.Scope, lr.Profile}, res: g.limits(i, &lr.Limits), host: i, profile: g.profileIndex(lr.Profile), created: st.created,
		recheck: recheck, busy: st.busy, said: st.said, ending: st.ending, closing: st.closing, repository: cmp.Or(st.repository, g.reg.before.of(lr.Name)),
	})
	if !recheck { // else nobody knows yet
		g.sayHeld(i, lr)
	}
	g.l.settle(g.now())
}

// sayHeld says once of a stray that it stays until it ends; g.mu is held.
func (g *generation) sayHeld(i int, lr *hostapi.Runner) {
	st := g.l.strays[lr.Name]
	if st.said {
		return
	}
	st.said = true
	g.l.strays[lr.Name] = st
	g.log.Info("pool.runner.held", "detail", "no scale set of the settings holds it, so its room stays taken until it ends", "host", g.hosts[i].cfg.Name,
		"scope", g.nameOf(lr.Scope), "profile", lr.Profile, "runner", lr.Name)
}

// ranFor is how long lr has run by its host's word.
func ranFor(lr *hostapi.Runner) time.Duration { return time.Duration(lr.Ran) * time.Millisecond }

// endStray removes an ended runner of no scale set the settings hold and
// frees its reservation.
func (g *generation) endStray(ctx context.Context, i int, lr *hostapi.Runner) {
	g.mu.Lock()
	st, held := g.l.strays[lr.Name]
	if held && st.closing == "" && lr.State == hostapi.StateRunning { // it is ended here
		st.closing = map[bool]ExitReason{true: exitCancelled, false: exitLifetime}[st.ending]
		g.l.strays[lr.Name] = st
	}
	reason := cmp.Or(st.closing, recordlessExit(lr))
	g.mu.Unlock()
	if !g.endListed(ctx, i, lr, reason) {
		return
	}
	g.mu.Lock()
	g.l.release(lr.Name, g.now())
	g.mu.Unlock()
	g.unregister(ctx, lr.Scope, lr.Name, int64(lr.RunnerID))
}

// endListed removes a runner no record holds, handing its end to the run
// history with its evidence unless it never ran, and reports whether its
// container is gone.
func (g *generation) endListed(ctx context.Context, i int, lr *hostapi.Runner, reason ExitReason) bool {
	if lr.State != hostapi.StateExited && lr.State != hostapi.StateRunning {
		return g.remove(ctx, i, lr.Name)
	}
	ev, ok := g.endContainer(ctx, i, lr, reason)
	if ok {
		g.mu.Lock()
		scope := g.nameOf(lr.Scope)
		g.mu.Unlock()
		g.sayEnded(ctx, i, lr, scope, reason, &ev)
		g.exited(ctx, g.hosts[i].cfg.Name, lr.Name, reason, &ev)
	}
	return ok
}

// limits is the reservation of a runner built with lim on host i: its
// quota, memory, and its disk where the host's budget
// counts disk; g.mu is held.
func (g *generation) limits(i int, lim *hostapi.Limits) res {
	r := res{cpu: int64(lim.MilliCPUs), mem: int64(lim.Memory), runners: 1}
	if g.l.hosts[i].disk {
		r.disk = int64(lim.Disk)
	}
	return r
}
