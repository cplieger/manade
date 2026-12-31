package store

import (
	"errors"
	"fmt"
	"reflect"
	"slices"
	"testing"
	"time"
)

// aRun ended minutes after at.
func aRun(id uint64, minutes int, repository, result string) *Run {
	return &Run{ID: id, RunID: 7, Repository: repository, Profile: "small", Host: "nas", Runner: fmt.Sprint("r", id), Result: result, SeenAt: at, EndedAt: at.Add(time.Duration(minutes) * time.Minute)}
}

func ids(rows []Run) (out []uint64) {
	for i := range rows {
		out = append(out, rows[i].ID)
	}
	return out
}

// Finished jobs are read newest first, page by page, there and back, each once. Two that
// ended at one moment are two.
func TestTheFinishedRunsInPages(t *testing.T) {
	s := newStore(t)
	history(t, s, func(h *HistoryTx) error {
		return errors.Join(
			h.PutRun(aRun(1, 1, "acme/app", "failed")), h.PutRun(aRun(2, 3, "acme/app", "succeeded")), h.PutRun(aRun(3, 3, "acme/web", "succeeded")),
			h.PutRun(aRun(4, 5, "acme/app", "failed")), h.PutRun(aRun(5, 4, "acme/app", "failed")), h.PutRun(&Run{ID: 6, SeenAt: at, Runner: "r6"}),
		)
	})
	read := func(q RunsQuery, from *Place, backward bool, want []uint64, before, total int64) Listed[Run] {
		t.Helper()
		got, err := s.Runs(t.Context(), &q, from, backward, 2, false)
		if err != nil || !slices.Equal(ids(got.Rows), want) || got.Before != before || got.Total != total {
			t.Errorf("%+v from %+v, backward %v: %v, %d before of %d, %v; want %v, %d of %d", q, from, backward, ids(got.Rows), got.Before, got.Total, err, want, before, total)
		}
		return got
	}
	last := func(l Listed[Run]) *Place { p := l.Rows[len(l.Rows)-1].Place(); return &p }
	first := func(l Listed[Run]) *Place { p := l.Rows[0].Place(); return &p }
	one := read(RunsQuery{}, nil, false, []uint64{4, 5}, 0, 5)
	two := read(RunsQuery{}, last(one), false, []uint64{3, 2}, 2, 5)
	three := read(RunsQuery{}, last(two), false, []uint64{1}, 4, 5)
	read(RunsQuery{}, last(three), false, nil, 0, 5)
	read(RunsQuery{}, first(three), true, []uint64{3, 2}, 2, 5)
	read(RunsQuery{}, first(two), true, []uint64{4, 5}, 0, 5)
	read(RunsQuery{Repositories: []string{"acme/app"}, Results: []string{"failed"}}, nil, false, []uint64{4, 5}, 0, 3)
	read(RunsQuery{Hosts: []string{"nobody"}}, nil, false, nil, 0, 0)
	read(RunsQuery{Profiles: []string{"small"}, From: at.Add(3 * time.Minute), To: at.Add(3 * time.Minute)}, nil, false, []uint64{3, 2}, 0, 2)
}

// Deleted are those that ended before the time, with what they left, and nothing that
// still runs. The journal says who did it, once.
func TestClearingTheHistory(t *testing.T) {
	s := newStore(t)
	history(t, s, func(h *HistoryTx) error {
		var err error
		for i := range uint64(clearAtOnce) + 1 {
			err = errors.Join(err, h.PutRun(aRun(i+1, 0, "acme/app", "failed")))
		}
		return errors.Join(err, h.PutBlob(1, &Blob{StoredAt: at, Log: "text"}), h.PutRun(aRun(1000, 5, "acme/app", "failed")), h.PutRun(&Run{ID: 1001, SeenAt: at, Runner: "r1001"}))
	})
	by := &Actor{Kind: ActorPerson, ID: "1", Name: "alice"}
	for i, want := range []int64{clearAtOnce + 1, 0} {
		if n, err := s.ClearRuns(t.Context(), by, at.Add(5*time.Minute)); err != nil || n != want {
			t.Errorf("time %d: %d deleted, %v; want %d", i, n, err, want)
		}
	}
	if count(t, s, "runs") != 2 || count(t, s, "run_evidence") != 0 {
		t.Errorf("%d runs and %d of what they left, want the later one and the one that runs", count(t, s, "runs"), count(t, s, "run_evidence"))
	}
	lines, err := s.Journal(t.Context(), &JournalQuery{Actions: []string{"runs_cleared"}}, nil, false, 9, false)
	if err != nil || lines.Total != 1 || lines.Rows[0].Actor != *by || lines.Rows[0].Facts["runs"] != "501" {
		t.Errorf("journal %+v, %v; want one line of alice's with 501", lines, err)
	}
}

// What was deleted before a clearing was cut off is in the journal.
func TestAClearingThatIsCutOff(t *testing.T) {
	s := newStore(t)
	history(t, s, func(h *HistoryTx) error {
		var err error
		for i := range uint64(clearAtOnce) + 1 {
			err = errors.Join(err, h.PutRun(aRun(i+1, 0, "acme/app", "failed")))
		}
		return err
	})
	c := clearing{by: &Actor{Kind: ActorPerson, ID: "1"}, before: at.Add(time.Hour)}
	if more, err := s.clearSome(t.Context(), &c); err != nil || !more {
		t.Fatalf("more %v, %v; want a second piece", more, err)
	}
	lines, err := s.Journal(t.Context(), &JournalQuery{Actions: []string{"runs_cleared"}}, nil, false, 9, false)
	if err != nil || lines.Total != 1 || lines.Rows[0].Facts["runs"] != "500" || count(t, s, "runs") != 1 {
		t.Errorf("the journal %+v, %v; want one line with 500", lines, err)
	}
}

// Each save of the settings has a line with who and what, and points at the fields.
func TestASaveOfTheSettingsStandsInTheJournal(t *testing.T) {
	s := newStore(t)
	if err := serve(t, s, 11); err != nil {
		t.Fatal(err)
	}
	lines, err := s.Journal(t.Context(), &JournalQuery{}, nil, false, 9, false)
	if err != nil || len(lines.Rows) != 1 {
		t.Fatalf("journal %+v, %v; want one line", lines, err)
	}
	if e := lines.Rows[0]; e.Action != "settings_saved" || e.Subject != "repositories" || e.Actor.Name != "test" || e.Facts["change"] != "1" || e.At.IsZero() {
		t.Errorf("%+v, want the save of the repositories, change 1", e)
	}
}

// The runs that have not ended come in the order in which their jobs were queued.
func TestTheOpenRuns(t *testing.T) {
	s := newStore(t)
	history(t, s, func(h *HistoryTx) error {
		return errors.Join(
			h.PutRun(aRun(1, 1, "acme/app", "failed")), h.PutRun(&Run{ID: 2, SeenAt: at.Add(time.Hour), QueuedAt: at.Add(time.Minute), Runner: "r2"}),
			h.PutRun(&Run{ID: 3, SeenAt: at}), h.PutRun(&Run{ID: 4, SeenAt: at.Add(2 * time.Minute)}),
		)
	})
	if got, err := s.OpenRuns(t.Context()); err != nil || !slices.Equal(ids(got), []uint64{3, 2, 4}) {
		t.Errorf("%v, %v; want 3, 2 and 4", ids(got), err)
	}
}

// A join code that somebody cancels is gone, and one that was used stays. The journal
// has a line only where there was one.
func TestAJoinTokenIsCancelled(t *testing.T) {
	s := newStore(t)
	by := Actor{Kind: ActorPerson, ID: "1", Name: "alice"}
	if err := s.UpdateEnrol(t.Context(), func(e *EnrolTx) error {
		return errors.Join(e.PutJoin([]byte{1}, &Join{Name: "nas", CreatedAt: at, ExpiresAt: at}), e.PutJoin([]byte{2}, &Join{Name: "nas", CreatedAt: at, ExpiresAt: at, UsedAt: at}), e.PutJoin([]byte{3}, &Join{Name: "attic", CreatedAt: at, ExpiresAt: at}))
	}); err != nil {
		t.Fatal(err)
	}
	for range 2 {
		if err := s.UpdateEnrol(t.Context(), func(e *EnrolTx) error { return e.CancelJoins(&by, "nas") }); err != nil {
			t.Fatal(err)
		}
	}
	l, err := s.Journal(t.Context(), &JournalQuery{Subjects: []string{"nas"}}, nil, false, 5, false)
	if err != nil || len(l.Rows) != 1 || l.Rows[0].Action != actionJoinTokenCancelled || l.Rows[0].Actor != by {
		t.Errorf("the journal %+v, %v; want one line of alice's", l.Rows, err)
	}
	if n := count(t, s, "joins"); n != 2 {
		t.Errorf("%d tokens left, want the used one and the other machine's", n)
	}
}

// Both files say how they are, by their names.
func TestHowTheFilesAre(t *testing.T) {
	s := newStore(t)
	got, err := s.Files(t.Context())
	if err != nil || len(got) != 2 || got[File].Bytes == 0 || got[accountsFile].Bytes == 0 {
		t.Errorf("%+v, %v; want both files", got, err)
	}
}

// A search finds each of its words in the repository, the job or the workflow, whatever
// its case and accents, and takes no sign for more than it is. A filter takes several
// values, and the numbers behind it leave that filter out and keep the others.
func TestTheRunsThatSomebodyLooksFor(t *testing.T) {
	s := newStore(t)
	run := func(id uint64, repository, job, workflow, host, result string) *Run {
		r := aRun(id, int(id), repository, result)
		r.Job, r.WorkflowRef, r.Host = job, workflow, host
		return r
	}
	history(t, s, func(h *HistoryTx) error {
		return errors.Join(
			h.PutRun(run(1, "acme/app", "Café tests", "acme/app/.github/workflows/ci.yaml", "nas", "failed")),
			h.PutRun(run(2, "acme/web", "build 100%", "acme/web/.github/workflows/release.yaml", "pi", "succeeded")),
			h.PutRun(run(3, "alice/app", "build", "alice/app/.github/workflows/ci.yaml", "", "")),
			h.PutRun(&Run{ID: 4, SeenAt: at, Runner: "r4", Repository: "acme/app", Job: "build"}),
		)
	})
	for name, tc := range map[string]struct {
		q    RunsQuery
		want []uint64
	}{
		"a word without its accent":     {RunsQuery{Pieces: []string{"cafe"}}, []uint64{1}},
		"two words in two fields":       {RunsQuery{Pieces: []string{"acme", "build"}}, []uint64{2}},
		"a word that is not there":      {RunsQuery{Pieces: []string{"build", "nothing"}}, nil},
		"a sign that is only itself":    {RunsQuery{Pieces: []string{"100%"}}, []uint64{2}},
		"and one that would be a joker": {RunsQuery{Pieces: []string{"b_ild"}}, nil},
		"an account":                    {RunsQuery{Accounts: []string{"acme"}}, []uint64{2, 1}},
		"half of an account":            {RunsQuery{Accounts: []string{"acm"}}, nil},
		"two repositories":              {RunsQuery{Repositories: []string{"acme/web", "alice/app"}}, []uint64{3, 2}},
		"two filters":                   {RunsQuery{Repositories: []string{"acme/web", "alice/app"}, Results: []string{"unknown"}}, []uint64{3}},
		"text that is no text of SQL":   {RunsQuery{Hosts: []string{`") or true --`}}, nil},
	} {
		got, err := s.Runs(t.Context(), &tc.q, nil, false, 9, false)
		if err != nil || !slices.Equal(ids(got.Rows), tc.want) || got.Total != int64(len(tc.want)) || got.Counts != nil {
			t.Errorf("%s: %v of %d, %v, %v; want %v", name, ids(got.Rows), got.Total, got.Counts, err, tc.want)
		}
	}
	got, err := s.Runs(t.Context(), &RunsQuery{Accounts: []string{"acme"}, Results: []string{"failed"}}, nil, false, 9, true)
	want := map[string]map[string]int64{
		"account": {"acme": 1}, "repository": {"acme/app": 1}, "profile": {"small": 1}, "host": {"nas": 1}, "result": {"failed": 1, "succeeded": 1},
	}
	if err != nil || !reflect.DeepEqual(got.Counts, want) {
		t.Errorf("the numbers %v, %v; want %v", got.Counts, err, want)
	}
}

// The journal is searched by what was changed and by who did it.
func TestTheLinesThatSomebodyLooksFor(t *testing.T) {
	s := newStore(t)
	for _, line := range []struct{ kind, who, act, subject string }{
		{ActorPerson, "Zoë", "host_paused", "nas"}, {ActorPerson, "Zoë", "host_resumed", "nas"}, {ActorKey, "deploy", "host_paused", "pi"},
	} {
		if err := s.Note(t.Context(), &Actor{Kind: line.kind, ID: "1", Name: line.who}, line.act, line.subject, nil); err != nil {
			t.Fatal(err)
		}
	}
	got, err := s.Journal(t.Context(), &JournalQuery{Actions: []string{"host_paused"}, Pieces: []string{"zoe"}}, nil, false, 9, true)
	want := map[string]map[string]int64{"action": {"host_paused": 1, "host_resumed": 1}, "subject": {"nas": 1}, "by": {ActorPerson: 1}}
	if err != nil || got.Total != 1 || got.Rows[0].Subject != "nas" || !reflect.DeepEqual(got.Counts, want) {
		t.Errorf("%+v, %v; want Zoë's one line and %v", got, err, want)
	}
}
