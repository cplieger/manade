package pool

import (
	"slices"

	"github.com/cplieger/go/urlform"
	"github.com/cplieger/manade/internal/github"
)

// Stop is a profile that leaves a repository as the pool reads it, with the
// repository's queued and assigned jobs of it; Jobs are the queued ones its
// last read named, which Stop now leaves queued. Ended reports that every one
// of them has run, read from statistics GitHub sent and a queue read that both
// came after this generation was built.
type Stop struct {
	Repo, Name       string
	Profile          string
	Jobs             []github.QueuedJob
	Queued, Assigned int
	Ended            bool
}

// settler ends the stopping states the pool read as ended, from settings
// revision rev: it writes off whose jobs of which profile the pool runs, each with its
// journal row, and hands the next revision to Registry.Apply. Settle must
// return at once and owns retrying a commit that fails: a generation hands
// each stop it read ended once. A stop of a revision older than the
// settings in force is dropped, since the generation serving those reads
// its counts again and hands it once more.
type settler interface {
	Settle(rev uint64, ended []Stop)
}

// stops reads every stopping state of the generation's settings; g.mu is
// held.
func (g *generation) stops() []Stop {
	var out []Stop
	for i := range g.cfg.Repos {
		r := g.repos[g.cfg.Repos[i].Key]
		for _, profile := range r.cfg.Leaving {
			st := Stop{Repo: r.cfg.Key, Name: r.cfg.Name, Profile: profile, Ended: true}
			g.count(&st, r)
			out = append(out, st)
		}
	}
	return out
}

// count fills st with r's jobs, and whether they have all run, read after its
// routing variable settled in this generation, so no job routed before the
// variable changed is missed: first reads that list none, then a poll that
// counts none. A public scope leaves nothing the pool can run;
// a profile with no scale set recorded yet cannot be read, so it has not ended.
func (g *generation) count(st *Stop, r *repo) {
	sc := r.at(st.Profile)
	if sc == nil || sc.public {
		return
	}
	b := g.bookOf(sc.cfg.Key, st.Profile)
	if b == nil {
		st.Ended = false
		return
	}
	st.Jobs = r.jobsOf(st.Profile)
	st.Queued, st.Assigned = max(len(st.Jobs), b.asg.stats.Available-sc.queuedElsewhere(b, r)), sc.assigned(b, r)
	// A job the reads did not list had started, so a poll after them counts it.
	empty := r.empty[st.Profile]
	st.Ended = !r.routed.IsZero() && empty.After(r.routed) && b.asg.at.After(empty) && st.Queued == 0 && st.Assigned == 0
}

// queuedElsewhere counts the queued jobs of b's profile the other repositories
// of sc are known to have, those GitHub has assigned since left out.
func (sc *scope) queuedElsewhere(b *book, r *repo) int {
	n := 0
	for _, o := range sc.repos {
		if o == r {
			continue
		}
		for _, j := range o.jobsOf(b.ss.Profile) {
			if _, assigned := b.asg.named[jobKey{j.Name, j.RunID}]; !assigned {
				n++
			}
		}
	}
	return n
}

// assigned counts b's assigned jobs that may be r's: all but those a message
// named another repository of sc for, so that r leaves too late and never too
// early.
func (sc *scope) assigned(b *book, r *repo) int {
	n := b.asg.stats.Assigned
	others := func(name string) bool {
		return slices.ContainsFunc(sc.repos, func(o *repo) bool { return o != r && urlform.EqualASCIIFold(o.cfg.Name, name) })
	}
	for _, name := range b.asg.named {
		if others(name) {
			n--
		}
	}
	for _, rr := range b.runners {
		if rr.state == busy && !rr.completed && others(rr.repository) {
			n--
		}
	}
	return max(0, n)
}

// settle hands the settler each stop that ended and that this generation
// has not handed it before.
func (g *generation) settle() {
	g.mu.Lock()
	var ended []Stop
	for _, st := range g.stops() {
		k := setKey{st.Repo, st.Profile}
		if st.Ended && !g.settled[k] {
			g.settled[k] = true
			ended = append(ended, st)
		}
	}
	rev := g.rev
	g.mu.Unlock()
	if len(ended) > 0 {
		g.log.Info("Stopping states ended with every job they held run", "count", len(ended), "revision", rev)
		g.d.Settle.Settle(rev, ended)
	}
}
