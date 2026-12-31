package store

import (
	"context"
	"database/sql"
	"strings"
	"time"

	"github.com/cplieger/go/sqlitestore"
	"github.com/cplieger/go/storewire/settingsapi"
)

// Run is one job run's row. Key is GitHub's ID of the job from its assignment to its end,
// and ID the store's own number, 0 until the row is saved. A zero time is one not recorded yet.
type Run struct {
	QueuedAt   time.Time
	AssignedAt time.Time
	StartedAt  time.Time
	FinishedAt time.Time
	ExitedAt   time.Time
	// EndedAt is the first of FinishedAt and ExitedAt recorded, zero while
	// the run is open.
	EndedAt time.Time
	// SeenAt is when the first message naming the run arrived.
	SeenAt   time.Time
	ExitCode *int
	// Usage is what the runner used, from its host's exit report.
	Usage *Usage
	Scope string
	// Repository is owner/name.
	Repository  string
	WorkflowRef string
	Job         string
	// Event is what started the workflow run.
	Event   string
	Profile string
	Host    string
	Runner  string
	// Image is the digest of what its runner was made from, "" while nobody said.
	Image string
	// Result is GitHub's verdict on the job and ResultText its own word;
	// Exit is the pool's verdict on the runner.
	Result     string
	ResultText string
	Exit       string
	// WaitReason is the pool's job reason the run waited under longest while
	// queued, empty when the pool saw it waiting under none.
	WaitReason string
	WaitMS     int64
	// DurationMS is 0 while nobody knows how long it ran.
	DurationMS int64
	RunID      int64
	ID         uint64
	Key        string
}

// Usage is what a run's runner used over its container's life,
// in whole milliseconds; PeakMemory is 0 when its host read none.
type Usage struct {
	CPUMS      int64
	RanMS      int64
	PeakMemory int64
}

// Blob is a run's evidence: its log tail and _diag tar, and names its host refused while
// it ran.
type Blob struct {
	StoredAt time.Time
	Log      string
	Diag     []byte
	Blocked  []string
}

// Exit is a runner's exit that no run row held when it arrived, kept until
// a job message names the runner.
type Exit struct {
	// ID is the store's own number of one that no run has claimed.
	ID     int64
	At     time.Time
	Code   *int
	Usage  *Usage
	Host   string
	Reason string
	Log    string
	Runner string
	Image  string
	Diag   []byte
	// Blocked are as a Blob's.
	Blocked []string
}

// HistoryTx is one save over the history.
type HistoryTx struct{ t tx }

// UpdateHistory runs fn in one save.
func (s *Store) UpdateHistory(ctx context.Context, fn func(*HistoryTx) error) error {
	return s.save(ctx, func(t tx) error { return fn(&HistoryTx{t}) })
}

const runColumns = `id, job_id, run_id, scope, repository, workflow_ref, job, event, profile, host, runner, result, result_text, exit, exit_code,
	wait_reason, wait_ms, duration_ms, queued_at, assigned_at, started_at, finished_at, exited_at, ended_at, seen_at, cpu_ms, ran_ms, peak_memory_bytes, image`

func scanRun(rows *sql.Rows) (r Run, err error) {
	var queued, assigned, started, finished, exited, ended, seen, code sql.NullInt64
	var u usageRow
	err = rows.Scan(&r.ID, &r.Key, &r.RunID, &r.Scope, &r.Repository, &r.WorkflowRef, &r.Job, &r.Event, &r.Profile, &r.Host, &r.Runner, &r.Result, &r.ResultText, &r.Exit, &code,
		&r.WaitReason, &r.WaitMS, &r.DurationMS, &queued, &assigned, &started, &finished, &exited, &ended, &seen, &u.cpu, &u.ran, &u.memory, &r.Image)
	r.QueuedAt, r.AssignedAt, r.StartedAt, r.FinishedAt = timeOf(queued), timeOf(assigned), timeOf(started), timeOf(finished)
	r.ExitedAt, r.EndedAt, r.SeenAt = timeOf(exited), timeOf(ended), timeOf(seen)
	r.ExitCode, r.Usage = intOf(code), u.usage()
	return r, err
}

// usageRow is a Usage in its three columns, all NULL for none.
type usageRow struct{ cpu, ran, memory sql.NullInt64 }

func rowOf(u *Usage) (r usageRow) {
	if u != nil {
		r = usageRow{number(u.CPUMS), number(u.RanMS), number(u.PeakMemory)}
	}
	return r
}

func (r *usageRow) usage() *Usage {
	if !r.cpu.Valid {
		return nil
	}
	return &Usage{CPUMS: r.cpu.Int64, RanMS: r.ran.Int64, PeakMemory: r.memory.Int64}
}

func number(n int64) sql.NullInt64 { return sql.NullInt64{Int64: n, Valid: true} }

func intOf(v sql.NullInt64) *int {
	if !v.Valid {
		return nil
	}
	n := int(v.Int64)
	return &n
}

// run answers run id's row.
func (h *HistoryTx) run(id uint64) (Run, bool, error) {
	return sqlitestore.One(h.t.ctx, h.t, scanRun, `select `+runColumns+` from runs where id = ?`, id)
}

// RunOfJob answers the run of the job with GitHub's ID key.
func (h *HistoryTx) RunOfJob(key string) (Run, bool, error) {
	return sqlitestore.One(h.t.ctx, h.t, scanRun, `select `+runColumns+` from runs where job_id = ? and job_id <> ''`, key)
}

// PutRun writes r under its ID, and gives it one where it has none.
func (h *HistoryTx) PutRun(r *Run) error {
	u := rowOf(r.Usage)
	if err := h.t.exec(`insert into runs(`+runColumns+`, words) values(nullif(?, 0), ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
		on conflict(id) do update set job_id = excluded.job_id, run_id = excluded.run_id, scope = excluded.scope, repository = excluded.repository,
		workflow_ref = excluded.workflow_ref, job = excluded.job, event = excluded.event, profile = excluded.profile, host = excluded.host,
		runner = excluded.runner, result = excluded.result, result_text = excluded.result_text, exit = excluded.exit, exit_code = excluded.exit_code,
		wait_reason = excluded.wait_reason, wait_ms = excluded.wait_ms, duration_ms = excluded.duration_ms, queued_at = excluded.queued_at,
		assigned_at = excluded.assigned_at, started_at = excluded.started_at, finished_at = excluded.finished_at, exited_at = excluded.exited_at,
		ended_at = excluded.ended_at, seen_at = excluded.seen_at, cpu_ms = excluded.cpu_ms, ran_ms = excluded.ran_ms, peak_memory_bytes = excluded.peak_memory_bytes, image = excluded.image, words = excluded.words`,
		r.ID, r.Key, r.RunID, r.Scope, r.Repository, r.WorkflowRef, r.Job, r.Event, r.Profile, r.Host, r.Runner, r.Result, r.ResultText, r.Exit, r.ExitCode,
		r.WaitReason, r.WaitMS, r.DurationMS, ms(r.QueuedAt), ms(r.AssignedAt), ms(r.StartedAt), ms(r.FinishedAt), ms(r.ExitedAt), ms(r.EndedAt), ms(r.SeenAt),
		u.cpu, u.ran, u.memory, r.Image, words(r.Repository, r.Job, r.WorkflowRef)); err != nil {
		return err
	}
	if r.ID == 0 {
		if err := h.t.QueryRowContext(h.t.ctx, `select last_insert_rowid()`).Scan(&r.ID); err != nil {
			return err
		}
	}
	if r.EndedAt.IsZero() { // which the list does not show yet
		return nil
	}
	return h.t.moved(ListRuns)
}

// DeleteRun deletes run id's row and its evidence.
func (h *HistoryTx) DeleteRun(id uint64) error {
	if err := h.t.exec(`delete from runs where id = ?`, id); err != nil {
		return err
	}
	return h.t.moved(ListRuns)
}

// RunOfRunner answers the run the runner named name took.
func (h *HistoryTx) RunOfRunner(name string) (Run, bool, error) {
	return sqlitestore.One(h.t.ctx, h.t, scanRun, `select `+runColumns+` from runs where runner = ? and runner <> ''`, name)
}

// OpenRuns answers every run with a runner on host and no exit.
func (h *HistoryTx) OpenRuns(host string) ([]Run, error) {
	return sqlitestore.All(h.t.ctx, h.t, scanRun, `select `+runColumns+` from runs where host = ? and runner <> '' and exit = '' order by runner`, host)
}

// PutBlob writes run id's evidence. The run has to be there.
func (h *HistoryTx) PutBlob(id uint64, b *Blob) error {
	if err := h.t.exec(`insert into run_evidence(run, stored_at, log, archive, blocked) values(?, ?, ?, ?, ?)
		on conflict(run) do update set stored_at = excluded.stored_at, log = excluded.log, archive = excluded.archive, blocked = excluded.blocked`,
		id, ms(b.StoredAt), b.Log, b.Diag, strings.Join(b.Blocked, "\n")); err != nil {
		return err
	}
	return h.t.moved(ListRuns)
}

// Blob answers run id's evidence.
func (h *HistoryTx) Blob(id uint64) (Blob, bool, error) {
	return sqlitestore.One(h.t.ctx, h.t, func(rows *sql.Rows) (b Blob, err error) {
		var stored sql.NullInt64
		var blocked string
		err = rows.Scan(&stored, &b.Log, &b.Diag, &blocked)
		b.StoredAt, b.Blocked = timeOf(stored), lines(blocked)
		return b, err
	}, `select stored_at, log, archive, blocked from run_evidence where run = ?`, id)
}

// lines are those of a text that joins them.
func lines(text string) []string {
	if text == "" {
		return nil
	}
	return strings.Split(text, "\n")
}

// Exit answers the kept exit of the runner named name.
func (h *HistoryTx) Exit(name string) (Exit, bool, error) {
	return sqlitestore.One(h.t.ctx, h.t, func(rows *sql.Rows) (e Exit, err error) {
		var at, code sql.NullInt64
		var u usageRow
		var blocked string
		err = rows.Scan(&e.Runner, &e.Host, &at, &e.Reason, &code, &u.cpu, &u.ran, &u.memory, &e.Image, &e.Log, &e.Diag, &blocked)
		e.At, e.Code, e.Usage, e.Blocked = timeOf(at), intOf(code), u.usage(), lines(blocked)
		return e, err
	}, `select runner, host, exited_at, reason, exit_code, cpu_ms, ran_ms, peak_memory_bytes, image, log, archive, blocked from early_exits where runner = ?`, name)
}

// PutExit keeps e until a job message names its runner.
func (h *HistoryTx) PutExit(e *Exit) error {
	u := rowOf(e.Usage)
	if err := h.t.exec(`insert into early_exits(runner, host, exited_at, reason, exit_code, cpu_ms, ran_ms, peak_memory_bytes, image, log, archive, blocked) values(?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
		on conflict(runner) do update set host = excluded.host, exited_at = excluded.exited_at, reason = excluded.reason, exit_code = excluded.exit_code,
		cpu_ms = excluded.cpu_ms, ran_ms = excluded.ran_ms, peak_memory_bytes = excluded.peak_memory_bytes, image = excluded.image, log = excluded.log, archive = excluded.archive, blocked = excluded.blocked`,
		e.Runner, e.Host, ms(e.At), e.Reason, e.Code, u.cpu, u.ran, u.memory, e.Image, e.Log, e.Diag, strings.Join(e.Blocked, "\n")); err != nil {
		return err
	}
	return h.t.moved(ListBroken)
}

// DeleteExit drops the kept exit of the runner named name.
func (h *HistoryTx) DeleteExit(name string) error {
	if err := h.t.exec(`delete from early_exits where runner = ?`, name); err != nil {
		return err
	}
	return h.t.moved(ListBroken)
}

// Retention is what the history keeps: a row older than its time goes.
type Retention struct {
	// Runs, by their end, or their first message while open.
	Runs time.Time
	// Never are the runs that GitHub never gave a runner, by their first message.
	Never time.Time
	// Exits that no run has claimed, all of them: the message about a job can come late.
	// After that those of runners that broke stay until Evidence, as what runs left does,
	// the newest Broken of each machine.
	Evidence, Exits time.Time
	Broken          int64
	// Hosts are the events and proofs of machines.
	Hosts time.Time
	// Joins are the join codes, by their expiry.
	Joins time.Time
	// Journal rows go by Journal, and the oldest beyond JournalRows.
	Journal     time.Time
	JournalRows int64
	// Held are the machines the settings hold; what was last seen of any
	// other goes.
	Held []string
}

// Retain deletes what r no longer keeps, in small saves: SQLite writes over
// what it deletes, so an archive goes in a save of its own, and rows in
// pieces of 500. It deletes nothing before somebody has confirmed the settings, and what
// was there when somebody made a time shorter stays a day longer.
func (s *Store) Retain(ctx context.Context, r *Retention) error {
	var confirmed bool
	var spared time.Time
	if err := s.read(ctx, func(t tx) (err error) {
		if confirmed, err = settingsapi.Confirmed(t.ctx, t, settingsapi.Deletes); err == nil {
			spared, err = settingsapi.SparedBefore(t.ctx, t, "history")
		}
		return err
	}); err != nil || !confirmed {
		return err
	}
	held, err := text(append([]string{}, r.Held...))
	if err != nil {
		return err
	}
	for _, d := range []struct {
		list, query string
		args        []any
	}{
		{ListRuns, `delete from run_evidence where run = (select run from run_evidence where stored_at < ? and stored_at > ? order by stored_at limit 1)`, []any{ms(r.Evidence), spared.UnixMilli()}},
		{ListRuns, `delete from run_evidence where run = (select e.run from runs r join run_evidence e on e.run = r.id
			where coalesce(r.ended_at, r.seen_at) < ? and coalesce(r.ended_at, r.seen_at) > ? limit 1)`, []any{ms(r.Runs), spared.UnixMilli()}},
		{"", `delete from early_exits where id = (select id from early_exits where exited_at < ? and not ` + broke + ` limit 1)`, []any{ms(r.Exits)}},
		{ListBroken, `delete from early_exits where id = (select id from early_exits where exited_at < ? and exited_at > ? limit 1)`, []any{ms(r.Evidence), spared.UnixMilli()}},
		{ListBroken, `delete from early_exits where id = (select id from (select id, exited_at, host, row_number() over (partition by host order by exited_at desc, id desc) as place from early_exits where ` + broke + `)
			where exited_at < ? and (place > ? or host not in (select value from json_each(?))) limit 1)`, []any{ms(r.Exits), r.Broken, held}},
		{ListRuns, `delete from runs where id in (select id from runs where ended_at is null and runner = '' and seen_at < ? limit 500)`, []any{ms(r.Never)}},
		{ListRuns, `delete from runs where id in (select id from runs where coalesce(ended_at, seen_at) < ? and coalesce(ended_at, seen_at) > ? order by coalesce(ended_at, seen_at) limit 500)`, []any{ms(r.Runs), spared.UnixMilli()}},
		{ListHostEvents, `delete from host_events where id in (select id from host_events where happened_at < ? order by happened_at limit 500)`, []any{ms(r.Hosts)}},
		{ListHostTests, `delete from probes where id in (select id from probes where ended_at < ? order by ended_at limit 500)`, []any{ms(r.Hosts)}},
		{"", `delete from joins where hash in (select hash from joins where expires_at < ? limit 500)`, []any{ms(r.Joins)}},
		{ListJournal, `delete from journal where id in (select id from journal where done_at < ? and done_at > ? order by done_at limit 500)`, []any{ms(r.Journal), spared.UnixMilli()}},
		{ListJournal, `delete from journal where id in (select id from journal where id <= (select id from journal order by id desc limit 1 offset ?) order by id limit 500)`, []any{r.JournalRows}},
		{"", `delete from host_seen where host not in (select value from json_each(?))`, []any{held}},
		{"", `delete from host_events where id in (select id from host_events where host not in (select value from json_each(?)) limit 500)`, []any{held}},
		{"", `delete from probes where id in (select id from probes where host not in (select value from json_each(?)) limit 500)`, []any{held}},
	} {
		if err := s.pieces(ctx, d.list, d.query, d.args...); err != nil {
			return err
		}
	}
	return nil
}

// broke is an exit of a runner that somebody has to look into (pool.unclean).
const broke = `reason in ('failed', 'oom', 'lost', 'lifetime')`

// lossOf are the queries of HistoryLoss, by the field of the settings.
var lossOf = map[string]string{
	"runs_days":     `select count(*), min(coalesce(ended_at, seen_at)) from runs where coalesce(ended_at, seen_at) < ?`,
	"evidence_days": `select count(*), min(at) from (select stored_at as at from run_evidence union all select exited_at from early_exits where ` + broke + `) where at < ?`,
	"journal_days":  `select count(*), min(done_at) from journal where done_at < ?`,
}

// HistoryLoss counts what Retain deletes by the time that field sets, once that is before.
func HistoryLoss(ctx context.Context, q sqlitestore.Queryer, field string, before time.Time) (settingsapi.Loss, error) {
	loss, _, err := sqlitestore.One(ctx, q, func(rows *sql.Rows) (l settingsapi.Loss, err error) {
		var oldest sql.NullInt64
		err = rows.Scan(&l.Count, &oldest)
		l.OldestAt = timeOf(oldest)
		return l, err
	}, lossOf[field], before.UnixMilli())
	return loss, err
}
