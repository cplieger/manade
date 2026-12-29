package store

import (
	"context"
	"database/sql"
	"strconv"
	"time"

	"github.com/cplieger/go/sqlitestore"
)

// ScaleSet is the record of one scale set the pool ensured: its
// scope and profile, which name it, GitHub's ID for it and when the pool
// recorded that ID.
type ScaleSet struct {
	EnsuredAt time.Time
	Scope     string
	Profile   string
	ID        int
	// Group is the number of its runner group, 0 for the repository's own.
	Group int64
}

// ScaleSets answers every recorded scale set, ordered by scope and profile.
func (s *Store) ScaleSets(ctx context.Context) (out []ScaleSet, err error) {
	err = s.read(ctx, func(t tx) error {
		out, err = sqlitestore.All(t.ctx, t, func(rows *sql.Rows) (ss ScaleSet, err error) {
			var at sql.NullInt64
			err = rows.Scan(&ss.Scope, &ss.Profile, &ss.ID, &ss.Group, &at)
			ss.EnsuredAt = timeOf(at)
			return ss, err
		}, `select scope, profile, github_id, runner_group, ensured_at from scale_sets order by scope, profile`)
		return err
	})
	return out, err
}

// DropScaleSet drops the record of ss, a scale set GitHub no longer has,
// with its journal row in one save. A record an ensure has since moved to
// another ID, or one already gone, is kept and journals nothing.
func (s *Store) DropScaleSet(ctx context.Context, ss ScaleSet, at time.Time) error {
	return s.save(ctx, func(t tx) error {
		n, err := t.change(`delete from scale_sets where scope = ? and profile = ? and github_id = ?`, ss.Scope, ss.Profile, ss.ID)
		if err != nil || n == 0 {
			return err
		}
		return write(t, &JournalEntry{
			At: at, Actor: Actor{Kind: actorPool}, Action: actionScaleSetRecordDropped, Subject: ss.Scope, Outcome: outcomeDone,
			Facts: map[string]string{"profile": ss.Profile, "scale_set_id": strconv.Itoa(ss.ID)},
		})
	})
}

// RecordScaleSets writes every one of sets in one save, each in the place of
// the record of the same scope and profile.
func (s *Store) RecordScaleSets(ctx context.Context, sets []ScaleSet) error {
	return s.save(ctx, func(t tx) error {
		for i := range sets {
			if err := putScaleSet(t, &sets[i]); err != nil {
				return err
			}
		}
		return nil
	})
}

func putScaleSet(t tx, ss *ScaleSet) error {
	return t.exec(`insert into scale_sets(scope, profile, github_id, runner_group, ensured_at) values(?, ?, ?, ?, ?)
		on conflict(scope, profile) do update set github_id = excluded.github_id, runner_group = excluded.runner_group, ensured_at = excluded.ensured_at`,
		ss.Scope, ss.Profile, ss.ID, ss.Group, ms(ss.EnsuredAt))
}

// TakeOver records ss, a scale set or a runner group of place that manade did not make, as
// its own, with who asked for it.
func (s *Store) TakeOver(ctx context.Context, by *Actor, ss *ScaleSet, place string) error {
	number := int64(ss.ID)
	if ss.Group != 0 {
		number = ss.Group
	}
	return s.save(ctx, func(t tx) error {
		if err := putScaleSet(t, ss); err != nil {
			return err
		}
		return write(t, &JournalEntry{
			At: ss.EnsuredAt, Actor: *by, Action: actionTakenOver, Subject: place, Outcome: outcomeDone,
			Facts: map[string]string{"profile": ss.Profile, "number": strconv.FormatInt(number, 10)},
		})
	})
}
