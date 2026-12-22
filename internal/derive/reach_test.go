package derive

import (
	"slices"
	"testing"

	"github.com/cplieger/manade/internal/config"
	"github.com/cplieger/manade/internal/forge"
	"github.com/cplieger/manade/internal/store"
)

func rowOf(t *testing.T, rows []store.Binding, id string) store.Binding {
	t.Helper()
	i := slices.IndexFunc(rows, func(b store.Binding) bool { return b.ID == id })
	if i < 0 {
		t.Fatalf("no row %s in %v", id, lines(rows))
	}
	return rows[i]
}

// A repository that moves to another owner leaves its old account's bindings
// only at that account's own read: the new owner's pass, applied first, gives
// the new owner its bindings and leaves the old group whole, until the old
// owner's own pass reads the repository gone.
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

// A group that drained while its account had no strategy, restored when the
// strategy returns in the middle of a move, keeps the moving member its own
// read still reaches: the restore freezes nothing.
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
	if b := rowOf(t, got, group.ID); line(b) != "group github:2002 team-ci [github:41 settings t1, github:42 settings t1] draining settings" {
		t.Errorf("%s, want both members still leaving by settings", line(b))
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
	if b := rowOf(t, got, group.ID); line(b) != "group github:2002 team-ci [github:41 settings t1, github:42 handoff] draining realisation" {
		t.Errorf("%s, want github:41 leaving and github:42 handed off, not frozen", line(b))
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

// A pass read before a move and applied after the new owner's sets the resolved
// owner back, which chooses only where new bindings are desired: the new
// owner's group keeps the repository its own read still reaches.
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

// A repository binding's public cut reads its own account's read, so a resolved
// row that another account's read leaves private does not hide it: the free
// organisation reads github:31 public, then bob's read, applied after, gives
// it private and bob's.
func TestAPublicCutReadsTheAccountsOwnRead(t *testing.T) {
	st, base := servedBound(t)
	pass := afterPass(st, base, t1)
	pass.Reach = reachOf(st.Inventory)
	pass.Reach[freeOrg][id("github:31")] = config.RepositoryFacts{Account: freeOrg, Public: true}
	pass.Reach[bob][id("github:31")] = config.RepositoryFacts{Account: bob}
	pass.Inventory[id("github:31")] = config.RepositoryFacts{Account: bob}
	got := run(t, parse(t, fourOwners, st.Inventory), &pass)
	for _, profile := range []string{"default", "free-ci"} {
		if b := byKey(t, got.Bindings, freeOrg, profile, "github:31"); line(b) != "repository github:2001 "+profile+" [github:31] cut repository_public" {
			t.Errorf("%s, want cut repository_public", line(b))
		}
	}
}

// moved is st after a pass at t1 in which bob's read gives each of repos, while
// the team organisation's own read still reaches them.
func moved(st State, base Result, repos ...string) State {
	next := afterPass(st, base, t1)
	next.Reach = reachOf(st.Inventory)
	for _, r := range repos {
		next.Inventory[id(r)] = config.RepositoryFacts{Account: bob}
		next.Reach[bob][id(r)] = config.RepositoryFacts{Account: bob}
	}
	return next
}

// A permission predecessor's member that its account's own read still reaches
// is held under the key its active successor holds by another member, though
// no repository's resolved owner desires that key: a drain joins a key an
// active binding desires.
func TestADrainJoinsAKeyAnActiveBindingHolds(t *testing.T) {
	st, base := servedBound(t)
	active := teamCI(t, base.Bindings, store.StateActive)
	active.Members = []store.Member{{Repository: id("github:42")}}
	pred := active
	pred.ID, pred.State, pred.DrainClass = "predecessor", store.StateDraining, store.DrainPermission
	pred.Members = []store.Member{{Repository: id("github:41"), Departure: store.DepartureSettings, LeavingSince: t0}}
	next := moved(st, base, "github:41", "github:42")
	next.Bindings = []store.Binding{active, pred}
	d := deriver{doc: parse(t, fourOwners, st.Inventory), st: &next}
	if got, want := d.desired()[keyOf(&active)], []forge.ID{id("github:41"), id("github:42")}; !slices.Equal(got, want) {
		t.Errorf("team-ci desires %v, want %v", got, want)
	}
}

// A finished member of a draining group supplies no hold, though its account's
// own read still reaches it and the group's key is desired anyway: it is on no
// GitHub list, so it never joins that key's binding again.
func TestAFinishedMemberSuppliesNoHold(t *testing.T) {
	st, base := servedBound(t)
	group := teamCI(t, base.Bindings, store.StateActive)
	group.State, group.DrainClass = store.StateDraining, store.DrainSettings
	group.Members = []store.Member{
		{Repository: id("github:41"), Departure: store.DepartureFinished},
		{Repository: id("github:42"), Departure: store.DepartureSettings, LeavingSince: t0},
	}
	next := moved(st, base, "github:41")
	next.Bindings = []store.Binding{group}
	d := deriver{doc: parse(t, fourOwners, st.Inventory), st: &next}
	if got, want := d.desired()[keyOf(&group)], []forge.ID{id("github:42")}; !slices.Equal(got, want) {
		t.Errorf("team-ci desires %v, want %v", got, want)
	}
}

// A member is reached only through its account's own row of it: a row that
// account's read gives another owner is gone, and a resolved row with no owner
// leaves the member to the read that still reaches it.
func TestAMemberIsReachedOnlyByItsAccountsOwnRow(t *testing.T) {
	for _, tc := range []struct {
		name, want string
		edit       func(*State)
	}{
		{"a row its read gives another owner", "group github:2002 team-ci [github:42] active", func(s *State) {
			s.Reach[teamOrg][id("github:41")] = config.RepositoryFacts{Account: bob}
		}},
		{"a resolved row with no owner", "group github:2002 team-ci [github:41, github:42] active", func(s *State) {
			s.Inventory[id("github:41")] = config.RepositoryFacts{}
		}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			st, base := servedBound(t)
			group := teamCI(t, base.Bindings, store.StateActive)
			next := afterPass(st, base, t1)
			next.Reach = reachOf(st.Inventory)
			tc.edit(&next)
			got := run(t, parse(t, fourOwners, st.Inventory), &next).Bindings
			if b := rowOf(t, got, group.ID); line(b) != tc.want {
				t.Errorf("%s, want %s", line(b), tc.want)
			}
			for _, b := range got {
				if b.Account.IsZero() {
					t.Errorf("%s, want no binding for no account", line(b))
				}
			}
		})
	}
}
