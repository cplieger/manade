package store

import (
	"context"
	"database/sql"
	"time"

	"github.com/cplieger/go/sqlitestore"
	"github.com/cplieger/manade/internal/serving"
	"github.com/cplieger/manade/internal/settings"
)

// Credential is a key for GitHub. Its text is sealed, and empty where the row
// came out of a backup, which holds none.
type Credential struct {
	// Key names the row for good.
	Key, Name string
	// Kind is CredentialApp or CredentialToken.
	Kind string
	// Sealed is the text, sealed, and Binding draws anew with each new text.
	Sealed string
	// Problem is a code that says why the key reaches nothing, "" for none.
	Problem string
	Binding int64
}

// The credential kinds.
const (
	CredentialApp   = "app"
	CredentialToken = "token"
)

// Account is a person or an organization at GitHub as last read.
type Account struct {
	// ReadAt is when its last whole reading began, zero before one.
	ReadAt time.Time
	// Credential is the key it was read with.
	Credential string
	// Problem is a code that says why it cannot be read, "" for none.
	Problem string
	serving.Account
}

const keyColumns = `key, name, kind, binding, coalesce(sealed_text, ''), problem`

func credential(rows *sql.Rows) (c Credential, err error) {
	err = rows.Scan(&c.Key, &c.Name, &c.Kind, &c.Binding, &c.Sealed, &c.Problem)
	return c, err
}

// Credentials answers every key, by name.
func (s *Store) Credentials(ctx context.Context) (out []Credential, err error) {
	err = s.read(ctx, func(t tx) error {
		out, err = credentials(t)
		return err
	})
	return out, err
}

func credentials(t tx) ([]Credential, error) {
	return sqlitestore.All(t.ctx, t, credential, `select `+keyColumns+` from credentials order by name, key`)
}

// Credential answers the key named key.
func (s *Store) Credential(ctx context.Context, key string) (c Credential, found bool, err error) {
	err = s.read(ctx, func(t tx) error {
		c, found, err = sqlitestore.One(t.ctx, t, credential, `select `+keyColumns+` from credentials where key = ?`, key)
		return err
	})
	return c, found, err
}

// PutCredential saves c in the place of the one with its key.
func (s *Store) PutCredential(ctx context.Context, c *Credential) error {
	return s.save(ctx, func(t tx) error {
		return t.exec(`insert into credentials(key, name, kind, binding, sealed_text, problem) values(?, ?, ?, ?, nullif(?, ''), ?)
			on conflict(key) do update set name = excluded.name, kind = excluded.kind, binding = excluded.binding, sealed_text = excluded.sealed_text, problem = excluded.problem`,
			c.Key, c.Name, c.Kind, c.Binding, c.Sealed, c.Problem)
	})
}

// ResealCredential writes the text of the key named key where it still has
// binding, and reports whether it has.
func (s *Store) ResealCredential(ctx context.Context, key string, binding int64, text string) (found bool, err error) {
	err = s.save(ctx, func(t tx) (err error) {
		var n int64
		n, err = t.change(`update credentials set sealed_text = ? where key = ? and binding = ?`, text, key, binding)
		found = n > 0
		return err
	})
	return found, err
}

// DropCredential removes the key named key. What it reached stays, for a new key
// of the same accounts to go on with.
func (s *Store) DropCredential(ctx context.Context, key string) error {
	return s.save(ctx, func(t tx) error { return t.exec(`delete from credentials where key = ?`, key) })
}

// NoteCredential records why the key named key reaches nothing, "" for a key
// that works.
func (s *Store) NoteCredential(ctx context.Context, key, problem string) error {
	return s.save(ctx, func(t tx) error {
		return t.exec(`update credentials set problem = ? where key = ? and problem <> ?`, problem, key, problem)
	})
}

// Accounts answers every account a key reached, by name.
func (s *Store) Accounts(ctx context.Context) (out []Account, err error) {
	err = s.read(ctx, func(t tx) error {
		out, err = accounts(t)
		return err
	})
	return out, err
}

func accounts(t tx) ([]Account, error) {
	return sqlitestore.All(t.ctx, t, func(rows *sql.Rows) (a Account, err error) {
		var at sql.NullInt64
		err = rows.Scan(&a.ID, &a.Credential, &a.Name, &a.Organization, &a.Installation, &at, &a.Problem)
		a.ReadAt = timeOf(at)
		return a, err
	}, `select number, credential, name, organization, installation, read_at, problem from accounts order by name, number`)
}

func repositories(ctx context.Context, q sqlitestore.Queryer) ([]serving.Repository, error) {
	return sqlitestore.All(ctx, q, func(rows *sql.Rows) (r serving.Repository, err error) {
		err = rows.Scan(&r.ID, &r.Account, &r.Name, &r.Private)
		return r, err
	}, `select number, account, name, private from repositories order by number`)
}

// GitHub is what the store knows of GitHub at one moment, with the settings.
type GitHub struct {
	Settings     *settings.State
	Credentials  []Credential
	Accounts     []Account
	Repositories []serving.Repository
	Serves       []serving.Row
}

// GitHub answers all of it from one read.
func (s *Store) GitHub(ctx context.Context) (g GitHub, err error) {
	err = s.read(ctx, func(t tx) (err error) {
		if g.Settings, err = s.settings.Read(t.ctx, t); err != nil {
			return err
		}
		if g.Credentials, err = credentials(t); err != nil {
			return err
		}
		if g.Accounts, err = accounts(t); err != nil {
			return err
		}
		if g.Repositories, err = repositories(t.ctx, t); err != nil {
			return err
		}
		g.Serves, err = serves(t.ctx, t)
		return err
	})
	return g, err
}

// others reports whether account number has another key than key: an account has
// one, and keeps it while the store holds that key.
func others(t tx, number int64, key string) (bool, error) {
	_, found, err := sqlitestore.One(t.ctx, t, one,
		`select 1 from accounts join credentials on credentials.key = accounts.credential where accounts.number = ? and accounts.credential <> ?`, number, key)
	return found, err
}

// one is the row of a question whether there is any.
func one(rows *sql.Rows) (n int, err error) {
	err = rows.Scan(&n)
	return n, err
}

// NoteAccount records why a, which a key names, cannot be read now. What was
// read of it before stays. It changes nothing and reports false where the
// account has another key.
func (s *Store) NoteAccount(ctx context.Context, a *Account) (own bool, err error) {
	return s.own(ctx, a, func(t tx) error {
		return t.exec(`insert into accounts(number, credential, name, organization, installation, problem) values(?, ?, ?, ?, ?, ?)
			on conflict(number) do update set credential = excluded.credential, name = excluded.name, organization = excluded.organization,
				installation = excluded.installation, problem = excluded.problem`,
			a.ID, a.Credential, a.Name, a.Organization, a.Installation, a.Problem)
	})
}

// own runs save where a's key has the account or no key has it, and reports
// whether it did.
func (s *Store) own(ctx context.Context, a *Account, save func(tx) error) (own bool, err error) {
	err = s.save(ctx, func(t tx) error {
		other, fault := others(t, a.ID, a.Credential)
		if own = fault == nil && !other; !own {
			return fault
		}
		return save(t)
	})
	return own && err == nil, err
}

// SaveReading saves one whole reading of a in the place of the one before, and
// with it whom the pool serves then.
// Readings are saved one after another as they were made, so a repository that
// moved is the account's that was read last. It saves nothing and reports false
// where the account has another key.
func (s *Store) SaveReading(ctx context.Context, a *Account, repos []serving.Repository) (own bool, err error) {
	return s.own(ctx, a, func(t tx) error {
		if err := t.exec(`insert into accounts(number, credential, name, organization, installation, read_at, problem) values(?, ?, ?, ?, ?, ?, '')
			on conflict(number) do update set credential = excluded.credential, name = excluded.name, organization = excluded.organization,
				installation = excluded.installation, read_at = excluded.read_at, problem = ''`,
			a.ID, a.Credential, a.Name, a.Organization, a.Installation, ms(a.ReadAt)); err != nil {
			return err
		}
		if err := t.exec(`delete from repositories where account = ?`, a.ID); err != nil {
			return err
		}
		for _, r := range repos {
			if err := t.exec(`insert into repositories(number, account, name, private) values(?, ?, ?, ?)
				on conflict(number) do update set account = excluded.account, name = excluded.name, private = excluded.private`,
				r.ID, a.ID, r.Name, r.Private); err != nil {
				return err
			}
		}
		return s.serveNow(t)
	})
}
