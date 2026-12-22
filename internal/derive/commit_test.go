package derive

import (
	"errors"
	"path/filepath"
	"reflect"
	"slices"
	"testing"
	"time"

	"github.com/cplieger/bolttable/v2"
	"github.com/cplieger/manade/internal/config"
	"github.com/cplieger/manade/internal/config/configtest"
	"github.com/cplieger/manade/internal/store"
)

func openStore(t *testing.T) *store.Store {
	t.Helper()
	s, err := store.New(filepath.Join(t.TempDir(), store.File), store.Options{Build: "v1.0.0-test"})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := s.Close(); err != nil {
			t.Error(err)
		}
	})
	if err := s.Open(); err != nil {
		t.Fatal(err)
	}
	return s
}

func committed(t *testing.T, s *store.Store) (store.Derived, []store.Binding) {
	t.Helper()
	d, rows, err := s.Bindings(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	return d, rows
}

// The rows a derive computes, and meta.derived, commit in the transaction that
// changed its input, and answer what Run answers over the stored state.
func TestADeriveCommitsInItsCallersTransaction(t *testing.T) {
	s := openStore(t)
	in := fresh().Input
	doc := parse(t, fourOwners, in.Inventory)

	var first Result
	if err := s.Update(t.Context(), func(tx *bolttable.Tx) error {
		var err error
		first, err = commitAt(tx, doc, 3, &in)
		return err
	}); err != nil {
		t.Fatalf("a save's derive: %v", err)
	}
	want := run(t, doc, &State{Input: in, Derived: store.Derived{Revision: 3, Sequence: 1}})
	if !reflect.DeepEqual(first, want) {
		t.Fatalf("Commit answered\n%v\nwant Run's\n%v", lines(first.Bindings), lines(want.Bindings))
	}
	d, rows := committed(t, s)
	if d != (store.Derived{Revision: 3, Sequence: 1}) || !reflect.DeepEqual(rows, first.Bindings) {
		t.Fatalf("committed %+v\n%v\nwant revision 3 sequence 1 and\n%v", d, lines(rows), lines(first.Bindings))
	}

	// An account pass at the same revision reads the stored rows and takes
	// the next sequence.
	next := in
	next.At = t1
	next.Accounts = strategies()
	next.Accounts[teamOrg] = ""
	var second Result
	if err := s.Update(t.Context(), func(tx *bolttable.Tx) error {
		var err error
		second, err = commitAt(tx, doc, 3, &next)
		return err
	}); err != nil {
		t.Fatalf("an account pass's derive: %v", err)
	}
	want = run(t, doc, &State{Input: next, Derived: store.Derived{Revision: 3, Sequence: 2}, Bindings: first.Bindings})
	if !reflect.DeepEqual(second, want) {
		t.Fatalf("Commit answered\n%v\nwant Run's over the stored rows\n%v", lines(second.Bindings), lines(want.Bindings))
	}
	if d, rows := committed(t, s); d != (store.Derived{Revision: 3, Sequence: 2}) || !reflect.DeepEqual(rows, second.Bindings) {
		t.Fatalf("committed %+v\n%v\nwant revision 3 sequence 2 and\n%v", d, lines(rows), lines(second.Bindings))
	}
}

// A derive that fails fails its transaction, and a transaction that fails after
// its derive commits none of that derive.
func TestAFailingTransactionCommitsNoneOfItsDerive(t *testing.T) {
	s := openStore(t)
	in := fresh().Input
	doc := parse(t, fourOwners, in.Inventory)
	if err := s.Update(t.Context(), func(tx *bolttable.Tx) error {
		_, err := commitAt(tx, doc, 4, &in)
		return err
	}); err != nil {
		t.Fatal(err)
	}
	beforeD, before := committed(t, s)

	narrowed := parse(t, document(fourOwnersServing("github:11"), fourOwnersProfiles), in.Inventory)
	later := in
	later.At = t1

	t.Run("a derive out of turn", func(t *testing.T) {
		err := s.Update(t.Context(), func(tx *bolttable.Tx) error {
			if _, err := commitAt(tx, narrowed, 5, &later); err != nil {
				return err
			}
			_, err := commitAt(tx, doc, 4, &later)
			return err
		})
		if !errors.Is(err, store.ErrDeriveOutOfTurn) {
			t.Fatalf("an older revision's derive after a newer one = %v, want ErrDeriveOutOfTurn", err)
		}
	})
	t.Run("the caller failing after its derive", func(t *testing.T) {
		refused := errors.New("the save's tag is stale")
		err := s.Update(t.Context(), func(tx *bolttable.Tx) error {
			if _, err := commitAt(tx, narrowed, 5, &later); err != nil {
				return err
			}
			return refused
		})
		if !errors.Is(err, refused) {
			t.Fatalf("Update = %v, want the caller's refusal", err)
		}
	})
	if d, rows := committed(t, s); d != beforeD || !reflect.DeepEqual(rows, before) {
		t.Fatalf("after the failed transactions: %+v\n%v\nwant them as before: %+v\n%v", d, lines(rows), beforeD, lines(before))
	}
}

// A save that narrows a group binding commits its frozen predecessor and its
// successor whichever of the two sorts first: here the stored binding's ID
// sorts after every ID a derive mints.
func TestANarrowingCommitsWhicheverRowSortsFirst(t *testing.T) {
	s := openStore(t)
	st, base := servedBound(t)
	rows := slices.Clone(base.Bindings)
	for i := range rows {
		if rows[i].Account == teamOrg && rows[i].Profile == "team-ci" {
			rows[i].ID = "zzzzzzzzzzzzzzzz"
		}
	}
	if err := s.Update(t.Context(), func(tx *bolttable.Tx) error {
		return firstDerive(tx, st.Derived, rows)
	}); err != nil {
		t.Fatalf("the first derive: %v", err)
	}
	next := afterSave(st, Result{Bindings: rows}, t1)
	doc := parse(t, narrowedTeamCI, next.Inventory)
	var got Result
	if err := s.Update(t.Context(), func(tx *bolttable.Tx) error {
		var err error
		got, err = commitAt(tx, doc, next.Derived.Revision, &next.Input)
		return err
	}); err != nil {
		t.Fatalf("the narrowing save's derive: %v", err)
	}
	pred, succ := teamCI(t, got.Bindings, store.StateDraining), teamCI(t, got.Bindings, store.StateActive)
	if pred.ID != "zzzzzzzzzzzzzzzz" || succ.ID >= pred.ID {
		t.Fatalf("predecessor %s, successor %s; want the successor to sort first", pred.ID, succ.ID)
	}
	if _, stored := committed(t, s); !reflect.DeepEqual(stored, got.Bindings) {
		t.Errorf("committed\n%v\nwant\n%v", lines(stored), lines(got.Bindings))
	}
}

// A pass that reads a repository public commits its bindings cut, and the pass
// that reads it private again commits a new binding beside the cut one, which
// reads back cut under its own ID.
func TestAPublicCutCommitsAndAPrivatePassBindsAnew(t *testing.T) {
	s := openStore(t)
	st, base := bound(t)
	if err := s.Update(t.Context(), func(tx *bolttable.Tx) error {
		return firstDerive(tx, st.Derived, base.Bindings)
	}); err != nil {
		t.Fatalf("the first derive: %v", err)
	}
	doc, err := config.Committed(configtest.Document(config.FirstStart, []byte(fourOwners)))
	if err != nil {
		t.Fatalf("Committed: %v", err)
	}
	pass := func(t *testing.T, in *State) (Result, []store.Binding) {
		t.Helper()
		var res Result
		if err := s.Update(t.Context(), func(tx *bolttable.Tx) error {
			var err error
			res, err = commitAt(tx, doc, in.Derived.Revision, &in.Input)
			return err
		}); err != nil {
			t.Fatalf("the pass's derive: %v", err)
		}
		_, rows := committed(t, s)
		for _, b := range res.Bindings {
			if i := slices.IndexFunc(rows, func(r store.Binding) bool { return r.ID == b.ID }); i < 0 || !reflect.DeepEqual(rows[i], b) {
				t.Fatalf("committed\n%v\nwant every row of\n%v", lines(rows), lines(res.Bindings))
			}
		}
		return res, rows
	}
	public := afterPass(st, base, t1)
	public.Inventory[id("github:31")] = config.RepositoryFacts{Account: freeOrg, Public: true}
	res, rows := pass(t, &public)
	var cut []store.Binding
	for _, p := range []string{"default", "free-ci"} {
		c := byKey(t, rows, freeOrg, p, "github:31")
		if c.State != store.StateCut || c.Cause != "repository_public" || !c.Since.Equal(t1) {
			t.Fatalf("stored %s since %v, want cut repository_public since t1", line(c), c.Since)
		}
		cut = append(cut, c)
	}

	private := afterPass(public, res, t2)
	private.Inventory[id("github:31")] = config.RepositoryFacts{Account: freeOrg}
	_, rows = pass(t, &private)
	for _, c := range cut {
		var old, bound []store.Binding
		for _, b := range rows {
			switch {
			case b.ID == c.ID:
				old = append(old, b)
			case b.Strategy == c.Strategy && b.Account == c.Account && b.Profile == c.Profile &&
				b.Members[0].Repository == c.Members[0].Repository && b.State == store.StateActive:
				bound = append(bound, b)
			}
		}
		if len(old) != 1 || old[0].State != store.StateCut || old[0].Cause != "repository_public" || !old[0].Since.Equal(t1) {
			t.Errorf("%s: stored %v under the cut ID, want it read back cut repository_public since t1", c.Profile, lines(old))
		}
		if len(bound) != 1 {
			t.Errorf("%s: stored active %v beside the cut %s, want one new binding", c.Profile, lines(bound), c.ID)
		}
	}
}

// A permission predecessor whose every member a pass reads unreachable commits
// cut, with no class and no replacement named, so the pass is not refused.
func TestAPredecessorLeftWithNoMemberCommitsCut(t *testing.T) {
	s := openStore(t)
	st, base := servedBound(t)
	if err := s.Update(t.Context(), func(tx *bolttable.Tx) error {
		return firstDerive(tx, st.Derived, base.Bindings)
	}); err != nil {
		t.Fatalf("the first derive: %v", err)
	}
	commit := func(t *testing.T, doc *config.Config, in *State) Result {
		t.Helper()
		var res Result
		if err := s.Update(t.Context(), func(tx *bolttable.Tx) error {
			var err error
			res, err = commitAt(tx, doc, in.Derived.Revision, &in.Input)
			return err
		}); err != nil {
			t.Fatalf("the derive: %v", err)
		}
		return res
	}
	next := afterSave(st, base, t1)
	narrowed := commit(t, parse(t, narrowedTeamCI, next.Inventory), &next)
	if p := teamCI(t, narrowed.Bindings, store.StateDraining); p.ReplacedBy == "" {
		t.Fatalf("%s names no replacement, want its successor", line(p))
	}
	again := afterPass(next, narrowed, t2)
	unreachable := config.RepositoryFacts{Unreachable: true}
	again.Inventory[id("github:41")], again.Inventory[id("github:42")] = unreachable, unreachable
	commit(t, parse(t, narrowedTeamCI, st.Inventory), &again)
	_, stored := committed(t, s)
	for _, b := range stored {
		if b.Account != teamOrg || b.Profile != "team-ci" {
			continue
		}
		if line(b) != "group github:2002 team-ci [] cut repository_unreachable" || b.ReplacedBy != "" {
			t.Errorf("stored %s replaced by %q, want cut repository_unreachable with no replacement", line(b), b.ReplacedBy)
		}
	}
}

// A permission predecessor's dropped member granted again and withdrawn once
// more takes a new departure through the store: the second withdrawal's
// sequence is that derive's, never the first's, so no late result of the first
// departure stamps it.
func TestAPermissionMemberWithdrawnAgainCommitsANewSequence(t *testing.T) {
	s := openStore(t)
	st, base := servedBound(t)
	if err := s.Update(t.Context(), func(tx *bolttable.Tx) error {
		return firstDerive(tx, st.Derived, base.Bindings)
	}); err != nil {
		t.Fatalf("the first derive: %v", err)
	}
	commit := func(t *testing.T, doc string, in *State) Result {
		t.Helper()
		var res Result
		if err := s.Update(t.Context(), func(tx *bolttable.Tx) error {
			var err error
			res, err = commitAt(tx, parse(t, doc, in.Inventory), in.Derived.Revision, &in.Input)
			return err
		}); err != nil {
			t.Fatalf("the derive at sequence %d: %v", in.Derived.Sequence, err)
		}
		return res
	}
	predecessorsMember := func(t *testing.T, id string) store.Member {
		t.Helper()
		_, rows := committed(t, s)
		for i := range rows {
			if rows[i].ID == id {
				return member(t, &rows[i], "github:42")
			}
		}
		t.Fatalf("no stored binding %s", id)
		return store.Member{}
	}
	pred := teamCI(t, base.Bindings, store.StateActive).ID
	next := afterSave(st, base, t1)
	narrowed := commit(t, narrowedTeamCI, &next)
	if m := predecessorsMember(t, pred); m.Departure != store.DepartureSettings || m.LeavingSeq != next.Derived.Sequence {
		t.Fatalf("%+v, want github:42 leaving at sequence %d", m, next.Derived.Sequence)
	}
	again := afterSave(next, narrowed, t2)
	regranted := commit(t, fourOwners, &again)
	if m := predecessorsMember(t, pred); m.Departure != store.DepartureHandoff || m.LeavingSeq != 0 {
		t.Fatalf("%+v, want github:42 granted again, a handoff with no sequence", m)
	}
	third := afterSave(again, regranted, t2)
	commit(t, narrowedTeamCI, &third)
	if m := predecessorsMember(t, pred); m.Departure != store.DepartureSettings || m.LeavingSeq != third.Derived.Sequence {
		t.Errorf("%+v, want a new departure at sequence %d, not the first one's %d", m, third.Derived.Sequence, next.Derived.Sequence)
	}
}

// The realiser's record of a replacement's first open and an account pass's
// derive in one transaction: the derive reads the facts the realiser just
// wrote, latches each handed-off member finished, and the store takes the
// latch.
func TestADeriveAfterTheRealisersWriteLatchesFinished(t *testing.T) {
	s := openStore(t)
	st, base := servedBound(t)
	if err := s.Update(t.Context(), func(tx *bolttable.Tx) error {
		return firstDerive(tx, st.Derived, base.Bindings)
	}); err != nil {
		t.Fatalf("the first derive: %v", err)
	}
	doc := parse(t, fourOwners, st.Inventory)
	free := afterPass(st, base, t1)
	free.Accounts[teamOrg] = store.StrategyRepository
	var moved Result
	if err := s.Update(t.Context(), func(tx *bolttable.Tx) error {
		var err error
		moved, err = commitAt(tx, doc, free.Derived.Revision, &free.Input)
		return err
	}); err != nil {
		t.Fatalf("the account pass that hands team-ci over: %v", err)
	}
	drain := teamCI(t, moved.Bindings, store.StateDraining)
	pass := afterPass(free, moved, t2)
	if err := s.Update(t.Context(), func(tx *bolttable.Tx) error {
		if err := store.WriteRealised(tx, serving(moved.Bindings)); err != nil {
			return err
		}
		_, err := commitAt(tx, doc, pass.Derived.Revision, &pass.Input)
		return err
	}); err != nil {
		t.Fatalf("the realiser's write and the derive in one transaction: %v", err)
	}
	_, rows := committed(t, s)
	i := slices.IndexFunc(rows, func(b store.Binding) bool { return b.ID == drain.ID })
	if want := "group github:2002 team-ci [github:41 finished, github:42 finished] draining realisation"; i < 0 || line(rows[i]) != want {
		t.Errorf("stored %v, want %s as %s", lines(rows), drain.ID, want)
	}
}

// commitAt is Commit over in as run reads it: each account's reach read
// from the resolved rows when in gives none.
func commitAt(tx *bolttable.Tx, doc *config.Config, revision uint64, in *Input) (Result, error) {
	r := withReach(*in)
	return Commit(tx, doc, revision, &r)
}

// firstDerive writes rows as the first derive and then the realiser's
// records on them, as boot's first derive and the realiser give: the
// derive writes no realiser fact (store.WriteRealised's), so it writes
// rows without them and the realiser writes rows.
func firstDerive(tx *bolttable.Tx, d store.Derived, rows []store.Binding) error {
	bare := slices.Clone(rows)
	for i := range bare {
		b := &bare[i]
		b.Facts, b.ReadBackAt, b.QuietSince, b.GitHub = nil, time.Time{}, time.Time{}, store.GitHubObjects{}
		b.Members = slices.Clone(b.Members)
		for j := range b.Members {
			m := &b.Members[j]
			m.WrittenAt, m.ReadBackAt, m.QuietSince, m.ServedOn, m.ReadBackGroup = time.Time{}, time.Time{}, time.Time{}, nil, 0
		}
	}
	if err := store.WriteDerive(tx, d, bare); err != nil {
		return err
	}
	return store.WriteRealised(tx, rows)
}

// A Commit whose input holds no applied read for an account that holds a live
// binding is refused and writes nothing: no read is no evidence that any of
// that account's repositories is gone.
func TestACommitRefusesAnAccountWithNoRead(t *testing.T) {
	s := openStore(t)
	in := fresh().Input
	doc := parse(t, fourOwners, in.Inventory)
	if err := s.Update(t.Context(), func(tx *bolttable.Tx) error {
		_, err := commitAt(tx, doc, 4, &in)
		return err
	}); err != nil {
		t.Fatal(err)
	}
	beforeD, before := committed(t, s)
	later := in
	later.At = t1
	later.Reach = reachOf(in.Inventory)
	delete(later.Reach, teamOrg)
	err := s.Update(t.Context(), func(tx *bolttable.Tx) error {
		_, err := Commit(tx, doc, 4, &later)
		return err
	})
	if !errors.Is(err, errUnread) {
		t.Fatalf("a Commit with no read for the team organisation = %v, want errUnread", err)
	}
	if d, rows := committed(t, s); d != beforeD || !slices.Equal(lines(rows), lines(before)) {
		t.Errorf("after the refusal: %+v %v, want %+v %v", d, lines(rows), beforeD, lines(before))
	}
}
