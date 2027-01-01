package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/cplieger/go/sqlitestore"
	"github.com/cplieger/go/textfold"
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
	// Counts are, where somebody asked, the rows behind each value of each filter, with that
	// filter left out.
	Counts map[string]map[string]int64
}

// words is what a search looks through in a row with these fields: each folded, on a line
// of its own.
func words(fields ...string) string {
	folded := make([]string, len(fields))
	for i, f := range fields {
		folded[i] = textfold.Fold(f)
	}
	return strings.Join(folded, "\n")
}

// anyOf is the argument of a filter, null where it narrows nothing.
func anyOf(values []string) any {
	if len(values) == 0 {
		return nil
	}
	b, err := json.Marshal(values)
	if err != nil {
		panic(err) // texts always marshal
	}
	return string(b)
}

// RunsQuery is which finished runs somebody asks for: those with one value of each filter
// and all pieces of a search in their words. An empty filter asks for all, and the result
// "unknown" for those that GitHub gave none. An account is the part of a repository's name
// before the slash.
type RunsQuery struct {
	Accounts, Repositories, Profiles, Hosts, Results, Pieces []string
	// From and To are the times that a run has ended between, both included, zero for no
	// end.
	From, To time.Time
}

// wanted is what q asks of each of runFilters.
func (q *RunsQuery) wanted() Wanted {
	return Wanted{q.Accounts, q.Repositories, q.Profiles, q.Hosts, q.Results}
}

func (q *RunsQuery) args() []any {
	return append(q.wanted().args(), ms(q.From), ms(q.To), anyOf(q.Pieces))
}

// runFilters are the filters of the runs in the order of their arguments, each with what
// it asks of a run.
var runFilters = []filter{
	{"account", `substr(repository, 1, instr(repository, '/') - 1)`},
	column("repository"), column("profile"), column("host"),
	{"result", `coalesce(nullif(result, ''), 'unknown')`},
}

// Wanted is what somebody asks of each filter of a list, by the filter's place. An empty
// one asks for all.
type Wanted [][]string

func (w Wanted) args() []any {
	out := make([]any, len(w))
	for i, values := range w {
		out[i] = anyOf(values)
	}
	return out
}

// Take reports whether somebody asks for a row with these values, and behind which filters
// it counts: all of them where it is asked for, and else the one that alone refuses it.
func (w Wanted) Take(values []string) (in bool, behind []int) {
	for i, v := range values {
		if len(w[i]) == 0 || slices.Contains(w[i], v) {
			continue
		}
		if behind != nil {
			return false, nil
		}
		behind = []int{i}
	}
	if behind != nil {
		return false, behind
	}
	for i := range values {
		behind = append(behind, i)
	}
	return true, behind
}

// filter is one of a list by its name, and the text of a row that has to be among what
// somebody asks for.
type filter struct{ name, of string }

// column is a filter with the name of a column.
func column(name string) filter { return filter{name, name} }

// where is the part of a query for filters, whose arguments come first.
func where(filters []filter) string {
	var b strings.Builder
	for i, f := range filters {
		n := strconv.Itoa(i + 1)
		b.WriteString(` and (?` + n + ` is null or ` + f.of + ` in (select value from json_each(?` + n + `)))`)
	}
	return b.String()
}

// counted answers the rows of a list behind each value of each filter: how many there would
// be with that one alone in place of the filter's own. It reads the list once, with no
// filter, so that a long history is not searched again for each.
func counted(t tx, from string, filters []filter, want Wanted, args []any) (map[string]map[string]int64, error) {
	args = slices.Clone(args)
	out, columns := map[string]map[string]int64{}, make([]string, len(filters))
	for i, f := range filters {
		args[i], columns[i], out[f.name] = nil, f.of, map[string]int64{}
	}
	by := strings.Join(columns, `, `)
	_, err := sqlitestore.All(t.ctx, t, func(r *sql.Rows) (_ struct{}, err error) {
		var n int64
		values, into := make([]string, len(filters)), []any{&n}
		for i := range values {
			into = append(into, &values[i])
		}
		if err := r.Scan(into...); err != nil {
			return struct{}{}, err
		}
		_, behind := want.Take(values)
		for _, i := range behind {
			if values[i] != "" {
				out[filters[i].name][values[i]] += n
			}
		}
		return struct{}{}, nil
	}, `select count(*), `+by+from+` group by `+by, args...)
	return out, err
}

// Place is r's place in the list of finished runs.
func (r *Run) Place() Place { return Place{At: r.EndedAt, ID: int64(r.ID)} } //nolint:gosec // G115: the store counts them from 1

// finished is what a RunsQuery asks for, its eight arguments first.
var finished = ` from runs where ended_at is not null` + where(runFilters) + ` and (?6 is null or ended_at >= ?6) and (?7 is null or ended_at <= ?7)
	and not exists (select 1 from json_each(?8) where instr(words, value) = 0)`

// Runs answers the page of at most limit finished runs that comes after from in the
// list, or before it with backward. Nil is the start of the list. With count it counts the
// rows behind the filters too.
func (s *Store) Runs(ctx context.Context, q *RunsQuery, from *Place, backward bool, limit int, count bool) (out Listed[Run], err error) {
	args := q.args()
	err = s.read(ctx, func(t tx) error {
		out, err = newest(t, scanRun, (*Run).Place, from, backward, limit, args, queries{
			after:  `select ` + runColumns + finished + ` and (?9 is null or (coalesce(ended_at, seen_at), id) < (?9, ?10)) order by coalesce(ended_at, seen_at) desc, id desc limit ?11`,
			before: `select ` + runColumns + finished + ` and (coalesce(ended_at, seen_at), id) > (?9, ?10) order by coalesce(ended_at, seen_at), id limit ?11`,
			newer:  `select count(*)` + finished + ` and (coalesce(ended_at, seen_at), id) > (?9, ?10)`,
			all:    `select count(*)` + finished,
		})
		if err == nil && count {
			out.Counts, err = counted(t, finished, runFilters, q.wanted(), args)
		}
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

// JournalQuery is which lines of the journal somebody asks for, as RunsQuery.
type JournalQuery struct{ Actions, Subjects, Kinds, Pieces []string }

// wanted is what q asks of each of journalFilters.
func (q *JournalQuery) wanted() Wanted { return Wanted{q.Actions, q.Subjects, q.Kinds} }

func (q *JournalQuery) args() []any { return append(q.wanted().args(), anyOf(q.Pieces)) }

// journalFilters are those of the journal, as runFilters.
var journalFilters = []filter{column("action"), column("subject"), {"by", "actor_kind"}}

// Place is e's in the journal.
func (e *JournalEntry) Place() Place { return Place{At: e.At, ID: e.ID} }

const journalColumns = `id, done_at, actor_kind, actor_id, actor_name, action, subject, outcome, facts`

var journaled = ` from journal where true` + where(journalFilters) + ` and not exists (select 1 from json_each(?4) where instr(words, value) = 0)`

// Journal answers the page of the journal as Runs does.
func (s *Store) Journal(ctx context.Context, q *JournalQuery, from *Place, backward bool, limit int, count bool) (out Listed[JournalEntry], err error) {
	args := q.args()
	err = s.read(ctx, func(t tx) error {
		out, err = newest(t, scanJournal, (*JournalEntry).Place, from, backward, limit, args, queries{
			after:  `select ` + journalColumns + journaled + ` and (?5 is null or (done_at, id) < (?5, ?6)) order by done_at desc, id desc limit ?7`,
			before: `select ` + journalColumns + journaled + ` and (done_at, id) > (?5, ?6) order by done_at, id limit ?7`,
			newer:  `select count(*)` + journaled + ` and (done_at, id) > (?5, ?6)`,
			all:    `select count(*)` + journaled,
		})
		if err == nil && count {
			out.Counts, err = counted(t, journaled, journalFilters, q.wanted(), args)
		}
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

// eventFilters are those of the events of a host, as runFilters.
var eventFilters = []filter{column("kind")}

// Place is e's among the events of its host.
func (e *HostEvent) Place() Place { return Place{At: e.At, ID: e.ID} }

var happened = ` from host_events where host = ?2` + where(eventFilters)

// HostEvents answers a page of the events of host as Runs does, of all kinds where kinds is
// empty.
func (s *Store) HostEvents(ctx context.Context, host string, kinds []string, from *Place, backward bool, limit int, count bool) (out Listed[HostEvent], err error) {
	want := Wanted{kinds}
	args := append(want.args(), host)
	err = s.read(ctx, func(t tx) error {
		out, err = newest(t, scanHostEvent, (*HostEvent).Place, from, backward, limit, args, queries{
			after:  `select id, happened_at, host, kind, state, detail, outcome, instance, profile, image, digest, count` + happened + ` and (?3 is null or (happened_at, id) < (?3, ?4)) order by happened_at desc, id desc limit ?5`,
			before: `select id, happened_at, host, kind, state, detail, outcome, instance, profile, image, digest, count` + happened + ` and (happened_at, id) > (?3, ?4) order by happened_at, id limit ?5`,
			newer:  `select count(*)` + happened + ` and (happened_at, id) > (?3, ?4)`,
			all:    `select count(*)` + happened,
		})
		if err == nil && count {
			out.Counts, err = counted(t, happened, eventFilters, want, args)
		}
		return err
	})
	return out, err
}

func scanHostEvent(rows *sql.Rows) (e HostEvent, err error) {
	var at sql.NullInt64
	err = rows.Scan(&e.ID, &at, &e.Host, &e.Kind, &e.State, &e.Detail, &e.Outcome, &e.Instance, &e.Profile, &e.Image, &e.Digest, &e.Count)
	e.At = timeOf(at)
	return e, err
}

// Place is p's among the probes of its host.
func (p *Probe) Place() Place { return Place{At: p.At, ID: p.ID} }

// Probes answers a page of the probes of host as Runs does.
func (s *Store) Probes(ctx context.Context, host string, from *Place, backward bool, limit int) (out Listed[Probe], err error) {
	const probed = ` from probes where host = ?1`
	err = s.read(ctx, func(t tx) error {
		out, err = newest(t, scanProbe, (*Probe).Place, from, backward, limit, []any{host}, queries{
			after:  `select id, ended_at, host, instance, proven, unproven, code, failure, json_array_length(checks), dropped` + probed + ` and (?2 is null or (ended_at, id) < (?2, ?3)) order by ended_at desc, id desc limit ?4`,
			before: `select id, ended_at, host, instance, proven, unproven, code, failure, json_array_length(checks), dropped` + probed + ` and (ended_at, id) > (?2, ?3) order by ended_at, id limit ?4`,
			newer:  `select count(*)` + probed + ` and (ended_at, id) > (?2, ?3)`,
			all:    `select count(*)` + probed,
		})
		return err
	})
	return out, err
}

func scanProbe(rows *sql.Rows) (p Probe, err error) {
	var at sql.NullInt64
	err = rows.Scan(&p.ID, &at, &p.Host, &p.Instance, &p.Proven, &p.Unproven, &p.Code, &p.Failure, &p.Made, &p.Dropped)
	p.At = timeOf(at)
	return p, err
}

// Probe answers the probe id of host with its checks.
func (s *Store) Probe(ctx context.Context, host string, id int64) (p Probe, found bool, err error) {
	err = s.read(ctx, func(t tx) error {
		p, found, err = sqlitestore.One(t.ctx, t, func(rows *sql.Rows) (p Probe, err error) {
			var at sql.NullInt64
			var checks string
			err = rows.Scan(&p.ID, &at, &p.Host, &p.Instance, &p.Proven, &p.Unproven, &p.Code, &p.Failure, &checks, &p.Dropped)
			if err == nil {
				err = json.Unmarshal([]byte(checks), &p.Checks)
			}
			p.At, p.Made = timeOf(at), len(p.Checks)
			return p, err
		}, `select id, ended_at, host, instance, proven, unproven, code, failure, checks, dropped from probes where host = ? and id = ?`, host, id)
		return err
	})
	return p, found, err
}

// Place is e's among the broken runners of its host.
func (e *Exit) Place() Place { return Place{At: e.At, ID: e.ID} }

// Broken answers a page of the runners of host that broke before they had a job, as Runs
// does, each with the sizes of its log and archive in place of them.
func (s *Store) Broken(ctx context.Context, host string, from *Place, backward bool, limit int) (out Listed[BrokenRunner], err error) {
	const columns, broken = `select id, exited_at, runner, reason, exit_code, image, octet_length(log), coalesce(length(archive), 0)`, ` from early_exits where host = ?1 and ` + broke
	err = s.read(ctx, func(t tx) error {
		out, err = newest(t, scanBroken, (*BrokenRunner).Place, from, backward, limit, []any{host}, queries{
			after:  columns + broken + ` and (?2 is null or (exited_at, id) < (?2, ?3)) order by exited_at desc, id desc limit ?4`,
			before: columns + broken + ` and (exited_at, id) > (?2, ?3) order by exited_at, id limit ?4`,
			newer:  `select count(*)` + broken + ` and (exited_at, id) > (?2, ?3)`,
			all:    `select count(*)` + broken,
		})
		return err
	})
	return out, err
}

// BrokenRunner is a runner that broke before it had a job.
type BrokenRunner struct {
	Exit
	LogBytes, DiagBytes int64
}

func scanBroken(rows *sql.Rows) (b BrokenRunner, err error) {
	var at, code sql.NullInt64
	err = rows.Scan(&b.ID, &at, &b.Runner, &b.Reason, &code, &b.Image, &b.LogBytes, &b.DiagBytes)
	b.At, b.Code = timeOf(at), intOf(code)
	return b, err
}

// BrokenLeft answers what the broken runner id of host left.
func (s *Store) BrokenLeft(ctx context.Context, host string, id int64) (b Blob, found bool, err error) {
	err = s.read(ctx, func(t tx) error {
		b, found, err = sqlitestore.One(t.ctx, t, func(rows *sql.Rows) (b Blob, err error) {
			err = rows.Scan(&b.Log, &b.Diag)
			return b, err
		}, `select log, archive from early_exits where host = ? and id = ? and `+broke, host, id)
		return err
	})
	return b, found, err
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
var eachRun = `select ` + runColumns + finished + ` and coalesce(ended_at, seen_at) >= coalesce(?6, 0)`

// EachRun calls fn with each finished run that q asks for, in no order. The run is fn's
// until it returns.
func (s *Store) EachRun(ctx context.Context, q *RunsQuery, fn func(*Run)) error {
	return s.read(ctx, func(t tx) error {
		rows, err := t.QueryContext(t.ctx, eachRun, q.args()...)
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
