package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"slices"
	"strconv"
	"time"

	"github.com/cplieger/go/sqlitestore"
)

// Place is a place in a list that is read newest first. Two rows of one moment are told
// apart by their number.
type Place struct {
	At time.Time
	ID int64
}

// Listed is one page of a list, newest first. Before counts what is newer than its first
// row, and Total all of the list.
type Listed[T any] struct {
	Rows          []T
	Before, Total int64
}

// RunsQuery is which finished runs somebody asks for. An empty field asks for all, and the
// result "unknown" for those that GitHub gave none.
type RunsQuery struct {
	Repository, Profile, Host, Result string
	// From and To are the times that a run has ended between, zero for no end.
	From, To time.Time
}

// Place is r's place in the list of finished runs.
func (r *Run) Place() Place { return Place{At: r.EndedAt, ID: int64(r.ID)} } //nolint:gosec // G115: the store counts them from 1

// finished is what a RunsQuery asks for, its six arguments first.
const finished = ` from runs where ended_at is not null and (?1 = '' or repository = ?1) and (?2 = '' or profile = ?2) and (?3 = '' or host = ?3)
	and (?4 = '' or coalesce(nullif(result, ''), 'unknown') = ?4) and (?5 is null or ended_at >= ?5) and (?6 is null or ended_at < ?6)`

// Runs answers the page of at most limit finished runs that comes after from in the
// list, or before it with backward. Nil is the start of the list.
func (s *Store) Runs(ctx context.Context, q *RunsQuery, from *Place, backward bool, limit int) (out Listed[Run], err error) {
	args := []any{q.Repository, q.Profile, q.Host, q.Result, ms(q.From), ms(q.To)}
	err = s.read(ctx, func(t tx) error {
		out, err = newest(t, scanRun, (*Run).Place, from, backward, limit, args, queries{
			after:  `select ` + runColumns + finished + ` and (?7 is null or (coalesce(ended_at, seen_at), id) < (?7, ?8)) order by coalesce(ended_at, seen_at) desc, id desc limit ?9`,
			before: `select ` + runColumns + finished + ` and (coalesce(ended_at, seen_at), id) > (?7, ?8) order by coalesce(ended_at, seen_at), id limit ?9`,
			newer:  `select count(*)` + finished + ` and (coalesce(ended_at, seen_at), id) > (?7, ?8)`,
			all:    `select count(*)` + finished,
		})
		return err
	})
	return out, err
}

const unfinished = ` from runs where ended_at is null order by coalesce(queued_at, seen_at), id`

// OpenRuns answers the runs that have not ended, the oldest first.
func (s *Store) OpenRuns(ctx context.Context) (out []Run, err error) {
	err = s.read(ctx, func(t tx) error {
		out, err = sqlitestore.All(t.ctx, t, scanRun, `select `+runColumns+unfinished)
		return err
	})
	return out, err
}

// JournalQuery is which lines of the journal somebody asks for. An empty field asks for
// all.
type JournalQuery struct{ Action, Subject string }

// Place is e's in the journal.
func (e *JournalEntry) Place() Place { return Place{At: e.At, ID: e.ID} }

const (
	journalColumns = `id, done_at, actor_kind, actor_id, actor_name, action, subject, outcome, facts`
	journaled      = ` from journal where (?1 = '' or action = ?1) and (?2 = '' or subject = ?2)`
)

// Journal answers the page of the journal as Runs does.
func (s *Store) Journal(ctx context.Context, q *JournalQuery, from *Place, backward bool, limit int) (out Listed[JournalEntry], err error) {
	err = s.read(ctx, func(t tx) error {
		out, err = newest(t, scanJournal, (*JournalEntry).Place, from, backward, limit, []any{q.Action, q.Subject}, queries{
			after:  `select ` + journalColumns + journaled + ` and (?3 is null or (done_at, id) < (?3, ?4)) order by done_at desc, id desc limit ?5`,
			before: `select ` + journalColumns + journaled + ` and (done_at, id) > (?3, ?4) order by done_at, id limit ?5`,
			newer:  `select count(*)` + journaled + ` and (done_at, id) > (?3, ?4)`,
			all:    `select count(*)` + journaled,
		})
		return err
	})
	return out, err
}

func scanJournal(rows *sql.Rows) (e JournalEntry, err error) {
	var at sql.NullInt64
	var facts string
	if err := rows.Scan(&e.ID, &at, &e.Actor.Kind, &e.Actor.ID, &e.Actor.Name, &e.Action, &e.Subject, &e.Outcome, &facts); err != nil {
		return e, err
	}
	e.At = timeOf(at)
	return e, json.Unmarshal([]byte(facts), &e.Facts)
}

// queries read one list: what comes after a place, what before it, how many are newer
// than one, and how many there are.
type queries struct{ after, before, newer, all string }

// newest answers a page of the list that q reads for args. Each query takes the place's
// two numbers after them, and after and before the limit last.
func newest[T any](t tx, scan func(*sql.Rows) (T, error), place func(*T) Place, from *Place, backward bool, limit int, args []any, q queries) (out Listed[T], err error) {
	at := []any{nil, nil}
	if from != nil {
		at = []any{ms(from.At), from.ID}
	}
	query := q.after
	if backward {
		query = q.before
	}
	if out.Rows, err = sqlitestore.All(t.ctx, t, scan, query, slices.Concat(args, at, []any{limit})...); err != nil {
		return out, err
	}
	if backward {
		slices.Reverse(out.Rows)
	}
	if err = t.QueryRowContext(t.ctx, q.all, args...).Scan(&out.Total); err != nil || len(out.Rows) == 0 {
		return out, err
	}
	first := place(&out.Rows[0])
	err = t.QueryRowContext(t.ctx, q.newer, slices.Concat(args, []any{ms(first.At), first.ID})...).Scan(&out.Before)
	return out, err
}

// Evidence answers what the failed run id left, and false for one that left nothing or
// whose time is over.
func (s *Store) Evidence(ctx context.Context, id uint64) (b Blob, found bool, err error) {
	err = s.read(ctx, func(t tx) error {
		b, found, err = (&HistoryTx{t}).Blob(id)
		return err
	})
	return b, found, err
}

// Run answers run id, with the sizes of what it left.
func (s *Store) Run(ctx context.Context, id uint64) (r Run, left Left, found bool, err error) {
	err = s.read(ctx, func(t tx) error {
		if r, found, err = (&HistoryTx{t}).run(id); err != nil || !found {
			return err
		}
		left, _, err = sqlitestore.One(t.ctx, t, func(rows *sql.Rows) (l Left, err error) {
			var blocked string
			err = rows.Scan(&l.Log, &l.Diagnostics, &blocked)
			l.Blocked = len(lines(blocked))
			return l, err
		}, `select length(cast(log as blob)), coalesce(length(archive), 0), blocked from run_evidence where run = ?`, id)
		return err
	})
	return r, left, found, err
}

// Left is how many bytes a run left of its log and its diagnostics, and how many names
// that its host refused.
type Left struct {
	Log, Diagnostics int64
	Blocked          int
}

// clearAtOnce is how many runs one save of ClearRuns deletes, so that others wait only for
// a moment.
const clearAtOnce = 500

// ClearRuns deletes the finished runs that ended before at, with what they left, and
// journals it as by's, in one line that is true after each piece. It answers how many they
// were.
func (s *Store) ClearRuns(ctx context.Context, by *Actor, at time.Time) (int64, error) {
	c := clearing{by: by, before: at}
	for more := true; more; {
		var err error
		if more, err = s.clearSome(ctx, &c); err != nil {
			return c.runs, err
		}
	}
	return c.runs, nil
}

// clearing is one of the history that goes on: how many runs it has deleted, and its line
// in the journal, 0 before the first.
type clearing struct {
	by         *Actor
	before     time.Time
	runs, line int64
}

// clearSome deletes a piece for c, and reports whether there can be more.
func (s *Store) clearSome(ctx context.Context, c *clearing) (more bool, err error) {
	next := *c
	err = s.save(ctx, func(t tx) error {
		gone, fault := t.change(`delete from runs where id in (select id from runs where coalesce(ended_at, seen_at) < ? and ended_at is not null order by coalesce(ended_at, seen_at) limit ?)`, ms(c.before), clearAtOnce)
		if fault != nil || gone == 0 {
			return fault
		}
		if untold := t.moved(ListRuns); untold != nil {
			return untold
		}
		more, next.runs = gone == clearAtOnce, c.runs+gone
		e := &JournalEntry{
			ID: c.line, At: now(), Actor: *c.by, Action: actionRunsCleared, Outcome: outcomeDone,
			Facts: map[string]string{"before": c.before.UTC().Format(time.RFC3339), "runs": strconv.FormatInt(next.runs, 10)},
		}
		if c.line > 0 {
			return rewrite(t, e)
		}
		fault = write(t, e)
		next.line = e.ID
		return fault
	})
	if err != nil {
		return false, err
	}
	*c = next
	return more, nil
}

// eachRun has the bound once more as the index runs_age has it.
const eachRun = `select ` + runColumns + finished + ` and coalesce(ended_at, seen_at) >= coalesce(?5, 0)`

// EachRun calls fn with each finished run that q asks for, in no order. The run is fn's
// until it returns.
func (s *Store) EachRun(ctx context.Context, q *RunsQuery, fn func(*Run)) error {
	return s.read(ctx, func(t tx) error {
		rows, err := t.QueryContext(t.ctx, eachRun, q.Repository, q.Profile, q.Host, q.Result, ms(q.From), ms(q.To))
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			r, err := scanRun(rows)
			if err != nil {
				return err
			}
			fn(&r)
		}
		return rows.Err()
	})
}
