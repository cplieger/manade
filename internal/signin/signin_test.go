package signin_test

import (
	"errors"
	"log/slog"
	"net/netip"
	"testing"

	"github.com/cplieger/access"
	"github.com/cplieger/access/accessdb"
	"github.com/cplieger/access/account"
	"github.com/cplieger/go/core/sealed"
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

// Somebody at home sets manade up without a code. From this machine itself, where jobs
// run, and from outside it takes one.
func TestTheFirstSetupAtHomeNeedsNoCode(t *testing.T) {
	for addr, want := range map[string]error{
		"192.168.177.20": nil,
		"127.0.0.1":      account.ErrSetupTokenRequired,
		"203.0.113.7":    account.ErrSetupTokenRequired,
	} {
		t.Run(addr, func(t *testing.T) {
			s, err := signin.Open(t.Context(), &signin.Options{DB: newDB(t), Secrets: settings.NewSecrets(sealed.NewEphemeral()), Log: slog.New(slog.DiscardHandler)})
			if err != nil {
				t.Fatal(err)
			}
			defer func() { _ = s.Close(t.Context()) }()
			_, err = s.SetupWithPassword(t.Context(), account.Client{Host: "192.168.177.2:29260", Secure: true, Direct: true, Peer: netip.MustParseAddr(addr)},
				account.SetupPassword{Username: "alice@home.example", Password: access.NewSecret("a long enough passphrase")})
			if !errors.Is(err, want) {
				t.Errorf("a setup without a code: %v, want %v", err, want)
			}
		})
	}
}
