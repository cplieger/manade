package derive

import (
	"bytes"
	"cmp"
	"encoding/json"
	"slices"
	"strings"
	"testing"

	"github.com/cplieger/manade/internal/forge"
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

// A save that drops a member from a group binding that has served freezes it
// as a permission predecessor still listing the member, leaving by
// settings, and binds a successor without it; the predecessor never returns
// to active (design §5.7 Derive step 1, §9.5 "A permission change replaces
// the group"). The leaving member's start is the settings time that applies:
// left to the realiser while the read-back of manade's variable, whoever set
// its value, names the leaving profile.
func TestNarrowingAGroupsAccessReplacesIt(t *testing.T) {
	cases := map[string]struct {
		routes map[forge.ID]string
		want   string
	}{
		"the variable routes to another profile":     {map[forge.ID]string{id("github:42"): "default"}, "t1"},
		"manade owns no variable":                    {nil, "t1"},
		"the variable routes to the leaving profile": {map[forge.ID]string{id("github:42"): "team-ci"}, "t-"},
	}
	for name, c := range cases {
		t.Run(name, func(t *testing.T) {
			st, base := servedBound(t)
			next := afterSave(st, base, t1)
			next.Routes = c.routes
			got := Run(parse(t, narrowedTeamCI, next.Inventory), &next)
			wantLines(t, got.Bindings, append(fourOwnersBound[:9:9],
				"group github:2002 team-ci [github:41, github:42 leaving settings "+c.want+"] draining permission",
				"group github:2002 team-ci [github:41] active",
			)...)
		})
	}
	st, base := servedBound(t)
	next := afterSave(st, base, t1)
	narrowed := Run(parse(t, narrowedTeamCI, next.Inventory), &next)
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
		got := Run(parse(t, fourOwners, again.Inventory), &again)
		wantLines(t, got.Bindings, append(fourOwnersBound[:9:9],
			"group github:2002 team-ci [github:41, github:42 leaving settings t1] draining permission",
			"group github:2002 team-ci [github:41, github:42] active",
		)...)
		if s := teamCI(t, got.Bindings, store.StateActive); s.ID != succ.ID || teamCI(t, got.Bindings, store.StateDraining).ReplacedBy != succ.ID {
			t.Errorf("the successor %s gained the member under ID %s; want it widened in place and still the replacement", succ.ID, s.ID)
		}
	})
	t.Run("before the realiser proved it", func(t *testing.T) {
		st, base := bound(t)
		next := afterSave(st, base, t1)
		got := Run(parse(t, narrowedTeamCI, next.Inventory), &next)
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

// A change of a group profile's privilege over its binding's snapshot
// replaces the group, while a repository binding takes it in place and a
// change that grants nothing more keeps the group (design §9.5 "A
// permission change replaces the group").
func TestAPrivilegeChangeReplacesAGroup(t *testing.T) {
	serving := fourOwnersServing("github:11", "github:21", "github:31", "github:32", "github:41", "github:42")
	baseDoc := documentOn(postureHosts, serving, onHosts(fourOwnersProfiles, `"hosts": ["default", "edge"]`))
	replaced := append(fourOwnersBound[:9:9],
		"group github:2002 team-ci [github:41, github:42] draining permission",
		"group github:2002 team-ci [github:41, github:42] active",
	)
	cases := map[string]struct {
		doc  string
		want []string
	}{
		"made elevated": {
			documentOn(postureHosts, serving, onHosts(fourOwnersProfiles, `"hosts": ["default", "edge"], "allow_root": true`)), replaced,
		},
		"a listed host's internet off": {
			documentOn(`{"default": {}, "edge": {"egress": {"internet": false}}, "quiet": {},
				"lab": {"egress": {"internet": false, "allow": [{"to": "10.0.5.0/24", "ports": ["5432"]}]}}}`,
				serving, onHosts(fourOwnersProfiles, `"hosts": ["default", "edge"]`)), replaced,
		},
		"an elevated host added": {
			documentOn(postureHosts, serving, onHosts(fourOwnersProfiles, `"hosts": ["default", "edge", "lab"]`)), replaced,
		},
		"a closed host added": {
			documentOn(postureHosts, serving, onHosts(fourOwnersProfiles, `"hosts": ["default", "edge", "quiet"]`)), fourOwnersBound,
		},
	}
	for name, c := range cases {
		t.Run(name, func(t *testing.T) {
			st := fresh()
			first := Run(parse(t, baseDoc, st.Inventory), &st)
			first.Bindings = proven(first.Bindings)
			next := afterSave(st, first, t1)
			got := Run(parse(t, c.doc, next.Inventory), &next)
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
		first := Run(parse(t, baseDoc, st.Inventory), &st)
		first.Bindings = proven(first.Bindings)
		next := afterSave(st, first, t1)
		raised := Run(parse(t, cases["made elevated"].doc, next.Inventory), &next)
		succ := teamCI(t, raised.Bindings, store.StateActive)
		again := afterSave(next, raised, t2)
		again.Bindings = slices.DeleteFunc(slices.Clone(again.Bindings), func(r store.Binding) bool { return r.ID == succ.ID })
		got := Run(parse(t, baseDoc, again.Inventory), &again)
		wantLines(t, got.Bindings, replaced...)
		if pred, now := teamCI(t, got.Bindings, store.StateDraining), teamCI(t, got.Bindings, store.StateActive); now.ID == pred.ID || pred.ReplacedBy != now.ID {
			t.Errorf("active %s, predecessor %s replaced by %q; want the predecessor never active again and a new successor", now.ID, pred.ID, pred.ReplacedBy)
		}
	})
	t.Run("a stored privilege that does not decode", func(t *testing.T) {
		st := fresh()
		first := Run(parse(t, baseDoc, st.Inventory), &st)
		first.Bindings = proven(first.Bindings)
		next := afterPass(st, first, t1)
		for i := range next.Bindings {
			if next.Bindings[i].Profile == "team-ci" {
				next.Bindings[i].Privilege = json.RawMessage(`{`)
			}
		}
		wantLines(t, Run(parse(t, baseDoc, next.Inventory), &next).Bindings, replaced...)
	})
}

// A second save while a predecessor drains is resolved by what the key's
// current successor has done: one that has served is frozen in turn, one
// that has not is superseded, and every predecessor names the new successor
// (design §9.5 "a second save"). A save that leaves the key no active
// binding gives every predecessor's staying member the settings row.
func TestASecondSaveWhileAPredecessorDrains(t *testing.T) {
	raised := document(fourOwnersServing("github:11", "github:21", "github:31", "github:32", "github:41", "github:42"),
		with(fourOwnersProfiles, "team-ci", `{"access": ["github:41"], "allow_root": true}`))
	deleted := document(fourOwnersServing("github:11", "github:21", "github:31", "github:32", "github:41", "github:42"),
		with(fourOwnersProfiles, "team-ci", ""))
	narrowedOnce := func(t *testing.T, successor store.Ownership) (State, store.Binding, store.Binding) {
		t.Helper()
		st, base := servedBound(t)
		next := afterSave(st, base, t1)
		r := Run(parse(t, narrowedTeamCI, next.Inventory), &next)
		for i := range r.Bindings {
			if r.Bindings[i].Profile == "team-ci" && r.Bindings[i].State == store.StateActive {
				r.Bindings[i].GitHub.Ownership = successor
			}
		}
		return afterSave(next, r, t2), teamCI(t, r.Bindings, store.StateDraining), teamCI(t, r.Bindings, store.StateActive)
	}
	for _, o := range []store.Ownership{"", store.OwnershipProofPending, store.OwnershipAssociated} {
		t.Run("a successor that has not served, "+cmp.Or(string(o), "no ownership yet"), func(t *testing.T) {
			st, a, b := narrowedOnce(t, o)
			got := Run(parse(t, raised, st.Inventory), &st)
			wantLines(t, got.Bindings, append(fourOwnersBound[:9:9],
				"group github:2002 team-ci [github:41, github:42 leaving settings t1] draining permission",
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
		got := Run(parse(t, raised, st.Inventory), &st)
		wantLines(t, got.Bindings, append(fourOwnersBound[:9:9],
			"group github:2002 team-ci [github:41, github:42 leaving settings t1] draining permission",
			"group github:2002 team-ci [github:41] draining permission",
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
		got := Run(parse(t, deleted, st.Inventory), &st)
		wantLines(t, got.Bindings, append(fourOwnersBound[:9:9],
			"group github:2002 team-ci [github:41 leaving settings t2, github:42 leaving settings t1] draining permission",
			"group github:2002 team-ci [github:41 start t2] draining settings",
		)...)
		for _, r := range got.Bindings {
			if r.ID == a.ID && r.ReplacedBy != "" {
				t.Errorf("A replaced by %q with no active binding of its key, want none", r.ReplacedBy)
			}
		}
		t.Run("and defined again", func(t *testing.T) {
			again := afterSave(st, got, t2.Add(1))
			back := Run(parse(t, narrowedTeamCI, again.Inventory), &again)
			wantLines(t, back.Bindings, append(fourOwnersBound[:9:9],
				"group github:2002 team-ci [github:41 leaving settings t2, github:42 leaving settings t1] draining permission",
				"group github:2002 team-ci [github:41] active",
			)...)
			if s := teamCI(t, back.Bindings, store.StateActive); s.ID != b.ID || teamCI(t, back.Bindings, store.StateDraining).ReplacedBy != b.ID {
				t.Errorf("active %s; want B %s active again and A replaced by it", s.ID, b.ID)
			}
		})
		t.Run("and defined again once B is deleted", func(t *testing.T) {
			again := afterSave(st, got, t2.Add(1))
			again.Bindings = slices.DeleteFunc(slices.Clone(again.Bindings), func(r store.Binding) bool { return r.ID == b.ID })
			back := Run(parse(t, narrowedTeamCI, again.Inventory), &again)
			wantLines(t, back.Bindings, append(fourOwnersBound[:9:9],
				"group github:2002 team-ci [github:41 leaving settings t2, github:42 leaving settings t1] draining permission",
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
		second := Run(parse(t, raised, st.Inventory), &st)
		third := afterSave(st, second, t2.Add(1))
		third.Bindings = slices.DeleteFunc(proven(third.Bindings), func(r store.Binding) bool { return r.ID == a.ID })
		got := Run(parse(t, narrowedTeamCI, third.Inventory), &third)
		d := teamCI(t, got.Bindings, store.StateActive)
		if d.NameHolder != a.ID {
			t.Errorf("D's name holder %q, want A %s, which took the name, never B %s or C, which drained before their renames", d.NameHolder, a.ID, b.ID)
		}
	})
}

// A second save that drops another member while the first save's
// predecessor still drains gives that member the settings row on every
// predecessor of its key, so no predecessor keeps taking the jobs of a
// member its key's access no longer grants (§9.5 "a second save", the
// permission row: a dropped member's jobs as a leaving member).
func TestASecondNarrowingDrainsEveryPredecessorsDroppedMember(t *testing.T) {
	served := fourOwnersServing("github:11", "github:21", "github:31", "github:32", "github:41", "github:42", "github:43")
	teamCIOn := func(access string) string {
		return document(served, with(fourOwnersProfiles, "team-ci", `{"access": [`+access+`]}`))
	}
	secondSave := func(t *testing.T, successor store.Ownership) Result {
		t.Helper()
		st := fresh()
		st.Inventory[id("github:43")] = st.Inventory[id("github:41")]
		base := Run(parse(t, teamCIOn(`"github:41", "github:42", "github:43"`), st.Inventory), &st)
		base.Bindings = proven(base.Bindings)
		next := afterSave(st, base, t1)
		once := Run(parse(t, teamCIOn(`"github:41", "github:43"`), next.Inventory), &next)
		for i := range once.Bindings {
			if once.Bindings[i].Profile == "team-ci" && once.Bindings[i].State == store.StateActive {
				once.Bindings[i].GitHub.Ownership = successor
			}
		}
		again := afterSave(next, once, t2)
		return Run(parse(t, teamCIOn(`"github:41"`), again.Inventory), &again)
	}
	t.Run("a successor that has not served", func(t *testing.T) {
		got := secondSave(t, store.OwnershipProofPending)
		wantLines(t, teamCIRows(got.Bindings),
			"group github:2002 team-ci [github:41, github:42 leaving settings t1, github:43 leaving settings t2] draining permission",
			"group github:2002 team-ci [github:41, github:43] cut superseded",
			"group github:2002 team-ci [github:41] active",
		)
	})
	t.Run("a successor that has served", func(t *testing.T) {
		got := secondSave(t, store.OwnershipProven)
		wantLines(t, teamCIRows(got.Bindings),
			"group github:2002 team-ci [github:41, github:42 leaving settings t1, github:43 leaving settings t2] draining permission",
			"group github:2002 team-ci [github:41, github:43 leaving settings t2] draining permission",
			"group github:2002 team-ci [github:41] active",
		)
	})
}

// A member a save dropped whose leaving start waits for manade's route
// change starts at the derive that turns its repository's write_variable
// off, since no route change of manade's will record it (§9.5's settings
// time 2, §9.7).
func TestALeavingMemberWhoseVariableTurnsOff(t *testing.T) {
	st, base := servedBound(t)
	next := afterSave(st, base, t1)
	next.Routes = map[forge.ID]string{id("github:42"): "team-ci"}
	first := Run(parse(t, narrowedTeamCI, next.Inventory), &next)
	if p := teamCI(t, first.Bindings, store.StateDraining); line(p) != "group github:2002 team-ci [github:41, github:42 leaving settings t-] draining permission" {
		t.Fatalf("%s, want github:42's start left to the realiser", line(p))
	}
	const on = `"github:42": {"default_profile": "default", "write_variable": true}`
	if !strings.Contains(narrowedTeamCI, on) {
		t.Fatalf("fixture %s lacks %s", narrowedTeamCI, on)
	}
	off := strings.Replace(narrowedTeamCI, on, `"github:42": {"default_profile": "default", "write_variable": false}`, 1)
	again := afterSave(next, first, t2)
	got := Run(parse(t, off, again.Inventory), &again)
	if p, want := teamCI(t, got.Bindings, store.StateDraining), "group github:2002 team-ci [github:41, github:42 leaving settings t2] draining permission"; line(p) != want {
		t.Errorf("%s, want %s", line(p), want)
	}
}

// teamCIRows answers the team-ci rows of rows.
func teamCIRows(rows []store.Binding) []store.Binding {
	return slices.DeleteFunc(slices.Clone(rows), func(b store.Binding) bool { return b.Profile != "team-ci" })
}

// A save that defines a deleted group profile again, for fewer members or
// at another privilege, freezes its draining binding and never moves a
// recorded cutoff later: each member whose settings drain had started leaves
// with that start, so no job it queued after its cutoff runs on the frozen
// definition (§9.5 "A permission change replaces the group").
func TestARestoreKeepsEveryRecordedCutoff(t *testing.T) {
	served := fourOwnersServing("github:11", "github:21", "github:31", "github:32", "github:41", "github:42")
	deleted := document(served, with(fourOwnersProfiles, "team-ci", ""))
	cases := map[string]struct {
		doc  string
		want []string
	}{
		"for fewer members": {narrowedTeamCI, []string{
			"group github:2002 team-ci [github:41 leaving settings t1, github:42 leaving settings t1] draining permission",
			"group github:2002 team-ci [github:41] active",
		}},
		"at another privilege": {document(served, with(fourOwnersProfiles, "team-ci", `{"access": ["github:41", "github:42"], "allow_root": true}`)), []string{
			"group github:2002 team-ci [github:41 leaving settings t1, github:42 leaving settings t1] draining permission",
			"group github:2002 team-ci [github:41, github:42] active",
		}},
	}
	for name, c := range cases {
		t.Run(name, func(t *testing.T) {
			st, base := servedBound(t)
			next := afterSave(st, base, t1)
			drained := Run(parse(t, deleted, next.Inventory), &next)
			if b := teamCI(t, drained.Bindings, store.StateDraining); line(b) != "group github:2002 team-ci [github:41 start t1, github:42 start t1] draining settings" {
				t.Fatalf("%s, want both members' starts recorded at t1", line(b))
			}
			again := afterSave(next, drained, t2)
			wantLines(t, teamCIRows(Run(parse(t, c.doc, again.Inventory), &again).Bindings), c.want...)
		})
	}
}

// A save that gives a dropped member its access and default back before
// manade rewrote its variable leaves no route change to wait for, so the
// member's leaving start on the frozen predecessor is that save's time
// (§9.5's settings time 2), its later jobs being the successor's, which
// takes the member back in place.
func TestARestoredDefaultStartsTheLeavingMember(t *testing.T) {
	served := fourOwnersServing("github:11", "github:21", "github:31", "github:32", "github:41")
	served["github:42"] = "team-ci"
	onTeamCI := document(served, fourOwnersProfiles)
	st := fresh()
	base := Run(parse(t, onTeamCI, st.Inventory), &st)
	base.Bindings = proven(base.Bindings)
	next := afterSave(st, base, t1)
	next.Routes = map[forge.ID]string{id("github:42"): "team-ci"}
	first := Run(parse(t, narrowedTeamCI, next.Inventory), &next)
	if p := teamCI(t, first.Bindings, store.StateDraining); line(p) != "group github:2002 team-ci [github:41, github:42 leaving settings t-] draining permission" {
		t.Fatalf("%s, want github:42's start left to the realiser's rewrite", line(p))
	}
	again := afterSave(next, first, t2)
	wantLines(t, teamCIRows(Run(parse(t, onTeamCI, again.Inventory), &again).Bindings),
		"group github:2002 team-ci [github:41, github:42 leaving settings t2] draining permission",
		"group github:2002 team-ci [github:41, github:42] active",
	)
}

// A plan change while a permission predecessor drains leaves its key no
// active binding, so its staying members take the settings row; one whose
// variable keeps routing to the profile needs no route change, so its start
// is the pass's time (§9.5's settings time 2, §9.6 "A plan change").
func TestAPlanChangeStartsAPredecessorsStayingMembers(t *testing.T) {
	served := fourOwnersServing("github:11", "github:21", "github:31", "github:32", "github:42")
	served["github:41"] = "team-ci"
	st := fresh()
	base := Run(parse(t, document(served, fourOwnersProfiles), st.Inventory), &st)
	base.Bindings = proven(base.Bindings)
	next := afterSave(st, base, t1)
	next.Routes = map[forge.ID]string{id("github:41"): "team-ci"}
	doc := parse(t, document(served, with(fourOwnersProfiles, "team-ci", `{"access": ["github:41"]}`)), next.Inventory)
	once := Run(doc, &next)
	once.Bindings = proven(once.Bindings)
	pass := afterPass(next, once, t2)
	pass.Accounts[teamOrg] = store.StrategyRepository
	wantLines(t, teamCIRows(Run(doc, &pass).Bindings),
		"group github:2002 team-ci [github:41 leaving settings t2, github:42 leaving settings t1] draining permission",
		"group github:2002 team-ci [github:41] draining realisation",
		"repository github:2002 team-ci [github:41] active",
	)
}
