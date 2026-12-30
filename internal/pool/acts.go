package pool

import (
	"context"
	"slices"
	"time"

	"github.com/cplieger/go/core/urlform"
	"github.com/cplieger/manade/internal/config"
)

// What a person or a program asks the pool for, beside its settings. Each act returns at
// once: a host's next pass carries it out, and the snapshot shows how it went.

// act runs do on the generation in force, which none takes the place of meanwhile. Before
// the first one it does nothing.
func (r *Registry) act(do func(g *generation)) {
	r.mu.RLock()
	defer r.mu.RUnlock()
	if r.cur != nil {
		r.cur.mu.Lock()
		defer r.cur.mu.Unlock()
		do(r.cur)
	}
}

// Stop ends the job on the runner named name, and reports whether it runs one that can be
// ended, and whether this call is the first to ask. GitHub calls the job failed.
func (r *Registry) Stop(name string) (runs, first bool) {
	r.act(func(g *generation) {
		all, fresh := g.end(func(w *working) bool { return w.name == name })
		runs, first = all > 0, fresh > 0
	})
	return runs, first
}

// StopWaitedFor ends the jobs that a change of the settings of the host named name waits
// for, and answers how many nobody had ended before.
func (r *Registry) StopWaitedFor(name string) (fresh int) {
	r.act(func(g *generation) {
		if i := slices.IndexFunc(g.hosts, func(h *host) bool { return h.cfg.Name == name }); i >= 0 {
			names := g.waitsFor(g.hosts[i])
			_, fresh = g.end(func(w *working) bool { return slices.Contains(names, w.name) })
		}
	})
	return fresh
}

// StopLeaving ends the jobs of the repository named key on the profiles that it leaves,
// and answers how many nobody had ended before. A job of a shared scale set whose
// repository nobody has named is left alone.
func (r *Registry) StopLeaving(key string) (fresh int) {
	r.act(func(g *generation) {
		if i := slices.IndexFunc(g.cfg.Repos, func(rp config.Repo) bool { return rp.Key == key }); i >= 0 {
			rp := &g.cfg.Repos[i]
			_, fresh = g.end(func(w *working) bool { return slices.Contains(rp.Leaving, w.set.profile) && w.of(rp) })
		}
	})
	return fresh
}

// Check has host checked again for what its jobs can reach, and reports whether it can
// be: one that does not answer cannot.
func (r *Registry) Check(host string) (can bool) {
	r.act(func(g *generation) {
		for _, h := range g.hosts {
			if h.cfg.Name == host && h.reachable && h.up {
				h.asked, h.answered, can = g.now(), time.Time{}, true
				wake(h.want)
			}
		}
	})
	return can
}

// working is a runner with a job, also one whose scale set the settings hold no more.
type working struct {
	name, repository string
	set              setKey
	host             int
	// ending says that its end is asked for, and endable that it can be: its host
	// answers, and GitHub has not called the job over.
	ending, endable bool
	end             func()
}

// of reports a job of rp: nobody else has one on a scale set of its own.
func (w *working) of(rp *config.Repo) bool {
	return urlform.EqualASCIIFold(w.repository, rp.Name) || w.repository == "" && w.set.scope == rp.Key
}

// atWork answers every runner with a job; g.mu is held.
func (g *generation) atWork() (out []working) {
	for _, b := range g.l.books {
		for _, r := range b.runners {
			if r.state == busy {
				out = append(out, working{
					name: r.name, repository: r.repository, set: keyOf(b.ss), host: r.host, ending: r.closing != "",
					endable: !r.completed && g.hosts[r.host].reachable, end: func() { r.closing = exitStopped },
				})
			}
		}
	}
	for name, st := range g.l.strays {
		if st.busy {
			out = append(out, working{
				name: name, repository: st.repository, set: st.set, host: st.host, ending: st.ending, endable: g.hosts[st.host].reachable,
				end: func() { st.ending = true; g.l.strays[name] = st },
			})
		}
	}
	return out
}

// end has each job that can be ended and that match names ended by its host. It answers
// how many they are, and how many were not ending before; g.mu is held.
func (g *generation) end(match func(*working) bool) (all, fresh int) {
	jobs := g.atWork()
	for i := range jobs {
		w := &jobs[i]
		if !w.endable || !match(w) {
			continue
		}
		all++
		if !w.ending {
			w.end()
			fresh++
		}
		wake(g.hosts[w.host].wake)
	}
	return all, fresh
}

// waitsFor are the runners that h waits for before it applies the settings it should have.
// What it waits for because of older ones is over once it has been sent these.
func (g *generation) waitsFor(h *host) []string {
	if h.st == nil || !h.reachable || h.st.Section.PendingHash == "" || h.st.Section.PendingHash != g.sections[h.cfg.Name].Hash {
		return nil
	}
	return h.st.Section.Waiting
}

// counted counts the jobs that match names, and those of them that can be ended and are
// not yet.
func counted(jobs []working, match func(*working) bool) (all, fresh int) {
	for i := range jobs {
		w := &jobs[i]
		if !match(w) {
			continue
		}
		all++
		if w.endable && !w.ending {
			fresh++
		}
	}
	return all, fresh
}

// TakeOver has the pool work from now on with name, a scale set or runner group that has
// the name of a profile's at scope and that manade did not make, once record has kept its
// number. It reports false where another one has the name now, or none.
func (r *Registry) TakeOver(scope string, name *TakenName, record func(id int, group int64) error) (bool, error) {
	made, known := r.made(scope)
	var at string
	r.act(func(g *generation) {
		if sc := g.scopes[scope]; sc != nil && name.ID != 0 && sc.taken[name.Profile] == name.Taken {
			at = sc.cfg.Name
		}
	})
	switch {
	case at == "":
		return false, nil
	case !known:
		return false, errUnknown
	}
	had := made[name.Profile]
	ss := had
	ss.Scope, ss.Name, ss.Profile = scope, at, name.Profile
	if name.Group {
		ss.Group = name.ID
	} else {
		ss.ID = int(name.ID)
	}
	if had.ID == ss.ID && had.Group == ss.Group {
		return true, nil // asked for before, and the place was not looked at since
	}
	// Not by r.record, which tries again what the store did not take: whoever asked was
	// told that nothing came of it.
	r.rmu.Lock()
	now := r.recorded[keyOf(ss)]
	same := now.ID == had.ID && now.Group == had.Group // else the pool has made its own since
	var err error
	if same {
		if err = record(ss.ID, ss.Group); err == nil {
			r.recorded[keyOf(ss)] = ss
		}
	}
	r.rmu.Unlock()
	if !same || err != nil {
		return false, err
	}
	r.act(func(g *generation) { wake(g.reensure) })
	return true, nil
}

// askWithin is how long a host may take to say that it looks for an image: whoever asked
// waits for all of them.
const askWithin = 5 * time.Second

// PullImage has each host that profile runs on look for a newer image of it now, and
// answers how many do. One that does not answer looks for it by itself once it is back.
func (r *Registry) PullImage(ctx context.Context, profile string) int {
	var g *generation
	var on []int
	r.act(func(cur *generation) {
		g = cur
		for i, h := range g.hosts {
			if h.reachable && h.up && g.runsOn(profile, h.cfg.Name) {
				on = append(on, i)
			}
		}
	})
	at := r.now()
	ctx, cancel := context.WithTimeout(ctx, askWithin)
	defer cancel()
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
	if n > 0 {
		r.rmu.Lock()
		r.pulls[profile] = at
		r.rmu.Unlock()
	}
	return n
}

func (g *generation) runsOn(profile, host string) bool {
	i := g.profileIndex(profile)
	return i >= 0 && slices.Contains(g.cfg.Profiles[i].Hosts, host)
}
