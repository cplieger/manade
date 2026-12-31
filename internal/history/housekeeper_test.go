package history

import (
	"context"
	"log/slog"
	"strconv"
	"testing"
	"time"

	"github.com/cplieger/go/core/slogx/capture"
	"github.com/cplieger/manade/internal/config"
	"github.com/cplieger/manade/internal/github"
	"github.com/cplieger/manade/internal/pool"
	"github.com/cplieger/manade/internal/store"
)

func housekeeper(st *store.Store, cfg **config.Config) *Housekeeper {
	return NewHousekeeper(st, func() *config.Config { return *cfg }, slog.New(slog.DiscardHandler))
}

// While nobody can sign in every row stays, and the housekeeper is well.
func TestNothingGoesWhileNobodyCanSignIn(t *testing.T) {
	now := time.Date(2026, 11, 20, 12, 0, 0, 0, time.UTC)
	rec, st := recorder(t, &now)
	e := message(github.Started, 1, "f1", "")
	write(t, rec, "nas", e)
	rec.Exited(t.Context(), exitOf(e.Runner, pool.ExitFailed, 1, now.Add(-8*day)))
	var cfg *config.Config
	k := housekeeper(st, &cfg)
	k.run(t.Context())
	if _, found := run(t, st, 1); !found || !k.Healthy() || k.Due().IsZero() {
		t.Errorf("the run is kept: %v, and the housekeeper well: %v; want both", found, k.Healthy())
	}
	cfg = settings(7*day, 2*day)
	if k.run(t.Context()); func() bool { _, found := run(t, st, 1); return found }() {
		t.Error("the old run stays though somebody can sign in")
	}
}

// Each kind of row leaves at its own retention: runs with their evidence
// at history.runs, evidence at history.evidence and kept exits after a
// day.
func TestRetention(t *testing.T) {
	now := time.Date(2026, 11, 20, 12, 0, 0, 0, time.UTC)
	rec, st := recorder(t, &now)
	failed := func(id int64, at time.Time) {
		e := message(github.Started, id, "f"+strconv.FormatInt(id, 10), "")
		write(t, rec, "nas", e)
		x := exitOf(e.Runner, pool.ExitFailed, 1, at)
		x.Log = []byte("tail")
		rec.Exited(t.Context(), x)
	}
	failed(1, now.Add(-8*day))
	failed(2, now.Add(-3*day))
	failed(3, now.Add(-time.Hour))
	rec.Exited(t.Context(), exitOf("stray-old", pool.ExitCompleted, 0, now.Add(-25*time.Hour)))
	rec.Exited(t.Context(), exitOf("stray-new", pool.ExitCompleted, 0, now.Add(-23*time.Hour)))
	rec.Exited(t.Context(), exitOf("broken", pool.ExitFailed, 1, now.Add(-25*time.Hour)))
	cfg := settings(7*day, 2*day)
	cfg.Hosts = []config.Host{{Name: "nas"}}
	if err := housekeeper(st, &cfg).keep(t.Context(), cfg, now); err != nil {
		t.Fatal(err)
	}
	t.Run("runs", func(t *testing.T) {
		for id, want := range map[uint64]bool{1: false, 2: true, 3: true} {
			if _, found := run(t, st, id); found != want {
				t.Errorf("run %d kept = %v, want %v", id, found, want)
			}
		}
	})
	t.Run("evidence", func(t *testing.T) {
		for id, want := range map[uint64]bool{1: false, 2: false, 3: true} {
			if _, found := blob(t, st, id); found != want {
				t.Errorf("evidence of run %d kept = %v, want %v", id, found, want)
			}
		}
	})
	t.Run("exits", func(t *testing.T) {
		if err := st.UpdateHistory(t.Context(), func(h *store.HistoryTx) error {
			for name, want := range map[string]bool{"stray-old": false, "stray-new": true, "broken": true} {
				if _, found, err := h.Exit(name); err != nil || found != want {
					t.Errorf("exit of %s kept = %v (%v), want %v", name, found, err, want)
				}
			}
			return nil
		}); err != nil {
			t.Fatal(err)
		}
	})
}

// A finished run is due two hours after Run began or the last run
// finished; a failed run moves nothing.
// A stored number of days that no version ever took deletes nothing: read as
// it stands, minus one day would clear the history up to tomorrow.
func TestNoRetentionDeletesNothing(t *testing.T) {
	now := time.Date(2026, 11, 20, 12, 0, 0, 0, time.UTC)
	rec, st := recorder(t, &now)
	write(t, rec, "nas", message(github.Started, 1, "r1", ""))
	x := exitOf("r1", pool.ExitFailed, 1, now.Add(-300*day))
	x.Log = []byte("tail")
	rec.Exited(t.Context(), x)
	for _, days := range []config.Days{0, -1} {
		cfg := &config.Config{History: config.History{Runs: days, Evidence: days, Journal: days}}
		if err := housekeeper(st, &cfg).keep(t.Context(), cfg, now); err != nil {
			t.Fatal(err)
		}
		if _, found := run(t, st, 1); !found {
			t.Errorf("%d days cleared the run", days)
		}
		if _, found := blob(t, st, 1); !found {
			t.Errorf("%d days cleared its evidence", days)
		}
	}
}

// The journal goes by its own time.
func TestTheJournalStaysAsLongAsTheSettingsSay(t *testing.T) {
	st := openStore(t)
	if err := st.Note(t.Context(), &store.Actor{Kind: store.ActorPerson, Name: "alice"}, store.ActJobCancelled, "acme/app", nil); err != nil {
		t.Fatal(err)
	}
	cfg := settings(7*day, 2*day)
	cfg.History.Journal = 90
	for _, c := range []struct {
		after time.Duration
		want  int64
	}{{89 * day, 1}, {91 * day, 0}} {
		if err := housekeeper(st, &cfg).keep(t.Context(), cfg, time.Now().Add(c.after)); err != nil {
			t.Fatal(err)
		}
		if l, err := st.Journal(t.Context(), &store.JournalQuery{}, nil, false, 5, false); err != nil || l.Total != c.want {
			t.Errorf("%d lines after %v, %v; want %d", l.Total, c.after, err, c.want)
		}
	}
}

func TestHousekeeperDue(t *testing.T) {
	now := time.Date(2026, 11, 20, 12, 0, 0, 0, time.UTC)
	cfg := settings(7*day, 2*day)
	k := housekeeper(openStore(t), &cfg)
	k.now = func() time.Time { return now }
	if !k.Due().IsZero() || !k.Healthy() {
		t.Errorf("Due %v, Healthy %v before Run, want zero and healthy", k.Due(), k.Healthy())
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	k.Run(ctx)
	if want := now.Add(2 * time.Hour); !k.Due().Equal(want) {
		t.Errorf("Due = %v after Run began, want %v", k.Due(), want)
	}
	now = now.Add(time.Hour)
	k.run(t.Context())
	if want := now.Add(2 * time.Hour); !k.Due().Equal(want) {
		t.Errorf("Due = %v after a finished run, want %v", k.Due(), want)
	}
	now = now.Add(2 * time.Hour)
	if !k.Healthy() {
		t.Error("unhealthy at Due")
	}
	now = now.Add(time.Second)
	if k.Healthy() {
		t.Error("healthy past Due")
	}
}

// A run over a closed store is skipped, as a writer on its own schedule
// skips a tick: it moves no deadline and warns of nothing.
func TestASkippedHousekeepingRunMovesNoDeadline(t *testing.T) {
	now := time.Date(2026, 11, 20, 12, 0, 0, 0, time.UTC)
	st := newStore(t)
	cfg := settings(7*day, 2*day)
	k := housekeeper(st, &cfg)
	log, rec := capture.New()
	k.log = log
	k.now = func() time.Time { return now }
	k.run(t.Context())
	due := k.Due()
	if err := st.Close(); err != nil {
		t.Fatal(err)
	}
	now = now.Add(time.Hour)
	k.run(t.Context())
	if !k.Due().Equal(due) {
		t.Errorf("Due = %v after a skipped run, want it kept at %v", k.Due(), due)
	}
	if rec.CountLevel(slog.LevelInfo, "history.housekeeping.skipped") != 1 {
		t.Errorf("no skipped line; logged %v", rec.Messages())
	}
	if n := rec.CountLevel(slog.LevelWarn, ""); n != 0 {
		t.Errorf("a skipped run warned %d times; logged %v", n, rec.Messages())
	}
}
