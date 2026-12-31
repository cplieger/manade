// Package settingstest has what tests of other packages need of the settings.
package settingstest

import (
	"context"
	"testing"

	"github.com/cplieger/go/sqlitestore"
	"github.com/cplieger/go/storewire/settingsapi"
)

// Confirm has the settings of db count as confirmed, as at a first start.
func Confirm(tb testing.TB, db *sqlitestore.DB) {
	tb.Helper()
	if err := db.Save(tb.Context(), func(ctx context.Context, tx *sqlitestore.Tx) error {
		return (&settingsapi.Set{}).Begin(ctx, tx, false)
	}); err != nil {
		tb.Fatal(err)
	}
}

// Unconfirm has nobody confirmed the settings of db, as after a restore.
func Unconfirm(tb testing.TB, db *sqlitestore.DB) {
	tb.Helper()
	if err := db.Save(tb.Context(), func(ctx context.Context, tx *sqlitestore.Tx) error {
		_, err := tx.ExecContext(ctx, `delete from settingsapi_confirmed`)
		return err
	}); err != nil {
		tb.Fatal(err)
	}
}
