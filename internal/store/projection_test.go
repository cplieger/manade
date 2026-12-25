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
	// With no reach given, each connected account reaches the rows it owns:
	// the accounts' reads agree.
	reached := *in
	if reached.Reach == nil {
		reached.Reach = map[forge.ID]config.Inventory{}
		for account := range in.Accounts {
			reached.Reach[account] = config.Inventory{}
		}
		for repo, f := range in.Inventory {
			if f.Account.IsZero() {
				continue
			}
			if reached.Reach[f.Account] == nil {
				reached.Reach[f.Account] = config.Inventory{}
			}
			reached.Reach[f.Account][repo] = f
		}
	}
	var res derive.Result
	if err := s.Update(t.Context(), func(tx *bolttable.Tx) error {
		res, err = derive.Commit(tx, cfg, revision, &reached)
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

var (
	wideTeam     = teamDoc(`{"access": ["github:41", "github:42"]}`, "team-ci")
	narrowedTeam = teamDoc(`{"access": ["github:41"]}`, "default")
	// noTeam deletes team-ci, github:42 on default again.
	noTeam = `{"hosts": {"default": {}}, "repositories": {` +
		`"github:41": {"default_profile": "default", "write_variable": true}, ` +
		`"github:42": {"default_profile": "default", "write_variable": true}}, ` +
		`"profiles": {"default": {}}}`
)

// provenTeam is a store holding an organisation's groups, bound from
// wideTeam and proven by the realiser, github:42's variable routing to
// team-ci, and the input of its next derive, an hour later.
func provenTeam(t *testing.T) (*store.Store, derive.Input) {
	t.Helper()
	s, err := store.New(filepath.Join(t.TempDir(), store.File), store.Options{Log: slog.New(slog.DiscardHandler)})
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
	commitDerive(t, s, wideTeam, 1, &in)
	proveGroups(t, s, t0)
	in.At, in.Routes = t0.Add(time.Hour), map[derive.Route]string{{Repository: ghID(t, "github:42"), Name: "MANADE_RUNNER"}: "team-ci"}
	return s, in
}

// A history derives over provenTeam's store and answers the document and
// revision of the derive the test commits next, an hour after its last.
type history func(t *testing.T, s *store.Store, in *derive.Input) (string, uint64)

// histories hold every draining shape: a permission predecessor with a
// handoff and a pending settings departure beside its unproven successor
// (narrowed), then a realisation drain of handoffs (the plan change), or
// the successor proven; a realisation drain with no predecessor; a settings
// drain with a recorded and a pending start, and its repository binding
// left to its cut once its repository is out of its account's reach; and
// that drain restored whole.
var histories = map[string]history{
	"a plan change's overlap": func(t *testing.T, s *store.Store, in *derive.Input) (string, uint64) {
		commitDerive(t, s, narrowedTeam, 2, in)
		in.At, in.Accounts[ghID(t, "github:2002")] = in.At.Add(time.Hour), store.StrategyRepository
		commitDerive(t, s, narrowedTeam, 2, in)
		in.At = in.At.Add(time.Hour)
		return narrowedTeam, 2
	},
	"a successor proven since a save": func(t *testing.T, s *store.Store, in *derive.Input) (string, uint64) {
		commitDerive(t, s, narrowedTeam, 2, in)
		proveGroups(t, s, in.At.Add(time.Hour))
		in.At = in.At.Add(2 * time.Hour)
		return narrowedTeam, 2
	},
	"a plan change with no predecessor": func(t *testing.T, s *store.Store, in *derive.Input) (string, uint64) {
		in.Accounts[ghID(t, "github:2002")] = store.StrategyRepository
		commitDerive(t, s, wideTeam, 1, in)
		in.At = in.At.Add(time.Hour)
		return wideTeam, 1
	},
	"a profile deleted": func(t *testing.T, s *store.Store, in *derive.Input) (string, uint64) {
		commitDerive(t, s, noTeam, 2, in)
		in.At = in.At.Add(time.Hour)
		return noTeam, 2
	},
	"a repository binding left to its cut": func(t *testing.T, s *store.Store, in *derive.Input) (string, uint64) {
		org := ghID(t, "github:2002")
		in.Accounts[org] = store.StrategyRepository
		commitDerive(t, s, wideTeam, 1, in)
		in.At = in.At.Add(time.Hour)
		commitDerive(t, s, noTeam, 2, in)
		in.At = in.At.Add(time.Hour)
		in.Reach = map[forge.ID]config.Inventory{org: {ghID(t, "github:41"): in.Inventory[ghID(t, "github:41")]}}
		return noTeam, 2
	},
	"a whole restore": func(t *testing.T, s *store.Store, in *derive.Input) (string, uint64) {
		commitDerive(t, s, noTeam, 2, in)
		in.At = in.At.Add(time.Hour)
		return wideTeam, 3
	},
}

// A binding row may carry projections for its readers, but the derive never
// reads them: over stored rows whose every projection is scrambled, each
// member's handoff or settings departure, a binding's summary class and a
// predecessor's replacement, the facts held fixed, a Commit writes the rows an
// unscrambled store's Commit writes, byte for byte.
func TestADeriveReadsNoStoredProjection(t *testing.T) {
	for name, h := range histories {
		t.Run(name, func(t *testing.T) {
			plain, in := provenTeam(t)
			doc, revision := h(t, plain, &in)
			scrambled, again := provenTeam(t)
			h(t, scrambled, &again)
			if seen := scramble(t, scrambled); seen < 2 {
				t.Fatalf("scrambled %d departures, want every handoff and settings one", seen)
			}
			commitDerive(t, plain, doc, revision, &in)
			commitDerive(t, scrambled, doc, revision, &in)
			if g, w := storedRows(t, scrambled), storedRows(t, plain); g != w {
				t.Errorf("scrambled store's rows:\n%s\nwant:\n%s", g, w)
			}
		})
	}
}

// A withdrawal, a whole restore and a withdrawal again through Commit on a real
// store: the second departure takes the sequence of its own derive, never the
// first one's, and the store's transition check accepts both.
func TestAWithdrawalAfterAWholeRestoreTakesANewSequence(t *testing.T) {
	s, in := provenTeam(t)
	seqOf41 := func() (store.Departure, uint64) {
		t.Helper()
		_, rows, err := s.Bindings(t.Context())
		if err != nil {
			t.Fatal(err)
		}
		for _, b := range rows {
			if b.Profile == "team-ci" && b.State != store.StateCut {
				for _, m := range b.Members {
					if m.Repository == ghID(t, "github:41") {
						return m.Departure, m.LeavingSeq
					}
				}
			}
		}
		t.Fatal("no team-ci row holds github:41")
		return "", 0
	}
	commitDerive(t, s, noTeam, 2, &in)
	if dep, seq := seqOf41(); dep != store.DepartureSettings || seq != 2 {
		t.Fatalf("first withdrawal: %s %d, want settings of sequence 2", dep, seq)
	}
	in.At = in.At.Add(time.Hour)
	commitDerive(t, s, wideTeam, 3, &in)
	if dep, seq := seqOf41(); dep != "" || seq != 0 {
		t.Fatalf("whole restore: %q %d, want an active member with no departure", dep, seq)
	}
	in.At = in.At.Add(time.Hour)
	commitDerive(t, s, noTeam, 4, &in)
	if dep, seq := seqOf41(); dep != store.DepartureSettings || seq != 4 {
		t.Errorf("second withdrawal: %s %d, want settings of sequence 4, never the first one's", dep, seq)
	}
}

// scramble flips, in s's stored rows, every projection: each draining
// member's handoff or settings departure, a recorded start's included, a
// binding's summary class and a predecessor's replacement, and answers how
// many departures it flipped. Facts stay: finished, a recorded start, the
// leaving sequence.
func scramble(t *testing.T, s *store.Store) int {
	t.Helper()
	var seen int
	rewrite(t, s, func(b *store.Binding) {
		if b.State != store.StateDraining {
			return
		}
		for i := range b.Members {
			switch m := &b.Members[i]; m.Departure {
			case store.DepartureFinished:
			case store.DepartureHandoff:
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
