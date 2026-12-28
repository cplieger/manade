package pool

import (
	"slices"
	"time"

	"github.com/cplieger/go/textsafe"
	"github.com/cplieger/go/urlform"
	"github.com/cplieger/manade/internal/config"
	"github.com/cplieger/manade/internal/github"
)

// foreignFor is how long an assigned job of a repository that has no place at a
// scale set holds that set back at most. GitHub takes back one that nobody
// starts after about five minutes.
const foreignFor = 10 * time.Minute

type foreignJob struct {
	until time.Time
	repo  string
}

// strange reports that GitHub gave s a job of a repository that has no place
// there. A runner takes any job of its scale set, so none may start or wait.
func (s *set) strange(now time.Time) bool {
	for _, j := range s.foreign {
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

// admit takes who poll's assigned jobs belong to, where an organization's
// repositories share s; g.mu is held.
func (g *generation) admit(s *set, ss github.ScaleSet, poll *github.Poll) {
	if s.scope.cfg.Kind != config.ScopeOrg {
		return
	}
	if poll.Stats != nil && poll.Stats.Assigned == 0 {
		clear(s.foreign)
	}
	for i := range poll.Events {
		e := &poll.Events[i]
		if e.Kind != github.Assigned {
			delete(s.foreign, e.RequestID)
			continue
		}
		if s.scope.has(e.Repository) {
			continue
		}
		g.log.Error("GitHub gave a job of a repository that is not served there, so the profile starts nothing until GitHub has taken it back",
			"scope", ss.Name, "profile", ss.Profile, "repository", textsafe.SanitizeSingleLineBounded(e.Repository, 140), "run_id", e.RunID)
		s.foreign[e.RequestID] = foreignJob{repo: e.Repository, until: g.now().Add(foreignFor)}
		// It can have another name now, or somebody changed the group.
		g.d.Reread()
		g.repair(s.scope)
	}
}
