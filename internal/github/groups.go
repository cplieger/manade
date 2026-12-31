package github

import (
	"context"
	"errors"
	"fmt"
	"slices"

	"github.com/actions/scaleset"
	"github.com/cplieger/forgeapi/v3"
	"github.com/cplieger/forgeapi/v3/github/actions"
	"github.com/cplieger/go/core/urlform"
	"github.com/cplieger/manade/internal/config"
)

// Stand is a scope with what manade made there, by profile, and the
// repositories whose jobs run there.
type Stand struct {
	Scope *config.Scope
	Made  map[string]ScaleSet
	Repos []int64
}

// Taken is a scale set, or with Group a runner group, that stands at GitHub
// under the name manade's would have, and that manade did not make.
type Taken struct {
	Name  string
	ID    int64
	Group bool
}

var (
	errGroupOpen  = errors.New("github: the runner group is open to more than the repositories on its list")
	errGroupList  = errors.New("github: the runner group's list has a repository that is public or not served")
	errGroupEmpty = errors.New("github: the scale set does not stand in its runner group")
)

// forge answers forgeapi's client under s's grant, the same one each time.
func (a *auth) forge(ctx context.Context, s *config.Place) (*forgeapi.Client, error) {
	src, err := a.source(s)
	if err != nil {
		return nil, err
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	if c := a.clients[src]; c != nil {
		return c, nil
	}
	conn := a.gh.Connection
	conn.Credential = src
	c, err := forgeapi.Open(ctx, conn, a.gh.Options...)
	if err != nil {
		return nil, fmt.Errorf("github: client for %s: %w", s.Name, err)
	}
	a.clients[src] = c
	return c, nil
}

// putGroup finds the runner group of at by its number, 0 for none yet, puts its
// name, its rights and its list right, and answers its number: another one where
// it had to be made. It touches no group manade did not make, and answers one
// that has the name.
func (r *REST) putGroup(ctx context.Context, at *Stand, number int64) (int64, *Taken, error) {
	c, err := r.auth.forge(ctx, &at.Scope.Place)
	if err != nil {
		return 0, nil, err
	}
	org, name := at.Scope.Owner, at.Scope.RunnerGroup
	groups, err := groupsOf(ctx, c, org)
	if err != nil {
		return 0, nil, err
	}
	ours := slices.IndexFunc(groups, func(g actions.RunnerGroup) bool { return number != 0 && g.ID == number })
	other := slices.IndexFunc(groups, func(g actions.RunnerGroup) bool { return g.ID != number && urlform.EqualASCIIFold(g.Name, name) })
	selected := actions.VisibilitySelected
	switch {
	case ours < 0 && other >= 0:
		return 0, &Taken{Group: true, ID: groups[other].ID, Name: groups[other].Name}, nil
	case other >= 0: // ours works as well under the name it has
		name = groups[ours].Name
	case ours < 0:
		whole, cancel := making(ctx)
		defer cancel()
		made, fault := actions.CreateRunnerGroup(whole, c, org, &actions.NewRunnerGroup{Name: name, Visibility: selected, RepoIDs: at.Repos})
		return made.ID, nil, fault
	}
	if g := &groups[ours]; g.Name != name || g.Visibility != selected || g.AllowsPublicRepos {
		open := false
		if _, err = actions.UpdateRunnerGroup(ctx, c, org, number, &actions.RunnerGroupChange{Name: name, Visibility: &selected, AllowsPublicRepos: &open}); err != nil {
			return 0, nil, err
		}
	}
	return number, nil, putRepos(ctx, c, org, number, at.Repos)
}

func groupsOf(ctx context.Context, c *forgeapi.Client, org string) ([]actions.RunnerGroup, error) {
	return forgeapi.ListAll(ctx, func(ctx context.Context, opts ...forgeapi.ListOption) (forgeapi.Page[actions.RunnerGroup], error) {
		return actions.ListRunnerGroups(ctx, c, org, opts...)
	}, func(g actions.RunnerGroup) int64 { return g.ID })
}

// making is the context of a call that makes something: whoever waits for it can
// go, but not its answer, which has the number.
func making(ctx context.Context) (context.Context, context.CancelFunc) {
	return context.WithTimeout(context.WithoutCancel(ctx), requestTimeout)
}

// putRepos makes repos the list of runner group number, where it is another.
func putRepos(ctx context.Context, c *forgeapi.Client, org string, number int64, repos []int64) error {
	list, err := groupRepos(ctx, c, org, number)
	if err != nil {
		return err
	}
	have := make([]int64, len(list))
	for i := range list {
		have[i] = list[i].ForgeID
	}
	slices.Sort(have)
	if slices.Equal(have, slices.Sorted(slices.Values(repos))) {
		return nil
	}
	return actions.SetRunnerGroupRepos(ctx, c, org, number, repos)
}

func groupRepos(ctx context.Context, c *forgeapi.Client, org string, number int64) ([]forgeapi.Repository, error) {
	return forgeapi.ListAll(ctx, func(ctx context.Context, opts ...forgeapi.ListOption) (forgeapi.Page[forgeapi.Repository], error) {
		return actions.ListRunnerGroupRepos(ctx, c, org, number, opts...)
	}, func(repo forgeapi.Repository) int64 { return repo.ForgeID })
}

// Private reports whether only private repositories of the scope's account
// reach it. A failed read, or an organization's runner group that is not as
// manade made it, proves nothing and is counted as a visibility error.
func (s *ScaleSets) Private(ctx context.Context, at *Stand) (bool, error) {
	if at.Scope.Kind == config.ScopeRepo {
		return s.rest.private(ctx, at.Scope)
	}
	// scaleset's own retries wait as long as GitHub says, and every other scope
	// waits for this answer.
	bounded, cancel := context.WithTimeout(ctx, requestTimeout)
	defer cancel()
	err := s.closed(bounded, at)
	if err != nil {
		s.rest.failure(ctx, opVisibility)
	}
	return err == nil, err
}

// closed answers nil where the scale set of at stands in its group, the group is
// for the repositories on its list alone, and each of them is private and served.
func (s *ScaleSets) closed(ctx context.Context, at *Stand) error {
	made := at.Made[at.Scope.Profiles[0]]
	c, err := s.rest.auth.forge(ctx, &at.Scope.Place)
	if err != nil {
		return err
	}
	g, err := actions.ReadRunnerGroup(ctx, c, at.Scope.Owner, made.Group)
	if err != nil {
		return err
	}
	if g.Visibility != actions.VisibilitySelected || g.AllowsPublicRepos {
		return errGroupOpen
	}
	list, err := groupRepos(ctx, c, at.Scope.Owner, made.Group)
	if err != nil {
		return err
	}
	for i := range list {
		private := list[i].Visibility == forgeapi.VisibilityPrivate || list[i].Visibility == forgeapi.VisibilityInternal
		if !private || !slices.Contains(at.Repos, list[i].ForgeID) {
			return errGroupList
		}
	}
	sets, err := s.client(ctx, s.scope(at.Scope))
	if err != nil {
		return err
	}
	all, err := sets.ListRunnerScaleSets(ctx, int(made.Group))
	if err != nil {
		return failed("scale sets of "+at.Scope.Name, err)
	}
	if !slices.ContainsFunc(all, func(set scaleset.RunnerScaleSet) bool { return set.ID == made.ID }) {
		return errGroupEmpty
	}
	return nil
}
