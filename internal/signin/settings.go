package signin

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"log/slog"
	"slices"
	"sync/atomic"
	"time"

	"github.com/cplieger/access"
	"github.com/cplieger/access/accesswire"
	wire "github.com/cplieger/access/accesswire/signin"
	"github.com/cplieger/access/account"
	"github.com/cplieger/access/mailsend"
	"github.com/cplieger/go/core/sealed"
	"github.com/cplieger/go/health/v2"
	"github.com/cplieger/go/httpwire"
	"github.com/cplieger/go/sqlitestore"
	"github.com/cplieger/go/sqlitestore/settings"
	"github.com/cplieger/go/storewire/reachapi"
	"github.com/cplieger/go/storewire/settingsapi"
)

const appName = "manade"

// Sections are the names of the sections of Settings.
var Sections = []string{"address", "stay", "factors", "mail", "reach"}

// pages are the pages that a link in a mail opens. There is one owner, so nobody is invited.
var pages = mailsend.Pages{Password: "/signin#link="} //nolint:gosec // the address of a page

// Settings are what the owner decides about the sign-in and the way into manade: the
// address people open it by, how long they stay signed in, whether they need a second
// factor, the mail server for a forgotten password, and which proxies it trusts. They lie in the file of the people, so they count
// also on a day on which manade's own file does not open.
type Settings struct {
	// Reach is the way in, on which the ports act.
	Reach   *reachapi.Section
	set     *wire.Set
	db      atomic.Pointer[sqlitestore.DB]
	renamed chan struct{}
	log     *slog.Logger
}

// NewSettings answers the settings of one store. older reports that something older lies
// beside this manade, such as backups, which whoever sets it up could bring back; nil is
// nothing. seal is for the password of the mail server; without it none
// is saved and the stored one does not open.
func NewSettings(older func(context.Context) bool, seal *sealed.Sealer, log *slog.Logger) (*Settings, error) {
	s := &Settings{renamed: make(chan struct{}, 1), log: cmp.Or(log, slog.Default())}
	var err error
	if s.Reach, err = reachapi.New(&reachapi.Config{
		File: s.file, Names: s.names, Logger: log,
		Save: httpwire.Access{Class: httpwire.Session, Schemes: []string{accesswire.SchemeSession}, Scope: access.RightOwner, PersonOnly: true, RecentAuth: httpwire.RecentFullSignIn},
	}); err != nil {
		return nil, fmt.Errorf("signin: %w", err)
	}
	if s.set, err = wire.New(wire.Config{
		App: appName, Title: appName, ReadRight: access.RightSettings, Logger: log, Pages: pages, Sealer: cmp.Or(seal, new(sealed.Sealer)),
		Rules:    account.Rules{SetupTokenRequired: codeNeeded(older), KeyPrefix: "manade_"},
		Sections: []settings.Definition{s.Reach.Definition()}, Rows: []settingsapi.Row{s.Reach.Row()}, Landed: s.Reach.Apply,
		Named: func(wire.Address) {
			select {
			case s.renamed <- struct{}{}:
			default: // Follow reads these names too
			}
		},
	}); err != nil {
		return nil, fmt.Errorf("signin: %w", err)
	}
	return s, nil
}

// Part is their part of the people's file.
func (s *Settings) Part() sqlitestore.Part { return s.set.Part() }

func (s *Settings) file() (*sqlitestore.DB, error) {
	if db := s.db.Load(); db != nil {
		return db, nil
	}
	return nil, errors.New("signin: the file of the people is not open")
}

// names are the address that people open manade by, and the further ones it answers to.
func (s *Settings) names(ctx context.Context) (address, further []string, err error) {
	db, err := s.file()
	if err != nil {
		return nil, nil, err
	}
	err = db.Read(ctx, func(ctx context.Context, tx *sqlitestore.Tx) error {
		at, e := s.set.Address(ctx, tx)
		if at.Address != "" {
			address = []string{string(at.Address)}
		}
		for _, a := range at.Aliases {
			further = append(further, string(a))
		}
		return e
	})
	return address, further, err
}

// Address is where people open manade, "" while nobody has given it a name.
func (s *Settings) Address(ctx context.Context) string {
	if at, _, err := s.names(ctx); err == nil && len(at) > 0 {
		return at[0]
	}
	return ""
}

// SetAddress saves the address for the command on the server, and answers what that takes
// from people.
func (s *Settings) SetAddress(ctx context.Context, people *account.Service, to string) (account.RulesImpact, error) {
	return s.set.SetAddress(ctx, people, to)
}

// Adapter are the calls of these settings, and of own.
func (s *Settings) Adapter(people *account.Service, own settingsapi.Set) (*httpwire.Adapter, error) {
	return s.set.Adapter(people, own)
}

// Close ends the sending of mails. Whoever still waits for one asks again.
func (s *Settings) Close(ctx context.Context) error { return s.set.Shutdown(ctx) }

// Stored are all sections as their file holds them.
func (s *Settings) Stored() *settings.Settings { return s.set.Settings() }

// ConditionCodes are what Conditions can name. What accesswire says of a login service is not
// among them, since manade has none.
func ConditionCodes() health.Codes {
	return append(settings.ConditionCodes(), slices.DeleteFunc(accesswire.ConditionCodes(), func(c health.Code) bool { return c.Name != "mail_failing" })...)
}

// Conditions are the sections with a stored value that this version does not take, and a mail
// server that takes no mail.
func (s *Settings) Conditions(ctx context.Context) ([]health.Condition, error) {
	return s.set.Conditions(ctx)
}

// Follow has the ports go by names that no page waits for, those of the first setup and of
// the command on the server, until ctx ends.
func (s *Settings) Follow(ctx context.Context) error {
	var again <-chan time.Time
	for {
		select {
		case <-ctx.Done():
			return nil
		case <-s.renamed:
		case <-again:
		}
		again = nil
		if err := s.Reach.Apply(ctx); err != nil && ctx.Err() == nil {
			s.log.Error("signin.names.unchanged", "detail", "manade answers to the names from before, and tries again in a minute", "error", err)
			again = time.After(time.Minute)
		}
	}
}
