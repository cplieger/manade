package pool

import (
	"context"
	"slices"
	"time"

	"github.com/cplieger/go/urlform"
	"github.com/cplieger/manade/internal/config"
	"github.com/cplieger/manade/internal/github"
)

// What a person or a program asks the pool for, beside its settings. Each act returns at
// once: a host's next pass carries it out, and the snapshot shows how it went.

// Stop ends the job on the runner named name, and reports whether it runs one. GitHub
// calls the job cancelled.
func (r *Registry) Stop(name string) bool {
	g := r.current()
	g.mu.Lock()
	defer g.mu.Unlock()
	return g.end(func(rr *runner, _ string) bool { return rr.name == name }) > 0
}

// StopWaitedFor ends the jobs that a change of the settings of the host named name waits for, and answers how
// many they are.
func (r *Registry) StopWaitedFor(name string) int {
	g := r.current()
	g.mu.Lock()
	defer g.mu.Unlock()
	i := slices.IndexFunc(g.hosts, func(h *host) bool { return h.cfg.Name == name })
	if i < 0 {
		return 0
	}
	names := g.hosts[i].waited()
	return g.end(func(rr *runner, _ string) bool { return slices.Contains(names, rr.name) })
}

// waited are the runners that a change of h's settings waits for.
func (h *host) waited() []string {
	if h.st == nil || !h.reachable {
		return nil
	}
	return h.st.Section.Waiting
}

// busyAmong counts the runners of names that have a job; g.mu is held.
func (g *generation) busyAmong(names []string) (n int) {
	if len(names) == 0 {
		return 0
	}
	for _, b := range g.l.books {
		for _, r := range b.runners {
			if r.state == busy && slices.Contains(names, r.name) {
				n++
			}
		}
	}
	return n
}

// StopLeaving ends the jobs of the repository named key on the profiles that it leaves,
// and answers how many they are. A job whose repository no message named is left alone.
func (r *Registry) StopLeaving(key string) int {
	g := r.current()
	i := slices.IndexFunc(g.cfg.Repos, func(rp config.Repo) bool { return rp.Key == key })
	if i < 0 {
		return 0
	}
	rp := &g.cfg.Repos[i]
	g.mu.Lock()
	defer g.mu.Unlock()
	return g.end(func(rr *runner, profile string) bool { return slices.Contains(rp.Leaving, profile) && rr.runs(rp) })
}

// runs reports that a message named rp as the repository of r's job.
func (r *runner) runs(rp *config.Repo) bool { return urlform.EqualASCIIFold(r.repository, rp.Name) }

// Check has host checked again for what its jobs can reach, and reports whether it can
// be: one that does not answer cannot.
func (r *Registry) Check(host string) bool {
	g := r.current()
	g.mu.Lock()
	defer g.mu.Unlock()
	for _, h := range g.hosts {
		if h.cfg.Name == host && h.reachable && h.up {
			h.asked, h.answered = g.now(), time.Time{}
			wake(h.want)
			return true
		}
	}
	return false
}

// end marks each runner with a job that match names, by its profile too, and has its host
// end it; g.mu is held.
func (g *generation) end(match func(r *runner, profile string) bool) (n int) {
	for _, b := range g.l.books {
		for _, r := range b.runners {
			if r.state != busy || !match(r, b.ss.Profile) {
				continue
			}
			if r.closing == "" {
				r.closing = exitStopped
			}
			n++
			wake(g.hosts[r.host].wake)
		}
	}
	return n
}

// TakeOver has the pool work from now on with the scale set or runner group number, which
// has the name of profile's at scope and which manade did not make. It reports false
// where another one has the name now, or none.
func (r *Registry) TakeOver(ctx context.Context, scope, profile string, number int64) (bool, error) {
	g := r.current()
	g.mu.Lock()
	sc := g.scopes[scope]
	var other github.Taken
	if sc != nil {
		other = sc.taken[profile]
	}
	g.mu.Unlock()
	if number == 0 || other.ID != number {
		return false, nil
	}
	made, known := r.made(scope)
	if !known {
		return false, errUnknown
	}
	ss := made[profile]
	ss.Scope, ss.Name, ss.Profile = scope, sc.cfg.Name, profile
	if other.Group {
		ss.ID, ss.Group = 0, number // a scale set of before stood in another group
	} else {
		ss.ID = int(number)
	}
	if err := r.record(ctx, []github.ScaleSet{ss}); err != nil {
		return false, err
	}
	wake(g.reensure)
	return true, nil
}

// PullImage has each host that profile runs on look for a newer image of it now, and
// answers how many do. One that does not answer looks for it by itself once it is back.
func (r *Registry) PullImage(ctx context.Context, profile string) int {
	g := r.current()
	g.mu.Lock()
	var on []int
	for i, h := range g.hosts {
		if h.reachable && h.up && g.runsOn(profile, h.cfg.Name) {
			on = append(on, i)
		}
	}
	g.mu.Unlock()
	if len(on) > 0 {
		r.rmu.Lock()
		r.pulls[profile] = r.now()
		r.rmu.Unlock()
	}
	asked := make(chan bool, len(on))
	for _, i := range on {
		go func() {
			err := g.api(i).PullImage(ctx, profile)
			if err != nil {
				g.log.Warn("A host was not asked for a newer image", "host", g.hosts[i].cfg.Name, "profile", profile, "error", err)
			}
			asked <- err == nil
		}()
	}
	n := 0
	for range on {
		if <-asked {
			n++
		}
	}
	return n
}

func (g *generation) runsOn(profile, host string) bool {
	i := g.profileIndex(profile)
	return i >= 0 && slices.Contains(g.cfg.Profiles[i].Hosts, host)
}
