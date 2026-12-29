package pool

import (
	"slices"
	"time"

	"github.com/cplieger/go/urlform"
	"github.com/cplieger/manade/internal/config"
	"github.com/cplieger/manade/internal/github"
	"github.com/cplieger/manade/internal/serving"
)

// Stop is a profile that leaves a repository as the pool reads it, with the
// repository's queued and assigned jobs of it; Jobs are the queued ones its
// last read named, which Stop now leaves queued. Ended reports that every one
// of them has run, read from statistics GitHub sent and a queue read that both
// came after this generation was built.
type Stop struct {
	Repo, Name string
	Profile    string
	Jobs       []github.QueuedJob
	// scope is where its jobs run.
	scope               string
	repository, account int64
	Queued, Assigned    int
	// Running is how many of its jobs Registry.StopLeaving would end.
	Running int
	Ended   bool
}

// settler writes down what the pool has read of repositories that leave a profile:
// the last job of each of ran has run, and GitHub has taken each of gone out. Then
// it hands Registry.Apply what follows. Settle must return at once and owns retrying
// a save that fails: a generation hands each over once. What comes from an earlier
// turn than the last is dropped, since the generation of that one reads all of it
// again.
type settler interface {
	Settle(turn uint64, ran, gone []serving.Out)
}

// outAfter is how long after the last writing of a runner group's list, and after a
// start, a reading of it says that a repository is off it: an earlier writing whose
// answer never came has ended by then.
const outAfter = time.Minute

// stops reads every stopping state of the generation's settings; g.mu is
// held.
func (g *generation) stops() []Stop {
	var out []Stop
	for i := range g.cfg.Repos {
		r := g.repos[g.cfg.Repos[i].Key]
		for _, profile := range r.cfg.Leaving {
			st := Stop{Repo: r.cfg.Key, Name: r.cfg.Name, Profile: profile, repository: r.cfg.Repository, account: r.cfg.Account, Ended: true}
			if sc := r.at(profile); sc != nil {
				st.scope = sc.cfg.Key
			}
			g.count(&st, r)
			for _, b := range g.l.books {
				if b.ss.Profile == profile {
					st.Running += g.jobsAt(b, r.cfg)
				}
			}
			out = append(out, st)
		}
	}
	return out
}

// count fills st with r's jobs, and whether they have all run, read after its
// routing variable settled in this generation, so no job routed before the
// variable changed is missed: first reads that list none, then a poll that
// counts none. A public scope leaves nothing the pool can run;
// a profile whose
// scale set is not made yet has not ended, but one whose name somebody else has at
// GitHub never got a job, and with no key for the account none can come.
func (g *generation) count(st *Stop, r *repo) {
	sc := r.at(st.Profile)
	if sc == nil || sc.public {
		return
	}
	b := g.bookOf(sc.cfg.Key, st.Profile)
	_, taken := sc.taken[st.Profile]
	switch {
	case b == nil:
		st.Ended = taken || !g.connected(&sc.cfg.Place)
		return
	case taken: // somebody deleted ours, so only what runs is left of it
		st.Ended = !b.works()
		return
	}
	st.Jobs = r.jobsOf(st.Profile)
	st.Queued, st.Assigned = max(len(st.Jobs), b.asg.stats.Available-sc.queuedElsewhere(b, r)), sc.assigned(b, r)
	// A job the reads did not list had started, so a poll after them counts it.
	empty := r.empty[st.Profile]
	st.Ended = !r.routed.IsZero() && empty.After(r.routed) && b.asg.at.After(empty) && st.Queued == 0 && st.Assigned == 0
}

// jobsAt counts the jobs of rp on the runners of b that can be ended and are not yet.
func (g *generation) jobsAt(b *book, rp *config.Repo) (n int) {
	for _, r := range b.runners {
		if g.endable(r) && r.closing == "" && r.runs(rp) {
			n++
		}
	}
	return n
}

// works reports a runner of b with a job.
func (b *book) works() bool {
	for _, r := range b.runners {
		if r.state == busy {
			return true
		}
	}
	return false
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

// assigned counts b's assigned jobs that may be r's, or with none may be of a
// repository sc does not have: all but those a message named another repository of
// sc for, so that r leaves too late and never too early.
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

// settle hands the settler what has ended, each once.
func (g *generation) settle() {
	// It waits on a record write's store I/O, so not under g.mu.
	standing, known := g.reg.standing()
	g.mu.Lock()
	var ran, gone []serving.Out
	for _, st := range g.stops() {
		if o := st.out(); st.Ended && !g.settled[o] {
			g.settled[o], ran = true, append(ran, o)
		}
	}
	for _, o := range g.out {
		if !g.settled[o] && g.gone(&o, func() bool { return known && !standing[setKey{o.Scope, o.Profile}] }) {
			g.settled[o], gone = true, append(gone, o)
		}
	}
	turn := g.turn
	g.mu.Unlock()
	if len(ran)+len(gone) > 0 {
		g.d.Settle.Settle(turn, ran, gone)
	}
}

func (st *Stop) out() serving.Out {
	return serving.Out{Profile: st.Profile, Scope: st.scope, Repository: st.repository, Account: st.account}
}

// gone reports that GitHub gives o's profile no job of its repository any more:
// deleted says so where nobody else is served at its scope. Where nobody can ask,
// none can run here either. g.mu is held.
func (g *generation) gone(o *serving.Out, deleted func() bool) bool {
	at := g.scopeConfig(o.Scope)
	if at == nil || !g.connected(&at.Place) {
		return true
	}
	sc := g.scopes[o.Scope]
	if sc == nil || !sc.cfg.Serves(o.Profile) {
		return deleted()
	}
	if _, taken := sc.taken[o.Profile]; taken { // so nothing of ours is there
		return true
	}
	b := g.bookOf(o.Scope, o.Profile)
	return b != nil && sc.private() && !sc.unsure && !sc.off.IsZero() && b.asg.began.After(sc.off) && sc.assigned(b, nil) == 0
}

// offFrom is from when on a reading of sc's runner group says who is off its list.
func (g *generation) offFrom(sc *scope) time.Time {
	from := sc.written
	if from.Before(g.born) {
		from = g.born
	}
	return from.Add(outAfter)
}

// outDue reports that a repository waits to be read off sc's runner group.
func (g *generation) outDue(sc *scope, now time.Time) bool {
	return sc.failed.IsZero() && sc.off.IsZero() && !now.Before(g.offFrom(sc)) && slices.ContainsFunc(g.out, func(o serving.Out) bool { return o.Scope == sc.cfg.Key })
}

// runs reports a runner of ss, which the settings serve no more, on a host.
func (g *generation) runs(ss github.ScaleSet) bool {
	g.mu.Lock()
	defer g.mu.Unlock()
	for _, st := range g.l.strays {
		if st.set == keyOf(ss) {
			return true
		}
	}
	return false
}
