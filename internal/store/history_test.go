package store

import (
	"errors"
	"fmt"
	"reflect"
	"strconv"
	"testing"
	"time"

	"github.com/cplieger/manade/internal/settings/settingstest"
)

func TestARunComesBackAsItWasWritten(t *testing.T) {
	s := newStore(t)
	code := 137
	want := []Run{
		{ID: 1, SeenAt: at, Scope: "acme/app", Profile: "small"},
		{
			ID: 1<<63 - 1, RunID: 8, Scope: "acme", Repository: "acme/app", WorkflowRef: "ci.yaml@main", Job: "test", Event: "push", Profile: "small",
			Host: "nas", Runner: "r-1", Result: "failed", ResultText: "Failed", Exit: "oom", ExitCode: &code, WaitReason: "no_capacity", WaitMS: 1, DurationMS: 2,
			QueuedAt: at, AssignedAt: at.Add(1 * time.Millisecond), StartedAt: at.Add(2 * time.Millisecond), FinishedAt: at.Add(3 * time.Millisecond),
			ExitedAt: at.Add(4 * time.Millisecond), EndedAt: at.Add(3 * time.Millisecond), SeenAt: at.Add(5 * time.Millisecond), Usage: &Usage{CPUMS: 1, RanMS: 2},
		},
	}
	history(t, s, func(h *HistoryTx) error {
		for i := range want {
			if err := errors.Join(h.PutRun(&want[i]), h.PutRun(&want[i])); err != nil {
				return err
			}
			if got, found, err := h.run(want[i].ID); err != nil || !found || !reflect.DeepEqual(got, want[i]) {
				t.Errorf("run %d = %+v, %v, %v\nwant %+v", want[i].ID, got, found, err, want[i])
			}
		}
		if _, found, err := h.run(2); found || err != nil {
			t.Errorf("a run nobody wrote = %v, %v", found, err)
		}
		return nil
	})
}

func TestRunsByTheirRunner(t *testing.T) {
	s := newStore(t)
	history(t, s, func(h *HistoryTx) error {
		return errors.Join(
			h.PutRun(&Run{ID: 1, SeenAt: at, Host: "nas", Runner: "r-b"}), h.PutRun(&Run{ID: 2, SeenAt: at, Host: "nas", Runner: "r-a"}),
			h.PutRun(&Run{ID: 3, SeenAt: at, Host: "nas", Runner: "r-c", Exit: "completed"}), h.PutRun(&Run{ID: 4, SeenAt: at, Host: "other", Runner: "r-d"}),
			h.PutRun(&Run{ID: 5, SeenAt: at, Host: "nas"}), h.PutRun(&Run{ID: 6, SeenAt: at, Host: "nas"}),
		)
	})
	history(t, s, func(h *HistoryTx) error {
		if r, found, err := h.RunOfRunner("r-c"); err != nil || !found || r.ID != 3 {
			t.Errorf("the run of r-c = %d, %v, %v", r.ID, found, err)
		}
		if _, found, err := h.RunOfRunner(""); found || err != nil {
			t.Errorf("a run of no runner = %v, %v; two have none", found, err)
		}
		open, err := h.OpenRuns("nas")
		var ids []uint64
		for i := range open {
			ids = append(ids, open[i].ID)
		}
		if err != nil || fmt.Sprint(ids) != "[2 1]" {
			t.Errorf("open runs of nas = %v, %v; want 2 and 1, by runner", ids, err)
		}
		return nil
	})
	if err := s.UpdateHistory(t.Context(), func(h *HistoryTx) error { return h.PutRun(&Run{ID: 9, SeenAt: at, Runner: "r-a"}) }); err == nil {
		t.Error("two runs took one runner")
	}
}

func TestEvidenceGoesWithItsRun(t *testing.T) {
	s := newStore(t)
	if err := s.UpdateHistory(t.Context(), func(h *HistoryTx) error { return h.PutBlob(1, &Blob{StoredAt: at}) }); err == nil {
		t.Error("evidence of a run that is not there was kept")
	}
	history(t, s, func(h *HistoryTx) error {
		return errors.Join(h.PutRun(&Run{ID: 1, SeenAt: at}), h.PutBlob(1, &Blob{StoredAt: at, Log: "old"}), h.PutBlob(1, &Blob{StoredAt: at, Log: "new"}))
	})
	history(t, s, func(h *HistoryTx) error {
		want := Blob{StoredAt: at, Log: "log", Diag: []byte("tar"), Blocked: []string{"a.example", "(unreadable name)"}}
		if got, _, err := h.Blob(2); err != nil || got.Blocked != nil {
			t.Errorf("evidence of nothing %+v, %v", got, err)
		}
		if err := errors.Join(h.PutRun(&Run{ID: 2, SeenAt: at}), h.PutBlob(2, &want)); err != nil {
			return err
		}
		if got, _, err := h.Blob(2); err != nil || !reflect.DeepEqual(got, want) {
			t.Errorf("evidence %+v, %v; want %+v", got, err, want)
		}
		return h.DeleteRun(2)
	})
	if n := count(t, s, "run_evidence where log = 'new'"); n != 1 {
		t.Errorf("%d rows of the newest evidence, want 1", n)
	}
	history(t, s, func(h *HistoryTx) error { return h.DeleteRun(1) })
	if n := count(t, s, "run_evidence"); n != 0 {
		t.Errorf("%d evidence rows outlived their run", n)
	}
}

func TestAnExitIsKeptUntilItIsDropped(t *testing.T) {
	s := newStore(t)
	code := 1
	want := Exit{Runner: "r-1", Host: "nas", At: at, Reason: "failed", Code: &code, Usage: &Usage{CPUMS: 1, RanMS: 2, PeakMemory: 3}, Log: "log", Diag: []byte("tar"), Blocked: []string{"a.example", "(unreadable name)"}}
	history(t, s, func(h *HistoryTx) error { return h.PutExit(&want) })
	history(t, s, func(h *HistoryTx) error {
		if got, found, err := h.Exit("r-1"); err != nil || !found || !reflect.DeepEqual(got, want) {
			t.Errorf("exit = %+v, %v, %v", got, found, err)
		}
		return h.DeleteExit("r-1")
	})
	if n := count(t, s, "early_exits"); n != 0 {
		t.Errorf("%d exits left", n)
	}
}

// Every kind of row goes at its own time, whatever the number of rows, and a
// row that is exactly that old stays.
func TestRetain(t *testing.T) {
	s := newStore(t)
	const many = 1200 // more than two pieces
	old, young := at.Add(-time.Hour), at
	history(t, s, func(h *HistoryTx) error {
		for i := range uint64(many) {
			if err := h.PutRun(&Run{ID: 1000 + i, SeenAt: old, EndedAt: old}); err != nil {
				return err
			}
			if err := h.PutHostEvent(&HostEvent{Host: "nas", At: old, Kind: HostEventState}); err != nil {
				return err
			}
			if err := write(h.t, &JournalEntry{At: young, Action: "a"}); err != nil {
				return err
			}
		}
		return errors.Join(
			h.PutBlob(1000, &Blob{StoredAt: young}), // young evidence of an old run
			h.PutRun(&Run{ID: 1, SeenAt: old, EndedAt: young}), h.PutBlob(1, &Blob{StoredAt: old}),
			h.PutRun(&Run{ID: 2, SeenAt: young}), h.PutBlob(2, &Blob{StoredAt: young}),
			h.PutExit(&Exit{Host: "nas", Runner: "old", At: old}), h.PutExit(&Exit{Host: "nas", Runner: "young", At: young}),
			h.PutHostEvent(&HostEvent{Host: "nas", At: young, Kind: HostEventState}),
			h.PutProbe(&Probe{Host: "nas", At: old}), h.PutProbe(&Probe{Host: "nas", At: young}),
			h.PutHostSeen("nas", &HostSeen{}), h.PutHostSeen("gone", &HostSeen{}),
			write(h.t, &JournalEntry{At: old, Action: "old"}),
		)
	})
	if err := s.UpdateEnrol(t.Context(), func(e *EnrolTx) error {
		return errors.Join(e.PutJoin([]byte("old"), &Join{CreatedAt: old, ExpiresAt: old}), e.PutJoin([]byte("young"), &Join{CreatedAt: old, ExpiresAt: young}))
	}); err != nil {
		t.Fatal(err)
	}
	r := &Retention{Runs: at, Evidence: at, Exits: at, Hosts: at, Joins: at, Journal: at, JournalRows: 700, Held: []string{"nas"}}
	if err := s.Retain(t.Context(), r); err != nil {
		t.Fatal(err)
	}
	for table, want := range map[string]int{
		"runs": 2, "runs where id in (1, 2)": 2, "run_evidence": 1, "run_evidence where run = 2": 1, "early_exits": 1, "early_exits where runner = 'young'": 1,
		"host_events": 1, "probes": 1, "joins": 1, "joins where hash = x'796f756e67'": 1, "host_seen": 1, "host_seen where host = 'nas'": 1, "journal": 700, "journal where action = 'old'": 0,
	} {
		if n := count(t, s, table); n != want {
			t.Errorf("%s: %d rows, want %d", table, n, want)
		}
	}
	r.Held = nil
	if err := s.Retain(t.Context(), r); err != nil || count(t, s, "host_seen") != 0 {
		t.Errorf("with no machine held: %v, %d seen", err, count(t, s, "host_seen"))
	}
}

// Each end of a runner stays for a day, since the message about its job can come late, and
// then the newest of those that broke, of each machine that is still there.
func TestWhatStaysOfBrokenRunners(t *testing.T) {
	s := newStore(t)
	history(t, s, func(h *HistoryTx) (err error) {
		for i, e := range []Exit{
			{Host: "nas", Runner: "new", Reason: "failed", At: at},
			{Host: "nas", Runner: "no job yet", Reason: "completed", At: at},
			{Host: "nas", Runner: "second", Reason: "lifetime", At: at.Add(-time.Hour)},
			{Host: "nas", Runner: "third", Reason: "oom", At: at.Add(-2 * time.Hour)},
			{Host: "pi", Runner: "of another", Reason: "lost", At: at.Add(-3 * time.Hour)},
			{Host: "gone", Runner: "of none", Reason: "lost", At: at.Add(-time.Hour)},
			{Host: "gone", Runner: "of none, new", Reason: "lost", At: at},
			{Host: "pi", Runner: "too old", Reason: "lost", At: at.Add(-5 * time.Hour)},
			{Host: "nas", Runner: "never had one", Reason: "completed", At: at.Add(-time.Hour)},
		} {
			e.Image = strconv.Itoa(i)
			err = errors.Join(err, h.PutExit(&e))
		}
		return err
	})
	if err := s.Retain(t.Context(), &Retention{Evidence: at.Add(-4 * time.Hour), Exits: at, Broken: 2, Held: []string{"nas", "pi"}}); err != nil {
		t.Fatal(err)
	}
	for runner, want := range map[string]int{"new": 1, "no job yet": 1, "second": 1, "third": 0, "of another": 1, "of none": 0, "of none, new": 1, "too old": 0, "never had one": 0} {
		if n := count(t, s, `early_exits where runner = '`+runner+`'`); n != want {
			t.Errorf("%d rows of the runner %q, want %d", n, runner, want)
		}
	}
}

// While nobody has confirmed the settings, as after a restore, nothing goes by its age.
func TestNothingGoesBeforeSomebodyHasConfirmed(t *testing.T) {
	s := newStore(t)
	settingstest.Unconfirm(t, s.db)
	history(t, s, func(h *HistoryTx) error {
		return h.PutRun(&Run{ID: 1, SeenAt: at.Add(-time.Hour), EndedAt: at.Add(-time.Hour)})
	})
	if err := s.Retain(t.Context(), &Retention{Runs: at}); err != nil || count(t, s, "runs") != 1 {
		t.Errorf("before: %v, %d jobs; want the job kept", err, count(t, s, "runs"))
	}
	settingstest.Confirm(t, s.db)
	if err := s.Retain(t.Context(), &Retention{Runs: at}); err != nil || count(t, s, "runs") != 0 {
		t.Errorf("after: %v, %d jobs; want the job gone", err, count(t, s, "runs"))
	}
}

// A journal that is too long loses its oldest lines, whatever their time.
func TestTheJournalLosesItsOldest(t *testing.T) {
	s := newStore(t)
	history(t, s, func(h *HistoryTx) error {
		return errors.Join(write(h.t, &JournalEntry{At: at.Add(time.Hour), Action: "first"}), write(h.t, &JournalEntry{At: at, Action: "second"}), write(h.t, &JournalEntry{At: at, Action: "third"}))
	})
	if err := s.Retain(t.Context(), &Retention{JournalRows: 1}); err != nil {
		t.Fatal(err)
	}
	if all, third := count(t, s, "journal"), count(t, s, "journal where action = 'third'"); all != 1 || third != 1 {
		t.Errorf("%d lines stay, %d of them the newest; want the newest alone", all, third)
	}
}

// A job that GitHub gave and took back unseen goes after a day, and one with a runner
// stays.
func TestAJobThatNeverRanGoes(t *testing.T) {
	s := newStore(t)
	history(t, s, func(h *HistoryTx) error {
		old := at.Add(-time.Hour)
		return errors.Join(h.PutRun(&Run{ID: 1, SeenAt: old}), h.PutRun(&Run{ID: 2, SeenAt: old, Runner: "r"}), h.PutRun(&Run{ID: 3, SeenAt: at}), h.PutRun(&Run{ID: 4, SeenAt: old, EndedAt: old}))
	})
	if err := s.Retain(t.Context(), &Retention{Never: at}); err != nil {
		t.Fatal(err)
	}
	if left := count(t, s, "runs"); left != 3 || count(t, s, "runs where id = 1") != 0 {
		t.Errorf("%d runs left, want all but the first", left)
	}
}
