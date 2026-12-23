package derive

import (
	"bytes"
	"cmp"
	"encoding/json"
	"slices"
	"strings"
	"testing"

	"github.com/cplieger/manade/internal/store"
)

var narrowedTeamCI = document(fourOwnersServing("github:11", "github:21", "github:31", "github:32", "github:41", "github:42"),
	with(fourOwnersProfiles, "team-ci", `{"access": ["github:41"]}`))

// teamCI answers the team organisation's team-ci row in state.
func teamCI(t *testing.T, rows []store.Binding, state store.BindingState) store.Binding {
	t.Helper()
	var found []store.Binding
	for _, b := range rows {
		if b.Account == teamOrg && b.Profile == "team-ci" && b.State == state {
			found = append(found, b)
		}
	}
	if len(found) != 1 {
		t.Fatalf("%d team-ci rows %s, want one", len(found), state)
	}
	return found[0]
}

// A save that drops a member from a group binding that has served freezes it as
// a permission predecessor still listing the member, leaving by settings, and
// binds a successor without it; the predecessor never returns to active. The
// leaving member's start is the settings time that applies: left to the
// realiser while the read-back of manade's variable, whoever set its value,
// names the leaving profile and the derive changes it. Widened again at the
// frozen privilege, the dropped member is a handoff once more, its cutoff
// cleared.
func TestNarrowingAGroupsAccessReplacesIt(t *testing.T) {
	cases := map[string]struct {
		routes map[Route]string
		want   string
	}{
		"the variable routes to another profile":     {map[Route]string{route("github:42"): "default"}, "t1"},
		"manade owns no variable":                    {nil, "t1"},
		"the variable routes to the leaving profile": {map[Route]string{route("github:42"): "team-ci"}, "t-"},
	}
	for name, c := range cases {
		t.Run(name, func(t *testing.T) {
			st, base := servedBound(t)
			next := afterSave(st, base, t1)
			next.Routes = c.routes
			got := run(t, parse(t, narrowedTeamCI, next.Inventory), &next)
			wantLines(t, got.Bindings, append(fourOwnersBound[:9:9],
				"group github:2002 team-ci [github:41 handoff, github:42 settings "+c.want+"] draining permission",
				"group github:2002 team-ci [github:41] active",
			)...)
		})
	}
	st, base := servedBound(t)
	next := afterSave(st, base, t1)
	narrowed := run(t, parse(t, narrowedTeamCI, next.Inventory), &next)
	before := teamCI(t, base.Bindings, store.StateActive)
	pred, succ := teamCI(t, narrowed.Bindings, store.StateDraining), teamCI(t, narrowed.Bindings, store.StateActive)
	t.Run("the predecessor is frozen", func(t *testing.T) {
		if pred.ID != before.ID || pred.Since != t1 || pred.Revision != before.Revision ||
			!bytes.Equal(pred.Snapshot, before.Snapshot) || !bytes.Equal(pred.Privilege, before.Privilege) ||
			pred.GitHub.Ownership != store.OwnershipProven {
			t.Errorf("predecessor %+v, want the row %s frozen since t1 at revision %d with its snapshot and ownership", pred, before.ID, before.Revision)
		}
	})
	t.Run("the successor is new and named its replacement", func(t *testing.T) {
		if succ.ID == before.ID || succ.Since != t1 || succ.Revision != 2 || pred.ReplacedBy != succ.ID || succ.NameHolder != pred.ID {
			t.Errorf("successor %s since %v revision %d name holder %q, predecessor replaced by %q; want a new row since t1 at revision 2, holder %s, replacing it",
				succ.ID, succ.Since, succ.Revision, succ.NameHolder, pred.ReplacedBy, pred.ID)
		}
	})
	t.Run("widened again", func(t *testing.T) {
		again := afterSave(next, narrowed, t2)
		got := run(t, parse(t, fourOwners, again.Inventory), &again)
		wantLines(t, got.Bindings, append(fourOwnersBound[:9:9],
			"group github:2002 team-ci [github:41 handoff, github:42 handoff] draining permission",
			"group github:2002 team-ci [github:41, github:42] active",
		)...)
		if s := teamCI(t, got.Bindings, store.StateActive); s.ID != succ.ID || teamCI(t, got.Bindings, store.StateDraining).ReplacedBy != succ.ID {
			t.Errorf("the successor %s gained the member under ID %s; want it widened in place and still the replacement", succ.ID, s.ID)
		}
	})
	t.Run("before the realiser proved it", func(t *testing.T) {
		st, base := bound(t)
		next := afterSave(st, base, t1)
		got := run(t, parse(t, narrowedTeamCI, next.Inventory), &next)
		wantLines(t, got.Bindings, append(fourOwnersBound[:9:9],
			"group github:2002 team-ci [github:41, github:42] cut superseded",
			"group github:2002 team-ci [github:41] active",
		)...)
		if s := teamCI(t, got.Bindings, store.StateActive); s.ID == before.ID || s.NameHolder != "" {
			t.Errorf("successor %s holder %q; want a new row with no name holder, since the cut row never served", s.ID, s.NameHolder)
		}
	})
}

// postureHosts are two closed hosts, one with an allow entry, and a third
// closed one.
const postureHosts = `{"default": {}, "edge": {}, "quiet": {},
	"lab": {"egress": {"internet": false, "allow": [{"to": "10.0.5.0/24", "ports": ["5432"]}]}}}`

func onHosts(profiles map[string]string, hosts string) map[string]string {
	out := with(profiles, "team-ci", `{"access": ["github:41", "github:42"], `+hosts+`}`)
	return with(out, "free-ci", `{"access": ["github:31", "github:32"], `+hosts+`}`)
}

// A change of a group profile's privilege over its binding's snapshot replaces
// the group, while a repository binding takes it in place and a change that
// grants nothing more keeps the group.
func TestAPrivilegeChangeReplacesAGroup(t *testing.T) {
	served := fourOwnersServing("github:11", "github:21", "github:31", "github:32", "github:41", "github:42")
	baseDoc := documentOn(postureHosts, served, onHosts(fourOwnersProfiles, `"hosts": ["default", "edge"]`))
	replaced := append(fourOwnersBound[:9:9],
		"group github:2002 team-ci [github:41 handoff, github:42 handoff] draining permission",
		"group github:2002 team-ci [github:41, github:42] active",
	)
	cases := map[string]struct {
		doc  string
		want []string
	}{
		"made elevated": {
			documentOn(postureHosts, served, onHosts(fourOwnersProfiles, `"hosts": ["default", "edge"], "allow_root": true`)), replaced,
		},
		"a listed host's internet off": {
			documentOn(`{"default": {}, "edge": {"egress": {"internet": false}}, "quiet": {},
				"lab": {"egress": {"internet": false, "allow": [{"to": "10.0.5.0/24", "ports": ["5432"]}]}}}`,
				served, onHosts(fourOwnersProfiles, `"hosts": ["default", "edge"]`)), replaced,
		},
		"an elevated host added": {
			documentOn(postureHosts, served, onHosts(fourOwnersProfiles, `"hosts": ["default", "edge", "lab"]`)), replaced,
		},
		"a closed host added": {
			documentOn(postureHosts, served, onHosts(fourOwnersProfiles, `"hosts": ["default", "edge", "quiet"]`)), fourOwnersBound,
		},
	}
	for name, c := range cases {
		t.Run(name, func(t *testing.T) {
			st := fresh()
			first := run(t, parse(t, baseDoc, st.Inventory), &st)
			first.Bindings = serving(first.Bindings)
			next := afterSave(st, first, t1)
			got := run(t, parse(t, c.doc, next.Inventory), &next)
			wantLines(t, got.Bindings, c.want...)
			for _, repo := range []string{"github:31", "github:32"} {
				was, is := byKey(t, first.Bindings, freeOrg, "free-ci", repo), byKey(t, got.Bindings, freeOrg, "free-ci", repo)
				if is.ID != was.ID || bytes.Equal(was.Privilege, is.Privilege) {
					t.Errorf("free-ci on %s: ID %s privilege %s, was %s %s; want the same row with the save's privilege", repo, is.ID, is.Privilege, was.ID, was.Privilege)
				}
			}
		})
	}
	t.Run("the first definition restored once the successor is gone", func(t *testing.T) {
		st := fresh()
		first := run(t, parse(t, baseDoc, st.Inventory), &st)
		first.Bindings = serving(first.Bindings)
		next := afterSave(st, first, t1)
		raised := run(t, parse(t, cases["made elevated"].doc, next.Inventory), &next)
		succ := teamCI(t, raised.Bindings, store.StateActive)
		again := afterSave(next, raised, t2)
		again.Bindings = asDeleted(again.Bindings, succ.ID)
		got := run(t, parse(t, baseDoc, again.Inventory), &again)
		wantLines(t, got.Bindings, replaced...)
		if pred, now := teamCI(t, got.Bindings, store.StateDraining), teamCI(t, got.Bindings, store.StateActive); now.ID == pred.ID || pred.ReplacedBy != now.ID {
			t.Errorf("active %s, predecessor %s replaced by %q; want the predecessor never active again and a new successor", now.ID, pred.ID, pred.ReplacedBy)
		}
	})
	t.Run("a stored privilege that does not decode", func(t *testing.T) {
		st := fresh()
		first := run(t, parse(t, baseDoc, st.Inventory), &st)
		first.Bindings = serving(first.Bindings)
		next := afterPass(st, first, t1)
		for i := range next.Bindings {
			if next.Bindings[i].Profile == "team-ci" {
				next.Bindings[i].Privilege = json.RawMessage(`["allow_root"]`)
			}
		}
		wantLines(t, run(t, parse(t, baseDoc, next.Inventory), &next).Bindings, replaced...)
	})
}

// A second save while a predecessor drains is resolved by what the key's
// current successor has done: one that has served is frozen in turn, one that
// has not is superseded, and every predecessor names the new successor. A
// staying member the served successor took over is finished on the predecessor
// and stays so, whatever a later save does, the profile's deletion included.
func TestASecondSaveWhileAPredecessorDrains(t *testing.T) {
	raised := document(fourOwnersServing("github:11", "github:21", "github:31", "github:32", "github:41", "github:42"),
		with(fourOwnersProfiles, "team-ci", `{"access": ["github:41"], "allow_root": true}`))
	deleted := document(fourOwnersServing("github:11", "github:21", "github:31", "github:32", "github:41", "github:42"),
		with(fourOwnersProfiles, "team-ci", ""))
	narrowedOnce := func(t *testing.T, successor store.Ownership) (State, store.Binding, store.Binding) {
		t.Helper()
		st, base := servedBound(t)
		next := afterSave(st, base, t1)
		r := run(t, parse(t, narrowedTeamCI, next.Inventory), &next)
		for i := range r.Bindings {
			if r.Bindings[i].Profile == "team-ci" && r.Bindings[i].State == store.StateActive {
				r.Bindings[i].GitHub.Ownership = successor
			}
		}
		if successor == store.OwnershipProven {
			r.Bindings = serving(r.Bindings)
		}
		return afterSave(next, r, t2), teamCI(t, r.Bindings, store.StateDraining), teamCI(t, r.Bindings, store.StateActive)
	}
	for _, o := range []store.Ownership{"", store.OwnershipProofPending, store.OwnershipAssociated} {
		t.Run("a successor that has not served, "+cmp.Or(string(o), "no ownership yet"), func(t *testing.T) {
			st, a, b := narrowedOnce(t, o)
			got := run(t, parse(t, raised, st.Inventory), &st)
			wantLines(t, got.Bindings, append(fourOwnersBound[:9:9],
				"group github:2002 team-ci [github:41 handoff, github:42 settings t1] draining permission",
				"group github:2002 team-ci [github:41] cut superseded",
				"group github:2002 team-ci [github:41] active",
			)...)
			c := teamCI(t, got.Bindings, store.StateActive)
			if teamCI(t, got.Bindings, store.StateCut).ID != b.ID || c.ID == b.ID || c.NameHolder != a.ID ||
				teamCI(t, got.Bindings, store.StateDraining).ReplacedBy != c.ID {
				t.Errorf("B %s superseded by C %s holding %q; want B cut, a new C with A %s as its name holder and A replaced by C", b.ID, c.ID, c.NameHolder, a.ID)
			}
		})
	}
	t.Run("a successor that has served", func(t *testing.T) {
		st, a, b := narrowedOnce(t, store.OwnershipProven)
		got := run(t, parse(t, raised, st.Inventory), &st)
		wantLines(t, got.Bindings, append(fourOwnersBound[:9:9],
			"group github:2002 team-ci [github:41 finished, github:42 settings t1] draining permission",
			"group github:2002 team-ci [github:41 handoff] draining permission",
			"group github:2002 team-ci [github:41] active",
		)...)
		c := teamCI(t, got.Bindings, store.StateActive)
		for _, r := range got.Bindings {
			if r.Profile == "team-ci" && r.State == store.StateDraining && r.ReplacedBy != c.ID {
				t.Errorf("predecessor %s replaced by %q, want the current successor %s", r.ID, r.ReplacedBy, c.ID)
			}
		}
		if c.NameHolder != a.ID || c.ID == b.ID {
			t.Errorf("C %s name holder %q; want a new row whose holder is A %s, which took the name, never B %s", c.ID, c.NameHolder, a.ID, b.ID)
		}
	})
	t.Run("the profile deleted", func(t *testing.T) {
		st, a, b := narrowedOnce(t, store.OwnershipProven)
		got := run(t, parse(t, deleted, st.Inventory), &st)
		wantLines(t, got.Bindings, append(fourOwnersBound[:9:9],
			"group github:2002 team-ci [github:41 finished, github:42 settings t1] draining permission",
			"group github:2002 team-ci [github:41 settings t2] draining settings",
		)...)
		for _, r := range got.Bindings {
			if r.ID == a.ID && r.ReplacedBy != "" {
				t.Errorf("A replaced by %q with no active binding of its key, want none", r.ReplacedBy)
			}
		}
		t.Run("and defined again", func(t *testing.T) {
			again := afterSave(st, got, t2.Add(1))
			back := run(t, parse(t, narrowedTeamCI, again.Inventory), &again)
			wantLines(t, back.Bindings, append(fourOwnersBound[:9:9],
				"group github:2002 team-ci [github:41 finished, github:42 settings t1] draining permission",
				"group github:2002 team-ci [github:41] active",
			)...)
			if s := teamCI(t, back.Bindings, store.StateActive); s.ID != b.ID || teamCI(t, back.Bindings, store.StateDraining).ReplacedBy != b.ID {
				t.Errorf("active %s; want B %s active again and A replaced by it", s.ID, b.ID)
			}
		})
		t.Run("and defined again once B is deleted", func(t *testing.T) {
			again := afterSave(st, got, t2.Add(1))
			again.Bindings = asDeleted(again.Bindings, b.ID)
			back := run(t, parse(t, narrowedTeamCI, again.Inventory), &again)
			wantLines(t, back.Bindings, append(fourOwnersBound[:9:9],
				"group github:2002 team-ci [github:41 finished, github:42 settings t1] draining permission",
				"group github:2002 team-ci [github:41] active",
			)...)
			c := teamCI(t, back.Bindings, store.StateActive)
			if c.ID == a.ID || c.NameHolder != a.ID || teamCI(t, back.Bindings, store.StateDraining).ReplacedBy != c.ID {
				t.Errorf("active %s holding %q; want A %s left frozen, a new successor holding its name and A replaced by it", c.ID, c.NameHolder, a.ID)
			}
		})
	})
	t.Run("a third save once the name's holder is deleted", func(t *testing.T) {
		st, a, b := narrowedOnce(t, store.OwnershipProven)
		second := run(t, parse(t, raised, st.Inventory), &st)
		third := afterSave(st, second, t2.Add(1))
		third.Bindings = asDeleted(serving(third.Bindings), a.ID)
		got := run(t, parse(t, narrowedTeamCI, third.Inventory), &third)
		d := teamCI(t, got.Bindings, store.StateActive)
		if d.NameHolder != a.ID {
			t.Errorf("D's name holder %q, want A %s, which took the name, never B %s or C, which drained before their renames", d.NameHolder, a.ID, b.ID)
		}
	})
}

// A second save that drops another member while the first save's predecessor
// still drains gives that member the settings row on each predecessor of its
// key still handing it off, and a predecessor whose successor took it over has
// it finished, so no predecessor keeps taking the jobs of a member its key's
// access no longer grants.
func TestASecondNarrowingDrainsEveryPredecessorsDroppedMember(t *testing.T) {
	served := fourOwnersServing("github:11", "github:21", "github:31", "github:32", "github:41", "github:42", "github:43")
	teamCIOn := func(access string) string {
		return document(served, with(fourOwnersProfiles, "team-ci", `{"access": [`+access+`]}`))
	}
	secondSave := func(t *testing.T, successor store.Ownership) Result {
		t.Helper()
		st := fresh()
		st.Inventory[id("github:43")] = st.Inventory[id("github:41")]
		base := run(t, parse(t, teamCIOn(`"github:41", "github:42", "github:43"`), st.Inventory), &st)
		base.Bindings = serving(base.Bindings)
		next := afterSave(st, base, t1)
		once := run(t, parse(t, teamCIOn(`"github:41", "github:43"`), next.Inventory), &next)
		for i := range once.Bindings {
			if once.Bindings[i].Profile == "team-ci" && once.Bindings[i].State == store.StateActive {
				once.Bindings[i].GitHub.Ownership = successor
			}
		}
		if successor == store.OwnershipProven {
			once.Bindings = serving(once.Bindings)
		}
		again := afterSave(next, once, t2)
		return run(t, parse(t, teamCIOn(`"github:41"`), again.Inventory), &again)
	}
	t.Run("a successor that has not served", func(t *testing.T) {
		got := secondSave(t, store.OwnershipProofPending)
		wantLines(t, teamCIRows(got.Bindings),
			"group github:2002 team-ci [github:41 handoff, github:42 settings t1, github:43 settings t2] draining permission",
			"group github:2002 team-ci [github:41, github:43] cut superseded",
			"group github:2002 team-ci [github:41] active",
		)
	})
	t.Run("a successor that has served", func(t *testing.T) {
		got := secondSave(t, store.OwnershipProven)
		wantLines(t, teamCIRows(got.Bindings),
			"group github:2002 team-ci [github:41 finished, github:42 settings t1, github:43 finished] draining permission",
			"group github:2002 team-ci [github:41 handoff, github:43 settings t2] draining permission",
			"group github:2002 team-ci [github:41] active",
		)
	})
}

// A member a save dropped whose leaving start waits for manade's route change
// starts at the derive that turns its repository's write_variable off, since no
// route change of manade's will record it.
func TestALeavingMemberWhoseVariableTurnsOff(t *testing.T) {
	st, base := servedBound(t)
	next := afterSave(st, base, t1)
	next.Routes = map[Route]string{route("github:42"): "team-ci"}
	first := run(t, parse(t, narrowedTeamCI, next.Inventory), &next)
	if p := teamCI(t, first.Bindings, store.StateDraining); line(p) != "group github:2002 team-ci [github:41 handoff, github:42 settings t-] draining permission" {
		t.Fatalf("%s, want github:42's start left to the realiser", line(p))
	}
	const on = `"github:42": {"default_profile": "default", "write_variable": true}`
	if !strings.Contains(narrowedTeamCI, on) {
		t.Fatalf("fixture %s lacks %s", narrowedTeamCI, on)
	}
	off := strings.Replace(narrowedTeamCI, on, `"github:42": {"default_profile": "default", "write_variable": false}`, 1)
	again := afterSave(next, first, t2)
	got := run(t, parse(t, off, again.Inventory), &again)
	if p, want := teamCI(t, got.Bindings, store.StateDraining), "group github:2002 team-ci [github:41 handoff, github:42 settings t2] draining permission"; line(p) != want {
		t.Errorf("%s, want %s", line(p), want)
	}
}

// A group binding draining by realisation whose key a save wants again at a new
// privilege is frozen as a permission predecessor beside its successor, never
// restored: its revision, snapshot and privilege are the drain's, and the store
// takes the freeze.
func TestARealisationDrainWantedAtANewPrivilegeFreezes(t *testing.T) {
	served := fourOwnersServing("github:11", "github:21", "github:31", "github:32", "github:41", "github:42")
	st := fresh()
	doc := parse(t, documentOn(postureHosts, served, onHosts(fourOwnersProfiles, `"hosts": ["default", "edge"]`)), st.Inventory)
	first := run(t, doc, &st)
	first.Bindings = serving(first.Bindings)
	free := afterPass(st, first, t1)
	free.Accounts[teamOrg] = store.StrategyRepository
	moved := run(t, doc, &free)
	drain := teamCI(t, moved.Bindings, store.StateDraining)
	if want := "group github:2002 team-ci [github:41 handoff, github:42 handoff] draining realisation"; line(drain) != want {
		t.Fatalf("%s, want %s", line(drain), want)
	}
	next := afterSave(free, moved, t2)
	next.Accounts[teamOrg] = store.StrategyGroup
	raised := parse(t, documentOn(postureHosts, served, onHosts(fourOwnersProfiles, `"hosts": ["default", "edge"], "allow_root": true`)), next.Inventory)
	got := run(t, raised, &next).Bindings
	i := slices.IndexFunc(got, func(b store.Binding) bool { return b.ID == drain.ID })
	if i < 0 {
		t.Fatalf("%s is gone from %v", drain.ID, lines(got))
	}
	frozen := got[i]
	if want := "group github:2002 team-ci [github:41 handoff, github:42 handoff] draining permission"; line(frozen) != want {
		t.Fatalf("%s, want %s", line(frozen), want)
	}
	if !frozen.Since.Equal(t2) || frozen.Revision != drain.Revision || !bytes.Equal(frozen.Snapshot, drain.Snapshot) || !bytes.Equal(frozen.Privilege, drain.Privilege) {
		t.Errorf("frozen since %v at revision %d, want since t2 with the drain's revision %d, snapshot and privilege", frozen.Since, frozen.Revision, drain.Revision)
	}
	j := slices.IndexFunc(got, func(b store.Binding) bool { return b.ID == frozen.ReplacedBy })
	if j < 0 || line(got[j]) != "group github:2002 team-ci [github:41, github:42] active" || bytes.Equal(got[j].Privilege, drain.Privilege) {
		t.Errorf("replaced by %q in %v, want a new active team-ci group at the raised privilege", frozen.ReplacedBy, lines(got))
	}
}

func teamCIRows(rows []store.Binding) []store.Binding {
	return slices.DeleteFunc(slices.Clone(rows), func(b store.Binding) bool { return b.Profile != "team-ci" })
}

// A save that defines a deleted group profile again, for fewer members or at
// another privilege, freezes its draining binding. A member granted again at
// the frozen privilege is a handoff, its cutoff cleared as a whole restore's
// is; a member left out, or granted only at another privilege, keeps its
// recorded cutoff, so no job it queued after that cutoff runs on the frozen
// definition.
func TestARestoreKeepsEveryRecordedCutoff(t *testing.T) {
	served := fourOwnersServing("github:11", "github:21", "github:31", "github:32", "github:41", "github:42")
	deleted := document(served, with(fourOwnersProfiles, "team-ci", ""))
	cases := map[string]struct {
		doc  string
		want []string
	}{
		"for fewer members": {narrowedTeamCI, []string{
			"group github:2002 team-ci [github:41 handoff, github:42 settings t1] draining permission",
			"group github:2002 team-ci [github:41] active",
		}},
		"at another privilege": {document(served, with(fourOwnersProfiles, "team-ci", `{"access": ["github:41", "github:42"], "allow_root": true}`)), []string{
			"group github:2002 team-ci [github:41 settings t1, github:42 settings t1] draining permission",
			"group github:2002 team-ci [github:41, github:42] active",
		}},
	}
	for name, c := range cases {
		t.Run(name, func(t *testing.T) {
			st, base := servedBound(t)
			next := afterSave(st, base, t1)
			drained := run(t, parse(t, deleted, next.Inventory), &next)
			if b := teamCI(t, drained.Bindings, store.StateDraining); line(b) != "group github:2002 team-ci [github:41 settings t1, github:42 settings t1] draining settings" {
				t.Fatalf("%s, want both members' starts recorded at t1", line(b))
			}
			again := afterSave(next, drained, t2)
			wantLines(t, teamCIRows(run(t, parse(t, c.doc, again.Inventory), &again).Bindings), c.want...)
		})
	}
}

// A save that gives a dropped member its access and default back before manade
// rewrote its variable cancels the member's pending start: it never left, so it
// is a handoff on the frozen predecessor, whose privilege it holds again, until
// the successor, which takes it back in place, serves it.
func TestARestoredDefaultCancelsAPendingStart(t *testing.T) {
	served := fourOwnersServing("github:11", "github:21", "github:31", "github:32", "github:41")
	served["github:42"] = "team-ci"
	onTeamCI := document(served, fourOwnersProfiles)
	st := fresh()
	base := run(t, parse(t, onTeamCI, st.Inventory), &st)
	base.Bindings = serving(base.Bindings)
	next := afterSave(st, base, t1)
	next.Routes = map[Route]string{route("github:42"): "team-ci"}
	first := run(t, parse(t, narrowedTeamCI, next.Inventory), &next)
	if p := teamCI(t, first.Bindings, store.StateDraining); line(p) != "group github:2002 team-ci [github:41 handoff, github:42 settings t-] draining permission" {
		t.Fatalf("%s, want github:42's start left to the realiser's rewrite", line(p))
	}
	again := afterSave(next, first, t2)
	wantLines(t, teamCIRows(run(t, parse(t, onTeamCI, again.Inventory), &again).Bindings),
		"group github:2002 team-ci [github:41 handoff, github:42 handoff] draining permission",
		"group github:2002 team-ci [github:41, github:42] active",
	)
}

// A save that changes only the case of the routing variable's name renames
// nothing, since GitHub matches a variable's name in any case: the
// repository keeps one route, written to its default, and no delete.
func TestACaseOnlyRenameKeepsOneRoute(t *testing.T) {
	st, base := servedBound(t)
	next := afterSave(st, base, t1)
	next.Routes = map[Route]string{route("github:42"): "team-ci"}
	first := run(t, parse(t, narrowedTeamCI, next.Inventory), &next)
	doc := parse(t, strings.Replace(narrowedTeamCI, `{"hosts": `, `{"pool": {"name": "manade", "runner_variable": "Manade_Runner"}, "hosts": `, 1), next.Inventory)
	rename := afterSave(next, first, t2)
	res := run(t, doc, &rename)
	var named []Route
	for rt := range res.Routes {
		if rt.Repository == id("github:42") {
			named = append(named, rt)
		}
	}
	if len(named) != 1 || res.Routes[route("github:42")] != "default" {
		t.Errorf("routes = %v, want github:42's one route written to default", res.Routes)
	}
}

// A rename of the routing variable while a dropped member's start waits for
// manade's route change deletes the old name beside writing the new one, and
// the next pass, given the route records this derive leaves, deletes it again,
// so the old variable, still routing to the leaving profile, is deleted and the
// start still waits for it.
func TestARenameMidDrainStillDeletesTheOldName(t *testing.T) {
	st, base := servedBound(t)
	next := afterSave(st, base, t1)
	next.Routes = map[Route]string{route("github:42"): "team-ci"}
	first := run(t, parse(t, narrowedTeamCI, next.Inventory), &next)
	renamedDoc := strings.Replace(narrowedTeamCI, `{"hosts": `, `{"pool": {"name": "manade", "runner_variable": "MANADE_POOL"}, "hosts": `, 1)
	renamed := Route{Repository: id("github:42"), Name: "MANADE_POOL"}
	doc := parse(t, renamedDoc, next.Inventory)
	if doc.RunnerVariable != renamed.Name {
		t.Fatalf("runner variable %q, want %q", doc.RunnerVariable, renamed.Name)
	}
	rename := afterSave(next, first, t2)
	got := run(t, doc, &rename)
	nextPass := afterPass(rename, got, t2)
	for _, step := range []struct {
		name string
		st   State
	}{{"at the rename", rename}, {"at the next pass", nextPass}} {
		res := run(t, doc, &step.st)
		if v, ok := res.Routes[route("github:42")]; !ok || v != "" {
			t.Errorf("%s: routes = %v, want the old name deleted", step.name, res.Routes)
		}
		if v := res.Routes[renamed]; v != "default" {
			t.Errorf("%s: routes = %v, want the new name written to default", step.name, res.Routes)
		}
		if p, want := teamCI(t, res.Bindings, store.StateDraining), "group github:2002 team-ci [github:41 handoff, github:42 settings t-] draining permission"; line(p) != want {
			t.Errorf("%s: %s, want %s", step.name, line(p), want)
		}
	}
}
