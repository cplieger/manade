package store

import (
	"context"
	"database/sql"
	"time"

	"github.com/cplieger/go/sqlitestore"
)

// Route is a scope's routing variable as the pool last wrote it: its
// name and value, the value empty once the pool deleted it. A value GitHub
// holds that differs from it was set by hand.
type Route struct {
	WrittenAt time.Time
	Scope     string
	Variable  string
	Value     string
}

// Routes answers every scope's route record, ordered by scope.
func (s *Store) Routes(ctx context.Context) (out []Route, err error) {
	err = s.read(ctx, func(t tx) error {
		out, err = sqlitestore.All(t.ctx, t, func(rows *sql.Rows) (r Route, err error) {
			var at sql.NullInt64
			err = rows.Scan(&r.Scope, &r.Variable, &r.Value, &at)
			r.WrittenAt = timeOf(at)
			return r, err
		}, `select scope, variable, value, written_at from routes order by scope`)
		return err
	})
	return out, err
}

// RecordRoute writes rt in the place of its scope's record.
func (s *Store) RecordRoute(ctx context.Context, rt *Route) error {
	return s.save(ctx, func(t tx) error {
		return t.exec(`insert into routes(scope, variable, value, written_at) values(?, ?, ?, ?)
			on conflict(scope) do update set scope = excluded.scope, variable = excluded.variable, value = excluded.value, written_at = excluded.written_at`,
			rt.Scope, rt.Variable, rt.Value, ms(rt.WrittenAt))
	})
}
