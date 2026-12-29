package pool

import (
	"context"
	"fmt"
	"slices"
	"testing"
	"time"

	"github.com/cplieger/manade/internal/config"
	"github.com/cplieger/manade/internal/github"
)

const (
	web     = "acme/web"
	runnerV = "MANADE_RUNNER"
)

// twoScopes is twoProfiles serving app and web, each defaulting to small.
func twoScopes() *config.Config {
	cfg := twoProfiles()
	addRepo(cfg, web)
	for i := range cfg.Repos {
		cfg.Repos[i].DefaultProfile = "small"
	}
	return cfg
}

func routeOf(t *testing.T, snap *Snapshot, scope string) RouteStatus {
	t.Helper()
	i := slices.IndexFunc(snap.Repos, func(r RepoStatus) bool { return r.Repo == scope })
	if i < 0 {
		t.Fatalf("no route of %s among %+v", scope, snap.Repos)
	}
	return snap.Repos[i].Route
}

// handSet sets scope's variable on GitHub as a user would, outside the pool.
func (r *rig) handSet(scope, name, value string) {
	r.gh.set(func(g *fakeGitHub) { g.vars[varKey(scope, name)] = value })
}

// recheck runs the visibility check's pass over every scope.
func (r *rig) recheck() {
	r.now = r.now.Add(recheckEvery)
	r.pass()
}

// A served scope's variable names its default profile once the pool
// boots, and the write is recorded as the pool's.
func TestAServedScopeRoutesToItsDefaultProfile(t *testing.T) {
	t.Parallel()
	r := quietRig(t, twoScopes())
	if got := r.gh.takeOps(); !slices.Equal(got, []string{"set acme/app MANADE_RUNNER small", "set acme/web MANADE_RUNNER small"}) {
		t.Errorf("variable writes %q, want each scope's set to small", got)
	}
	snap := r.reg.Snapshot()
	if got, want := routeOf(t, &snap, app), (RouteStatus{Variable: runnerV, Value: "small", Found: true, State: routeSet}); got != want {
		t.Errorf("route %+v, want %+v", got, want)
	}
	if got := r.records.routes[app]; got != (Route{Repo: app, Variable: runnerV, Value: "small"}) {
		t.Errorf("record %+v, want the pool's write", got)
	}
	r.recheck()
	if got := r.gh.takeOps(); len(got) != 0 {
		t.Errorf("the visibility check wrote %q, want nothing", got)
	}
}

// A variable somebody else set is theirs: turning a row off leaves it, and so
// does a repository whose variable the settings keep the pool from.
func TestAVariableThatIsNotThePoolsStays(t *testing.T) {
	t.Parallel()
	t.Run("set by hand after the pool", func(t *testing.T) {
		t.Parallel()
		r := quietRig(t, oneHost())
		r.handSet(app, runnerV, "theirs")
		r.gh.takeOps()
		r.commit(func(cfg *config.Config) { turnOff(cfg, app) })
		if got, _ := r.gh.variable(app, runnerV); got != "theirs" || len(r.gh.takeOps()) != 0 {
			t.Errorf("the variable reads %q, want it as it was set by hand", got)
		}
		r.quiet(r.small())
		r.pass()
		r.pass()
		if calls := r.settler.take(); len(calls) != 1 {
			t.Errorf("settled %+v, want the stop to end beside a variable that is not the pool's", calls)
		}
	})
	t.Run("set by hand to the very value", func(t *testing.T) {
		t.Parallel()
		r := quietRig(t, oneHost())
		delete(r.records.routes, app)
		r.handSet(app, runnerV, "small")
		r.restart()
		r.gh.takeOps()
		r.commit(func(cfg *config.Config) { turnOff(cfg, app) })
		if got, _ := r.gh.variable(app, runnerV); got != "small" || len(r.gh.takeOps()) != 0 {
			t.Errorf("the variable reads %q, want it as it was set by hand", got)
		}
	})
	t.Run("never the pool's", func(t *testing.T) {
		t.Parallel()
		cfg := oneHost()
		cfg.Repos[0].WriteVariable = false
		r := quietRig(t, cfg)
		r.commit(func(cfg *config.Config) { turnOff(cfg, app) })
		if got := r.gh.takeOps(); len(got) != 0 {
			t.Errorf("variable writes %q, want none", got)
		}
		snap := r.reg.Snapshot()
		if got := routeOf(t, &snap, app); got != (RouteStatus{}) {
			t.Errorf("route %+v, want none", got)
		}
		r.now = r.now.Add(time.Second)
		r.quiet(r.small())
		r.pass()
		if calls := r.settler.take(); len(calls) != 1 {
			t.Errorf("settled %+v, want the stop to end with no variable to wait for", calls)
		}
	})
}

// GitHub took the variable and the store did not take the record: it is the
// pool's all the same, and written down with the next routing.
func TestAVariableTheStoreMissedIsStillThePools(t *testing.T) {
	t.Parallel()
	r := quietRig(t, oneHost())
	set := func(fail bool) {
		r.records.mu.Lock()
		r.records.fail = fail
		r.records.mu.Unlock()
	}
	set(true)
	r.commit(func(cfg *config.Config) { cfg.Pool.RunnerVariable = "OTHER" })
	set(false)
	r.recheck()
	if got := r.records.routes[app]; got.Variable != "OTHER" || got.Value != "small" {
		t.Errorf("record %+v, want the write the store missed", got)
	}
	r.commit(func(cfg *config.Config) { turnOff(cfg, app) })
	if _, found := r.gh.variable(app, "OTHER"); found {
		t.Error("the pool's variable stays after the repository left")
	}
}

// The answer to a write is lost, or the pool stops meanwhile: the value GitHub
// then holds is the pool's.
func TestAVariableWhoseWriteWasCutIsStillThePools(t *testing.T) {
	t.Parallel()
	for name, tc := range map[string]struct {
		err  error
		stay bool
	}{
		"no answer":             {fmt.Errorf("fake: no answer"), false},
		"forbidden, so by hand": {fmt.Errorf("%w: fake", github.ErrVariablesForbidden), true},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			r := quietRig(t, twoProfiles())
			r.gh.set(func(g *fakeGitHub) { g.writeErr = tc.err })
			r.commit(func(cfg *config.Config) { cfg.Repos[0].DefaultProfile = "small" })
			r.gh.set(func(g *fakeGitHub) { g.writeErr = nil })
			r.handSet(app, runnerV, "small") // by the write, or by a person
			r.now = r.now.Add(routeRetry)
			r.pass()
			r.commit(func(cfg *config.Config) { turnOff(cfg, app) })
			if _, found := r.gh.variable(app, runnerV); found != tc.stay {
				t.Errorf("the variable is there %v, want %v", found, tc.stay)
			}
		})
	}
	t.Run("the settings go back meanwhile", func(t *testing.T) {
		t.Parallel()
		r := quietRig(t, twoProfiles())
		r.gh.set(func(g *fakeGitHub) { g.writeErr = fmt.Errorf("fake: no answer") })
		r.commit(func(cfg *config.Config) { cfg.Repos[0].DefaultProfile = "small" })
		r.gh.set(func(g *fakeGitHub) { g.writeErr = nil })
		r.handSet(app, runnerV, "small") // by that write
		r.commit(func(cfg *config.Config) { cfg.Repos[0].DefaultProfile = "large" })
		if got, _ := r.gh.variable(app, runnerV); got != "large" {
			t.Errorf("the variable reads %q, want what the settings say", got)
		}
	})
	t.Run("a stop does not cut it", func(t *testing.T) {
		t.Parallel()
		r := quietRig(t, twoProfiles())
		ctx, cancel := context.WithCancel(t.Context())
		r.gh.set(func(g *fakeGitHub) { g.onWrite = cancel })
		r.p.cfg.Repos[0].DefaultProfile = "small"
		r.p.routing(ctx, true, r.now)
		if got := r.records.routes[app]; got.Value != "small" {
			t.Errorf("record %+v, want the write that was on its way", got)
		}
	})
}

// A scope that is gone at once, because it turned public or moved, leaves no
// variable that sends its jobs to a runner that never comes.
func TestTheVariableOfAScopeServedNoMoreIsDeleted(t *testing.T) {
	t.Parallel()
	for name, tc := range map[string]struct {
		by   string
		want bool
	}{"the pool's": {"small", false}, "set by hand since": {"theirs", true}} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			r := quietRig(t, twoScopes())
			r.handSet(web, runnerV, tc.by)
			r.commit(func(cfg *config.Config) { cfg.Repos = cfg.Repos[:1] })
			r.recheck()
			if got, found := r.gh.variable(web, runnerV); found != tc.want {
				t.Errorf("the variable reads %q, %v; want it there %v", got, found, tc.want)
			}
			r.gh.takeOps()
			r.recheck()
			if got := r.gh.takeOps(); len(got) != 0 {
				t.Errorf("writes %q at the next pass, want none", got)
			}
		})
	}
}

// Turning a row off deletes its variable first, so no new job is routed
// to the pool, and the scope keeps serving the jobs it holds.
func TestTurningARowOffDeletesTheVariableFirst(t *testing.T) {
	t.Parallel()
	r := quietRig(t, oneHost())
	r.gh.takeOps()
	b := r.small()
	r.busy(b)
	r.commit(func(cfg *config.Config) { turnOff(cfg, app) })
	if got := r.gh.takeOps(); !slices.Equal(got, []string{"delete acme/app MANADE_RUNNER"}) {
		t.Errorf("variable writes %q, want the delete", got)
	}
	if _, ok := r.p.servedSets()[setKey{app, "small"}]; !ok {
		t.Error("the stopping scope's session closed, want it serving its assigned job")
	}
	snap := r.reg.Snapshot()
	if got := routeOf(t, &snap, app); got.State != routeSet || got.Found {
		t.Errorf("route %+v, want the variable gone", got)
	}
}

// A stop ends only once its variable is gone: a failing delete, or a
// credential that may not write variables, holds the stop with nothing
// left to run, and the delete's retry a minute later frees it.
func TestAStopHoldsUntilItsVariableIsDeleted(t *testing.T) {
	t.Parallel()
	for name, refuse := range map[string]func(*fakeGitHub){
		"failing":   func(g *fakeGitHub) { g.varErr = fmt.Errorf("fake: GitHub answered 502") },
		"forbidden": func(g *fakeGitHub) { g.writeErr = fmt.Errorf("%w: fake", github.ErrVariablesForbidden) },
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			r := quietRig(t, oneHost())
			r.gh.set(refuse)
			r.commit(func(cfg *config.Config) { turnOff(cfg, app) })
			r.quiet(r.small())
			r.pass()
			r.pass()
			if calls := r.settler.take(); len(calls) != 0 {
				t.Fatalf("settled %+v with the variable still routing jobs", calls)
			}
			snap := r.reg.Snapshot()
			if want := map[string]RouteState{"failing": RouteFailed, "forbidden": RouteForbidden}[name]; routeOf(t, &snap, app).State != want {
				t.Errorf("route %+v, want %s", routeOf(t, &snap, app), want)
			}
			r.gh.set(func(g *fakeGitHub) { g.varErr, g.writeErr = nil, nil })
			r.now = r.now.Add(routeRetry)
			r.pass()
			r.now = r.now.Add(time.Second)
			r.quiet(r.small())
			r.pass()
			if calls := r.settler.take(); len(calls) != 1 || calls[0].ran[0].Scope != app {
				t.Errorf("settled %+v, want the scope's stop once its variable was deleted", calls)
			}
			if _, set := r.gh.variable(app, runnerV); set {
				t.Error("the variable is still set")
			}
		})
	}
}

// Where the key may not even read the variable, nobody would ever tell that it is
// gone, so a stop does not wait for that.
func TestAStopEndsWhereTheVariableCannotBeRead(t *testing.T) {
	t.Parallel()
	r := quietRig(t, oneHost())
	r.gh.set(func(g *fakeGitHub) { g.varErr = fmt.Errorf("%w: fake", github.ErrVariablesForbidden) })
	r.commit(func(cfg *config.Config) { turnOff(cfg, app) })
	r.quiet(r.small())
	r.pass()
	if calls := r.settler.take(); len(calls) != 1 || len(calls[0].ran) != 1 {
		t.Errorf("settled %+v, want the scope's stop", calls)
	}
}

// A value set by hand is left alone, across a restart too, until the user
// changes that row; a hand-set value naming no profile the scope may use
// reads as such.
func TestAHandSetVariableIsLeftAlone(t *testing.T) {
	t.Parallel()
	r := quietRig(t, twoScopes())
	r.gh.takeOps()
	r.handSet(app, runnerV, "large")
	r.handSet(web, runnerV, "huge")
	r.recheck()
	r.restart()
	r.recheck()
	if got := r.gh.takeOps(); len(got) != 0 {
		t.Errorf("variable writes %q, want none over hand-set values", got)
	}
	snap := r.reg.Snapshot()
	if got := routeOf(t, &snap, app); got.State != routeHandSet || got.Value != "large" {
		t.Errorf("app route %+v, want hand_set large", got)
	}
	if got := routeOf(t, &snap, web); got.State != RouteNamesNoProfile || got.Value != "huge" {
		t.Errorf("web route %+v, want names_no_profile huge", got)
	}
	r.commit(func(cfg *config.Config) { cfg.Repos[1].DefaultProfile = "large" })
	if got := r.gh.takeOps(); !slices.Equal(got, []string{"set acme/web MANADE_RUNNER large"}) {
		t.Errorf("variable writes %q, want the changed row written", got)
	}
}

// A profile that a rule of the settings stops is in no scope's scale sets, so a
// variable set to it by hand names no profile, although the scope lists it.
func TestAVariableNamingAStoppedProfileSaysSo(t *testing.T) {
	t.Parallel()
	r := quietRig(t, twoScopes())
	r.handSet(web, runnerV, "large")
	r.commit(func(cfg *config.Config) {
		cfg.Profiles = slices.DeleteFunc(slices.Clone(cfg.Profiles), func(p config.Profile) bool { return p.Name == "large" })
	})
	snap := r.reg.Snapshot()
	if got := routeOf(t, &snap, web); got.State != RouteNamesNoProfile {
		t.Errorf("route %+v, want it to name no profile", got)
	}
}

// A profile leaving a scope whose default it is gets the scope's
// variable rewritten to the new default before its stop can end; a scope
// whose variable names the leaving profile by hand is left alone.
func TestRetiringADefaultRewritesTheVariableBeforeTheStop(t *testing.T) {
	t.Parallel()
	r := quietRig(t, twoScopes())
	r.commit(func(cfg *config.Config) { cfg.Repos[0].DefaultProfile = "large" })
	r.handSet(web, runnerV, "large")
	r.gh.takeOps()
	r.commit(func(cfg *config.Config) {
		cfg.Repos[0].DefaultProfile = "small"
		leave(cfg, "large", app, web)
	})
	if got := r.gh.takeOps(); !slices.Equal(got, []string{"set acme/app MANADE_RUNNER small"}) {
		t.Errorf("variable writes %q, want app rewritten to its new default", got)
	}
	if v, _ := r.gh.variable(web, runnerV); v != "large" {
		t.Errorf("web's hand-set variable = %q, want large left alone", v)
	}
	snap := r.reg.Snapshot()
	if got := routeOf(t, &snap, web); got.State != RouteNamesNoProfile {
		t.Errorf("web route %+v, want names_no_profile: large is leaving it", got)
	}
}

// Renaming the variable sets the new name on every served scope and
// deletes the old one only where it still holds the pool's value.
func TestRenamingTheVariable(t *testing.T) {
	t.Parallel()
	r := quietRig(t, twoScopes())
	r.handSet(web, runnerV, "large")
	r.gh.takeOps()
	r.commit(func(cfg *config.Config) { cfg.Pool.RunnerVariable = "CI_RUNNER" })
	want := []string{"set acme/app CI_RUNNER small", "delete acme/app MANADE_RUNNER", "set acme/web CI_RUNNER small"}
	if got := r.gh.takeOps(); !slices.Equal(got, want) {
		t.Errorf("variable writes %q, want %q", got, want)
	}
	if v, _ := r.gh.variable(web, runnerV); v != "large" {
		t.Errorf("web's hand-set old variable = %q, want large left alone", v)
	}
}
