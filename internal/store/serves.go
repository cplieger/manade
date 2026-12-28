package store

import (
	"context"
	"database/sql"

	"github.com/cplieger/go/sqlitestore"
	"github.com/cplieger/manade/internal/serving"
)

// Serves answers whose jobs the pool runs, as last saved.
func (s *Store) Serves(ctx context.Context) (out []serving.Row, err error) {
	err = s.read(ctx, func(t tx) error {
		out, err = sqlitestore.All(t.ctx, t, func(rows *sql.Rows) (r serving.Row, err error) {
			var since, leaving sql.NullInt64
			err = rows.Scan(&r.Repository, &r.Account, &r.Profile, &since, &leaving)
			r.Since, r.Leaving = timeOf(since), timeOf(leaving)
			return r, err
		}, `select repository, account, profile, since_at, leaving_at from serves order by account, repository, profile`)
		return err
	})
	return out, err
}

// SaveServes puts rows in the place of every one before.
func (s *Store) SaveServes(ctx context.Context, rows []serving.Row) error {
	return s.save(ctx, func(t tx) error {
		if err := t.exec(`delete from serves`); err != nil {
			return err
		}
		for _, r := range rows {
			if err := t.exec(`insert into serves(repository, account, profile, since_at, leaving_at) values(?, ?, ?, ?, ?)`,
				r.Repository, r.Account, r.Profile, ms(r.Since), ms(r.Leaving)); err != nil {
				return err
			}
		}
		return nil
	})
}
