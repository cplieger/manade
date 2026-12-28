package pool

import (
	"context"
	"time"

	"github.com/cplieger/manade/internal/config"
)

const (
	// proofAge is how long a visibility proof lets a scope be funded past
	// its assignments, and its assignments start a runner.
	proofAge = time.Minute
	// proofRetry spaces the reads of a scope whose last read failed.
	proofRetry = time.Minute
	// recheckEvery is the pass that reads every scope's visibility, idle and
	// public ones included.
	recheckEvery = 10 * time.Minute
	// pruneEvery is how often scale sets that nobody needs are looked for, and
	// heardAfter how long a start waits with that for hosts that do not answer.
	pruneEvery, heardAfter = time.Minute, 10 * time.Minute
	// proofTick is how often the loop looks for a read due.
	proofTick = 5 * time.Second
	// refreshMargin is how long before proofAge a scope polls keep above
	// its assignments is read again: one proofTick until the loop sees it
	// due, and the read's own latency, so the next proof lands before the
	// last one lapses.
	refreshMargin = 10 * time.Second
)

// runVisibility reads visibility until ctx ends: a scope a poll found
// stale or the generation added at once, one a poll reported above its
// assignments before its proof lapses, a failed one proofRetry after its
// last read, and every scope each recheckEvery.
func (g *generation) runVisibility(ctx context.Context) {
	t := time.NewTicker(proofTick)
	defer t.Stop()
	g.visibility(ctx)
	for {
		select {
		case <-ctx.Done():
			return
		case <-g.verify:
		case <-t.C:
		}
		g.visibility(ctx)
	}
}

// visibility reads every scope due now, outside the lock, one at a time,
// then routes the scopes due; a read the stop cuts short records nothing. One
// with no key for its account is not read.
func (g *generation) visibility(ctx context.Context) {
	g.mu.Lock()
	now := g.now()
	all := now.Sub(g.rechecked) >= recheckEvery
	if all {
		g.rechecked = now
	}
	prune := !g.booting && now.Sub(g.pruned) >= pruneEvery
	if prune {
		g.pruned = now
	}
	unread := g.unread(now, all)
	if all {
		for _, sc := range g.scopes {
			g.repair(sc)
		}
	}
	g.mu.Unlock()
	for _, sc := range unread {
		if !g.read(ctx, sc) {
			return
		}
	}
	g.routing(ctx, all, now)
	if prune {
		g.reg.prune(ctx, g)
	}
}

// repair has the runner group of sc put right, where it has one; g.mu is held.
func (g *generation) repair(sc *scope) {
	if sc.cfg.Kind == config.ScopeOrg {
		sc.unsure = true
		wake(g.reensure)
	}
}

// unread answers the scopes to read at now, every one with all, but none of an
// organization before its group is made or while it is first put right, which asks
// for a read itself; g.mu is held.
func (g *generation) unread(now time.Time, all bool) []*scope {
	var out []*scope
	for i := range g.cfg.Scopes {
		sc := g.scopes[g.cfg.Scopes[i].Key]
		if sc.cfg.Kind == config.ScopeOrg && (g.lacksSets(sc) || sc.unsure && sc.ensureErr == nil) {
			continue
		}
		if g.connected(&sc.cfg.Place) && (all || !sc.public && (sc.wanted || sc.refresh(now) || g.outDue(sc, now) || !sc.failed.IsZero() && now.Sub(sc.read) >= proofRetry)) {
			out = append(out, sc)
		}
	}
	return out
}

// read reads sc's visibility outside the lock; it reports false, and records
// nothing, once ctx ended.
func (g *generation) read(ctx context.Context, sc *scope) bool {
	at := g.now()
	stand, _ := g.stand(sc)
	private, err := g.side(&sc.cfg.Place).ScaleSets.Private(ctx, stand)
	if ctx.Err() != nil {
		return false
	}
	g.mu.Lock()
	defer g.mu.Unlock()
	g.verdict(sc, private, err, at)
	return true
}

// look reports whether sc is private, by its proof or else by a read now: the
// last thing before a runner starts, since a start can have waited in the
// queue, on GitHub or for its host.
func (g *generation) look(ctx context.Context, sc *scope) bool {
	g.mu.Lock()
	proven, public := sc.proven(g.now()), sc.public
	g.mu.Unlock()
	if proven || public {
		return proven
	}
	if !g.read(ctx, sc) {
		return false
	}
	g.mu.Lock()
	defer g.mu.Unlock()
	return sc.private()
}

// verdict records a visibility read of sc begun at at; g.mu is held. A
// scope proven public is served no more, its sessions close and its idle runners
// are removed, until a later read proves it private.
func (g *generation) verdict(sc *scope, private bool, err error, at time.Time) {
	if at.Before(sc.read) { // a start reads beside the loop, and the newer read is told already
		return
	}
	sc.wanted, sc.read = false, at
	switch {
	case err != nil:
		sc.off = time.Time{}
		if sc.failed.IsZero() {
			sc.failed = at
			g.d.Reread()
			g.repair(sc)
			g.log.Warn("Reading a scope's visibility failed, so the pool funds nothing for it until a read succeeds",
				"scope", sc.cfg.Name, "error", err)
		}
	case !private:
		if sc.public {
			return
		}
		sc.public = true
		g.d.Reread()
		g.log.Error("A scope's repository is public or its runner group admits public repositories, so the pool stops serving it",
			"scope", sc.cfg.Name)
		g.reg.closeScope(sc.cfg.Key)
		// The variables are deleted at once, so no new job is routed to it.
		for _, r := range sc.repos {
			r.routed, r.routeTry = time.Time{}, time.Time{}
		}
		g.wakeAll()
	default:
		if sc.public {
			sc.public = false
			g.log.Info("A scope is private again, so the pool serves it", "scope", sc.cfg.Name)
			wake(g.reensure) // which opens its sessions
		}
		if !sc.failed.IsZero() {
			g.log.Info("A scope's visibility read succeeded again, so the pool serves it", "scope", sc.cfg.Name, "after", at.Sub(sc.failed).String())
		}
		sc.failed, sc.proof = time.Time{}, at
		if sc.off.IsZero() && !at.Before(g.offFrom(sc)) {
			sc.off = g.now()
		}
		g.poke()
	}
	g.gate()
}

// wantProof asks for sc's visibility to be read again; g.mu is held.
func (g *generation) wantProof(sc *scope) {
	sc.wanted = true
	wake(g.verify)
}

// refresh reports that a poll within proofAge reported capacity above sc's
// assignments and its proof lapses within refreshMargin. A failed scope
// waits for proofRetry instead.
func (sc *scope) refresh(now time.Time) bool {
	return sc.failed.IsZero() && now.Sub(sc.above) < proofAge && now.Sub(sc.proof) >= proofAge-refreshMargin
}
