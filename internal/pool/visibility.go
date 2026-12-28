package pool

import (
	"context"
	"errors"
	"time"

	"github.com/cplieger/manade/internal/github"
)

const (
	// proofAge is how long a visibility proof lets a scope be funded past
	// its assignments, and its assignments start a runner.
	proofAge = time.Minute
	// proofRetry spaces the reads of a scope whose last read failed.
	proofRetry = time.Minute
	// recheckEvery is the pass that reads every scope's visibility, idle
	// ones included, and its installation.
	recheckEvery = 10 * time.Minute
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
// last read, and every scope each recheckEvery, then the installations
// behind them.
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
	unread := g.unread(now, all)
	g.mu.Unlock()
	for _, sc := range unread {
		if !g.read(ctx, sc) {
			return
		}
	}
	g.routing(ctx, all, now)
	if all {
		g.reg.prune(ctx, g)
		for _, gh := range g.distinct() {
			if err := gh.ScaleSets.Recheck(ctx); err != nil && ctx.Err() == nil {
				g.log.Warn("Resolving the scopes' installations failed, so their clients stay as they are until the next pass", "error", err)
			}
		}
	}
}

// unread answers the scopes to read at now, and with all every one that is not
// known to be public; g.mu is held.
func (g *generation) unread(now time.Time, all bool) []*scope {
	var out []*scope
	for i := range g.cfg.Scopes {
		sc := g.scopes[g.cfg.Scopes[i].Key]
		if g.connected(&sc.cfg.Place) && !sc.public && (all || sc.wanted || sc.refresh(now) || !sc.failed.IsZero() && now.Sub(sc.read) >= proofRetry) {
			out = append(out, sc)
		}
	}
	return out
}

// read reads sc's visibility outside the lock; it reports false, and records
// nothing, once ctx ended.
func (g *generation) read(ctx context.Context, sc *scope) bool {
	at := g.now()
	private, err := g.side(&sc.cfg.Place).REST.Private(ctx, sc.cfg)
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
// scope proven public stays public for as long as the settings serve it:
// its sessions close and its idle runners are removed.
func (g *generation) verdict(sc *scope, private bool, err error, at time.Time) {
	sc.wanted, sc.read = false, at
	switch {
	case err != nil:
		if errors.Is(err, github.ErrRenamed) {
			g.d.Renamed()
		}
		if sc.failed.IsZero() {
			sc.failed = at
			g.log.Warn("Reading a scope's visibility failed, so the pool funds nothing for it until a read succeeds",
				"scope", sc.cfg.Name, "error", err)
		}
	case !private:
		sc.public = true
		g.log.Error("A scope's repository is public or its runner group admits public repositories, so the pool stops serving it",
			"scope", sc.cfg.Name)
		g.reg.closeScope(sc.cfg.Key)
		// The variables are deleted at once, so no new job is routed to it.
		for _, r := range sc.repos {
			r.routed, r.routeTry = time.Time{}, time.Time{}
		}
		g.wakeAll()
	default:
		if !sc.failed.IsZero() {
			g.log.Info("A scope's visibility read succeeded again, so the pool serves it", "scope", sc.cfg.Name, "after", at.Sub(sc.failed).String())
		}
		sc.failed, sc.proof = time.Time{}, at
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
