package store

import (
	"context"
	"database/sql"
	"errors"
	"strings"
	"time"

	"github.com/cplieger/forgeapi/v3/creds"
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
	// Credential is the key it was read with. Binding is that one's when the reading
	// began, and Taken is Store.Taken then: what comes back once the key has another
	// text or is gone, or somebody has handed the account over, is not saved.
	Credential     string
	Binding, Taken int64
	// Missing are the rights the App lacks there, "administration:write".
	Missing []string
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
	return sqlitestore.All(t.ctx, t, credential, `select `+keyColumns+` from connections order by name, key`)
}

// Credential answers the key named key.
func (s *Store) Credential(ctx context.Context, key string) (c Credential, found bool, err error) {
	err = s.read(ctx, func(t tx) error {
		c, found, err = sqlitestore.One(t.ctx, t, credential, `select `+keyColumns+` from connections where key = ?`, key)
		return err
	})
	return c, found, err
}

// PutCredential saves c in the place of the one with its key.
func (s *Store) PutCredential(ctx context.Context, c *Credential) error {
	return s.save(ctx, func(t tx) error { return putCredential(t, c) })
}

func putCredential(t tx, c *Credential) error {
	return t.exec(`insert into connections(key, name, kind, binding, sealed_text, problem) values(?, ?, ?, ?, nullif(?, ''), ?)
		on conflict(key) do update set name = excluded.name, kind = excluded.kind, binding = excluded.binding, sealed_text = excluded.sealed_text, problem = excluded.problem`,
		c.Key, c.Name, c.Kind, c.Binding, c.Sealed, c.Problem)
}

// ResealCredential writes the text of the key named key where it still has
// binding, and reports whether it has.
func (s *Store) ResealCredential(ctx context.Context, key string, binding int64, text string) (found bool, err error) {
	err = s.save(ctx, func(t tx) (err error) {
		var n int64
		n, err = t.change(`update connections set sealed_text = ? where key = ? and binding = ?`, text, key, binding)
		found = n > 0
		return err
	})
	return found, err
}

// SaveConnection saves the key c in the place of the one with its name in the store,
// which has to have the binding expected, 0 for none, and reports whether it had. One
// without a text keeps the saved one.
func (s *Store) SaveConnection(ctx context.Context, by *Actor, c *Credential, expected int64) (ok bool, err error) {
	err = s.save(ctx, func(t tx) error {
		now, _, fault := sqlitestore.One(t.ctx, t, credential, `select `+keyColumns+` from connections where key = ?`, c.Key)
		if ok = fault == nil && now.Binding == expected; !ok {
			return fault
		}
		line := journalConnection(t, by, actionConnectionSaved, c.Key, c.Name)
		if c.Sealed == "" {
			return errors.Join(line, t.exec(`update connections set name = ? where key = ?`, c.Name, c.Key))
		}
		// What another text reached says nothing of this one.
		return errors.Join(line, putCredential(t, c), t.exec(`delete from reached where credential = ?`, c.Key))
	})
	return ok && err == nil, err
}

// RemoveConnection removes the key named key, which has to have the binding expected,
// and reports whether it had or was gone already. The accounts it served stay with no
// key, for the next that reaches them to go on with.
func (s *Store) RemoveConnection(ctx context.Context, by *Actor, key string, expected int64) (ok bool, err error) {
	err = s.save(ctx, func(t tx) error {
		now, found, fault := sqlitestore.One(t.ctx, t, credential, `select `+keyColumns+` from connections where key = ?`, key)
		if ok = fault == nil && (!found || now.Binding == expected); !ok || !found {
			return fault
		}
		return errors.Join(
			t.exec(`update accounts set credential = '' where credential = ?`, key),
			t.exec(`delete from reached where credential = ?`, key),
			t.exec(`delete from connections where key = ?`, key),
			journalConnection(t, by, actionConnectionRemoved, key, now.Name),
		)
	})
	return ok && err == nil, err
}

// The problems of a key that the store itself knows of.
const (
	// ProblemOthers is a key all of whose accounts have another key.
	ProblemOthers = "accounts_have_a_key"
	// ProblemNoText is a key whose text is not here, as after a backup or a file of settings.
	ProblemNoText = "reconnect"
)

// GiveConnections answers the keys for GitHub as a file of settings has them.
func GiveConnections(ctx context.Context, t *sqlitestore.Tx) ([]map[string]any, error) {
	return sqlitestore.All(ctx, t, func(rows *sql.Rows) (map[string]any, error) {
		var key, name, kind string
		err := rows.Scan(&key, &name, &kind)
		return map[string]any{"key": key, "name": name, "kind": kind}, err
	}, `select key, name, kind from connections order by key`)
}

// TakeConnections takes the keys for GitHub that a file of settings has, for by: their Key,
// Name and Kind. A new one waits for its text. One that is here keeps its text and takes the
// name, but stays as it is where the file has one of the other kind. One that the file lacks
// stays too, since no file brings a text back.
func (s *Store) TakeConnections(ctx context.Context, st *sqlitestore.Tx, by *Actor, keys []Credential) error {
	t := tx{ctx: ctx, Tx: st}
	for i := range keys {
		k := &keys[i]
		n, err := t.change(`insert into connections(key, name, kind, binding, problem) values(?, ?, ?, ?, ?)
			on conflict(key) do update set name = excluded.name, kind = excluded.kind
			where (name <> excluded.name or kind <> excluded.kind) and (kind = excluded.kind or sealed_text is null)`, k.Key, k.Name, k.Kind, creds.NewBinding(), ProblemNoText)
		if err == nil && n > 0 {
			err = journalConnection(t, by, actionConnectionSaved, k.Key, k.Name)
		}
		if err != nil {
			return err
		}
	}
	return nil
}

// HasConnection reports whether there is a key for GitHub with its text.
func HasConnection(ctx context.Context, t *sqlitestore.Tx) (bool, error) {
	return exists(ctx, t, `select exists(select 1 from connections where sealed_text is not null)`)
}

// HasHost reports whether a machine has joined.
func HasHost(ctx context.Context, t *sqlitestore.Tx) (bool, error) {
	return exists(ctx, t, `select exists(select 1 from hosts)`)
}

func exists(ctx context.Context, t *sqlitestore.Tx, query string) (is bool, err error) {
	err = t.QueryRowContext(ctx, query).Scan(&is)
	return is, err
}

// journalConnection writes the line of an act on the key named key: name is what people
// call the key, or the account it took.
func journalConnection(t tx, by *Actor, action, key, name string) error {
	return write(t, &JournalEntry{At: now(), Actor: *by, Action: action, Subject: key, Outcome: outcomeDone, Facts: map[string]string{"name": name}})
}

// NoteCredential records why the key named key cannot be read, where it still has
// binding.
func (s *Store) NoteCredential(ctx context.Context, key string, binding int64, problem string) error {
	return s.save(ctx, func(t tx) error {
		_, err := noteProblem(t, key, binding, problem)
		return err
	})
}

// NoteReached records what a whole reading of the key named key found beside its own
// accounts, where it still has binding: why it serves nobody, "" where it does, and the
// accounts that it reaches too though another key serves them.
func (s *Store) NoteReached(ctx context.Context, key string, binding int64, problem string, also []Account) error {
	return s.save(ctx, func(t tx) error {
		now, err := noteProblem(t, key, binding, problem)
		if err != nil || !now {
			return err
		}
		if err := t.exec(`delete from reached where credential = ?`, key); err != nil {
			return err
		}
		for i := range also {
			a := &also[i]
			if err := t.exec(`insert into reached(credential, account, name, organization, missing, problem) select ?, ?, ?, ?, ?, ?
				where not exists (select 1 from accounts where number = ? and credential = ?)`,
				key, a.ID, a.Name, a.Organization, strings.Join(a.Missing, " "), a.Problem, a.ID, key); err != nil {
				return err
			}
		}
		return nil
	})
}

func noteProblem(t tx, key string, binding int64, problem string) (now bool, err error) {
	if now, err = has(t, key, binding); err != nil || !now {
		return false, err
	}
	if problem == ProblemOthers {
		_, given, err := sqlitestore.One(t.ctx, t, one, `select 1 from accounts where credential = ? and problem = '' limit 1`, key)
		if err != nil {
			return false, err
		}
		if given { // since it was read
			problem = ""
		}
	}
	return true, t.exec(`update connections set problem = ? where key = ? and problem <> ?`, problem, key, problem)
}

// has reports whether key is there with binding.
func has(t tx, key string, binding int64) (bool, error) {
	_, found, err := sqlitestore.One(t.ctx, t, one, `select 1 from connections where key = ? and binding = ?`, key, binding)
	return found, err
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
		var missing string
		err = rows.Scan(&a.ID, &a.Credential, &a.Name, &a.Organization, &a.Groups, &a.Installation, &at, &missing, &a.Problem)
		a.ReadAt, a.Missing = timeOf(at), rights(missing)
		return a, err
	}, `select number, credential, name, organization, groups, installation, read_at, missing, problem from accounts order by name, number`)
}

// rights is the list that a column holds with spaces between, nil for an empty one.
func rights(column string) []string {
	if column == "" {
		return nil
	}
	return strings.Fields(column)
}

func repositories(ctx context.Context, q sqlitestore.Queryer) ([]serving.Repository, error) {
	return sqlitestore.All(ctx, q, func(rows *sql.Rows) (r serving.Repository, err error) {
		err = rows.Scan(&r.ID, &r.Account, &r.Name, &r.Private, &r.Archived)
		return r, err
	}, `select number, account, name, private, archived from repositories order by number`)
}

// GitHub is what the store knows of GitHub at one moment, with the settings.
type GitHub struct {
	Settings *settings.State
	// Born tells each entry of the settings from another one that had its name before.
	Born         map[Entry]string
	Credentials  []Credential
	Accounts     []Account
	Repositories []serving.Repository
	Serves       []serving.Row
}

// GitHub answers all of it from one read.
func (s *Store) GitHub(ctx context.Context) (g GitHub, err error) {
	err = s.read(ctx, func(t tx) error {
		g, err = s.gitHub(t)
		return err
	})
	return g, err
}

func (s *Store) gitHub(t tx) (g GitHub, err error) {
	if g.Settings, err = s.settings.Read(t.ctx, t); err != nil {
		return g, err
	}
	if g.Credentials, err = credentials(t); err != nil {
		return g, err
	}
	if g.Accounts, err = accounts(t); err != nil {
		return g, err
	}
	if g.Repositories, err = repositories(t.ctx, t); err != nil {
		return g, err
	}
	if g.Born, err = texts(t, `select path, born from entries`); err != nil {
		return g, err
	}
	g.Serves, err = serves(t.ctx, t)
	return g, err
}

// others reports whether account number has another key than key: an account has
// one, and keeps it while the store holds that key.
func others(t tx, number int64, key string) (bool, error) {
	_, found, err := sqlitestore.One(t.ctx, t, one,
		`select 1 from accounts join connections on connections.key = accounts.credential where accounts.number = ? and accounts.credential <> ?`, number, key)
	return found, err
}

// one is the row of a question whether there is any.
func one(rows *sql.Rows) (n int, err error) {
	err = rows.Scan(&n)
	return n, err
}

// NoteAccount records why a, which a key names, cannot be read now. What was
// read of it before stays. It changes nothing and reports false where the
// account has another key, or the key another text.
func (s *Store) NoteAccount(ctx context.Context, a *Account) (own bool, err error) {
	return s.own(ctx, a, func(t tx) error { return errors.Join(putAccount(t, a, time.Time{}), s.serveNow(t)) })
}

// putAccount saves a as its key's, read whole at the time read, zero for one that was
// not, whose way to be served stays what it was, with the rights that this lacks.
func putAccount(t tx, a *Account, read time.Time) error {
	return errors.Join(
		t.exec(`insert into accounts(number, credential, name, organization, groups, installation, read_at, taken, missing, problem) values(?, ?, ?, ?, ?, ?, ?, 0, ?, ?)
			on conflict(number) do update set credential = excluded.credential, name = excluded.name, organization = excluded.organization,
				groups = iif(excluded.read_at is null, groups, excluded.groups), installation = excluded.installation, read_at = coalesce(excluded.read_at, read_at), missing = iif(excluded.read_at is null, missing, excluded.missing), problem = excluded.problem`,
			a.ID, a.Credential, a.Name, a.Organization, a.Groups, a.Installation, ms(read), strings.Join(a.Missing, " "), a.Problem),
		t.exec(`delete from reached where credential = ? and account = ?`, a.Credential, a.ID),
	)
}

// Taken answers a number that grows each time somebody hands an account over.
func (s *Store) Taken(ctx context.Context) (n int64, err error) {
	err = s.read(ctx, func(t tx) error {
		n, err = taken(t)
		return err
	})
	return n, err
}

func taken(t tx) (n int64, err error) {
	err = t.QueryRowContext(t.ctx, `select coalesce(max(taken), 0) from accounts`).Scan(&n)
	return n, err
}

// own runs save where a's key has the account or no key has it, and still has the text
// that a was read with, and reports that. A reading that began before the account was
// handed over last saves nothing.
func (s *Store) own(ctx context.Context, a *Account, save func(tx) error) (own bool, err error) {
	err = s.save(ctx, func(t tx) error {
		now, fault := has(t, a.Credential, a.Binding)
		other := false
		if fault == nil && now {
			other, fault = others(t, a.ID, a.Credential)
		}
		if own = fault == nil && now && !other; !own {
			return fault
		}
		_, late, fault := sqlitestore.One(t.ctx, t, one, `select 1 from accounts where number = ? and taken > ?`, a.ID, a.Taken)
		if fault != nil || late {
			return fault
		}
		return save(t)
	})
	return own && err == nil, err
}

// SaveReading saves one whole reading of a in the place of the one before, and
// with it whom the pool serves then. a.Problem is why there is nothing in it.
// Readings are saved one after another as they were made, so a repository that
// moved is the account's that was read last. It saves nothing and reports false
// where the account has another key, or the key another text.
func (s *Store) SaveReading(ctx context.Context, a *Account, repos []serving.Repository) (own bool, err error) {
	return s.own(ctx, a, func(t tx) error { return s.saveReading(t, a, repos) })
}

func (s *Store) saveReading(t tx, a *Account, repos []serving.Repository) error {
	if err := errors.Join(putAccount(t, a, a.ReadAt), t.exec(`delete from repositories where account = ?`, a.ID)); err != nil {
		return err
	}
	for _, r := range repos {
		if err := t.exec(`insert into repositories(number, account, name, private, archived) values(?, ?, ?, ?, ?)
			on conflict(number) do update set account = excluded.account, name = excluded.name, private = excluded.private, archived = excluded.archived`,
			r.ID, a.ID, r.Name, r.Private, r.Archived); err != nil {
			return err
		}
	}
	return s.serveNow(t)
}

// TakeAccount is SaveReading for an account that another key may serve: a's key serves
// it from now on, and the other one, where it still works, reaches it too. It reports
// false where a's key has another text or is gone.
func (s *Store) TakeAccount(ctx context.Context, by *Actor, a *Account, repos []serving.Repository) (ok bool, err error) {
	err = s.save(ctx, func(t tx) (err error) {
		if ok, err = has(t, a.Credential, a.Binding); err != nil || !ok {
			return err
		}
		n, err := taken(t)
		if err != nil {
			return err
		}
		return errors.Join(
			t.exec(`insert into reached(credential, account, name, organization, missing, problem)
				select connections.key, number, accounts.name, organization, missing, '' from accounts join connections on connections.key = accounts.credential
				where number = ? and connections.key <> ? and accounts.problem = '' and connections.problem = ''
				on conflict do nothing`, a.ID, a.Credential),
			s.saveReading(t, a, repos),
			t.exec(`update accounts set taken = ? where number = ?`, n+1, a.ID),
			t.exec(`update connections set problem = '' where key = ?`, a.Credential),
			journalConnection(t, by, actionAccountTaken, a.Credential, a.Name),
		)
	})
	return ok && err == nil, err
}

func reached(t tx) ([]Account, error) {
	return sqlitestore.All(t.ctx, t, func(rows *sql.Rows) (a Account, err error) {
		var missing string
		err = rows.Scan(&a.Credential, &a.ID, &a.Name, &a.Organization, &missing, &a.Problem)
		a.Missing = rights(missing)
		return a, err
	}, `select credential, account, name, organization, missing, problem from reached order by credential, name, account`)
}

// Connections is every key for GitHub with what it reaches, at one moment.
type Connections struct {
	Credentials []Credential
	// Accounts are served by their Credential, and Also are reached by theirs and
	// served by another.
	Accounts, Also []Account
}

// Connections answers all of it from one read.
func (s *Store) Connections(ctx context.Context) (c Connections, err error) {
	err = s.read(ctx, func(t tx) error {
		if c.Credentials, err = credentials(t); err != nil {
			return err
		}
		if c.Accounts, err = accounts(t); err != nil {
			return err
		}
		c.Also, err = reached(t)
		return err
	})
	return c, err
}
