package derive

import (
	"reflect"
	"slices"
	"testing"

	"github.com/cplieger/manade/internal/config"
	"github.com/cplieger/manade/internal/config/configtest"
	"github.com/cplieger/manade/internal/forge"
	"github.com/cplieger/manade/internal/store"
)

// teamToFree is the team organisation's plan change to the repository
// strategy, read by the pass at t1 over the served four owners: team-ci's
// group drains by realisation, each member a handoff to its new repository
// binding (§9.6 "A plan change").
func teamToFree(t *testing.T) (State, Result) {
	t.Helper()
	st, base := servedBound(t)
	next := afterPass(st, base, t1)
	next.Accounts[teamOrg] = store.StrategyRepository
	got := run(t, parse(t, fourOwners, next.Inventory), &next)
	if b := byKey(t, got.Bindings, teamOrg, "team-ci", ""); line(b) != "group github:2002 team-ci [github:41 handoff, github:42 handoff] draining realisation" {
		t.Fatalf("%s, want both members handed off", line(b))
	}
	return next, got
}

// A save during a plan change's overlap that stops granting a pair gives
// that member its own settings start, by the one start rule, while the
// members still granted keep their handoffs; the old binding never keeps a
// withdrawn member's jobs for good (§9.5 "Each member's departure").
func TestAWithdrawalDuringAPlanChangeGivesItsOwnCutoff(t *testing.T) {
	served := fourOwnersServing("github:11", "github:21", "github:31", "github:32", "github:41", "github:42")
	for name, c := range map[string]struct {
		doc  string
		want []string
	}{
		"its profile access removed": {document(served, with(fourOwnersProfiles, "team-ci", `{"access": ["github:41"]}`)), []string{
			"group github:2002 team-ci [github:41 handoff, github:42 settings t2] draining realisation",
			"repository github:2002 team-ci [github:41] active",
			"repository github:2002 team-ci [github:42 settings t2] draining settings",
		}},
		"its repository unserved": {document(fourOwnersServing("github:11", "github:21", "github:31", "github:32", "github:41"), fourOwnersProfiles), []string{
			"group github:2002 team-ci [github:41 handoff, github:42 settings t2] draining realisation",
			"repository github:2002 team-ci [github:41] active",
			"repository github:2002 team-ci [github:42 settings t2] draining settings",
		}},
		"the profile deleted": {document(served, with(fourOwnersProfiles, "team-ci", "")), []string{
			"group github:2002 team-ci [github:41 settings t2, github:42 settings t2] draining settings",
			"repository github:2002 team-ci [github:41 settings t2] draining settings",
			"repository github:2002 team-ci [github:42 settings t2] draining settings",
		}},
	} {
		t.Run(name, func(t *testing.T) {
			next, overlap := teamToFree(t)
			save := afterSave(next, overlap, t2)
			wantLines(t, teamCIRows(run(t, parse(t, c.doc, save.Inventory), &save).Bindings), c.want...)
		})
	}
}

// A settings drain whose pair the document grants again under the other
// strategy cancels a pending start, the member becoming a handoff, and
// keeps a recorded one: a regrant under another key never moves a cutoff,
// and the new binding's service finishes the handoff, never the member
// leaving, whose jobs queued before its cutoff only the drain runs.
func TestARegrantUnderTheOtherStrategyKeepsARecordedCutoff(t *testing.T) {
	served := fourOwnersServing("github:11", "github:21", "github:31", "github:32", "github:42")
	served["github:41"] = "team-ci"
	st := fresh()
	base := run(t, parse(t, document(served, fourOwnersProfiles), st.Inventory), &st)
	base.Bindings = serving(base.Bindings)
	next := afterSave(st, base, t1)
	next.Routes = map[forge.ID]string{id("github:41"): "team-ci"}
	defaulted := with(served, "github:41", "default")
	drained := run(t, parse(t, document(defaulted, with(fourOwnersProfiles, "team-ci", "")), next.Inventory), &next)
	if b := teamCI(t, drained.Bindings, store.StateDraining); line(b) != "group github:2002 team-ci [github:41 settings t-, github:42 settings t1] draining settings" {
		t.Fatalf("%s, want github:41's start left to the route change and github:42's at t1", line(b))
	}
	again := afterSave(next, drained, t2)
	again.Accounts[teamOrg] = store.StrategyRepository
	regranted := run(t, parse(t, document(defaulted, fourOwnersProfiles), again.Inventory), &again)
	wantLines(t, teamCIRows(regranted.Bindings),
		"group github:2002 team-ci [github:41 handoff, github:42 settings t1] draining realisation",
		"repository github:2002 team-ci [github:41] active",
		"repository github:2002 team-ci [github:42] active",
	)
	regranted.Bindings = serving(regranted.Bindings)
	later := afterPass(again, regranted, t2)
	wantLines(t, teamCIRows(run(t, parse(t, document(defaulted, fourOwnersProfiles), later.Inventory), &later).Bindings),
		"group github:2002 team-ci [github:41 finished, github:42 settings t1] draining realisation",
		"repository github:2002 team-ci [github:41] active",
		"repository github:2002 team-ci [github:42] active",
	)
}

// A plan change while a predecessor's successor is still unproven cuts the
// successor, which never served, and keeps the predecessor's staying member
// a handoff to its new repository binding instead of giving it a settings
// start: the repository stays served, so its jobs keep a serving set
// (§9.5 "Each member's departure", §9.6 "A plan change").
func TestAPlanChangeWithAnUnprovenSuccessor(t *testing.T) {
	st, base := servedBound(t)
	next := afterSave(st, base, t1)
	once := run(t, parse(t, narrowedTeamCI, next.Inventory), &next)
	pass := afterPass(next, once, t2)
	pass.Accounts[teamOrg] = store.StrategyRepository
	wantLines(t, teamCIRows(run(t, parse(t, narrowedTeamCI, pass.Inventory), &pass).Bindings),
		"group github:2002 team-ci [github:41 handoff, github:42 settings t1] draining permission",
		"group github:2002 team-ci [github:41] cut superseded",
		"repository github:2002 team-ci [github:41] active",
	)
}

// A predecessor's staying member is finished once the replacement the
// predecessor names is proven, and stays finished whatever a later derive
// reads, so a plan change never puts it back on the older privilege
// (§9.5 "Each member's departure").
func TestAFinishedHandoffStaysFinished(t *testing.T) {
	st, base := servedBound(t)
	next := afterSave(st, base, t1)
	once := run(t, parse(t, narrowedTeamCI, next.Inventory), &next)
	once.Bindings = serving(once.Bindings)
	pass := afterPass(next, once, t2)
	settled := run(t, parse(t, narrowedTeamCI, pass.Inventory), &pass)
	wantLines(t, teamCIRows(settled.Bindings),
		"group github:2002 team-ci [github:41 finished, github:42 settings t1] draining permission",
		"group github:2002 team-ci [github:41] active",
	)
	t.Run("after a plan change", func(t *testing.T) {
		later := afterPass(pass, settled, t2)
		later.Accounts[teamOrg] = store.StrategyRepository
		wantLines(t, teamCIRows(run(t, parse(t, narrowedTeamCI, later.Inventory), &later).Bindings),
			"group github:2002 team-ci [github:41 finished, github:42 settings t1] draining permission",
			"group github:2002 team-ci [github:41 handoff] draining realisation",
			"repository github:2002 team-ci [github:41] active",
		)
	})
	t.Run("the plan change read in the same derive", func(t *testing.T) {
		same := afterPass(next, once, t2)
		same.Accounts[teamOrg] = store.StrategyRepository
		wantLines(t, teamCIRows(run(t, parse(t, narrowedTeamCI, same.Inventory), &same).Bindings),
			"group github:2002 team-ci [github:41 finished, github:42 settings t1] draining permission",
			"group github:2002 team-ci [github:41 handoff] draining realisation",
			"repository github:2002 team-ci [github:41] active",
		)
	})
}

// A group binding whose session never opened never served, proven or not,
// so the derive that stops desiring it or replaces it cuts it superseded,
// whatever drops it, a plan change or a save, its intents kept on the row
// for the realiser to resolve (§9.5 "Each member's departure").
func TestAGroupThatNeverServedIsCutWhenItIsDropped(t *testing.T) {
	st, base := bound(t)
	t.Run("proven, its session never opened", func(t *testing.T) {
		proof := Result{Routes: base.Routes, Bindings: proven(base.Bindings)}
		for name, doc := range map[string]string{
			"dropped": document(fourOwnersServing("github:11", "github:21", "github:31", "github:32", "github:41", "github:42"),
				with(fourOwnersProfiles, "team-ci", "")),
			"narrowed": narrowedTeamCI,
		} {
			next := afterSave(st, proof, t1)
			got := run(t, parse(t, doc, next.Inventory), &next)
			if b := teamCI(t, got.Bindings, store.StateCut); line(b) != "group github:2002 team-ci [github:41, github:42] cut superseded" {
				t.Errorf("%s: %s, want cut superseded, not drained", name, line(b))
			}
		}
	})
	t.Run("by a plan change", func(t *testing.T) {
		next := afterPass(st, base, t1)
		next.Accounts[teamOrg] = store.StrategyRepository
		got := run(t, parse(t, fourOwners, next.Inventory), &next)
		if b := byKey(t, got.Bindings, teamOrg, "team-ci", ""); line(b) != "group github:2002 team-ci [github:41, github:42] cut superseded" || b.Since != t1 {
			t.Errorf("%s since %v, want cut superseded at t1", line(b), b.Since)
		}
	})
	t.Run("by a save", func(t *testing.T) {
		next := afterSave(st, base, t1)
		got := run(t, parse(t, document(fourOwnersServing("github:11", "github:21", "github:31", "github:32", "github:41", "github:42"),
			with(fourOwnersProfiles, "team-ci", "")), next.Inventory), &next)
		if b := byKey(t, got.Bindings, teamOrg, "team-ci", ""); line(b) != "group github:2002 team-ci [github:41, github:42] cut superseded" {
			t.Errorf("%s, want cut superseded", line(b))
		}
	})
	t.Run("associated, its members read back", func(t *testing.T) {
		associated := Result{Routes: base.Routes, Bindings: slices.Clone(base.Bindings)}
		for i := range associated.Bindings {
			if b := &associated.Bindings[i]; b.Strategy == store.StrategyGroup {
				b.GitHub.Group = &store.RunnerGroup{Name: "manade-" + b.Profile, RESTID: int64(100 + i)}
				b.GitHub.Ownership = store.OwnershipAssociated
				b.Members = slices.Clone(b.Members)
				for j := range b.Members {
					b.Members[j].ReadBackAt, b.Members[j].ReadBackGroup = t0, b.GitHub.Group.RESTID
				}
			}
		}
		next := afterSave(st, associated, t1)
		got := run(t, parse(t, document(fourOwnersServing("github:11", "github:21", "github:31", "github:32", "github:41", "github:42"),
			with(fourOwnersProfiles, "team-ci", "")), next.Inventory), &next)
		was, b := byKey(t, associated.Bindings, teamOrg, "team-ci", ""), byKey(t, got.Bindings, teamOrg, "team-ci", "")
		if line(b) != "group github:2002 team-ci [github:41, github:42] cut superseded" || b.ID != was.ID ||
			!reflect.DeepEqual(b.GitHub, was.GitHub) || !reflect.DeepEqual(b.Members, was.Members) {
			t.Errorf("%s %s %+v, want %s cut superseded with its group and read-backs kept for the realiser", b.ID, line(b), b.Members, was.ID)
		}
	})
}

// committedDoc reads doc as the pass's derive does: the committed document,
// under no rule of a later read.
func committedDoc(t *testing.T, doc string) *config.Config {
	t.Helper()
	cfg, err := config.Committed(configtest.Document(config.FirstStart, []byte(doc)))
	if err != nil {
		t.Fatalf("Committed: %v", err)
	}
	return cfg
}

// A member already waiting on a drain, a handoff or a pending settings
// start, takes what a later read gives its repository: written out of the
// group once public, unreachable or moved to another owner, and kept once
// blocked, its variable then deleted.
func TestAWaitingMemberTakesALaterRead(t *testing.T) {
	reads := map[string]config.RepositoryFacts{
		"public":      {Account: teamOrg, Public: true},
		"unreachable": {Unreachable: true},
		"transferred": {Account: bob},
		"blocked":     {Account: teamOrg, Blocked: true},
	}
	for name, facts := range reads {
		t.Run("a handoff turned "+name, func(t *testing.T) {
			next, overlap := teamToFree(t)
			pass := afterPass(next, overlap, t2)
			pass.Inventory[id("github:42")] = facts
			b := byKey(t, run(t, committedDoc(t, fourOwners), &pass).Bindings, teamOrg, "team-ci", "")
			want := "group github:2002 team-ci [github:41 handoff] draining realisation"
			if name == "blocked" {
				want = "group github:2002 team-ci [github:41 handoff, github:42 handoff] draining realisation"
			}
			if line(b) != want {
				t.Errorf("%s, want %s", line(b), want)
			}
		})
	}
	for name, facts := range reads {
		t.Run("a pending start turned "+name, func(t *testing.T) {
			served := fourOwnersServing("github:11", "github:21", "github:31", "github:32", "github:41")
			served["github:42"] = "team-ci"
			st := fresh()
			base := run(t, parse(t, document(served, fourOwnersProfiles), st.Inventory), &st)
			base.Bindings = serving(base.Bindings)
			next := afterSave(st, base, t1)
			next.Routes = map[forge.ID]string{id("github:42"): "team-ci"}
			doc := document(with(served, "github:42", "default"), with(fourOwnersProfiles, "team-ci", ""))
			drained := run(t, parse(t, doc, next.Inventory), &next)
			pass := afterPass(next, drained, t2)
			pass.Inventory[id("github:42")] = facts
			b := byKey(t, run(t, committedDoc(t, doc), &pass).Bindings, teamOrg, "team-ci", "")
			want := "group github:2002 team-ci [github:41 settings t1] draining settings"
			if name == "blocked" {
				want = "group github:2002 team-ci [github:41 settings t1, github:42 settings t-] draining settings"
			}
			if line(b) != want {
				t.Errorf("%s, want %s", line(b), want)
			}
		})
	}
}

// A member granted again and added in place to a successor that has served
// stays a handoff on the predecessor until the successor serves it: the
// successor's having served finishes only the members it records served on
// its current objects, so no derive between the addition and that service
// takes the member's one serving set away (§9.5 "Each member's departure").
func TestAMemberAddedToAServedSuccessorFinishesOnceItServesIt(t *testing.T) {
	st, base := servedBound(t)
	next := afterSave(st, base, t1)
	once := run(t, parse(t, narrowedTeamCI, next.Inventory), &next)
	once.Bindings = serving(once.Bindings)
	widen := afterSave(next, once, t2)
	widened := run(t, parse(t, fourOwners, widen.Inventory), &widen)
	added := []string{
		"group github:2002 team-ci [github:41 finished, github:42 handoff] draining permission",
		"group github:2002 team-ci [github:41, github:42] active",
	}
	wantLines(t, teamCIRows(widened.Bindings), added...)
	pass := afterPass(widen, widened, t2)
	unread := run(t, parse(t, fourOwners, pass.Inventory), &pass)
	wantLines(t, teamCIRows(unread.Bindings), added...)
	read := afterPass(pass, unread, t2)
	read.Bindings = serving(read.Bindings)
	wantLines(t, teamCIRows(run(t, parse(t, fourOwners, read.Inventory), &read).Bindings),
		"group github:2002 team-ci [github:41 finished, github:42 finished] draining permission",
		"group github:2002 team-ci [github:41, github:42] active",
	)
}

// A handoff finishes only on its replacement's record of serving the member
// on that replacement's current objects: its scale set and, on a group
// binding, its group, proven now. A read-back alone, or service recorded on
// a group or scale set drift repair has created again since, finishes
// nothing until the replacement serves the member on the current ones (§9.5
// "Each member's departure").
func TestAHandoffFinishesOnlyOnItsReplacementsCurrentObjects(t *testing.T) {
	for name, c := range map[string]struct {
		redo     func(*store.Binding)
		finished bool
	}{
		"read back, not yet served":     {redo: func(b *store.Binding) { b.Members[0].ServedOn = nil }},
		"its proof redone":              {redo: func(b *store.Binding) { b.GitHub.Ownership = store.OwnershipProofPending }},
		"its group created again":       {redo: func(b *store.Binding) { b.GitHub.Group = &store.RunnerGroup{Name: b.GitHub.Group.Name, RESTID: 900} }},
		"its scale set created again":   {redo: func(b *store.Binding) { b.GitHub.ScaleSet = &store.ScaleSetRef{Name: b.GitHub.ScaleSet.Name, ID: 900} }},
		"served on its current objects": {redo: func(*store.Binding) {}, finished: true},
		"its group created again and served on it": {redo: func(b *store.Binding) {
			b.GitHub.Group = &store.RunnerGroup{Name: b.GitHub.Group.Name, RESTID: 900}
			b.Members[0].ReadBackGroup, b.Members[0].ServedOn = 900, servedOn(b)
		}, finished: true},
		"its scale set created again and served on it": {redo: func(b *store.Binding) {
			b.GitHub.ScaleSet = &store.ScaleSetRef{Name: b.GitHub.ScaleSet.Name, ID: 900}
			b.Members[0].ServedOn = servedOn(b)
		}, finished: true},
	} {
		t.Run(name, func(t *testing.T) {
			st, base := servedBound(t)
			next := afterSave(st, base, t1)
			once := run(t, parse(t, narrowedTeamCI, next.Inventory), &next)
			once.Bindings = serving(once.Bindings)
			for i := range once.Bindings {
				if b := &once.Bindings[i]; b.Profile == "team-ci" && b.State == store.StateActive {
					c.redo(b)
				}
			}
			pass := afterPass(next, once, t2)
			staying := "github:41 handoff"
			if c.finished {
				staying = "github:41 finished"
			}
			wantLines(t, teamCIRows(run(t, parse(t, narrowedTeamCI, pass.Inventory), &pass).Bindings),
				"group github:2002 team-ci ["+staying+", github:42 settings t1] draining permission",
				"group github:2002 team-ci [github:41] active",
			)
		})
	}
}

// finished is terminal: a loss of the replacement after the derive recorded
// finished, its scale set or group created again or its proof redone,
// leaves the member finished, while the same loss before the
// replacement served it leaves it a handoff, for a group successor and for
// the repository binding a plan change from Team to Free binds (§9.5 "Each
// member's departure").
func TestAFinishedHandoffOutlivesItsReplacementsLosses(t *testing.T) {
	type replaced struct {
		doc       string
		next      State
		once      Result
		pred, rep func([]store.Binding) *store.Binding
	}
	teamCIIn := func(state store.BindingState, strategy store.Strategy, repo string) func([]store.Binding) *store.Binding {
		return func(rows []store.Binding) *store.Binding {
			for i := range rows {
				b := &rows[i]
				if b.Profile == "team-ci" && b.State == state && b.Strategy == strategy && (repo == "" || b.Members[0].Repository == id(repo)) {
					return b
				}
			}
			return nil
		}
	}
	kinds := map[string]func(*testing.T) replaced{
		"a group successor": func(t *testing.T) replaced {
			st, base := servedBound(t)
			next := afterSave(st, base, t1)
			once := run(t, parse(t, narrowedTeamCI, next.Inventory), &next)
			once.Bindings = serving(once.Bindings)
			return replaced{
				doc: narrowedTeamCI, next: next, once: once,
				pred: teamCIIn(store.StateDraining, store.StrategyGroup, ""), rep: teamCIIn(store.StateActive, store.StrategyGroup, ""),
			}
		},
		"a repository binding from Team to Free": func(t *testing.T) replaced {
			st, base := servedBound(t)
			next := afterPass(st, base, t1)
			next.Accounts[teamOrg] = store.StrategyRepository
			once := run(t, parse(t, fourOwners, next.Inventory), &next)
			once.Bindings = serving(once.Bindings)
			return replaced{
				doc: fourOwners, next: next, once: once,
				pred: teamCIIn(store.StateDraining, store.StrategyGroup, ""), rep: teamCIIn(store.StateActive, store.StrategyRepository, "github:41"),
			}
		},
	}
	losses := map[string]func(*store.Binding){
		"its scale set created again": func(b *store.Binding) { b.GitHub.ScaleSet = &store.ScaleSetRef{Name: b.GitHub.ScaleSet.Name, ID: 900} },
		"its group created again": func(b *store.Binding) {
			if b.GitHub.Group != nil {
				b.GitHub.Group = &store.RunnerGroup{Name: b.GitHub.Group.Name, RESTID: 901}
				b.GitHub.Ownership = store.OwnershipProofPending
			}
		},
		"its proof redone": func(b *store.Binding) {
			if b.GitHub.Group != nil {
				b.GitHub.Ownership = store.OwnershipProofPending
			}
		},
	}
	departure := func(t *testing.T, b *store.Binding) store.Departure {
		t.Helper()
		if b == nil {
			t.Fatal("no predecessor")
		}
		return member(t, b, "github:41").Departure
	}
	for kind, setup := range kinds {
		for loss, apply := range losses {
			if kind != "a group successor" && loss != "its scale set created again" {
				continue
			}
			t.Run(kind+" "+loss+" after finished", func(t *testing.T) {
				c := setup(t)
				doc := parse(t, c.doc, c.next.Inventory)
				pass := afterPass(c.next, c.once, t2)
				settled := run(t, doc, &pass)
				if got := departure(t, c.pred(settled.Bindings)); got != store.DepartureFinished {
					t.Fatalf("github:41 %s before the loss, want finished", got)
				}
				later := afterPass(pass, settled, t2)
				apply(c.rep(later.Bindings))
				if got := departure(t, c.pred(run(t, doc, &later).Bindings)); got != store.DepartureFinished {
					t.Errorf("github:41 %s after the loss, want finished kept", got)
				}
			})
			t.Run(kind+" "+loss+" before it served", func(t *testing.T) {
				c := setup(t)
				apply(c.rep(c.once.Bindings))
				pass := afterPass(c.next, c.once, t2)
				if got := departure(t, c.pred(run(t, parse(t, c.doc, pass.Inventory), &pass).Bindings)); got != store.DepartureHandoff {
					t.Errorf("github:41 %s, want a handoff its stale evidence does not finish", got)
				}
			})
		}
	}
}

// A row holding a finished member is never restored: finished is terminal,
// so a key desired again binds anew under a new ID behind that drain, its
// name holder, and the drain goes on by its row (§9.5 "Why the rows
// differ"), whichever strategy the key is bound under.
func TestADrainHoldingAFinishedMemberIsNeverRestored(t *testing.T) {
	st, base := servedBound(t)
	doc := parse(t, fourOwners, st.Inventory)
	free := afterPass(st, base, t1)
	free.Accounts[teamOrg] = store.StrategyRepository
	moved := run(t, doc, &free)
	moved.Bindings = serving(moved.Bindings)
	pass := afterPass(free, moved, t2)
	settled := run(t, doc, &pass)
	wantLines(t, teamCIRows(settled.Bindings),
		"group github:2002 team-ci [github:41 finished, github:42 finished] draining realisation",
		"repository github:2002 team-ci [github:41] active",
		"repository github:2002 team-ci [github:42] active",
	)
	team := afterPass(pass, settled, t2)
	team.Accounts[teamOrg] = store.StrategyGroup
	back := run(t, doc, &team)
	wantLines(t, teamCIRows(back.Bindings),
		"group github:2002 team-ci [github:41 finished, github:42 finished] draining realisation",
		"group github:2002 team-ci [github:41, github:42] active",
		"repository github:2002 team-ci [github:41 handoff] draining realisation",
		"repository github:2002 team-ci [github:42 handoff] draining realisation",
	)
	var old, fresh store.Binding
	for _, b := range teamCIRows(back.Bindings) {
		if b.Strategy == store.StrategyGroup && b.State == store.StateDraining {
			old = b
		} else if b.Strategy == store.StrategyGroup {
			fresh = b
		}
	}
	if fresh.ID == old.ID || fresh.NameHolder != old.ID {
		t.Errorf("bound anew as %s with name holder %q, want a new ID behind %s", fresh.ID, fresh.NameHolder, old.ID)
	}
	t.Run("and back to Free", func(t *testing.T) {
		back.Bindings = serving(back.Bindings)
		pass := afterPass(team, back, t2)
		served := run(t, doc, &pass)
		freeAgain := afterPass(pass, served, t2)
		freeAgain.Accounts[teamOrg] = store.StrategyRepository
		got := run(t, doc, &freeAgain)
		wantLines(t, teamCIRows(got.Bindings),
			"group github:2002 team-ci [github:41 finished, github:42 finished] draining realisation",
			"group github:2002 team-ci [github:41 handoff, github:42 handoff] draining realisation",
			"repository github:2002 team-ci [github:41 finished] draining realisation",
			"repository github:2002 team-ci [github:42 finished] draining realisation",
			"repository github:2002 team-ci [github:41] active",
			"repository github:2002 team-ci [github:42] active",
		)
		was := byKey(t, served.Bindings, teamOrg, "team-ci", "github:41")
		for _, b := range got.Bindings {
			if b.Strategy == store.StrategyRepository && b.State == store.StateActive && b.Profile == "team-ci" && b.Members[0].Repository == id("github:41") &&
				(b.ID == was.ID || b.NameHolder != was.ID) {
				t.Errorf("github:41 bound anew as %s with name holder %q, want a new ID behind %s", b.ID, b.NameHolder, was.ID)
			}
		}
	})
}

// A finished member stays on its row whatever a later derive reads, its
// repository's reach lost included: it is on no GitHub list and takes no job,
// and the row it marks handed over is never restored. A key desired again
// after the loss binds anew behind that row, its name holder, whether the
// loss and the return come in two derives or in one (§9.5 "Each member's
// departure", "Why the rows differ").
func TestAFinishedMemberOutlivesItsRepositorysReach(t *testing.T) {
	st, base := servedBound(t)
	doc := parse(t, fourOwners, st.Inventory)
	free := afterPass(st, base, t1)
	free.Accounts[teamOrg] = store.StrategyRepository
	moved := run(t, doc, &free)
	moved.Bindings = serving(moved.Bindings)
	for i := range moved.Bindings {
		if b := &moved.Bindings[i]; b.Strategy == store.StrategyRepository && b.Members[0].Repository == id("github:42") {
			b.GitHub.Served, b.Members[0].ServedOn = false, nil
		}
	}
	pass := afterPass(free, moved, t2)
	settled := run(t, doc, &pass)
	handedOver := "group github:2002 team-ci [github:41 finished, github:42 handoff] draining realisation"
	if b := byKey(t, settled.Bindings, teamOrg, "team-ci", ""); line(b) != handedOver {
		t.Fatalf("%s, want github:41 finished and github:42 still a handoff", line(b))
	}
	was := byKey(t, settled.Bindings, teamOrg, "team-ci", "")
	unreachable := config.RepositoryFacts{Unreachable: true}
	boundAnew := func(t *testing.T, rows []store.Binding) {
		t.Helper()
		i := slices.IndexFunc(rows, func(b store.Binding) bool {
			return b.Profile == "team-ci" && b.Strategy == store.StrategyGroup && b.State == store.StateActive
		})
		if i < 0 {
			t.Fatal("team-ci not bound anew")
		}
		if b := rows[i]; line(b) != "group github:2002 team-ci [github:42] active" || b.ID == was.ID || b.NameHolder != was.ID {
			t.Errorf("%s %s with name holder %q, want a new binding of github:42 behind %s", b.ID, line(b), b.NameHolder, was.ID)
		}
	}
	t.Run("lost, then desired again", func(t *testing.T) {
		lost := afterPass(pass, settled, t2)
		lost.Inventory[id("github:41")] = unreachable
		gone := run(t, doc, &lost)
		wantLines(t, teamCIRows(gone.Bindings), handedOver,
			"repository github:2002 team-ci [github:41] active",
			"repository github:2002 team-ci [github:42] active",
		)
		team := afterPass(lost, gone, t2)
		team.Accounts[teamOrg] = store.StrategyGroup
		back := run(t, doc, &team)
		wantLines(t, teamCIRows(back.Bindings), handedOver,
			"group github:2002 team-ci [github:42] active",
			"repository github:2002 team-ci [github:41] active",
			"repository github:2002 team-ci [github:42 handoff] draining realisation",
		)
		boundAnew(t, back.Bindings)
	})
	t.Run("lost and desired again in one derive", func(t *testing.T) {
		both := afterPass(pass, settled, t2)
		both.Inventory[id("github:41")] = unreachable
		both.Accounts[teamOrg] = store.StrategyGroup
		got := run(t, doc, &both)
		if i := slices.IndexFunc(got.Bindings, func(b store.Binding) bool { return b.ID == was.ID }); i < 0 || line(got.Bindings[i]) != handedOver {
			t.Errorf("%s gone or changed, want %s", was.ID, handedOver)
		}
		boundAnew(t, got.Bindings)
	})
}

// A row whose members have all finished stays on its row, draining, once
// every one of their repositories is lost: the write-out keeps a finished
// member, so the unreachable cut never takes the row, whether it drains by
// realisation or as a permission predecessor (§9.5 "Each member's
// departure", §9.6).
func TestARowOfFinishedMembersOutlivesEveryReach(t *testing.T) {
	lose := func(t *testing.T, doc *config.Config, prev State, res Result, want string) {
		t.Helper()
		row := teamCI(t, res.Bindings, store.StateDraining)
		if line(row) != want {
			t.Fatalf("%s, want %s", line(row), want)
		}
		lost := afterPass(prev, res, t2)
		for _, r := range []string{"github:41", "github:42"} {
			lost.Inventory[id(r)] = config.RepositoryFacts{Unreachable: true}
		}
		got := run(t, doc, &lost)
		i := slices.IndexFunc(got.Bindings, func(b store.Binding) bool { return b.ID == row.ID })
		if i < 0 || line(got.Bindings[i]) != want {
			t.Errorf("%s gone or changed in %v, want %s", row.ID, lines(got.Bindings), want)
		}
	}
	t.Run("a realisation drain", func(t *testing.T) {
		st, base := servedBound(t)
		doc := parse(t, fourOwners, st.Inventory)
		free := afterPass(st, base, t1)
		free.Accounts[teamOrg] = store.StrategyRepository
		moved := run(t, doc, &free)
		moved.Bindings = serving(moved.Bindings)
		pass := afterPass(free, moved, t2)
		lose(t, doc, pass, run(t, doc, &pass), "group github:2002 team-ci [github:41 finished, github:42 finished] draining realisation")
	})
	t.Run("a permission predecessor", func(t *testing.T) {
		served := fourOwnersServing("github:11", "github:21", "github:31", "github:32", "github:41", "github:42")
		st := fresh()
		first := run(t, parse(t, documentOn(postureHosts, served, onHosts(fourOwnersProfiles, `"hosts": ["default", "edge"]`)), st.Inventory), &st)
		first.Bindings = serving(first.Bindings)
		next := afterSave(st, first, t1)
		doc := parse(t, documentOn(postureHosts, served, onHosts(fourOwnersProfiles, `"hosts": ["default", "edge"], "allow_root": true`)), next.Inventory)
		frozen := run(t, doc, &next)
		frozen.Bindings = serving(frozen.Bindings)
		pass := afterPass(next, frozen, t2)
		lose(t, doc, pass, run(t, doc, &pass), "group github:2002 team-ci [github:41 finished, github:42 finished] draining permission")
	})
}

// A finished handoff takes no departure sequence, so a pending settings
// member that the finished predicate finishes on a row the derive cuts or
// leaves to its cut holds none, and a row left draining takes the class its
// members give (§9.5 "A departure's sequence"). The replacement is injected
// as stored state beside the pending row, not reached through a plan change.
func TestAFinishedMemberHoldsNoLeavingSequence(t *testing.T) {
	st, base := servedBound(t)
	next := afterSave(st, base, t1)
	next.Routes = map[forge.ID]string{id("github:21"): "default"}
	unserved := document(fourOwnersServing("github:11", "github:31", "github:32", "github:41", "github:42"), fourOwnersProfiles)
	got := run(t, parse(t, unserved, next.Inventory), &next)
	pending := byKey(t, got.Bindings, bob, "default", "github:21")
	if line(pending) != "repository github:1002 default [github:21 settings t-] draining settings" {
		t.Fatalf("%s, want github:21 leaving with its start pending", line(pending))
	}
	replacement := pending
	replacement.ID, replacement.State, replacement.DrainClass = "replacement", store.StateActive, ""
	replacement.GitHub.ScaleSet = &store.ScaleSetRef{Name: "default", ID: 900}
	replacement.Members = []store.Member{{Repository: id("github:21"), ServedOn: &store.ServedOn{ScaleSet: 900}}}
	for name, c := range map[string]struct {
		facts config.RepositoryFacts
		want  string
	}{
		"left to its cut": {config.RepositoryFacts{Unreachable: true}, "repository github:1002 default [github:21 finished] draining realisation"},
		"cut public":      {config.RepositoryFacts{Account: bob, Public: true}, "repository github:1002 default [github:21 finished] cut repository_public"},
	} {
		t.Run(name, func(t *testing.T) {
			pass := afterPass(next, got, t2)
			pass.Bindings = append(pass.Bindings, replacement)
			pass.Inventory[id("github:21")] = c.facts
			rows := run(t, parse(t, unserved, st.Inventory), &pass).Bindings
			i := slices.IndexFunc(rows, func(b store.Binding) bool { return b.ID == pending.ID })
			if i < 0 {
				t.Fatal("the pending row is gone")
			}
			if b := rows[i]; line(b) != c.want || b.Members[0].LeavingSeq != 0 {
				t.Errorf("%s with sequence %d, want %s with none", line(b), b.Members[0].LeavingSeq, c.want)
			}
		})
	}
}

// A permission predecessor keeps each member's departure sequence: a member
// that left at the narrowing save keeps that save's, while a staying member
// that a later save withdraws, leaving the key no active binding, begins its
// own departure at that save (§9.5 "A departure's sequence").
func TestAPredecessorKeepsEachMembersSequence(t *testing.T) {
	st, base := servedBound(t)
	next := afterSave(st, base, t1)
	narrowed := run(t, parse(t, narrowedTeamCI, next.Inventory), &next)
	again := afterSave(next, narrowed, t2)
	deleted := document(fourOwnersServing("github:11", "github:21", "github:31", "github:32", "github:41", "github:42"),
		with(fourOwnersProfiles, "team-ci", ""))
	pred := teamCI(t, run(t, parse(t, deleted, again.Inventory), &again).Bindings, store.StateDraining)
	if m := member(t, &pred, "github:42"); m.Departure != store.DepartureSettings || m.LeavingSeq != next.Derived.Sequence {
		t.Errorf("%+v, want github:42 still leaving with the narrowing's sequence %d", m, next.Derived.Sequence)
	}
	if m := member(t, &pred, "github:41"); m.Departure != store.DepartureSettings || m.LeavingSeq != again.Derived.Sequence {
		t.Errorf("%+v, want github:41 leaving with the withdrawal's sequence %d", m, again.Derived.Sequence)
	}
}

// A superseded group stays cut: a later save that calls for its key again
// binds it anew under another ID, and the cut row is left as it was, never
// among the derive's rows again.
func TestASupersededGroupStaysCut(t *testing.T) {
	st, base := bound(t)
	next := afterSave(st, base, t1)
	narrowed := run(t, parse(t, narrowedTeamCI, next.Inventory), &next)
	cut := teamCI(t, narrowed.Bindings, store.StateCut)
	again := afterSave(next, narrowed, t2)
	widened := run(t, parse(t, fourOwners, again.Inventory), &again)
	for _, b := range widened.Bindings {
		if b.ID == cut.ID {
			t.Errorf("the superseded row %s is among the derive's rows again: %s", cut.ID, line(b))
		}
	}
	if b := teamCI(t, widened.Bindings, store.StateActive); b.ID == cut.ID || line(b) != "group github:2002 team-ci [github:41, github:42] active" {
		t.Errorf("%s %s, want the key bound anew under another ID than %s", b.ID, line(b), cut.ID)
	}
}

// member answers b's member of repo.
func member(t *testing.T, b *store.Binding, repo string) store.Member {
	t.Helper()
	for _, m := range b.Members {
		if m.Repository.String() == repo {
			return m
		}
	}
	t.Fatalf("%s holds no %s", line(*b), repo)
	return store.Member{}
}

// A settings departure cancelled by a grant and withdrawn once more is a new
// departure: it takes the sequence of the derive it began at, never the
// first one's, so a late result of the first departure's route change
// cannot stamp it (§9.5 "A departure's sequence").
func TestAWithdrawalAgainIsANewDeparture(t *testing.T) {
	served := fourOwnersServing("github:11", "github:21", "github:31", "github:32", "github:42")
	served["github:41"] = "team-ci"
	st := fresh()
	base := run(t, parse(t, document(served, fourOwnersProfiles), st.Inventory), &st)
	base.Bindings = serving(base.Bindings)
	next := afterSave(st, base, t1)
	next.Routes = map[forge.ID]string{id("github:41"): "team-ci"}
	defaulted := with(served, "github:41", "default")
	withdrawn := document(defaulted, with(fourOwnersProfiles, "team-ci", ""))
	first := run(t, parse(t, withdrawn, next.Inventory), &next)
	group := byKey(t, first.Bindings, teamOrg, "team-ci", "")
	if m := member(t, &group, "github:41"); m.Departure != store.DepartureSettings || !m.LeavingSince.IsZero() || m.LeavingSeq != next.Derived.Sequence {
		t.Fatalf("%+v, want a pending settings departure of sequence %d", m, next.Derived.Sequence)
	}
	if m := member(t, &group, "github:42"); m.LeavingSeq != next.Derived.Sequence {
		t.Fatalf("%+v, want github:42's departure of sequence %d", m, next.Derived.Sequence)
	}
	again := afterSave(next, first, t2)
	again.Accounts[teamOrg] = store.StrategyRepository
	regranted := run(t, parse(t, document(defaulted, fourOwnersProfiles), again.Inventory), &again)
	group = byKey(t, regranted.Bindings, teamOrg, "team-ci", "")
	if m := member(t, &group, "github:41"); m.Departure != store.DepartureHandoff || m.LeavingSeq != 0 {
		t.Fatalf("%+v, want the pending departure cancelled", m)
	}
	if m := member(t, &group, "github:42"); m.LeavingSeq != next.Derived.Sequence {
		t.Errorf("%+v, want github:42's recorded departure kept with its sequence %d", m, next.Derived.Sequence)
	}
	third := afterSave(again, regranted, t2)
	gone := run(t, parse(t, withdrawn, third.Inventory), &third)
	group = byKey(t, gone.Bindings, teamOrg, "team-ci", "")
	if m := member(t, &group, "github:41"); m.Departure != store.DepartureSettings || m.LeavingSeq != third.Derived.Sequence {
		t.Errorf("%+v, want a new departure of sequence %d, not the first one's %d", m, third.Derived.Sequence, next.Derived.Sequence)
	}
	later := afterPass(third, gone, t2)
	group = byKey(t, run(t, parse(t, withdrawn, later.Inventory), &later).Bindings, teamOrg, "team-ci", "")
	if m := member(t, &group, "github:41"); m.LeavingSeq != third.Derived.Sequence {
		t.Errorf("%+v, want the departure's sequence %d kept by a later derive", m, third.Derived.Sequence)
	}
}

// A draining repository binding whose repository its account no longer
// reaches is left as it is for its cut (§9.6): its member keeps its
// departure and the binding its class, never a settings start.
func TestADrainingRepositoryBindingIsLeftToItsCut(t *testing.T) {
	for name, facts := range map[string]config.RepositoryFacts{
		"unreachable": {Unreachable: true},
		"transferred": {Account: bob},
	} {
		t.Run(name, func(t *testing.T) {
			st, base := bound(t)
			next := afterPass(st, base, t1)
			next.Accounts[freeOrg] = store.StrategyGroup
			moved := run(t, parse(t, fourOwners, next.Inventory), &next)
			pass := afterPass(next, moved, t2)
			pass.Inventory[id("github:31")] = facts
			b := byKey(t, run(t, committedDoc(t, fourOwners), &pass).Bindings, freeOrg, "default", "github:31")
			if line(b) != "repository github:2001 default [github:31 handoff] draining realisation" {
				t.Errorf("%s, want it left draining by realisation for its cut", line(b))
			}
		})
	}
}

// A group that has served stays served when drift repair takes its proof
// back to pending: a save that narrows it freezes it as a predecessor and a
// save that drops it drains it, since GitHub may hold its jobs, never a cut
// with no drain (§9.5 "Each member's departure", served).
func TestAServedGroupStaysServedWhenItsProofIsRedone(t *testing.T) {
	redone := func(t *testing.T) (State, Result) {
		t.Helper()
		st, base := servedBound(t)
		for i := range base.Bindings {
			if base.Bindings[i].Strategy == store.StrategyGroup {
				base.Bindings[i].GitHub.Ownership = store.OwnershipProofPending
			}
		}
		return st, base
	}
	t.Run("narrowed", func(t *testing.T) {
		st, base := redone(t)
		next := afterSave(st, base, t1)
		wantLines(t, teamCIRows(run(t, parse(t, narrowedTeamCI, next.Inventory), &next).Bindings),
			"group github:2002 team-ci [github:41 handoff, github:42 settings t1] draining permission",
			"group github:2002 team-ci [github:41] active",
		)
	})
	t.Run("dropped", func(t *testing.T) {
		st, base := redone(t)
		next := afterSave(st, base, t1)
		deleted := document(fourOwnersServing("github:11", "github:21", "github:31", "github:32", "github:41", "github:42"),
			with(fourOwnersProfiles, "team-ci", ""))
		wantLines(t, teamCIRows(run(t, parse(t, deleted, next.Inventory), &next).Bindings),
			"group github:2002 team-ci [github:41 settings t1, github:42 settings t1] draining settings",
		)
	})
}

// A repository binding that drains takes the class its member's departure
// gives at each derive, and the store takes the switch: handed to a group
// and then withdrawn from it, its member leaves by settings; granted again,
// its recorded start keeps it leaving (§9.5 "Each member's departure").
func TestARepositoryDrainTakesItsMembersClass(t *testing.T) {
	st := fresh()
	st.Accounts[teamOrg] = store.StrategyRepository
	first := run(t, parse(t, fourOwners, st.Inventory), &st)
	first.Bindings = serving(first.Bindings)
	grouped := afterPass(st, first, t1)
	grouped.Accounts[teamOrg] = store.StrategyGroup
	handed := run(t, parse(t, fourOwners, grouped.Inventory), &grouped)
	r := byKey(t, handed.Bindings, teamOrg, "team-ci", "github:42")
	if want := "repository github:2002 team-ci [github:42 handoff] draining realisation"; line(r) != want {
		t.Fatalf("%s, want %s", line(r), want)
	}
	of := func(rows []store.Binding) string {
		i := slices.IndexFunc(rows, func(b store.Binding) bool { return b.ID == r.ID })
		if i < 0 {
			t.Fatalf("%s is gone from %v", r.ID, lines(rows))
		}
		return line(rows[i])
	}
	withdrawn := afterSave(grouped, handed, t2)
	narrowed := run(t, parse(t, narrowedTeamCI, withdrawn.Inventory), &withdrawn)
	if got, want := of(narrowed.Bindings), "repository github:2002 team-ci [github:42 settings t2] draining settings"; got != want {
		t.Fatalf("withdrawn: %s, want %s", got, want)
	}
	again := afterSave(withdrawn, narrowed, t2)
	if got, want := of(run(t, parse(t, fourOwners, again.Inventory), &again).Bindings), "repository github:2002 team-ci [github:42 settings t2] draining settings"; got != want {
		t.Errorf("granted again: %s, want %s", got, want)
	}
}
