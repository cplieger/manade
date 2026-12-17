package derive

import (
	"bytes"
	"maps"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/cplieger/manade/internal/config"
	"github.com/cplieger/manade/internal/config/configtest"
	"github.com/cplieger/manade/internal/forge"
	"github.com/cplieger/manade/internal/store"
)

// fourOwnersProfiles are fourOwners' profiles, for documents that change
// what they serve.
var fourOwnersProfiles = map[string]string{
	"default":  `{}`,
	"alice-ci": `{"access": ["github:11"]}`,
	"bob-ci":   `{"access": ["github:21"]}`,
	"free-ci":  `{"access": ["github:31", "github:32"]}`,
	"team-ci":  `{"access": ["github:41", "github:42"]}`,
}

func fourOwnersServing(repos ...string) map[string]string {
	out := map[string]string{}
	for _, r := range repos {
		out[r] = "default"
	}
	return out
}

func with(m map[string]string, k, v string) map[string]string {
	out := maps.Clone(m)
	if v == "" {
		delete(out, k)
	} else {
		out[k] = v
	}
	return out
}

// bound is fourOwners derived on a fresh pool, at t0.
func bound(t *testing.T) (State, Result) {
	t.Helper()
	st := fresh()
	return st, run(t, parse(t, fourOwners, st.Inventory), &st)
}

// servedBound is bound once every binding has served.
func servedBound(t *testing.T) (State, Result) {
	t.Helper()
	st, r := bound(t)
	r.Bindings = serving(r.Bindings)
	return st, r
}

// proven answers rows with every live group binding proven, as the
// realiser records its proof: its group recorded and each member read back
// by that group. No session has opened on it, so it has not served.
func proven(rows []store.Binding) []store.Binding {
	out := slices.Clone(rows)
	var groups int64
	for i := range out {
		if g := out[i].GitHub.Group; g != nil {
			groups = max(groups, g.RESTID)
		}
	}
	for i := range out {
		b := &out[i]
		if b.Strategy != store.StrategyGroup || !live(b) {
			continue
		}
		if b.GitHub.Group == nil {
			groups++
			b.GitHub.Group = &store.RunnerGroup{Name: "manade-" + b.Profile, RESTID: groups}
		}
		b.GitHub.Ownership = store.OwnershipProven
		b.Members = slices.Clone(b.Members)
		for j := range b.Members {
			if m := &b.Members[j]; m.ReadBackAt.IsZero() {
				m.ReadBackAt, m.ReadBackGroup = b.Since, b.GitHub.Group.RESTID
			}
		}
	}
	return out
}

// serving answers rows with every live binding serving, as the realiser
// records its first usable session open: each group proven, a scale set
// recorded, the binding served and each member served on its current
// group and scale set.
func serving(rows []store.Binding) []store.Binding {
	out := proven(rows)
	var sets int64
	for i := range out {
		if s := out[i].GitHub.ScaleSet; s != nil {
			sets = max(sets, s.ID)
		}
	}
	for i := range out {
		b := &out[i]
		if !live(b) {
			continue
		}
		if b.GitHub.ScaleSet == nil {
			sets++
			b.GitHub.ScaleSet = &store.ScaleSetRef{Name: b.Profile, ID: sets}
		}
		b.GitHub.Served = true
		b.Members = slices.Clone(b.Members)
		for j := range b.Members {
			if m := &b.Members[j]; m.ServedOn == nil {
				m.ServedOn = servedOn(b)
			}
		}
	}
	return out
}

// servedOn names b's current group and scale set.
func servedOn(b *store.Binding) *store.ServedOn {
	on := &store.ServedOn{ScaleSet: b.GitHub.ScaleSet.ID}
	if b.GitHub.Group != nil {
		on.Group = b.GitHub.Group.RESTID
	}
	return on
}

func live(b *store.Binding) bool {
	return b.State == store.StateActive || b.State == store.StateDraining
}

func TestFourOwnersOfBothKindsAreBound(t *testing.T) {
	st, got := bound(t)
	wantLines(t, got.Bindings, fourOwnersBound...)
	doc := parse(t, fourOwners, st.Inventory)
	seen := map[string]bool{}
	for _, b := range got.Bindings {
		if b.ID == "" || seen[b.ID] {
			t.Errorf("binding %q: want a new ID of its own", b.ID)
		}
		seen[b.ID] = true
		pr, _ := doc.Profile(b.Profile)
		if b.Forge != forge.GitHub || b.Since != t0 || b.Revision != 1 || !bytes.Equal(b.Snapshot, pr.Definition) {
			t.Errorf("binding %s: forge %q since %v revision %d snapshot %s; want github, t0, 1, %s's definition %s",
				line(b), b.Forge, b.Since, b.Revision, b.Snapshot, b.Profile, pr.Definition)
		}
	}
	wantRoutes := map[forge.ID]string{}
	for _, r := range []string{"github:11", "github:21", "github:31", "github:32", "github:41", "github:42"} {
		wantRoutes[id(r)] = "default"
	}
	if !maps.Equal(got.Routes, wantRoutes) {
		t.Errorf("routes = %v, want every served repository on its default profile %v", got.Routes, wantRoutes)
	}
}

// What the derive does not read leaves every binding as it was: the
// account's kind, and a plan read that did not answer, which keeps the
// strategy of the last one that did (§9.3).
func TestAStateThatKeepsItsStrategiesKeepsItsBindings(t *testing.T) {
	st, base := bound(t)
	doc := parse(t, fourOwners, st.Inventory)
	cases := map[string]func(*State){
		"a Team organisation's plan read refused after one answered": func(*State) {},
		"a personal account converted, its installation gone":        func(*State) {},
		"the converted account's App reinstalled, no plan read yet": func(s *State) {
			s.Inventory[id("github:11")] = config.RepositoryFacts{Account: alice}
			s.Inventory[id("github:12")] = config.RepositoryFacts{Account: alice}
		},
	}
	for name, change := range cases {
		t.Run(name, func(t *testing.T) {
			next := afterPass(st, base, t1)
			change(&next)
			got := run(t, doc, &next)
			if !reflect.DeepEqual(got.Bindings, base.Bindings) {
				t.Errorf("bindings changed:\n%v\nwant as they were:\n%v", lines(got.Bindings), lines(base.Bindings))
			}
		})
	}
}

func TestAnOrganisationThatNeverHadAStrategyDesiresNothing(t *testing.T) {
	st := fresh()
	st.Accounts[teamOrg] = ""
	got := run(t, parse(t, fourOwners, st.Inventory), &st)
	wantLines(t, got.Bindings, fourOwnersBound[:8]...)
	if got.Routes[id("github:41")] != "default" {
		t.Errorf("routes = %v, want github:41 still routed to default", got.Routes)
	}
}

func TestAPlanChangeDrainsByRealisation(t *testing.T) {
	st, base := servedBound(t)
	doc := parse(t, fourOwners, st.Inventory)
	t.Run("Free to Team", func(t *testing.T) {
		next := afterPass(st, base, t1)
		next.Accounts[freeOrg] = store.StrategyGroup
		got := run(t, doc, &next)
		wantLines(t, got.Bindings,
			fourOwnersBound[0], fourOwnersBound[1], fourOwnersBound[2], fourOwnersBound[3],
			"repository github:2001 default [github:31 handoff] draining realisation",
			"repository github:2001 default [github:32 handoff] draining realisation",
			"repository github:2001 free-ci [github:31 handoff] draining realisation",
			"repository github:2001 free-ci [github:32 handoff] draining realisation",
			"group github:2001 default [github:31, github:32] active",
			"group github:2001 free-ci [github:31, github:32] active",
			fourOwnersBound[8], fourOwnersBound[9],
		)
		drained := byKey(t, got.Bindings, freeOrg, "default", "github:31")
		if drained.ID != byKey(t, base.Bindings, freeOrg, "default", "github:31").ID || drained.Since != t1 {
			t.Errorf("drained row %s since %v; want the same row since t1", drained.ID, drained.Since)
		}
	})
	t.Run("Team to Free", func(t *testing.T) {
		next := afterPass(st, base, t1)
		next.Accounts[teamOrg] = store.StrategyRepository
		got := run(t, doc, &next)
		wantLines(t, got.Bindings, append(fourOwnersBound[:8:8],
			"group github:2002 default [github:41 handoff, github:42 handoff] draining realisation",
			"group github:2002 team-ci [github:41 handoff, github:42 handoff] draining realisation",
			"repository github:2002 default [github:41] active",
			"repository github:2002 default [github:42] active",
			"repository github:2002 team-ci [github:41] active",
			"repository github:2002 team-ci [github:42] active",
		)...)
	})
}

// A repository moved to another owner is unreachable under its old account
// and a new repository under its new one (D36, §9.6): a group writes it out
// at once, a repository binding keeps its state for the realiser's cut, and
// the new account's bindings serve it.
func TestARepositoryMovedToAnotherOwnerIsUnreachableUnderTheOld(t *testing.T) {
	st, base := bound(t)
	doc := parse(t, fourOwners, st.Inventory)
	t.Run("a personal repository to an organisation", func(t *testing.T) {
		next := afterPass(st, base, t1)
		next.Inventory[id("github:11")] = config.RepositoryFacts{Account: freeOrg}
		got := run(t, doc, &next)
		wantLines(t, got.Bindings, append(slices.Clone(fourOwnersBound),
			"repository github:2001 default [github:11] active",
			"repository github:2001 alice-ci [github:11] active",
		)...)
	})
	t.Run("out of a group to a personal account", func(t *testing.T) {
		next := afterPass(st, base, t1)
		next.Inventory[id("github:41")] = config.RepositoryFacts{Account: bob}
		got := run(t, doc, &next)
		wantLines(t, got.Bindings, append(fourOwnersBound[:8:8],
			"group github:2002 default [github:42] active",
			"group github:2002 team-ci [github:42] active",
			"repository github:1002 default [github:41] active",
			"repository github:1002 team-ci [github:41] active",
		)...)
	})
	t.Run("into a group", func(t *testing.T) {
		next := afterPass(st, base, t1)
		next.Inventory[id("github:21")] = config.RepositoryFacts{Account: teamOrg}
		got := run(t, doc, &next)
		wantLines(t, got.Bindings,
			fourOwnersBound[0], fourOwnersBound[1], fourOwnersBound[2], fourOwnersBound[3],
			fourOwnersBound[4], fourOwnersBound[5], fourOwnersBound[6], fourOwnersBound[7],
			"group github:2002 default [github:21, github:41, github:42] active",
			"group github:2002 bob-ci [github:21] active",
			fourOwnersBound[9],
		)
	})
}

func TestUnservingDrainsBySettings(t *testing.T) {
	st, base := servedBound(t)
	next := afterSave(st, base, t1)
	next.Routes = map[forge.ID]string{id("github:21"): "default"}
	unserved := document(fourOwnersServing("github:11", "github:31", "github:32", "github:41", "github:42"),
		with(fourOwnersProfiles, "team-ci", ""))
	got := run(t, parse(t, unserved, next.Inventory), &next)
	wantLines(t, got.Bindings,
		fourOwnersBound[0], fourOwnersBound[1],
		"repository github:1002 default [github:21 settings t-] draining settings",
		"repository github:1002 bob-ci [github:21 settings t1] draining settings",
		fourOwnersBound[4], fourOwnersBound[5], fourOwnersBound[6], fourOwnersBound[7], fourOwnersBound[8],
		"group github:2002 team-ci [github:41 settings t1, github:42 settings t1] draining settings",
	)
	if r, ok := got.Routes[id("github:21")]; !ok || r != "" {
		t.Errorf("routes = %v, want github:21's variable deleted where manade wrote it", got.Routes)
	}
	drained := byKey(t, got.Bindings, teamOrg, "team-ci", "")
	if want := byKey(t, base.Bindings, teamOrg, "team-ci", ""); !bytes.Equal(drained.Snapshot, want.Snapshot) || drained.Revision != 2 {
		t.Errorf("the deleted profile's draining binding: snapshot %s revision %d; want its definition %s at revision 2", drained.Snapshot, drained.Revision, want.Snapshot)
	}

	t.Run("taken back", func(t *testing.T) {
		again := afterSave(next, got, t2)
		back := run(t, parse(t, fourOwners, again.Inventory), &again)
		wantLines(t, back.Bindings, fourOwnersBound...)
		for _, key := range []struct {
			account     forge.ID
			profile, at string
		}{{bob, "bob-ci", "github:21"}, {teamOrg, "team-ci", ""}} {
			b := byKey(t, back.Bindings, key.account, key.profile, key.at)
			if b.ID != byKey(t, base.Bindings, key.account, key.profile, key.at).ID || b.Since != t2 {
				t.Errorf("%s: ID %s since %v; want the drained row active again since t2", line(b), b.ID, b.Since)
			}
		}
	})
	t.Run("still draining", func(t *testing.T) {
		again := afterSave(next, got, t2)
		still := run(t, parse(t, unserved, again.Inventory), &again)
		if !reflect.DeepEqual(still.Bindings, withRevision(got.Bindings, 3)) {
			t.Errorf("a second derive changed the drains:\n%v\nwant:\n%v", lines(still.Bindings), lines(got.Bindings))
		}
	})
}

// withRevision answers rows with every active row at revision rev, as a
// derive at rev that changes nothing else writes them.
func withRevision(rows []store.Binding, rev uint64) []store.Binding {
	out := make([]store.Binding, len(rows))
	for i, b := range rows {
		if b.State == store.StateActive {
			b.Revision = rev
		}
		out[i] = b
	}
	return out
}

// A repository the runner policy blocks keeps its bindings and sessions and
// loses only its variable (§9.3 pass step 4).
func TestABlockedRepositoryKeepsItsBindings(t *testing.T) {
	st, base := bound(t)
	doc := parse(t, fourOwners, st.Inventory)
	next := afterPass(st, base, t1)
	next.Inventory[id("github:31")] = config.RepositoryFacts{Account: freeOrg, Blocked: true}
	got := run(t, doc, &next)
	if !reflect.DeepEqual(got.Bindings, base.Bindings) {
		t.Errorf("bindings changed:\n%v\nwant as they were:\n%v", lines(got.Bindings), lines(base.Bindings))
	}
	if r, ok := got.Routes[id("github:31")]; !ok || r != "" || got.Routes[id("github:32")] != "default" {
		t.Errorf("routes = %v, want github:31's variable deleted and github:32's kept", got.Routes)
	}
	t.Run("allowed again", func(t *testing.T) {
		again := afterPass(next, got, t2)
		again.Inventory[id("github:31")] = config.RepositoryFacts{Account: freeOrg}
		if r := run(t, doc, &again).Routes[id("github:31")]; r != "default" {
			t.Errorf("route = %q, want the variable written again", r)
		}
	})
}

// An inventory read applied whole that reads a repository unreachable keeps
// its repository bindings in their state for §9.6's cut and writes it out of
// every group at once, never as a leaving member (§9.5's unreachable member
// row); a group the derive leaves with no member is cut at once (§9.6),
// and one it keeps takes the members its key now calls for in place.
func TestAnUnreachableRepository(t *testing.T) {
	st, base := servedBound(t)
	doc := parse(t, fourOwners, st.Inventory)
	unreachable := config.RepositoryFacts{Unreachable: true}
	t.Run("a repository binding's", func(t *testing.T) {
		next := afterPass(st, base, t1)
		next.Inventory[id("github:11")] = unreachable
		got := run(t, doc, &next)
		wantLines(t, got.Bindings, fourOwnersBound...)
		if got.Routes[id("github:11")] != "default" {
			t.Errorf("routes = %v, want github:11 still on default", got.Routes)
		}
	})
	t.Run("not in the inventory", func(t *testing.T) {
		next := afterPass(st, base, t1)
		delete(next.Inventory, id("github:11"))
		wantLines(t, run(t, doc, &next).Bindings, fourOwnersBound...)
	})
	t.Run("a group member's", func(t *testing.T) {
		next := afterPass(st, base, t1)
		next.Inventory[id("github:41")] = unreachable
		wantLines(t, run(t, doc, &next).Bindings, append(fourOwnersBound[:8:8],
			"group github:2002 default [github:42] active",
			"group github:2002 team-ci [github:42] active",
		)...)
	})
	t.Run("every group member's", func(t *testing.T) {
		next := afterPass(st, base, t1)
		next.Inventory[id("github:41")] = unreachable
		next.Inventory[id("github:42")] = unreachable
		got := run(t, doc, &next)
		wantLines(t, got.Bindings, append(fourOwnersBound[:8:8],
			"group github:2002 default [] cut repository_unreachable",
			"group github:2002 team-ci [] cut repository_unreachable",
		)...)
		if b := byKey(t, got.Bindings, teamOrg, "team-ci", ""); b.Since != t1 {
			t.Errorf("cut since %v, want the write-out's derive, t1", b.Since)
		}
	})
	t.Run("a kept group's last member's, another reached", func(t *testing.T) {
		st := fresh()
		st.Inventory[id("github:42")] = unreachable
		first := run(t, parse(t, fourOwners, st.Inventory), &st)
		first.Bindings = serving(first.Bindings)
		next := afterPass(st, first, t1)
		next.Inventory[id("github:41")], next.Inventory[id("github:42")] = unreachable, config.RepositoryFacts{Account: teamOrg}
		got := run(t, parse(t, fourOwners, next.Inventory), &next)
		for _, profile := range []string{"default", "team-ci"} {
			was, b := byKey(t, first.Bindings, teamOrg, profile, ""), byKey(t, got.Bindings, teamOrg, profile, "")
			if line(b) != "group github:2002 "+profile+" [github:42] active" || b.ID != was.ID {
				t.Errorf("%s %s, want %s kept with github:42 added in place", b.ID, line(b), was.ID)
			}
		}
	})
	t.Run("a leaving member's", func(t *testing.T) {
		unserved := document(fourOwnersServing("github:11", "github:21", "github:31", "github:32", "github:42"), fourOwnersProfiles)
		next := afterSave(st, base, t1)
		leaving := run(t, parse(t, unserved, next.Inventory), &next)
		if b := teamCI(t, leaving.Bindings, store.StateDraining); line(b) != "group github:2002 team-ci [github:41 settings t1, github:42 handoff] draining permission" {
			t.Fatalf("%s, want github:41 leaving with its cutoff recorded", line(b))
		}
		again := afterPass(next, leaving, t2)
		again.Inventory[id("github:41")] = unreachable
		wantLines(t, run(t, parse(t, unserved, st.Inventory), &again).Bindings, append(fourOwnersBound[:8:8],
			"group github:2002 default [github:42 handoff] draining permission",
			"group github:2002 default [github:42] active",
			"group github:2002 team-ci [github:42 handoff] draining permission",
			"group github:2002 team-ci [github:42] active",
		)...)
	})
	for name, facts := range map[string]config.RepositoryFacts{
		"unreachable": unreachable,
		"transferred": {Account: bob},
	} {
		t.Run("every member of a draining group's, "+name, func(t *testing.T) {
			next := afterPass(st, base, t1)
			next.Accounts[teamOrg] = store.StrategyRepository
			overlap := run(t, doc, &next)
			again := afterPass(next, overlap, t2)
			again.Inventory[id("github:41")], again.Inventory[id("github:42")] = facts, facts
			got := run(t, doc, &again)
			for _, profile := range []string{"default", "team-ci"} {
				if b := byKey(t, got.Bindings, teamOrg, profile, ""); line(b) != "group github:2002 "+profile+" [] cut repository_unreachable" {
					t.Errorf("%s, want the realisation drain cut at its write-out, no class", line(b))
				}
			}
		})
	}
	t.Run("every member of a permission predecessor's", func(t *testing.T) {
		next := afterSave(st, base, t1)
		narrowed := run(t, parse(t, narrowedTeamCI, next.Inventory), &next)
		again := afterPass(next, narrowed, t2)
		again.Inventory[id("github:41")], again.Inventory[id("github:42")] = unreachable, unreachable
		wantLines(t, teamCIRows(run(t, parse(t, narrowedTeamCI, st.Inventory), &again).Bindings),
			"group github:2002 team-ci [] cut repository_unreachable",
			"group github:2002 team-ci [] cut repository_unreachable",
		)
	})
	t.Run("every member of a group a save freezes", func(t *testing.T) {
		first := document(fourOwnersServing("github:11", "github:21", "github:31", "github:32", "github:41", "github:42"),
			with(fourOwnersProfiles, "team-ci", `{"access": ["github:41"]}`))
		raised := document(fourOwnersServing("github:11", "github:21", "github:31", "github:32", "github:41", "github:42"),
			with(fourOwnersProfiles, "team-ci", `{"access": ["github:42"], "allow_root": true}`))
		st := fresh()
		bound := run(t, parse(t, first, st.Inventory), &st)
		bound.Bindings = serving(bound.Bindings)
		next := afterSave(st, bound, t1)
		next.Inventory[id("github:41")] = unreachable
		got := run(t, parse(t, raised, st.Inventory), &next)
		wantLines(t, teamCIRows(got.Bindings),
			"group github:2002 team-ci [] cut repository_unreachable",
			"group github:2002 team-ci [github:42] active",
		)
		was := teamCI(t, bound.Bindings, store.StateActive)
		if succ := teamCI(t, got.Bindings, store.StateActive); succ.NameHolder != was.ID {
			t.Errorf("successor holder %q, want %s: cut, it holds the final name until it is deleted", succ.NameHolder, was.ID)
		}
	})
	t.Run("one member of a group a save freezes", func(t *testing.T) {
		raised := document(fourOwnersServing("github:11", "github:21", "github:31", "github:32", "github:41", "github:42"),
			with(fourOwnersProfiles, "team-ci", `{"access": ["github:41", "github:42"], "allow_root": true}`))
		next := afterSave(st, base, t1)
		next.Inventory[id("github:41")] = unreachable
		got := run(t, parse(t, raised, st.Inventory), &next)
		was := teamCI(t, base.Bindings, store.StateActive)
		pred, succ := teamCI(t, got.Bindings, store.StateDraining), teamCI(t, got.Bindings, store.StateActive)
		if line(pred) != "group github:2002 team-ci [github:42 handoff] draining permission" || pred.ID != was.ID {
			t.Errorf("%s %s, want %s frozen with github:41 written out", pred.ID, line(pred), was.ID)
		}
		if line(succ) != "group github:2002 team-ci [github:42] active" || succ.ID == was.ID || pred.ReplacedBy != succ.ID {
			t.Errorf("successor %s %s, predecessor replaced by %q: want a new binding of github:42 named the replacement", succ.ID, line(succ), pred.ReplacedBy)
		}
	})
	t.Run("every member of a settings drain's", func(t *testing.T) {
		noTeamCI := document(fourOwnersServing("github:11", "github:21", "github:31", "github:32", "github:41", "github:42"),
			with(fourOwnersProfiles, "team-ci", ""))
		next := afterSave(st, base, t1)
		drained := run(t, parse(t, noTeamCI, next.Inventory), &next)
		was := teamCI(t, drained.Bindings, store.StateDraining)
		again := afterPass(next, drained, t2)
		again.Inventory[id("github:41")], again.Inventory[id("github:42")] = unreachable, unreachable
		got := run(t, parse(t, noTeamCI, st.Inventory), &again)
		if b := byKey(t, got.Bindings, teamOrg, "team-ci", ""); line(b) != "group github:2002 team-ci [] cut repository_unreachable" || b.ID != was.ID {
			t.Errorf("%s %s, want %s cut at its write-out, no class", b.ID, line(b), was.ID)
		}
	})
	t.Run("a draining group's member", func(t *testing.T) {
		noTeamCI := document(fourOwnersServing("github:11", "github:21", "github:31", "github:32", "github:41", "github:42"),
			with(fourOwnersProfiles, "team-ci", ""))
		next := afterSave(st, base, t1)
		drained := run(t, parse(t, noTeamCI, next.Inventory), &next)
		again := afterPass(next, drained, t2)
		again.Inventory[id("github:41")] = unreachable
		got := run(t, parse(t, noTeamCI, again.Inventory), &again)
		if b := byKey(t, got.Bindings, teamOrg, "team-ci", ""); line(b) != "group github:2002 team-ci [github:42 settings t1] draining settings" {
			t.Errorf("draining group = %s, want github:41 written out and github:42 still draining", line(b))
		}
	})
}

// A repository turned public is cut at once (§9.8): the derive cuts its
// repository bindings with cause repository_public, writes it out of every
// group, and deletes its variable. The pass re-derives the committed
// document, which a save would now refuse (§9.3).
func TestARepositoryTurnedPublic(t *testing.T) {
	st, base := bound(t)
	next := afterPass(st, base, t1)
	next.Inventory[id("github:31")] = config.RepositoryFacts{Account: freeOrg, Public: true}
	next.Inventory[id("github:41")] = config.RepositoryFacts{Account: teamOrg, Public: true}
	if _, err := config.Parse(configtest.Document(config.FirstStart, []byte(fourOwners)), nil, config.Facts{Inventory: next.Inventory}); err == nil {
		t.Fatal("a save of the document under the new read was accepted, so the case tests nothing")
	}
	doc, err := config.Committed(configtest.Document(config.FirstStart, []byte(fourOwners)))
	if err != nil {
		t.Fatalf("Committed: %v", err)
	}
	got := run(t, doc, &next)
	wantLines(t, got.Bindings, append(fourOwnersBound[:4:4],
		"repository github:2001 default [github:31] cut repository_public",
		"repository github:2001 default [github:32] active",
		"repository github:2001 free-ci [github:31] cut repository_public",
		"repository github:2001 free-ci [github:32] active",
		"group github:2002 default [github:42] active",
		"group github:2002 team-ci [github:42] active",
	)...)
	for _, r := range []string{"github:31", "github:41"} {
		if v, ok := got.Routes[id(r)]; !ok || v != "" {
			t.Errorf("routes = %v, want %s's variable deleted", got.Routes, r)
		}
	}
	if c := byKey(t, got.Bindings, freeOrg, "default", "github:31"); c.Since != t1 {
		t.Errorf("cut since %v, want the pass's time t1", c.Since)
	}
	t.Run("while it drains", func(t *testing.T) {
		st, base := bound(t)
		next := afterSave(st, base, t1)
		unserved := parse(t, document(fourOwnersServing("github:11", "github:21", "github:32", "github:41", "github:42"),
			with(fourOwnersProfiles, "free-ci", `{"access": ["github:32"]}`)), next.Inventory)
		drained := run(t, unserved, &next)
		if c := byKey(t, drained.Bindings, freeOrg, "default", "github:31"); c.State != store.StateDraining {
			t.Fatalf("%s, want it draining before the pass", line(c))
		}
		pass := afterPass(next, drained, t2)
		pass.Inventory[id("github:31")] = config.RepositoryFacts{Account: freeOrg, Public: true}
		got := run(t, unserved, &pass)
		for _, p := range []string{"default", "free-ci"} {
			if c := byKey(t, got.Bindings, freeOrg, p, "github:31"); c.State != store.StateCut || c.Cause != "repository_public" || c.Since != t2 {
				t.Errorf("%s: %s since %v, want cut repository_public since t2", p, line(c), c.Since)
			}
		}
	})
	t.Run("and private again", func(t *testing.T) {
		again := afterPass(next, got, t2)
		again.Inventory[id("github:31")] = config.RepositoryFacts{Account: freeOrg}
		again.Inventory[id("github:41")] = config.RepositoryFacts{Account: teamOrg}
		back := run(t, doc, &again)
		cut := byKey(t, got.Bindings, freeOrg, "default", "github:31")
		if b := byKey(t, back.Bindings, freeOrg, "default", "github:31"); b.State != store.StateActive || b.ID == cut.ID {
			t.Errorf("%s %s, want the key bound anew beside the cut %s", b.ID, line(b), cut.ID)
		}
	})
}

func TestBindingIDs(t *testing.T) {
	st, base := bound(t)
	doc := parse(t, fourOwners, st.Inventory)
	t.Run("repeatable", func(t *testing.T) {
		if again := run(t, doc, new(fresh())); !reflect.DeepEqual(again, base) {
			t.Errorf("a second run over the same state answered\n%+v\nwant\n%+v", again, base)
		}
	})
	t.Run("a cut binding's key bound anew", func(t *testing.T) {
		next := afterPass(st, base, t1)
		cut := byKey(t, base.Bindings, alice, "default", "github:11")
		for i := range next.Bindings {
			if next.Bindings[i].ID == cut.ID {
				next.Bindings[i].State, next.Bindings[i].Cause = store.StateCut, "repository_public"
			}
		}
		got := run(t, doc, &next)
		wantLines(t, got.Bindings, fourOwnersBound...)
		bound := byKey(t, got.Bindings, alice, "default", "github:11")
		for _, b := range append(got.Bindings, next.Bindings...) {
			if b.ID == bound.ID && line(b) != line(bound) {
				t.Errorf("the new binding %s took the ID of %s", bound.ID, line(b))
			}
		}
		if bound.Since != t1 {
			t.Errorf("the new binding since %v, want t1", bound.Since)
		}
	})
	t.Run("a key bound again after its row was removed", func(t *testing.T) {
		later := fresh()
		later.Derived = store.Derived{Revision: 9, Sequence: 40}
		got := run(t, doc, &later)
		for _, b := range base.Bindings {
			if again := byKey(t, got.Bindings, b.Account, b.Profile, repositoryOf(b)); again.ID == b.ID {
				t.Errorf("%s bound again under its removed row's ID %s, which run rows may still name", line(b), b.ID)
			}
		}
	})
}

func repositoryOf(b store.Binding) string {
	if b.Strategy == store.StrategyGroup {
		return ""
	}
	return b.Members[0].Repository.String()
}

// The realiser's records on a row (its GitHub objects, facts and read-back,
// and each member's write, read-back and service) outlive the derive that
// drains it.
func TestADrainKeepsTheRealisersRecords(t *testing.T) {
	st, base := servedBound(t)
	for i := range base.Bindings {
		b := &base.Bindings[i]
		b.ReadBackAt, b.Facts = t0, map[string]string{"read": "ok"}
		for j := range b.Members {
			b.Members[j].WrittenAt = t0
		}
	}
	next := afterSave(st, base, t1)
	got := run(t, parse(t, document(fourOwnersServing(), fourOwnersProfiles), next.Inventory), &next)
	if len(got.Bindings) != len(base.Bindings) {
		t.Fatalf("%d rows, want the %d stored", len(got.Bindings), len(base.Bindings))
	}
	for _, b := range got.Bindings {
		was := byKey(t, base.Bindings, b.Account, b.Profile, repositoryOf(b))
		if b.State != store.StateDraining {
			t.Errorf("%s, want it drained", line(b))
		}
		if !reflect.DeepEqual(b.GitHub, was.GitHub) || b.ReadBackAt != was.ReadBackAt || !maps.Equal(b.Facts, was.Facts) {
			t.Errorf("%s lost the realiser's records: %+v", line(b), b)
		}
		for j, m := range b.Members {
			w := was.Members[j]
			if m.WrittenAt != w.WrittenAt || m.ReadBackAt != w.ReadBackAt || m.ReadBackGroup != w.ReadBackGroup || !reflect.DeepEqual(m.ServedOn, w.ServedOn) {
				t.Errorf("%s member %s lost the realiser's records: %+v", line(b), m.Repository, m)
			}
		}
	}
}

// A whole restore brings a draining group back under its own ID with the
// realiser's records of its group and its members' read-backs as they were.
func TestAWholeRestoreKeepsTheGroupsRecords(t *testing.T) {
	st, base := servedBound(t)
	noTeamCI := document(fourOwnersServing("github:11", "github:21", "github:31", "github:32", "github:41", "github:42"),
		with(fourOwnersProfiles, "team-ci", ""))
	next := afterSave(st, base, t1)
	drained := run(t, parse(t, noTeamCI, next.Inventory), &next)
	again := afterSave(next, drained, t2)
	got := run(t, parse(t, fourOwners, again.Inventory), &again)
	was, b := teamCI(t, base.Bindings, store.StateActive), teamCI(t, got.Bindings, store.StateActive)
	if b.ID != was.ID || !reflect.DeepEqual(b.GitHub, was.GitHub) || !reflect.DeepEqual(b.Members, was.Members) {
		t.Errorf("restored %s %+v %+v, want %s with its group and read-backs %+v %+v", b.ID, b.GitHub, b.Members, was.ID, was.GitHub, was.Members)
	}
}

// A row an earlier derive cut keeps its ID taken, so a key bound again
// gets an ID of its own even where the cut row holds the first candidate:
// the cut row never returns (§9.5 lifecycle).
func TestAKeyBoundAgainSkipsACutRowsID(t *testing.T) {
	st, base := servedBound(t)
	next := afterPass(st, base, t1)
	cut := -1
	for i := range next.Bindings {
		if next.Bindings[i].Profile == "alice-ci" {
			cut = i
		}
	}
	if cut < 0 {
		t.Fatal("no alice-ci binding")
	}
	k := keyOf(&next.Bindings[cut])
	first := newID(&k, next.Derived.Sequence, map[string]bool{})
	next.Bindings[cut].ID, next.Bindings[cut].State, next.Bindings[cut].Cause = first, store.StateCut, "stop_now"
	got := run(t, parse(t, fourOwners, next.Inventory), &next)
	for _, b := range got.Bindings {
		if b.Profile == "alice-ci" && (b.ID == first || b.State != store.StateActive) {
			t.Errorf("alice-ci bound again as %s %s; want a new ID, active", b.ID, b.State)
		}
	}
}

func TestAnActiveBindingTakesItsProfilesDefinition(t *testing.T) {
	st, base := bound(t)
	next := afterSave(st, base, t1)
	changed := document(fourOwnersServing("github:11", "github:21", "github:31", "github:32", "github:41", "github:42"),
		with(fourOwnersProfiles, "default", `{"cpus": 3}`))
	doc := parse(t, changed, next.Inventory)
	got := run(t, doc, &next)
	wantLines(t, got.Bindings, fourOwnersBound...)
	pr, _ := doc.Profile("default")
	for _, b := range got.Bindings {
		if b.Profile == "default" && (!bytes.Equal(b.Snapshot, pr.Definition) || b.Revision != 2) {
			t.Errorf("%s: snapshot %s revision %d, want %s at revision 2", line(b), b.Snapshot, b.Revision, pr.Definition)
		}
	}
}

func TestRoutes(t *testing.T) {
	st, base := bound(t)
	next := afterSave(st, base, t1)
	next.Routes = map[forge.ID]string{
		id("github:11"): "default",
		id("github:12"): "default",
	}
	got := run(t, parse(t, fourOwners, next.Inventory), &next)
	if v, ok := got.Routes[id("github:12")]; !ok || v != "" {
		t.Errorf("routes = %v, want github:12, which manade wrote and no longer serves, deleted", got.Routes)
	}
	if _, ok := got.Routes[id("github:22")]; ok {
		t.Errorf("routes = %v, want nothing for github:22, which manade neither serves nor wrote", got.Routes)
	}
}

// A repository whose write_variable is off leaves its routing variable to
// the user (§9.7, D37): the derive answers no route for it, neither a value
// nor a delete, even where manade wrote one before the field went off or
// once it is unserved after, and a settings drain of it starts at the
// derive's time, since no route change of manade's comes first (§9.5's
// settings time 2).
func TestAVariableTheUserOwns(t *testing.T) {
	repos := fourOwnersServing("github:21", "github:31", "github:32", "github:41", "github:42")
	repos["github:11"] = "alice-ci"
	moved := document(repos, with(fourOwnersProfiles, "default", `{"access": ["github:21", "github:31", "github:32", "github:41", "github:42"]}`))
	const on = `"github:11": {"default_profile": "alice-ci", "write_variable": true}`
	if !strings.Contains(moved, on) {
		t.Fatalf("fixture %s lacks %s", moved, on)
	}
	for _, c := range []struct {
		name, doc, start string
		route            bool
	}{
		{"on", moved, " settings t-", true},
		{"off", strings.Replace(moved, on, `"github:11": {"default_profile": "alice-ci", "write_variable": false}`, 1), " settings t1", false},
	} {
		t.Run(c.name, func(t *testing.T) {
			st, base := bound(t)
			next := afterSave(st, base, t1)
			next.Routes = map[forge.ID]string{id("github:11"): "default"}
			got := run(t, parse(t, c.doc, next.Inventory), &next)
			if b, want := byKey(t, got.Bindings, alice, "default", "github:11"), "repository github:1001 default [github:11"+c.start+"] draining settings"; line(b) != want {
				t.Errorf("%s, want %s", line(b), want)
			}
			if v, ok := got.Routes[id("github:11")]; ok != c.route || c.route && v != "alice-ci" {
				t.Errorf("routes = %v; want a route for github:11 %v", got.Routes, c.route)
			}
		})
	}
	t.Run("turned off while a drain waits for manade's route change", func(t *testing.T) {
		st, base := bound(t)
		next := afterSave(st, base, t1)
		next.Routes = map[forge.ID]string{id("github:11"): "default"}
		first := run(t, parse(t, moved, next.Inventory), &next)
		if b := byKey(t, first.Bindings, alice, "default", "github:11"); line(b) != "repository github:1001 default [github:11 settings t-] draining settings" {
			t.Fatalf("%s, want its start left to the realiser", line(b))
		}
		again := afterSave(next, first, t2)
		off := strings.Replace(moved, on, `"github:11": {"default_profile": "alice-ci", "write_variable": false}`, 1)
		got := run(t, parse(t, off, again.Inventory), &again)
		if b, want := byKey(t, got.Bindings, alice, "default", "github:11"), "repository github:1001 default [github:11 settings t2] draining settings"; line(b) != want {
			t.Errorf("%s, want %s: no route change of manade's will record it", line(b), want)
		}
	})
	t.Run("turned off, then unserved", func(t *testing.T) {
		off := strings.Replace(fourOwners, `"github:11": {"default_profile": "default", "write_variable": true}`,
			`"github:11": {"default_profile": "default", "write_variable": false}`, 1)
		if off == fourOwners {
			t.Fatal("fixture: github:11 is not on")
		}
		st, base := bound(t)
		next := afterSave(st, base, t1)
		next.Routes = map[forge.ID]string{id("github:11"): "default"}
		first := run(t, parse(t, off, next.Inventory), &next)
		if v, ok := first.Routes[id("github:11")]; ok {
			t.Fatalf("route %q for github:11, want none once its variable is the user's", v)
		}
		if _, ok := afterSave(next, first, t2).Routes[id("github:11")]; ok {
			t.Fatal("the route record of github:11 outlived the save that gave its variable to the user")
		}
		again := afterSave(next, first, t2)
		unserved := document(fourOwnersServing("github:21", "github:31", "github:32", "github:41", "github:42"), fourOwnersProfiles)
		got := run(t, parse(t, unserved, again.Inventory), &again)
		if v, ok := got.Routes[id("github:11")]; ok {
			t.Errorf("route %q for github:11, want none: the user's variable is never deleted", v)
		}
		if b, want := byKey(t, got.Bindings, alice, "default", "github:11"), "repository github:1001 default [github:11 settings t2] draining settings"; line(b) != want {
			t.Errorf("%s, want %s", line(b), want)
		}
	})
	t.Run("off on a repository turned public", func(t *testing.T) {
		st, base := bound(t)
		next := afterPass(st, base, t1)
		next.Routes = map[forge.ID]string{id("github:31"): "default"}
		next.Inventory[id("github:31")] = config.RepositoryFacts{Account: freeOrg, Public: true}
		doc, err := config.Committed(configtest.Document(config.FirstStart, []byte(strings.Replace(fourOwners,
			`"github:31": {"default_profile": "default", "write_variable": true}`, `"github:31": {"default_profile": "default", "write_variable": false}`, 1))))
		if err != nil {
			t.Fatalf("Committed: %v", err)
		}
		if r, ok := doc.Repository(id("github:31")); !ok || r.WriteVariable {
			t.Fatalf("fixture: github:31 %+v, want write_variable off", r)
		}
		if v, ok := run(t, doc, &next).Routes[id("github:31")]; ok {
			t.Errorf("route %q for github:31, want none: manade never deletes a variable the user owns", v)
		}
	})
}
