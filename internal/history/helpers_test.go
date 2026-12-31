package history

import (
	"fmt"
	"log/slog"
	"testing"
	"time"

	"github.com/cplieger/manade/internal/config"
	"github.com/cplieger/manade/internal/github"
	"github.com/cplieger/manade/internal/pool"
	"github.com/cplieger/manade/internal/settings/settingstest"
	"github.com/cplieger/manade/internal/store"
)

var (
	// queued is when the test's job was queued; it is assigned 10 seconds
	// later, a runner takes it after 30 and it finishes after 5 minutes.
	queued = time.Date(2026, 11, 16, 10, 0, 0, 0, time.UTC)
	ss     = github.ScaleSet{Scope: "org/1/small", Name: "acme", Profile: "small", ID: 3}
)

// openStore answers an open store that the test's end closes.
func openStore(t *testing.T) *store.Store {
	t.Helper()
	st := newStore(t)
	t.Cleanup(func() {
		if err := st.Close(); err != nil {
			t.Error(err)
		}
	})
	return st
}

// newStore answers an open store the test closes itself.
func newStore(t *testing.T) *store.Store {
	t.Helper()
	st, err := store.Open(t.Context(), t.TempDir(), store.Options{Build: "test", Log: slog.New(slog.DiscardHandler)})
	if err != nil {
		t.Fatal(err)
	}
	settingstest.Confirm(t, st.DB())
	return st
}

// recorder answers a recorder over a new store on a clock reading at.
func recorder(t *testing.T, at *time.Time) (*Recorder, *store.Store) {
	t.Helper()
	st := openStore(t)
	rec := NewRecorder(st, slog.New(slog.DiscardHandler))
	rec.now = func() time.Time { return *at }
	return rec, st
}

// message answers job message kind of request id: run 41's "build" job in
// acme/app's ci workflow, started by a push.
func message(kind github.EventKind, id int64, runner, result string) github.Event {
	e := github.Event{
		Kind: kind, ID: fmt.Sprint(id), RunID: 41, Name: "build", Repository: "acme/app",
		WorkflowRef: "acme/app/.github/workflows/ci.yaml@refs/heads/main", Trigger: "push",
		Queued: queued, Assigned: queued.Add(10 * time.Second), Runner: runner, Result: result,
	}
	if kind != github.Assigned {
		e.RunnerAssigned = queued.Add(30 * time.Second)
	}
	if kind == github.Completed {
		e.Finished = queued.Add(5*time.Minute + 30*time.Second)
	}
	return e
}

// write writes job message e on host as the recorder's loop does.
func write(t *testing.T, rec *Recorder, host string, e github.Event) {
	t.Helper()
	rec.write(t.Context(), &jobMsg{at: rec.now(), e: e, ss: ss, host: host})
}

func exitOf(runner string, reason pool.ExitReason, code int, at time.Time) *pool.RunnerExit {
	return &pool.RunnerExit{At: at, Code: &code, Host: "nas", Runner: runner, Reason: reason}
}

// run answers the row of the job with the ID id.
func run(t *testing.T, st *store.Store, id uint64) (store.Run, bool) {
	t.Helper()
	var r store.Run
	var found bool
	if err := st.UpdateHistory(t.Context(), func(h *store.HistoryTx) (err error) {
		r, found, err = h.RunOfJob(fmt.Sprint(id))
		return err
	}); err != nil {
		t.Fatal(err)
	}
	return r, found
}

// blob answers what that job left.
func blob(t *testing.T, st *store.Store, id uint64) (store.Blob, bool) {
	t.Helper()
	var b store.Blob
	var found bool
	if err := st.UpdateHistory(t.Context(), func(h *store.HistoryTx) error {
		r, _, err := h.RunOfJob(fmt.Sprint(id))
		if err != nil {
			return err
		}
		b, found, err = h.Blob(r.ID)
		return err
	}); err != nil {
		t.Fatal(err)
	}
	return b, found
}

func settings(runs, evidence time.Duration) *config.Config {
	return &config.Config{History: config.History{Runs: config.Days(runs / day), Evidence: config.Days(evidence / day)}}
}

const day = 24 * time.Hour
