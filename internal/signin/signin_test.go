package signin_test

import (
	"context"
	"database/sql"
	"errors"
	"log/slog"
	"net/netip"
	"slices"
	"testing"
	"time"

	"github.com/cplieger/access"
	"github.com/cplieger/access/accessdb"
	"github.com/cplieger/access/account"
	"github.com/cplieger/go/core/sealed"
	"github.com/cplieger/go/sqlitestore"
	"github.com/cplieger/go/sqlitestore/storetest"
	"github.com/cplieger/manade/internal/settings"
	"github.com/cplieger/manade/internal/signin"
	"github.com/cplieger/manade/internal/signin/signintest"
)

// theFile is the file of the people with what manade needs in it, and the settings there.
func theFile(t *testing.T, older bool) (*sqlitestore.DB, *signin.Settings) {
	t.Helper()
	set, err := signin.NewSettings(func(context.Context) bool { return older }, nil, slog.New(slog.DiscardHandler))
	if err != nil {
		t.Fatal(err)
	}
	return storetest.DB(t, accessdb.Part(), signin.Part, set.Part()), set
}

func open(t *testing.T, db *sqlitestore.DB, set *signin.Settings, key *settings.Secrets) *signin.Service {
	t.Helper()
	s, err := signin.Open(t.Context(), &signin.Options{DB: db, Settings: set, Secrets: key, Log: slog.New(slog.DiscardHandler)})
	if err != nil {
		t.Fatal(err)
	}
	return s
}

// home is a browser at home.
var home = account.Client{Host: "192.168.177.2:29260", Secure: true, Direct: true, Peer: netip.MustParseAddr("192.168.177.20")}

// makeOwner sets s up, and answers the secret of the owner's authenticator app.
func makeOwner(t *testing.T, s *signin.Service) (uri string) {
	t.Helper()
	in, err := s.SetupWithPassword(t.Context(), home, account.SetupPassword{Username: "alice@home.example", Password: access.NewSecret("a long enough passphrase")})
	if err != nil || in.Pending == nil || in.Pending.Next != account.NextEnrol {
		t.Fatalf("the setup answers %+v, %v; want a second factor asked for", in, err)
	}
	app, err := s.PendingTOTPBegin(t.Context(), home, in.Pending.Ticket)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.PendingTOTPFinish(t.Context(), home, in.Pending.Ticket, signintest.Code(t, app.URI.Reveal(), time.Now())); err != nil {
		t.Fatal(err)
	}
	return app.URI.Reveal()
}

// A password alone signs nobody in, the name of the app is none, and manade is for one
// person.
func TestWhatTheSignInAsksFor(t *testing.T) {
	db, set := theFile(t, false)
	s := open(t, db, set, settings.NewSecrets(sealed.NewEphemeral()))
	defer func() { _ = s.Close(t.Context()) }()
	if _, err := s.SetupWithPassword(t.Context(), home, account.SetupPassword{Username: "alice@home.example", Password: access.NewSecret("manade manade 2027")}); err == nil {
		t.Error("the app's own name is a password")
	}
	makeOwner(t, s)
	if _, err := s.CreateUser(t.Context(), account.OutOfBand("test"), account.NewUser{Username: "bob@home.example", Rights: []string{access.RightView}}); !errors.Is(err, account.ErrPolicyRefused) {
		t.Errorf("somebody beside the owner: %v, want ErrPolicyRefused", err)
	}
}

func TestTheTableAndItsQueries(t *testing.T) {
	db, _ := theFile(t, false)
	storetest.Rules(t, signin.Part)
	storetest.Queries(t, db, ".")
}

// The codes of the owner's authenticator app count as long as the key file is the one that
// it was set up with. Without that nobody gets in by the password alone, and nothing is
// lost: the file can come back, also after another one was made in its place.
func TestTheAuthenticatorAppNeedsItsKeyFile(t *testing.T) {
	db, set := theFile(t, false)
	first := settings.NewSecrets(sealed.NewEphemeral())
	s := open(t, db, set, first)
	uri := makeOwner(t, s)
	for _, under := range []struct {
		name string
		key  *settings.Secrets
		want error
	}{
		{"no key file", settings.NewSecrets(&sealed.Sealer{}), account.ErrSecondFactorUnavailable},
		{"one of which nobody could tell", settings.NewSecrets(sealed.NewEphemeral()).Unsure(), account.ErrSecondFactorUnavailable},
		{"another one in its place", settings.NewSecrets(sealed.NewEphemeral()), account.ErrSecondFactorUnavailable},
		{"the first one again", first, nil},
	} {
		if err := s.Close(t.Context()); err != nil {
			t.Fatal(err)
		}
		s = open(t, db, set, under.key)
		in, err := s.PasswordLogin(t.Context(), home, account.Credentials{Username: "alice@home.example", Password: access.NewSecret("a long enough passphrase")})
		if err != nil || in.Pending == nil {
			t.Fatalf("%s: the password answers %+v, %v; want a second step asked for", under.name, in, err)
		}
		// The code of the setup counts no second time, so this one is of the next half minute.
		if _, err := s.SignInWithCode(t.Context(), home, in.Pending.Ticket, signintest.Code(t, uri, time.Now().Add(30*time.Second))); !errors.Is(err, under.want) {
			t.Errorf("%s: the code answers %v, want %v", under.name, err, under.want)
		}
	}
	if err := s.Close(t.Context()); err != nil {
		t.Fatal(err)
	}
}

// Somebody at home sets manade up without a code. From this machine itself, where jobs
// run, and from outside it takes one, and everywhere beside old backups.
func TestTheFirstSetupAtHomeNeedsNoCode(t *testing.T) {
	for name, tc := range map[string]struct {
		addr  string
		older bool
		want  error
	}{
		"at home":                    {addr: "192.168.177.20"},
		"at home beside old backups": {addr: "192.168.177.20", older: true, want: account.ErrSetupTokenRequired},
		"this machine":               {addr: "127.0.0.1", want: account.ErrSetupTokenRequired},
		"from outside":               {addr: "203.0.113.7", want: account.ErrSetupTokenRequired},
	} {
		t.Run(name, func(t *testing.T) {
			db, set := theFile(t, tc.older)
			s := open(t, db, set, settings.NewSecrets(sealed.NewEphemeral()))
			defer func() { _ = s.Close(t.Context()) }()
			_, err := s.SetupWithPassword(t.Context(), account.Client{Host: "192.168.177.2:29260", Secure: true, Direct: true, Peer: netip.MustParseAddr(tc.addr)},
				account.SetupPassword{Username: "alice@home.example", Password: access.NewSecret("a long enough passphrase")})
			if !errors.Is(err, tc.want) {
				t.Errorf("a setup without a code: %v, want %v", err, tc.want)
			}
		})
	}
}

// After the way back the newest key is that of today, with which the people of today have
// sealed their authenticator apps, and those of the older state still open.
func TestTheWayBackKeepsTheKeysOfToday(t *testing.T) {
	older, _ := theFile(t, false)
	today, _ := theFile(t, false)
	for db, kept := range map[*sqlitestore.DB][]string{older: {"first"}, today: {"first", "second"}} {
		for _, key := range kept {
			if err := db.Save(t.Context(), func(ctx context.Context, tx *sqlitestore.Tx) error {
				_, err := tx.ExecContext(ctx, `insert into manade_signin(sealed_key) values(?)`, key)
				return err
			}); err != nil {
				t.Fatal(err)
			}
		}
	}
	if err := older.Save(t.Context(), func(ctx context.Context, tx *sqlitestore.Tx) error {
		return today.Read(t.Context(), func(_ context.Context, now *sqlitestore.Tx) error { return signin.Part.WentBack(ctx, now, tx) })
	}); err != nil {
		t.Fatal(err)
	}
	var got []string
	if err := older.Read(t.Context(), func(ctx context.Context, tx *sqlitestore.Tx) (err error) {
		got, err = sqlitestore.All(ctx, tx, func(r *sql.Rows) (key string, err error) { return key, r.Scan(&key) }, `select sealed_key from manade_signin order by id`)
		return err
	}); err != nil {
		t.Fatal(err)
	}
	if want := []string{"first", "second"}; !slices.Equal(got, want) {
		t.Errorf("the keys are %q, want %q", got, want)
	}
}
