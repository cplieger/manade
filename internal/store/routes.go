package store

import (
	"context"
	"database/sql"
	"time"

	"github.com/cplieger/go/sqlitestore"
)

// Route is a repository's routing variable as the pool last wrote it: its
// name and value, the value empty once the pool deleted it. A value GitHub
// holds that differs from it was set by hand.
type Route struct {
	WrittenAt time.Time
	Repo      string
	Variable  string
	Value     string
}

// Routes answers every repository's route record, ordered by key.
func (s *Store) Routes(ctx context.Context) (out []Route, err error) {
	err = s.read(ctx, func(t tx) error {
		out, err = sqlitestore.All(t.ctx, t, func(rows *sql.Rows) (r Route, err error) {
			var at sql.NullInt64
			err = rows.Scan(&r.Repo, &r.Variable, &r.Value, &at)
			r.WrittenAt = timeOf(at)
			return r, err
		}, `select repo, variable, value, written_at from routes order by repo`)
		return err
	})
	return out, err
}

// RecordRoute writes rt in the place of its repository's record.
func (s *Store) RecordRoute(ctx context.Context, rt *Route) error {
	return s.save(ctx, func(t tx) error {
		return t.exec(`insert into routes(repo, variable, value, written_at) values(?, ?, ?, ?)
			on conflict(repo) do update set variable = excluded.variable, value = excluded.value, written_at = excluded.written_at`,
			rt.Repo, rt.Variable, rt.Value, ms(rt.WrittenAt))
	})
}
