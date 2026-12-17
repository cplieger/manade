package store_test

import (
	"encoding/json"
	"log/slog"
	"path/filepath"
	"testing"
	"time"

	"github.com/cplieger/bolttable/v2"
	"github.com/cplieger/manade/internal/config"
	"github.com/cplieger/manade/internal/config/configtest"
	"github.com/cplieger/manade/internal/derive"
	"github.com/cplieger/manade/internal/forge"
	"github.com/cplieger/manade/internal/store"
)

func ghID(t *testing.T, s string) forge.ID {
	t.Helper()
	v, err := forge.ParseID(s)
	if err != nil {
		t.Fatal(err)
	}
	return v
}

// teamDoc serves an organisation's two repositories, github:42 on
// defaultOf42, with the profile default and team-ci as teamCI defines it.
func teamDoc(teamCI, defaultOf42 string) string {
	return `{"hosts": {"default": {}}, "repositories": {` +
		`"github:41": {"default_profile": "default", "write_variable": true}, ` +
		`"github:42": {"default_profile": "` + defaultOf42 + `", "write_variable": true}}, ` +
		`"profiles": {"default": {}, "team-ci": ` + teamCI + `}}`
}

func commitDerive(t *testing.T, s *store.Store, doc string, revision uint64, in *derive.Input) derive.Result {
	t.Helper()
	cfg, err := config.Parse(configtest.Document(config.FirstStart, []byte(doc)), nil, config.Facts{Inventory: in.Inventory})
	if err != nil {
		t.Fatalf("parse: %v", err)
	}
	var res derive.Result
	if err := s.Update(t.Context(), func(tx *bolttable.Tx) error {
		res, err = derive.Commit(tx, cfg, revision, in)
		return err
	}); err != nil {
		t.Fatalf("derive at revision %d: %v", revision, err)
	}
	return res
}

// rewrite applies edit to every stored binding row, written raw.
func rewrite(t *testing.T, s *store.Store, edit func(*store.Binding)) {
	t.Helper()
	if err := s.Update(t.Context(), func(tx *bolttable.Tx) error {
		_, rows, err := store.ReadDerive(tx.Read())
		if err != nil {
			return err
		}
		for i := range rows {
			edit(&rows[i])
			if err := store.PutBindingRaw(tx, &rows[i]); err != nil {
				return err
			}
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
}

// proveGroups records, as the realiser does, every live group proven: its
// group recorded, served, each member read back by that group at at.
func proveGroups(t *testing.T, s *store.Store, at time.Time) {
	t.Helper()
	var groups int64
	rewrite(t, s, func(b *store.Binding) {
		if b.Strategy != store.StrategyGroup || b.State != store.StateActive && b.State != store.StateDraining {
			return
		}
		if b.GitHub.Group == nil {
			groups++
			b.GitHub.Group = &store.RunnerGroup{Name: "manade-" + b.Profile, RESTID: at.Unix()*10 + groups}
		}
		b.GitHub.Ownership, b.GitHub.Served = store.OwnershipProven, true
		for i := range b.Members {
			if m := &b.Members[i]; m.ReadBackAt.IsZero() {
				m.ReadBackAt, m.ReadBackGroup = at, b.GitHub.Group.RESTID
			}
		}
	})
}

var narrowedTeam = teamDoc(`{"access": ["github:41"]}`, "default")

// narrowedStore is a store holding an organisation whose groups the
// realiser proved, then a save narrowing team-ci while github:42's
// variable still routes to it: a permission predecessor with a handoff and
// a pending settings departure, its successor unproven. overlap adds the
// plan change to the repository strategy, giving a realisation drain of
// handoffs; servedSuccessor instead proves the successor, so the next
// derive finishes the predecessor's handoff. It answers the input of the
// next derive.
func narrowedStore(t *testing.T, overlap, servedSuccessor bool) (*store.Store, derive.Input) {
	t.Helper()
	s, err := store.New(filepath.Join(t.TempDir(), store.File), store.Options{Build: "v1.0.0-test", Log: slog.New(slog.DiscardHandler)})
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
	org := ghID(t, "github:2002")
	t0 := time.Date(2026, 11, 21, 9, 0, 0, 0, time.UTC)
	in := derive.Input{
		At:        t0,
		Accounts:  map[forge.ID]store.Strategy{org: store.StrategyGroup},
		Inventory: config.Inventory{ghID(t, "github:41"): {Account: org}, ghID(t, "github:42"): {Account: org}},
	}
	commitDerive(t, s, teamDoc(`{"access": ["github:41", "github:42"]}`, "team-ci"), 1, &in)
	proveGroups(t, s, t0)
	in.At, in.Routes = t0.Add(time.Hour), map[forge.ID]string{ghID(t, "github:42"): "team-ci"}
	commitDerive(t, s, narrowedTeam, 2, &in)
	if overlap {
		in.At, in.Accounts[org] = t0.Add(2*time.Hour), store.StrategyRepository
		commitDerive(t, s, narrowedTeam, 2, &in)
	}
	if servedSuccessor {
		proveGroups(t, s, t0.Add(2*time.Hour))
	}
	in.At = t0.Add(3 * time.Hour)
	return s, in
}

// A binding row may carry projections for its readers, but the derive
// never reads them: over stored rows whose every projection is scrambled,
// each member's handoff or pending settings departure, a binding's summary
// class and a predecessor's replacement, the facts held fixed, a Commit
// writes the rows an unscrambled store's Commit writes, byte for byte (§9.5
// "Each member's departure").
func TestADeriveReadsNoStoredProjection(t *testing.T) {
	for name, c := range map[string]struct{ overlap, served bool }{
		"a plan change's overlap":         {overlap: true},
		"a successor proven since a save": {served: true},
	} {
		t.Run(name, func(t *testing.T) {
			plain, in := narrowedStore(t, c.overlap, c.served)
			scrambled, _ := narrowedStore(t, c.overlap, c.served)
			if seen := scramble(t, scrambled); seen < 2 {
				t.Fatalf("scrambled %d departures, want every handoff and pending one", seen)
			}
			commitDerive(t, plain, narrowedTeam, 2, &in)
			commitDerive(t, scrambled, narrowedTeam, 2, &in)
			if g, w := storedRows(t, scrambled), storedRows(t, plain); g != w {
				t.Errorf("scrambled store's rows:\n%s\nwant:\n%s", g, w)
			}
		})
	}
}

// scramble flips, in s's stored rows, every projection: each draining
// member's handoff or pending settings departure, a binding's summary class
// and a predecessor's replacement, and answers how many departures it
// flipped. Facts stay: finished, a recorded start, the leaving sequence.
func scramble(t *testing.T, s *store.Store) int {
	t.Helper()
	var seen int
	rewrite(t, s, func(b *store.Binding) {
		if b.State != store.StateDraining {
			return
		}
		for i := range b.Members {
			m := &b.Members[i]
			switch {
			case m.Departure == store.DepartureFinished || !m.LeavingSince.IsZero():
			case m.Departure == store.DepartureHandoff:
				m.Departure = store.DepartureSettings
				seen++
			default:
				m.Departure = store.DepartureHandoff
				seen++
			}
		}
		switch b.DrainClass {
		case store.DrainPermission:
			b.ReplacedBy = b.ID
		case store.DrainRealisation:
			b.DrainClass = store.DrainSettings
		default:
			b.DrainClass = store.DrainRealisation
		}
	})
	return seen
}

// storedRows answers s's binding rows as JSON.
func storedRows(t *testing.T, s *store.Store) string {
	t.Helper()
	_, rows, err := s.Bindings(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	b, err := json.Marshal(rows)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}
