package derive

import (
	"slices"
	"testing"

	"github.com/cplieger/manade/internal/config"
	"github.com/cplieger/manade/internal/store"
)

// rowOf answers the row of ID id in rows.
func rowOf(t *testing.T, rows []store.Binding, id string) store.Binding {
	t.Helper()
	i := slices.IndexFunc(rows, func(b store.Binding) bool { return b.ID == id })
	if i < 0 {
		t.Fatalf("no row %s in %v", id, lines(rows))
	}
	return rows[i]
}

// A repository that moves to another owner leaves its old account's
// bindings only at that account's own read: the new owner's pass, applied
// first, gives the new owner its bindings and leaves the old group whole,
// until the old owner's own pass reads the repository gone (D36, lead 6800
// (c)).
func TestAMoveLeavesTheOldAccountAtItsOwnRead(t *testing.T) {
	st, base := servedBound(t)
	doc := parse(t, fourOwners, st.Inventory)
	group := teamCI(t, base.Bindings, store.StateActive)
	moved := afterPass(st, base, t1)
	moved.Reach = reachOf(st.Inventory)
	moved.Inventory[id("github:41")] = config.RepositoryFacts{Account: bob}
	moved.Reach[bob][id("github:41")] = config.RepositoryFacts{Account: bob}
	got := run(t, doc, &moved)
	if b := rowOf(t, got.Bindings, group.ID); line(b) != "group github:2002 team-ci [github:41, github:42] active" {
		t.Errorf("at the new owner's pass: %s, want the group whole and active", line(b))
	}
	if b := byKey(t, got.Bindings, bob, "team-ci", "github:41"); b.State != store.StateActive {
		t.Errorf("the new owner's binding: %s, want active", line(b))
	}
	own := afterPass(moved, got, t2)
	delete(own.Reach[teamOrg], id("github:41"))
	if b := rowOf(t, run(t, doc, &own).Bindings, group.ID); line(b) != "group github:2002 team-ci [github:42] active" {
		t.Errorf("at the old owner's own pass: %s, want github:41 written out in place", line(b))
	}
}

// A group that drained while its account had no strategy, restored when
// the strategy returns in the middle of a move, keeps the moving member its
// own read still reaches: the restore freezes nothing (lead 6800 (c)).
func TestARestoreDuringAMoveKeepsTheMemberItsOwnReadReaches(t *testing.T) {
	st, base := servedBound(t)
	doc := parse(t, fourOwners, st.Inventory)
	group := teamCI(t, base.Bindings, store.StateActive)
	none := afterPass(st, base, t1)
	none.Accounts[teamOrg] = ""
	drained := run(t, doc, &none)
	if b := rowOf(t, drained.Bindings, group.ID); b.State != store.StateDraining {
		t.Fatalf("with no strategy: %s, want draining", line(b))
	}
	back := afterPass(none, drained, t2)
	back.Accounts[teamOrg] = store.StrategyGroup
	back.Reach = reachOf(st.Inventory)
	back.Inventory[id("github:41")] = config.RepositoryFacts{Account: bob}
	back.Reach[bob][id("github:41")] = config.RepositoryFacts{Account: bob}
	if b := rowOf(t, run(t, doc, &back).Bindings, group.ID); line(b) != "group github:2002 team-ci [github:41, github:42] active" {
		t.Errorf("restored during the move: %s, want the group whole and active", line(b))
	}
}

// A draining group whose only member left in its profile is moving away is
// not restored by that member: a member its own read still reaches keeps a
// draining binding only when its key is desired anyway.
func TestADrainingGroupIsNotRestoredByAMovingMember(t *testing.T) {
	st, base := servedBound(t)
	group := teamCI(t, base.Bindings, store.StateActive)
	none := afterPass(st, base, t1)
	none.Accounts[teamOrg] = ""
	drained := run(t, parse(t, fourOwners, st.Inventory), &none)
	back := afterSave(none, drained, t2)
	back.Accounts[teamOrg] = store.StrategyGroup
	back.Reach = reachOf(st.Inventory)
	back.Inventory[id("github:41")] = config.RepositoryFacts{Account: bob}
	back.Reach[bob][id("github:41")] = config.RepositoryFacts{Account: bob}
	got := run(t, parse(t, narrowedTeamCI, back.Inventory), &back).Bindings
	if b := rowOf(t, got, group.ID); b.State != store.StateDraining || b.DrainClass != store.DrainSettings {
		t.Errorf("%s, want it still draining by settings", line(b))
	}
	noTeamCIGroup(t, got)
}

// A move during a change of its old account's strategy holds nothing on
// the old strategy's group: the group drains, neither kept nor frozen.
func TestAStrategyChangeDuringAMoveDrainsTheOldGroup(t *testing.T) {
	st, base := servedBound(t)
	group := teamCI(t, base.Bindings, store.StateActive)
	next := afterPass(st, base, t1)
	next.Accounts[teamOrg] = store.StrategyRepository
	next.Reach = reachOf(st.Inventory)
	next.Inventory[id("github:41")] = config.RepositoryFacts{Account: bob}
	next.Reach[bob][id("github:41")] = config.RepositoryFacts{Account: bob}
	got := run(t, parse(t, fourOwners, st.Inventory), &next).Bindings
	if b := rowOf(t, got, group.ID); b.State != store.StateDraining || b.DrainClass == store.DrainPermission {
		t.Errorf("%s, want it draining, not frozen", line(b))
	}
	noTeamCIGroup(t, got)
}

// noTeamCIGroup fails t when rows hold an active team-ci group of the team
// organisation.
func noTeamCIGroup(t *testing.T, rows []store.Binding) {
	t.Helper()
	for _, b := range rows {
		if b.Account == teamOrg && b.Profile == "team-ci" && b.Strategy == store.StrategyGroup && b.State == store.StateActive {
			t.Errorf("%s, want no active team-ci group", line(b))
		}
	}
}

// A pass read before a move and applied after the new owner's sets the
// resolved owner back, which chooses only where new bindings are desired:
// the new owner's group keeps the repository its own read still reaches
// (D36).
func TestAStalePassLeavesTheNewOwnersMember(t *testing.T) {
	st, base := servedBound(t)
	doc := parse(t, fourOwners, st.Inventory)
	joined := afterPass(st, base, t1)
	joined.Reach = reachOf(st.Inventory)
	joined.Inventory[id("github:21")] = config.RepositoryFacts{Account: teamOrg}
	joined.Reach[teamOrg][id("github:21")] = config.RepositoryFacts{Account: teamOrg}
	first := run(t, doc, &joined)
	group := byKey(t, first.Bindings, teamOrg, "default", "")
	if want := "group github:2002 default [github:21, github:41, github:42] active"; line(group) != want {
		t.Fatalf("at the new owner's pass: %s, want %s", line(group), want)
	}
	stale := afterPass(joined, first, t2)
	stale.Inventory[id("github:21")] = config.RepositoryFacts{Account: bob}
	if b := rowOf(t, run(t, doc, &stale).Bindings, group.ID); line(b) != line(group) {
		t.Errorf("after the stale pass: %s, want %s", line(b), line(group))
	}
}

// A repository binding's public cut reads its own account's read, so a
// resolved row that another account's read leaves private does not hide
// it (§9.8, D36).
func TestAPublicCutReadsTheAccountsOwnRead(t *testing.T) {
	st, base := servedBound(t)
	pass := afterPass(st, base, t1)
	pass.Reach = reachOf(st.Inventory)
	pass.Reach[freeOrg][id("github:31")] = config.RepositoryFacts{Account: freeOrg, Public: true}
	got := run(t, parse(t, fourOwners, st.Inventory), &pass)
	for _, profile := range []string{"default", "free-ci"} {
		if b := byKey(t, got.Bindings, freeOrg, profile, "github:31"); line(b) != "repository github:2001 "+profile+" [github:31] cut repository_public" {
			t.Errorf("%s, want cut repository_public", line(b))
		}
	}
}
