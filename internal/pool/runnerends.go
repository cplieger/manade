package pool

import (
	"context"
	"errors"
	"maps"
	"slices"
	"time"

	"github.com/cplieger/manade/internal/config"
)

const (
	// endsTick is how often the versions of GitHub's runner in the images are looked at,
	// endsEvery how often GitHub is asked for each, and endsRetry how soon where it did not
	// answer.
	endsTick, endsEvery, endsRetry = time.Minute, 6 * time.Hour, 10 * time.Minute
)

// runnerEnd is what GitHub says of a version of its runner.
type runnerEnd struct {
	// at is when it gets no more jobs, zero while GitHub has set no day or not answered yet.
	at time.Time
	// next is when GitHub is asked again.
	next   time.Time
	failed bool
}

var errNoKey = errors.New("pool: GitHub answers no key now")

// runEnds asks GitHub until when it sends jobs to the runners in the images, until ctx
// ends.
func (g *generation) runEnds(ctx context.Context) {
	t := time.NewTicker(endsTick)
	defer t.Stop()
	for {
		g.readEnds(ctx)
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		}
	}
}

func (g *generation) readEnds(ctx context.Context) {
	for _, version := range g.reg.endsDue(g.runners(), g.now()) {
		g.reg.noteEnd(ctx, g, version)
	}
}

// runners are the versions of GitHub's runner in the images of the hosts.
func (g *generation) runners() []string {
	g.mu.Lock()
	defer g.mu.Unlock()
	var out []string
	for h := range g.hosts {
		st := g.hosts[h].st
		if st == nil {
			continue
		}
		for i := range st.Profiles {
			if v := st.Profiles[i].Runner; v != "" && !slices.Contains(out, v) {
				out = append(out, v)
			}
		}
	}
	return out
}

// endsDue answers those of versions to ask for at now, and forgets the others that no
// image has any more.
func (r *Registry) endsDue(versions []string, now time.Time) []string {
	r.rmu.Lock()
	defer r.rmu.Unlock()
	maps.DeleteFunc(r.ends, func(v string, _ runnerEnd) bool { return !slices.Contains(versions, v) })
	return slices.DeleteFunc(versions, func(v string) bool { return now.Before(r.ends[v].next) })
}

// endsSet are the days that GitHub has set; r.rmu is held.
func (r *Registry) endsSet() map[string]time.Time {
	out := map[string]time.Time{}
	for v, e := range r.ends {
		if !e.at.IsZero() {
			out[v] = e.at
		}
	}
	return out
}

// noteEnd asks GitHub for version. Where it does not answer, what it said before stays.
func (r *Registry) noteEnd(ctx context.Context, g *generation, version string) {
	at, err := g.endOf(ctx, version)
	if ctx.Err() != nil {
		return
	}
	r.rmu.Lock()
	defer r.rmu.Unlock()
	e := r.ends[version]
	if err != nil {
		if !e.failed {
			g.log.Warn("github.runner_end.unknown", "detail", "GitHub does not say until when it sends jobs to the runner in an image, so it is asked again every ten minutes", "runner", version, "error", err)
		}
		e.failed, e.next = true, g.now().Add(endsRetry)
	} else {
		e = runnerEnd{at: at, next: g.now().Add(endsEvery)}
	}
	if r.ends == nil {
		r.ends = map[string]runnerEnd{}
	}
	r.ends[version] = e
}

// endOf asks with one key after the other until one gets an answer.
func (g *generation) endOf(ctx context.Context, version string) (at time.Time, err error) {
	err = errNoKey
	for _, p := range g.answering() {
		if at, err = g.side(p).REST.RunnerEnd(ctx, p, version); err == nil || ctx.Err() != nil {
			return at, err
		}
	}
	return time.Time{}, err
}

// answering is one place for each key, at which GitHub answered that key the last time.
func (g *generation) answering() (out []*config.Place) {
	g.mu.Lock()
	defer g.mu.Unlock()
	for i := range g.cfg.Scopes {
		p := &g.cfg.Scopes[i].Place
		asked := slices.ContainsFunc(out, func(o *config.Place) bool { return g.side(o) == g.side(p) })
		if !asked && g.connected(p) && g.scopes[p.Key].private() {
			out = append(out, p)
		}
	}
	return out
}
