package store

import (
	"context"
	"errors"
	"strings"

	"github.com/cplieger/go/sqlitestore"
	"github.com/cplieger/manade/internal/config"
	"github.com/cplieger/manade/internal/settings"
)

// A backup says what people had decided: the settings. What stands at GitHub and on the
// machines is as it is today whatever a backup says, and what has happened since has
// happened, so today's file says that. takeOver runs before manade does, and Serve, at
// each start, lets go what the restored settings serve no more.

// ofToday are the tables that are today's whole.
var ofToday = []string{
	"scale_sets", "routes", "serves", // what manade made at GitHub, and which repositories have still to leave
	"ca", "joins", "hosts", "host_seen", // who may connect as a machine: one let go since must not come back
	"reached", "early_exits", "host_events", "probes",
}

// byKey are the tables of which today's rows take the place of the older ones with the
// same key, the first column, while those that only the older state has stay.
var byKey = []string{"credentials", "accounts", "repositories", "journal"}

// takeOver puts into older, a state that act has brought back, what today's file
// alone knows. today is nil where there is none, or where nobody can read it.
func takeOver(ctx context.Context, sections *settings.Sections, act string, today, older *sqlitestore.Tx) error {
	t := tx{ctx: ctx, Tx: older, wrote: new(bool)}
	if err := t.exec(`delete from runs where ended_at is null`); err != nil { // nobody would end them
		return err
	}
	if today == nil {
		// The certificate without its key signs nothing: the machines join anew.
		if err := t.exec(`delete from ca where sealed_key is null`); err != nil {
			return err
		}
		return noteRestored(t, act)
	}
	// A key for GitHub that somebody has removed since stays without its text.
	if err := t.exec(`update credentials set sealed_text = null`); err != nil {
		return err
	}
	for _, table := range byKey {
		if err := copyRows(t, today, table, true); err != nil {
			return err
		}
	}
	for _, table := range ofToday {
		if err := t.exec(`delete from ` + table); err != nil {
			return err
		}
		if err := copyRows(t, today, table, false); err != nil {
			return err
		}
	}
	if err := copyRuns(t, today); err != nil {
		return err
	}
	if err := keepHosts(t, sections, today); err != nil {
		return err
	}
	return noteRestored(t, act)
}

// copyRows puts the rows of today's table into the older one. With over, a row takes the
// place of the one that has its key; without, there must be none.
func copyRows(t tx, today *sqlitestore.Tx, table string, over bool) error {
	rows, err := today.QueryContext(t.ctx, `select * from `+table)
	if err != nil {
		return err
	}
	defer rows.Close()
	names, err := rows.Columns()
	if err != nil {
		return err
	}
	insert := `insert into ` + table + `(` + strings.Join(names, ", ") + `) values(?` + strings.Repeat(", ?", len(names)-1) + `)`
	if over {
		set := make([]string, len(names))
		for i, n := range names {
			set[i] = n + ` = excluded.` + n
		}
		insert += ` on conflict(` + names[0] + `) do update set ` + strings.Join(set, ", ")
	}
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

// copyRuns takes the jobs of today with what the failed ones printed. A job that only the
// older state knows stays, unless one of today has its number.
func copyRuns(t tx, today *sqlitestore.Tx) error {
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
		if err := errors.Join(
			t.exec(`delete from runs where id = ?`, id),
			t.exec(`delete from runs where job_id = ? and job_id <> ''`, job),
			t.exec(`delete from runs where runner = ? and runner <> ''`, runner),
		); err != nil {
			return err
		}
	}
	if err := rows.Err(); err != nil {
		return err
	}
	if err := copyRows(t, today, "runs", false); err != nil {
		return err
	}
	return copyRows(t, today, "run_evidence", false)
}

// keepHosts has each machine of today stay in the settings, as it is today where the
// older state does not know it.
func keepHosts(t tx, sections *settings.Sections, today *sqlitestore.Tx) error {
	now, err := sections.Read(t.ctx, today)
	if err != nil {
		return err
	}
	_, _, _, err = sections.Edit(t.ctx, t.Tx, "", "", func(set *config.Settings) error {
		for name, h := range now.Settings.Hosts {
			if set.Hosts == nil {
				set.Hosts = map[string]config.Host{}
			}
			if !in(set.Hosts, name) {
				set.Hosts[name] = h
			}
		}
		return nil
	})
	return err
}

func noteRestored(t tx, act string) error {
	return write(t, &JournalEntry{At: now(), Actor: Actor{Kind: actorPool}, Action: act, Subject: file, Outcome: outcomeDone})
}
