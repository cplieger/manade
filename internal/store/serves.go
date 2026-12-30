package store

import (
	"context"
	"database/sql"
	"errors"
	"slices"
	"time"

	"github.com/cplieger/go/sqlitestore"
	"github.com/cplieger/manade/internal/config"
	"github.com/cplieger/manade/internal/serving"
)

func serves(ctx context.Context, q sqlitestore.Queryer) ([]serving.Row, error) {
	return sqlitestore.All(ctx, q, func(rows *sql.Rows) (r serving.Row, err error) {
		var leaving, out sql.NullInt64
		err = rows.Scan(&r.Repository, &r.Account, &r.Profile, &leaving, &out)
		r.Leaving, r.Out = timeOf(leaving), timeOf(out)
		return r, err
	}, `select repository, account, profile, leaving_at, out_at from serves order by account, repository, profile`)
}

// Serve works out whose jobs the pool runs, by the settings and every repository
// known, and sees to it that each entry has a tag.
func (s *Store) Serve(ctx context.Context) error {
	return s.save(ctx, func(t tx) error { return s.serveNow(t) })
}

// serveNow is Serve inside the save of what changed: the fields of the settings at
// changed, or a reading.
func (s *Store) serveNow(t tx, changed ...string) error {
	st, err := s.settings.Read(t.ctx, t)
	if err != nil {
		return err
	}
	known, err := repositories(t.ctx, t)
	if err != nil {
		return err
	}
	owners, err := accounts(t)
	if err != nil {
		return err
	}
	return errors.Join(tagEntries(t, st.Settings, known, owners, changed), s.serve(t, st.Settings, known))
}

// serve is Serve by set and the repositories known, inside the save of what changed.
func (*Store) serve(t tx, set *config.Settings, known []serving.Repository) error {
	before, err := serves(t.ctx, t)
	if err != nil {
		return err
	}
	rows := serving.Next(before, set, known, now())
	if slices.Equal(rows, before) {
		return nil
	}
	if err := t.exec(`delete from serves`); err != nil {
		return err
	}
	for _, r := range rows {
		if err := t.exec(`insert into serves(repository, account, profile, leaving_at, out_at) values(?, ?, ?, ?, ?)`,
			r.Repository, r.Account, r.Profile, ms(r.Leaving), ms(r.Out)); err != nil {
			return err
		}
	}
	return nil
}

func now() time.Time { return time.Now().UTC().Truncate(time.Millisecond) }

// Settle writes down what the pool has read of repositories that leave: the last job
// of each of ran has run, and GitHub has taken each of gone out. A row that is
// served again stays as it is.
func (s *Store) Settle(ctx context.Context, ran, gone []serving.Out, at time.Time) error {
	return s.save(ctx, func(t tx) error {
		for _, o := range ran {
			if err := t.exec(`update serves set out_at = ? where repository = ? and account = ? and profile = ? and leaving_at is not null and out_at is null`,
				ms(at), o.Repository, o.Account, o.Profile); err != nil {
				return err
			}
		}
		for _, o := range gone {
			if err := t.exec(`delete from serves where repository = ? and account = ? and profile = ? and out_at is not null`, o.Repository, o.Account, o.Profile); err != nil {
				return err
			}
		}
		return nil
	})
}
