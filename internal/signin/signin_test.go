package signin_test

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"strings"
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

// A password alone signs nobody in, the name of the app is none, and manade is for one
// person.
func TestWhatTheSignInAsksFor(t *testing.T) {
	s, err := signin.Open(t.Context(), &signin.Options{DB: newDB(t), Secrets: settings.NewSecrets(sealed.NewEphemeral()), Log: slog.New(slog.DiscardHandler)})
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = s.Close(t.Context()) }()
	home := account.Client{Host: "192.168.177.2:29260", Secure: true, Direct: true, Peer: netip.MustParseAddr("192.168.177.20")}
	if _, err := s.SetupWithPassword(t.Context(), home, account.SetupPassword{Username: "alice@home.example", Password: access.NewSecret("manade manade 2027")}); err == nil {
		t.Error("the app's own name is a password")
	}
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
	if _, err := s.CreateUser(t.Context(), account.OutOfBand("test"), account.NewUser{Username: "bob@home.example", Rights: []string{access.RightView}}); !errors.Is(err, account.ErrPolicyRefused) {
		t.Errorf("somebody beside the owner: %v, want ErrPolicyRefused", err)
	}
}

// Who was refused stands in the log, and who has only the second step before them does not.
func TestWhoIsRefusedStandsInTheLog(t *testing.T) {
	var out strings.Builder
	audit := signin.Audit(slog.New(slog.NewTextHandler(&out, nil)))
	r := httptest.NewRequestWithContext(t.Context(), http.MethodPost, "/", http.NoBody)
	audit(r, access.AuditEvent{Kind: "login.success", Success: true})
	audit(r, access.AuditEvent{Kind: "setup.pending"})
	if out.Len() > 0 {
		t.Errorf("nobody was refused, and the log has %s", out.String())
	}
	audit(r, access.AuditEvent{Kind: "login.failure", Reason: "invalid_credentials", IP: "192.168.177.20"})
	if s := out.String(); strings.Count(s, "\n") != 1 || !strings.Contains(s, "level=WARN msg=signin.request.refused event=login.failure reason=invalid_credentials client=192.168.177.20") {
		t.Errorf("a wrong password left %q", s)
	}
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
			s, err := signin.Open(t.Context(), &signin.Options{
				DB: newDB(t), Secrets: settings.NewSecrets(sealed.NewEphemeral()), Older: func(context.Context) bool { return tc.older }, Log: slog.New(slog.DiscardHandler),
			})
			if err != nil {
				t.Fatal(err)
			}
			defer func() { _ = s.Close(t.Context()) }()
			_, err = s.SetupWithPassword(t.Context(), account.Client{Host: "192.168.177.2:29260", Secure: true, Direct: true, Peer: netip.MustParseAddr(tc.addr)},
				account.SetupPassword{Username: "alice@home.example", Password: access.NewSecret("a long enough passphrase")})
			if !errors.Is(err, tc.want) {
				t.Errorf("a setup without a code: %v, want %v", err, tc.want)
			}
		})
	}
}
