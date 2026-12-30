package pool

import (
	"context"
	"errors"
	"maps"
	"slices"
	"time"

	"github.com/cplieger/go/core/urlform"
	"github.com/cplieger/manade/internal/config"
	"github.com/cplieger/manade/internal/github"
)

// routeRetry spaces the routing of a scope whose last one failed.
const routeRetry = time.Minute

// Route is a repository's routing variable as the pool last wrote it: Value
// is empty once the pool deleted it.
type Route struct {
	Repo, Variable, Value string
}

// routeRecords is the store's record of each repository's routing variable as
// the pool last wrote it, which tells a hand-set value from the pool's.
type routeRecords interface {
	Routes(ctx context.Context) ([]Route, error)
	// RecordRoute replaces the record of rt's repository.
	RecordRoute(ctx context.Context, rt Route, at time.Time) error
}

// RouteState is what the pool last read of a repository's routing variable.
type RouteState string

// The route states; the client words each.
const (
	// routePending: not read since the generation began.
	routePending RouteState = "pending"
	// routeSet: GitHub holds what the settings route to, the variable
	// absent for a repository that leaves or is public.
	routeSet RouteState = "set"
	// routeHandSet: a value the pool did not write, left alone.
	routeHandSet RouteState = "hand_set"
	// RouteNamesNoProfile: a hand-set value naming no profile the
	// repository may use, whose jobs no runner takes.
	RouteNamesNoProfile RouteState = "names_no_profile"
	// RouteForbidden: the credential may not write variables, so the user
	// sets it by hand.
	RouteForbidden RouteState = "forbidden"
	// RouteFailed: the last read or write failed, retried every minute.
	RouteFailed RouteState = "failed"
)

// RouteStatus is a repository's routing variable in the snapshot: its name, the
// value GitHub held at the last read (Found false when unset) and its state.
type RouteStatus struct {
	Variable, Value string
	State           RouteState
	Found           bool
	// unseen reports a variable the key may not even read.
	unseen bool
}

// routing sets, rewrites or deletes the routing variable of each scope due:
// every repository and organization scope once per generation, a failed
// one routeRetry after its last try, and all of them when all is set, the
// visibility check's pass. A scope's stop ends only on counts read
// after its variable settled.
func (g *generation) routing(ctx context.Context, all bool, now time.Time) {
	recs, err := g.reg.routes(ctx)
	if err != nil {
		return
	}
	for _, j := range g.routesDue(all, now) {
		rec, recorded := recs[j.r.cfg.Key]
		var prev *Route
		if recorded {
			prev = &rec
		}
		st, err := g.route(ctx, j.r.cfg, Route{Repo: j.r.cfg.Key, Variable: g.cfg.Pool.RunnerVariable, Value: j.value}, prev)
		if ctx.Err() != nil {
			return
		}
		g.mu.Lock()
		g.routed(j.r, &st, err, now)
		g.mu.Unlock()
	}
	if all {
		g.unroute(ctx, recs)
	}
}

// unroute deletes each variable the pool wrote for a repository it serves no more,
// so that no job waits there for a runner that never comes. One that cannot be
// read or deleted now is tried again at the next pass over every scope.
func (g *generation) unroute(ctx context.Context, recs map[string]Route) {
	for key, rec := range maps.Clone(recs) {
		at := g.scopeConfig(key)
		if rec.Value == "" || g.repos[key] != nil || at == nil || !g.connected(&at.Place) {
			continue
		}
		gone := rec
		gone.Value = ""
		if _, err := g.route(ctx, &config.Repo{Place: at.Place}, gone, &rec); err != nil && ctx.Err() == nil {
			g.log.Warn("pool.runner_variable.delete_failed", "detail", "the repository is served no more; the next pass tries again", "repository", at.Name, "variable", rec.Variable, "error", err)
		}
	}
}

// routeJob is one repository's routing: its target value, empty for none.
type routeJob struct {
	r     *repo
	value string
}

// routesDue answers the scopes routing takes now with their targets, and
// stamps their try.
func (g *generation) routesDue(all bool, now time.Time) []routeJob {
	g.mu.Lock()
	defer g.mu.Unlock()
	var due []routeJob
	for i := range g.cfg.Repos {
		r := g.repos[g.cfg.Repos[i].Key]
		if !r.cfg.WriteVariable || !g.connected(&r.cfg.Place) || !all && (!r.routed.IsZero() || now.Sub(r.routeTry) < routeRetry) {
			continue
		}
		r.routeTry = now
		value := r.cfg.DefaultProfile
		if sc := r.at(value); sc == nil || sc.public || !r.cfg.Usable(value) {
			value = ""
		}
		due = append(due, routeJob{r, value})
	}
	return due
}

// route brings scope's routing variable to want. A value a user set by hand
// (theirs) is left alone. Otherwise it is written, since want then is a change
// the user made to the row. A renamed variable is deleted under its old name
// where it still holds the pool's last value.
func (g *generation) route(ctx context.Context, repo *config.Repo, want Route, prev *Route) (RouteStatus, error) {
	st := RouteStatus{Variable: want.Variable, State: routeSet}
	cur, found, err := g.side(&repo.Place).REST.Variable(ctx, &repo.Place, want.Variable)
	if err != nil {
		st.unseen = errors.Is(err, github.ErrVariablesForbidden)
		return st, err
	}
	st.Value, st.Found = cur, found
	if prev, err = g.reg.settle(ctx, &want, cur, prev); err != nil {
		return st, err
	}
	holds := found && cur == want.Value || !found && want.Value == ""
	if !holds && theirs(cur, &want, prev) {
		st.State = routeHandSet
		if found && !g.usableBy(repo, cur) {
			st.State = RouteNamesNoProfile
		}
		return st, nil
	}
	if !holds {
		if err := g.write(ctx, &repo.Place, want); err != nil {
			return st, err
		}
		st.Value, st.Found = want.Value, want.Value != ""
	}
	if err := g.dropRenamed(ctx, &repo.Place, want, prev); err != nil {
		return st, err
	}
	if now, changed := ours(want, prev, !holds); changed {
		return st, g.reg.recordRoute(ctx, now)
	}
	return st, nil
}

// ours is the record of the pool's own value once the variable is want, and
// whether it differs from prev, the one before. Where the pool wrote nothing,
// somebody else set the very value, and the pool has none.
func ours(want Route, prev *Route, wrote bool) (now Route, changed bool) {
	if prev != nil && *prev == want {
		return want, false
	}
	if !wrote {
		want.Value = ""
	}
	if prev == nil {
		return want, want.Value != ""
	}
	return want, *prev != want
}

// theirs reports that a user set cur, a value that is not want: the pool's last
// write, prev, was want already, or there is nothing to write and cur is not
// the pool's to delete.
func theirs(cur string, want, prev *Route) bool {
	if want.Value == "" && (prev == nil || cur != prev.Value) {
		return true
	}
	return prev != nil && *prev == *want
}

// write sets repo's variable to want, or deletes it for no value. A stop of the
// pool does not cut it short.
func (g *generation) write(ctx context.Context, repo *config.Place, want Route) error {
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), cleanupTimeout)
	defer cancel()
	g.reg.try(want)
	var err error
	if want.Value == "" {
		err = g.side(repo).REST.DeleteVariable(ctx, repo, want.Variable)
	} else {
		err = g.side(repo).REST.SetVariable(ctx, repo, want.Variable, want.Value)
	}
	if errors.Is(err, github.ErrVariablesForbidden) { // whoever sets it now is somebody else
		g.reg.try(Route{Repo: want.Repo})
	}
	return err
}

// dropRenamed deletes the variable prev names when want renamed it and it
// still holds the pool's last value; a value set by hand stays.
func (g *generation) dropRenamed(ctx context.Context, repo *config.Place, want Route, prev *Route) error {
	if prev == nil || urlform.EqualASCIIFold(prev.Variable, want.Variable) || prev.Value == "" {
		return nil
	}
	old, found, err := g.side(repo).REST.Variable(ctx, repo, prev.Variable)
	if err != nil || !found || old != prev.Value {
		return err
	}
	return g.side(repo).REST.DeleteVariable(ctx, repo, prev.Variable)
}

// usableBy reports a profile named name, without case as GitHub matches
// labels, that new jobs of scope may use.
func (g *generation) usableBy(repo *config.Repo, name string) bool {
	return slices.ContainsFunc(g.cfg.Profiles, func(p config.Profile) bool { return urlform.EqualASCIIFold(p.Name, name) && repo.Usable(p.Name) })
}

// routed records a routing of r begun at at; g.mu is held. A repository whose
// variable the key may read and not write stays unsettled, so its stops hold until
// the user sets it by hand. One it may not even read is settled, since nobody would
// ever tell that it changed.
func (g *generation) routed(r *repo, st *RouteStatus, err error, at time.Time) {
	before := r.route.State
	if r.routed.IsZero() && (err == nil || st.unseen) {
		r.routed = at
	}
	switch {
	case errors.Is(err, github.ErrVariablesForbidden):
		st.State = RouteForbidden
	case err != nil:
		st.State = RouteFailed
	}
	r.route = *st
	if st.State == before {
		return
	}
	switch st.State {
	case RouteForbidden:
		g.log.Warn("pool.runner_variable.not_allowed", "detail", "the key may not write it, so set it by hand", "scope", r.cfg.Name, "variable", st.Variable, "error", err)
	case RouteFailed:
		g.log.Warn("pool.runner_variable.write_failed", "detail", "it is tried again every minute", "scope", r.cfg.Name, "variable", st.Variable, "error", err)
	case routeHandSet:
		g.log.Info("pool.runner_variable.set_by_hand", "detail", "the pool leaves it alone", "scope", r.cfg.Name, "variable", st.Variable)
	case RouteNamesNoProfile:
		g.log.Warn("pool.runner_variable.wrong", "detail", "it was set by hand to no profile that the scope may use, so its jobs get no runner", "scope", r.cfg.Name, "variable", st.Variable)
	case routeSet, routePending:
	}
}

// routes answers the store's route records by scope, reading
// them on first use; a failed read is logged and tried again at the next
// routing.
func (r *Registry) routes(ctx context.Context) (map[string]Route, error) {
	r.rmu.Lock()
	defer r.rmu.Unlock()
	if r.routeRecs != nil {
		for key, rt := range r.unsaved {
			if r.d.Routes.RecordRoute(ctx, rt, r.now()) == nil {
				delete(r.unsaved, key)
			}
		}
		return r.routeRecs, nil
	}
	got, err := r.d.Routes.Routes(ctx)
	if err != nil {
		r.d.Log.Warn("pool.runner_variable.records_failed", "detail", "no variable is written until a read succeeds", "error", err)
		return nil, err
	}
	r.routeRecs = map[string]Route{}
	for _, rt := range got {
		r.routeRecs[rt.Repo] = rt
	}
	return r.routeRecs, nil
}

// try remembers a write that is about to go out: its answer may be lost, and
// GitHub then holds the pool's value and not a stranger's.
func (r *Registry) try(rt Route) {
	r.rmu.Lock()
	defer r.rmu.Unlock()
	r.attempts[rt.Repo] = rt
}

// settle answers the record of want's variable, prev, or the last write where
// its answer was lost: GitHub holds cur, which is that write.
func (r *Registry) settle(ctx context.Context, want *Route, cur string, prev *Route) (*Route, error) {
	r.rmu.Lock()
	sent, ok := r.attempts[want.Repo]
	r.rmu.Unlock()
	if !ok || sent.Variable != want.Variable || sent.Value != cur || prev != nil && *prev == sent {
		return prev, nil
	}
	return &sent, r.recordRoute(ctx, sent)
}

// recordRoute writes rt to the registry's copy and the store. One the store did
// not take is written with the next routing: GitHub holds the value already.
func (r *Registry) recordRoute(ctx context.Context, rt Route) error {
	r.rmu.Lock()
	defer r.rmu.Unlock()
	r.routeRecs[rt.Repo] = rt
	delete(r.unsaved, rt.Repo)
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), cleanupTimeout)
	defer cancel()
	err := r.d.Routes.RecordRoute(ctx, rt, r.now())
	if err != nil {
		r.unsaved[rt.Repo] = rt
	}
	return err
}
