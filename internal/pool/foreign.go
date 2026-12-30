package pool

import (
	"slices"
	"time"

	"github.com/cplieger/go/core/textsafe"
	"github.com/cplieger/go/core/urlform"
	"github.com/cplieger/manade/internal/config"
	"github.com/cplieger/manade/internal/github"
)

// foreignFor is how long an assigned job is remembered at most. GitHub takes back
// one that nobody starts after about five minutes.
const foreignFor = 10 * time.Minute

// assignedJob is a job GitHub gave a scale set, of the repository named repo.
type assignedJob struct {
	until time.Time
	repo  string
}

// strange reports that a job waits for s whose repository has no place there, or
// has none any more. A runner takes any job of its scale set, so none may start or
// wait.
func (s *set) strange(now time.Time) bool {
	for _, j := range s.assigned {
		if now.Before(j.until) && !s.scope.has(j.repo) {
			return true
		}
	}
	return false
}

// barred reports that no runner of s may start or wait for a job now.
func (s *set) barred(now time.Time) bool { return s.scope.refused() || s.strange(now) }

// has reports whether the repository named name has its place at sc.
func (sc *scope) has(name string) bool {
	return slices.ContainsFunc(sc.repos, func(r *repo) bool { return urlform.EqualASCIIFold(r.cfg.Name, name) })
}

// admit takes whose poll's assigned jobs are, where an organization's
// repositories share s; g.mu is held.
func (g *generation) admit(s *set, ss github.ScaleSet, poll *github.Poll) {
	if s.scope.cfg.Kind != config.ScopeOrg {
		return
	}
	if poll.Stats != nil && poll.Stats.Assigned == 0 {
		clear(s.assigned)
	}
	for i := range poll.Events {
		e := &poll.Events[i]
		if e.Kind != github.Assigned {
			delete(s.assigned, e.ID)
			continue
		}
		s.assigned[e.ID] = assignedJob{repo: e.Repository, until: g.now().Add(foreignFor)}
		if s.scope.has(e.Repository) {
			continue
		}
		g.log.Error("pool.job.foreign", "detail", "the repository is not served there, so the profile starts nothing until GitHub has taken the job back",
			"scope", ss.Name, "profile", ss.Profile, "repository", textsafe.SanitizeSingleLineBounded(e.Repository, 140), "run_id", e.RunID)
		// It can have another name now, or somebody changed the group.
		g.d.Reread()
		g.repair(s.scope)
	}
}
