package store

import (
	"context"
	"database/sql"
	"slices"

	"github.com/cplieger/go/sqlitestore"
	"github.com/cplieger/manade/internal/serving"
)

// Serves answers whose jobs the pool runs, as last saved.
func (s *Store) Serves(ctx context.Context) (out []serving.Row, err error) {
	err = s.read(ctx, func(t tx) error {
		out, err = serves(t)
		return err
	})
	return out, err
}

func serves(t tx) ([]serving.Row, error) {
	return sqlitestore.All(t.ctx, t, func(rows *sql.Rows) (r serving.Row, err error) {
		var leaving sql.NullInt64
		err = rows.Scan(&r.Repository, &r.Account, &r.Profile, &leaving)
		r.Leaving = timeOf(leaving)
		return r, err
	}, `select repository, account, profile, leaving_at from serves order by account, repository, profile`)
}

// Reserve works out whose jobs the pool runs: next answers the rows, of those
// before and every repository known.
func (s *Store) Reserve(ctx context.Context, next func([]serving.Row, []serving.Repository) []serving.Row) error {
	return s.save(ctx, func(t tx) error { return reserve(t, next) })
}

func reserve(t tx, next func([]serving.Row, []serving.Repository) []serving.Row) error {
	before, err := serves(t)
	if err != nil {
		return err
	}
	known, err := repositories(t)
	if err != nil {
		return err
	}
	rows := next(before, known)
	if slices.Equal(rows, before) {
		return nil
	}
	if err := t.exec(`delete from serves`); err != nil {
		return err
	}
	for _, r := range rows {
		if err := t.exec(`insert into serves(repository, account, profile, leaving_at) values(?, ?, ?, ?)`,
			r.Repository, r.Account, r.Profile, ms(r.Leaving)); err != nil {
			return err
		}
	}
	return nil
}
