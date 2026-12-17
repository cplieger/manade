package derive

import (
	"errors"
	"path/filepath"
	"reflect"
	"slices"
	"testing"

	"github.com/cplieger/bolttable/v2"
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

// TestADeriveCommitsInItsCallersTransaction pins §5.7 "Derive": the rows a
// derive computes, and meta.derived, commit in the transaction that changed
// its input, and answer what Run answers over the stored state.
func TestADeriveCommitsInItsCallersTransaction(t *testing.T) {
	s := openStore(t)
	in := fresh().Input
	doc := parse(t, fourOwners, in.Inventory)

	var first Result
	if err := s.Update(t.Context(), func(tx *bolttable.Tx) error {
		var err error
		first, err = Commit(tx, doc, 3, &in)
		return err
	}); err != nil {
		t.Fatalf("a save's derive: %v", err)
	}
	want := Run(doc, &State{Input: in, Derived: store.Derived{Revision: 3, Sequence: 1}})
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
		second, err = Commit(tx, doc, 3, &next)
		return err
	}); err != nil {
		t.Fatalf("an account pass's derive: %v", err)
	}
	want = Run(doc, &State{Input: next, Derived: store.Derived{Revision: 3, Sequence: 2}, Bindings: first.Bindings})
	if !reflect.DeepEqual(second, want) {
		t.Fatalf("Commit answered\n%v\nwant Run's over the stored rows\n%v", lines(second.Bindings), lines(want.Bindings))
	}
	if d, rows := committed(t, s); d != (store.Derived{Revision: 3, Sequence: 2}) || !reflect.DeepEqual(rows, second.Bindings) {
		t.Fatalf("committed %+v\n%v\nwant revision 3 sequence 2 and\n%v", d, lines(rows), lines(second.Bindings))
	}
}

// TestAFailingTransactionCommitsNoneOfItsDerive pins §5.7: a derive that
// fails fails its transaction, and a transaction that fails after its derive
// commits none of that derive.
func TestAFailingTransactionCommitsNoneOfItsDerive(t *testing.T) {
	s := openStore(t)
	in := fresh().Input
	doc := parse(t, fourOwners, in.Inventory)
	if err := s.Update(t.Context(), func(tx *bolttable.Tx) error {
		_, err := Commit(tx, doc, 4, &in)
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
			if _, err := Commit(tx, narrowed, 5, &later); err != nil {
				return err
			}
			_, err := Commit(tx, doc, 4, &later)
			return err
		})
		if !errors.Is(err, store.ErrDeriveOutOfTurn) {
			t.Fatalf("an older revision's derive after a newer one = %v, want ErrDeriveOutOfTurn", err)
		}
	})
	t.Run("the caller failing after its derive", func(t *testing.T) {
		refused := errors.New("the save's tag is stale")
		err := s.Update(t.Context(), func(tx *bolttable.Tx) error {
			if _, err := Commit(tx, narrowed, 5, &later); err != nil {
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
// successor whichever of the two sorts first (design §9.5 "A permission
// change replaces the group"): here the stored binding's ID sorts after
// every ID a derive mints.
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
		return store.WriteDerive(tx, st.Derived, rows)
	}); err != nil {
		t.Fatalf("the first derive: %v", err)
	}
	next := afterSave(st, Result{Bindings: rows}, t1)
	doc := parse(t, narrowedTeamCI, next.Inventory)
	var got Result
	if err := s.Update(t.Context(), func(tx *bolttable.Tx) error {
		var err error
		got, err = Commit(tx, doc, next.Derived.Revision, &next.Input)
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
