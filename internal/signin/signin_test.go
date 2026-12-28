package signin_test

import (
	"errors"
	"log/slog"
	"testing"

	"github.com/cplieger/access/accessdb"
	"github.com/cplieger/go/sealed/v2"
	"github.com/cplieger/go/sqlitestore"
	"github.com/cplieger/go/sqlitestore/storetest"
	"github.com/cplieger/manade/internal/settings"
	"github.com/cplieger/manade/internal/signin"
)

func newDB(t *testing.T) *sqlitestore.DB {
	t.Helper()
	return storetest.DB(t, accessdb.Part(), signin.Part)
}

func open(t *testing.T, db *sqlitestore.DB, key *sealed.Sealer) error {
	t.Helper()
	s, err := signin.Open(t.Context(), &signin.Options{DB: db, Secrets: settings.NewSecrets(key), Log: slog.New(slog.DiscardHandler)})
	if err == nil {
		t.Cleanup(func() { _ = s.Close(t.Context()) })
	}
	return err
}

func TestTheTableAndItsQueries(t *testing.T) {
	db := newDB(t)
	storetest.Rules(t, signin.Part)
	storetest.Queries(t, db, ".")
}

// The second factors of the people are sealed with the key that the first start made,
// so a start under another key file lets nobody in and makes no new one.
func TestTheKeyIsMadeOnceAndNeverAnew(t *testing.T) {
	db, file := newDB(t), sealed.NewEphemeral()
	if err := open(t, db, file); err != nil {
		t.Fatal(err)
	}
	made, err := signin.SealedKey(t.Context(), db)
	if err != nil || made == "" {
		t.Fatalf("the first start kept the key %q, %v", made, err)
	}
	if err := open(t, db, file); err != nil {
		t.Errorf("a second start: %v", err)
	}
	if err := open(t, db, sealed.NewEphemeral()); !errors.Is(err, sealed.ErrInvalid) {
		t.Errorf("opened under another key file: %v, want ErrInvalid", err)
	}
	if now, err := signin.SealedKey(t.Context(), db); err != nil || now != made {
		t.Errorf("the key changed, %v", err)
	}
}
