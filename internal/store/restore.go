package store

import (
	"context"
	"database/sql"
	"errors"
	"slices"
	"strings"

	"github.com/cplieger/go/sqlitestore"
	"github.com/cplieger/go/storewire/settingsapi"
)

// A backup says what people had decided: the settings. What stands at GitHub and on the
// machines is as it is today whatever a backup says, and what has happened since has
// happened, so today's file says that. takeOver runs before manade does, and Serve, at
// each start, lets go what the restored settings serve no more.

// The tables that are today's whole. One that points at another stands after it.
var (
	// atGitHub is what the keys reach, what manade made there, and which repositories
	// have still to leave.
	atGitHub = []string{"connections", "accounts", "reached", "repositories", "scale_sets", "routes", "serves"}
	// ofMachines is who may connect as a machine, and how each was.
	ofMachines = []string{"ca", "joins", "hosts", "host_seen", "early_exits", "host_events", "probes"}
)

// restored runs after a backup has come back. today is nil where there is no file of
// today: then the machines join anew, and each key for GitHub has to be given again. A
// file that somebody has made and not set up yet knows nothing of GitHub, and the
// backup's word on that stands.
func restored(ctx context.Context, today, older *sqlitestore.Tx) error {
	t := tx{ctx: ctx, Tx: older}
	if err := clean(t); err != nil {
		return err
	}
	if today == nil {
		// The certificate without its key signs nothing.
		return errors.Join(t.exec(`delete from ca where sealed_key is null`), note(t, actionRestored))
	}
	var keys, machines bool
	if err := today.QueryRowContext(ctx, `select exists(select 1 from connections) or exists(select 1 from accounts),
		exists(select 1 from hosts) or exists(select 1 from joins)`).Scan(&keys, &machines); err != nil {
		return err
	}
	return errors.Join(takeOver(t, today, keys, machines), note(t, actionRestored))
}

// wentBack runs after a state that a change had replaced has come back, whole and with its
// keys. today is nil only where a person has agreed that what was taken away since, a key
// or a machine, is there again.
func wentBack(ctx context.Context, today, older *sqlitestore.Tx) error {
	t := tx{ctx: ctx, Tx: older}
	// The yes in that state is one to its settings over the jobs of then, not over today's.
	if err := errors.Join(clean(t), settingsapi.AskAgain(ctx, older)); err != nil {
		return err
	}
	if today == nil {
		return errors.Join(t.exec(`delete from joins`), note(t, actionWentBack))
	}
	return errors.Join(takeOver(t, today, true, true), note(t, actionWentBack))
}

// clean takes what is true at no other time than its own.
func clean(t tx) error {
	return errors.Join(
		t.exec(`delete from entries`),                     // Serve gives each a new tag, which no page has
		t.exec(`delete from runs where ended_at is null`), // nobody would end them
	)
}

// takeOver puts into the older state what today's file alone knows: of GitHub where it has
// keys, and the settings of the machines where it has machines.
func takeOver(t tx, today *sqlitestore.Tx, keys, machines bool) error {
	tables := ofMachines
	if keys {
		tables = slices.Concat(atGitHub, ofMachines)
	}
	for _, table := range slices.Backward(tables) {
		if err := t.exec(`delete from ` + table); err != nil {
			return err
		}
	}
	for _, table := range tables {
		if err := copyRows(t, today, table, `select * from `+table); err != nil {
			return err
		}
	}
	if err := copyHistory(t, today); err != nil || !machines {
		return err
	}
	return copyHosts(t, today)
}

// copyRows puts what query answers from today's file into table, whose columns it has.
func copyRows(t tx, today *sqlitestore.Tx, table, query string) error {
	rows, err := today.QueryContext(t.ctx, query)
	if err != nil {
		return err
	}
	defer rows.Close()
	names, err := rows.Columns()
	if err != nil {
		return err
	}
	insert := `insert into ` + table + `(` + strings.Join(names, ", ") + `) values(?` + strings.Repeat(", ?", len(names)-1) + `)`
	values, at := make([]any, len(names)), make([]any, len(names))
	for i := range values {
		at[i] = &values[i]
	}
	for rows.Next() {
		if err := rows.Scan(at...); err != nil {
			return err
		}
		if err := t.exec(insert, values...); err != nil {
			return err
		}
	}
	return rows.Err()
}

// copyHistory takes the journal and the jobs of today, with what the failed ones printed.
// What only the older state knows stays, such as jobs that somebody has deleted since,
// unless one of today has its number.
func copyHistory(t tx, today *sqlitestore.Tx) error {
	rows, err := today.QueryContext(t.ctx, `select id, job_id, runner from runs`)
	if err != nil {
		return err
	}
	defer rows.Close()
	for rows.Next() {
		var id int64
		var job, runner string
		if err := rows.Scan(&id, &job, &runner); err != nil {
			return err
		}
		if err := t.exec(`delete from runs where id = ?1 or job_id = ?2 and job_id <> '' or runner = ?3 and runner <> ''`, id, job, runner); err != nil {
			return err
		}
	}
	if err := rows.Err(); err != nil {
		return err
	}
	var first sql.NullInt64
	if err := today.QueryRowContext(t.ctx, `select min(id) from journal`).Scan(&first); err != nil {
		return err
	}
	if first.Valid {
		if err := t.exec(`delete from journal where id >= ?`, first.Int64); err != nil {
			return err
		}
	}
	for _, table := range []string{"runs", "run_evidence", "journal"} {
		if err := copyRows(t, today, table, `select * from `+table); err != nil {
			return err
		}
	}
	return nil
}

// copyHosts has the settings of the machines stay as they are today: what one may reach,
// and whether it takes jobs. It copies the row as it is, with what this version cannot
// read of it.
func copyHosts(t tx, today *sqlitestore.Tx) error {
	if err := t.exec(`delete from settings_sections where name = 'hosts'`); err != nil {
		return err
	}
	return copyRows(t, today, "settings_sections", `select * from settings_sections where name = 'hosts'`)
}

func note(t tx, act string) error {
	return write(t, &JournalEntry{At: now(), Actor: Actor{Kind: actorPool}, Action: act, Subject: File, Outcome: outcomeDone})
}
