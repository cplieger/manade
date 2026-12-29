package pool

import (
	"cmp"
	"time"

	"github.com/cplieger/manade/internal/github"
)

// waitKey names a queued job of one profile the way a read and an
// assignment both can.
type waitKey struct {
	profile string
	job     jobKey
}

// dwell is how long one queued job has waited under each reason since a
// pass or read first saw it waiting; reason is the verdict it waits under
// since at, empty while it is assigned, and created when GitHub queued it.
type dwell struct {
	at      time.Time
	created time.Time
	spent   map[JobReason]time.Duration
	reason  JobReason
}

// longest answers the reason d waited under longest, empty for none.
func (d *dwell) longest() JobReason {
	var out JobReason
	for _, r := range JobReasons {
		if t, ok := d.spent[r]; ok && (out == "" || t > d.spent[out]) {
			out = r
		}
	}
	return out
}

// watch adds the time since each queued job's last verdict to that
// verdict's reason, and takes each one's verdict now from the allocator;
// g.mu is held.
func (g *generation) watch(now time.Time) {
	a := g.l.allocate(now)
	verdicts := map[*repo]map[waitKey]JobReason{}
	waiting := g.waiting(now, &a)
	for i := range waiting {
		w := &waiting[i]
		if w.Assigned {
			continue
		}
		r := g.repos[w.Repo]
		if verdicts[r] == nil {
			verdicts[r] = map[waitKey]JobReason{}
		}
		verdicts[r][waitKey{w.Profile, jobKey{w.Name, w.RunID}}] = w.Reason
	}
	for _, r := range g.repos {
		r.watch(now, verdicts[r])
	}
}

// watch moves r's waiting jobs to their verdicts at now, and forgets each
// job its last whole read no longer lists.
func (r *repo) watch(now time.Time, verdicts map[waitKey]JobReason) {
	listed := map[waitKey]time.Time{}
	for _, j := range r.jobs {
		listed[waitKey{j.Profile, jobKey{j.Name, j.RunID}}] = j.Created
	}
	for k, d := range r.waits {
		if listed[k].IsZero() {
			delete(r.waits, k)
			continue
		}
		if d.reason != "" {
			d.spent[d.reason] += now.Sub(d.at)
		}
		d.at = now
		d.take(verdicts[k])
	}
	for k, reason := range verdicts {
		if r.waits[k] == nil {
			d := &dwell{at: now, created: listed[k], spent: map[JobReason]time.Duration{}}
			d.take(reason)
			r.waits[k] = d
		}
	}
}

// take makes r the reason d waits under; an empty r waits under none.
func (d *dwell) take(r JobReason) {
	d.reason = r
	if _, ok := d.spent[r]; r != "" && !ok {
		d.spent[r] = 0
	}
}

// times fills in when GitHub queued e's job, which only its queue says, and answers the
// reason that it waited under longest, for a message that assigns it. One that nobody saw
// waiting was queued when it was assigned, as far as anybody knows. A job GitHub takes
// back waits again from its next verdict, on the same times.
func (s *set) times(profile string, e *github.Event) (longest JobReason) {
	switch e.Kind {
	case github.Assigned:
		var queued time.Time
		if d := s.scope.waiting(profile, e); d != nil {
			d.reason, queued, longest = "", d.created, d.longest()
		}
		if e.Queued.IsZero() {
			e.Queued = cmp.Or(queued, e.Assigned)
		}
		s.queued[e.ID] = e.Queued
	case github.Completed:
		defer delete(s.queued, e.ID)
		fallthrough
	default:
		if e.Queued.IsZero() {
			e.Queued = s.queued[e.ID]
		}
	}
	return longest
}

// waiting is the wait of e's job, a job of profile, nil for one never seen waiting.
func (sc *scope) waiting(profile string, e *github.Event) *dwell {
	for _, r := range sc.repos {
		if d := r.waits[waitKey{profile, jobKey{e.Name, e.RunID}}]; d != nil {
			return d
		}
	}
	return nil
}
