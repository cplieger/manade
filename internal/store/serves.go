package store

import (
	"context"
	"database/sql"
	"slices"
	"time"

	"github.com/cplieger/go/sqlitestore"
	"github.com/cplieger/manade/internal/config"
	"github.com/cplieger/manade/internal/serving"
)

func serves(t tx) ([]serving.Row, error) {
	return sqlitestore.All(t.ctx, t, func(rows *sql.Rows) (r serving.Row, err error) {
		var leaving sql.NullInt64
		err = rows.Scan(&r.Repository, &r.Account, &r.Profile, &leaving)
		r.Leaving = timeOf(leaving)
		return r, err
	}, `select repository, account, profile, leaving_at from serves order by account, repository, profile`)
}

// Serve works out whose jobs the pool runs, by the settings and every repository
// known.
func (s *Store) Serve(ctx context.Context) error {
	return s.save(ctx, s.serveNow)
}

func (s *Store) serveNow(t tx) error {
	st, err := s.settings.Read(t.ctx, t)
	if err != nil {
		return err
	}
	return s.serve(t, st.Settings)
}

// serve is Serve by set, inside the save of what changed.
func (*Store) serve(t tx, set *config.Settings) error {
	before, err := serves(t)
	if err != nil {
		return err
	}
	known, err := repositories(t)
	if err != nil {
		return err
	}
	rows := serving.Next(before, set, known, time.Now().UTC().Truncate(time.Millisecond))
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
