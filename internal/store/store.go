// Package store is the control plane's database in DATA_DIR/sqlite-live: manade.db,
// and accounts.db for who may use it. Every query of manade stands in this package.
package store

import (
	"cmp"
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"path/filepath"
	"strings"
	"time"

	"github.com/cplieger/access/accessdb"
	"github.com/cplieger/go/sqlitestore"
	"github.com/cplieger/go/storewire/settingsapi"
	"github.com/cplieger/manade/internal/settings"
	"github.com/cplieger/manade/internal/signin"
)

// Folder is the store's folder under DATA_DIR. It holds nothing else, and a
// backup of the machine leaves it out.
const Folder = "sqlite-live"

const (
	// File is the file of manade's own rows.
	File = "manade"
	// AccountsFile is the file of who may use manade.
	AccountsFile = "accounts"
	// backups is the folder of the backups under DATA_DIR.
	backups = "backups"
)

// ErrClosed reports a call on a closed store. A writer on its own schedule
// reads it as a skipped write.
var ErrClosed = sqlitestore.ErrClosed

// Options configures Open.
type Options struct {
	// Log is slog.Default() when nil.
	Log *slog.Logger
	// Build is the running build, named when a file is refused.
	Build string
	// KeyFile is what a first start makes after the store, so without one it says that a
	// store is lost.
	KeyFile string
	// Place is where somebody mounts other folders for the backups. One of manade in them
	// says that a store is lost, too.
	Place string
	// SignIn are the settings of the sign-in, whose part the file of the people has. Nil is
	// for new ones, which Store.SignIn answers.
	SignIn *signin.Settings
}

// complete fills in what a caller has left out.
func (o *Options) complete() (err error) {
	if o.SignIn == nil {
		o.SignIn, err = signin.NewSettings(nil, nil, o.Log)
	}
	return err
}

// Store is the open database.
type Store struct {
	// dir is DATA_DIR.
	dir string
	set *sqlitestore.Set
	// db is nil, and why in fault, where only its own file does not open: the owner signs
	// in without it, to bring a backup back.
	db    *sqlitestore.DB
	fault error
	// people is nil, and why in noPeople, where only their file does not open: the
	// jobs run without it.
	people   *sqlitestore.DB
	noPeople error
	settings *settings.Sections
	signIn   *signin.Settings
}

// Open opens the store under dataDir. It makes a new one only where nothing of one is
// left: a missing file beside others of it is sqlitestore.ErrMissing, and a backup or a key
// without a store is sqlitestore.ErrLost. An error leaves the files as they were. Where one
// file alone does not open there is a Store all the same, and Fault or People says why.
func Open(ctx context.Context, dataDir string, o Options) (*Store, error) {
	sections, err := settings.NewSections()
	if e := errors.Join(err, o.complete()); e != nil {
		return nil, e
	}
	c := configOf(dataDir, &o, sections)
	set, err := sqlitestore.Open(ctx, c)
	if missing := err; errors.Is(err, sqlitestore.ErrMissing) {
		if set, err = sqlitestore.Create(ctx, c); errors.Is(err, sqlitestore.ErrExists) { // something of a store is still there
			err = missing
		} else if err == nil {
			c.Logger.Info("store.files.created", "folder", c.Dir)
		}
	}
	if errors.Is(err, sqlitestore.ErrLost) {
		at, _ := sqlitestore.Left(ctx, c) // with an error it has what could be read
		err = fmt.Errorf("%w: %s", err, strings.Join(at, ", "))
	}
	if err != nil {
		return nil, err
	}
	s := &Store{set: set, settings: sections, signIn: o.SignIn, dir: dataDir}
	if s.db, err = set.DB(File); err != nil {
		s.fault = fault{err}
	}
	s.people, s.noPeople = set.DB(AccountsFile)
	if s.fault != nil && s.noPeople != nil {
		return nil, &openError{error: errors.Join(s.fault, set.Close(ctx)), accounts: s.noPeople}
	}
	return s, nil
}

// openError is the one of manade's own rows where neither file opens.
type openError struct {
	error
	accounts error
}

func (e *openError) Unwrap() error { return e.error }

// Unopened answers what of err, the answer of Open, is about that file.
func Unopened(err error, file string) error {
	if e, both := errors.AsType[*openError](err); both && file == AccountsFile {
		return e.accounts
	}
	return err
}

// signs are what a lost store has left outside of its own folder.
func (o *Options) signs() (all []string) {
	if o.KeyFile != "" {
		all = append(all, o.KeyFile)
	}
	if o.Place != "" {
		all = append(all, filepath.Join(o.Place, File+"-*.db"), filepath.Join(o.Place, "*", File+"-*.db"))
	}
	return all
}

func configOf(dataDir string, o *Options, sections *settings.Sections) sqlitestore.Config {
	return sqlitestore.Config{
		Dir: filepath.Join(dataDir, Folder), Version: cmp.Or(o.Build, "unstamped"), Logger: cmp.Or(o.Log, slog.Default()), Signs: o.signs(),
		Files: []sqlitestore.File{
			{Name: AccountsFile, Parts: []sqlitestore.Part{accessdb.Part(), signin.Part, o.SignIn.Part()}},
			{Name: File, Parts: []sqlitestore.Part{sections.Part(), settingsapi.Part(), part}},
		},
	}
}

// closeWait is how long Close waits for saves and reads to end.
const closeWait = 30 * time.Second

// Close waits for every save and read, then closes the store for good.
func (s *Store) Close() error {
	ctx, cancel := context.WithTimeout(context.Background(), closeWait)
	defer cancel()
	return errors.Join(s.signIn.Close(ctx), s.set.Close(ctx))
}

// Stopped is closed once nobody knows whether a save is on the disk. Every
// call fails from then on, and only a new start helps.
func (s *Store) Stopped() <-chan struct{} {
	if s.db == nil {
		return nil
	}
	return s.db.Stopped()
}

// Fault answers why the file of manade's own rows is not open, nil while it is. Every read
// and save of them answers it.
func (s *Store) Fault() error { return s.fault }

// fault is ErrClosed too, since a call has an answer for that and not for each reason, such
// as a file that manade may not read.
type fault struct{ error }

func (fault) Is(target error) bool { return target == ErrClosed }

func (f fault) Unwrap() error { return f.error }

// People answers the file of who may use manade, or why it is not open.
func (s *Store) People() (*sqlitestore.DB, error) { return s.people, s.noPeople }

// DB answers the file of manade's own rows, for the calls over its settings, nil with a Fault.
func (s *Store) DB() *sqlitestore.DB { return s.db }

// Sections answers the settings as the file holds them.
func (s *Store) Sections() *settings.Sections { return s.settings }

// SignIn answers the settings of the sign-in.
func (s *Store) SignIn() *signin.Settings { return s.signIn }

// PeopleStopped is Stopped of the file of who may use manade.
func (s *Store) PeopleStopped() <-chan struct{} {
	if s.people == nil {
		return nil
	}
	return s.people.Stopped()
}

// tx is one transaction with the context of its queries.
type tx struct {
	ctx context.Context
	*sqlitestore.Tx
}

// change runs a statement and answers how many rows it changed.
func (t tx) change(query string, args ...any) (int64, error) {
	res, err := t.ExecContext(t.ctx, query, args...)
	if err != nil {
		return 0, err
	}
	return res.RowsAffected()
}

func (t tx) exec(query string, args ...any) error {
	_, err := t.change(query, args...)
	return err
}

// The lists of the history, as a save says that one has changed ([sqlitestore.DB.OnSaved]).
const (
	ListRuns       = "runs"
	ListJournal    = "journal"
	ListHostEvents = "host_events"
	ListHostTests  = "host_tests"
	ListBroken     = "broken_runners"
)

// moved says that the save changes list.
func (t tx) moved(list string) error {
	_, err := t.Changed(t.ctx, list)
	return err
}

func (s *Store) read(ctx context.Context, fn func(tx) error) error {
	if s.fault != nil {
		return s.fault
	}
	return s.db.Read(ctx, func(ctx context.Context, t *sqlitestore.Tx) error { return fn(tx{ctx: ctx, Tx: t}) })
}

func (s *Store) save(ctx context.Context, fn func(tx) error) error {
	if s.fault != nil {
		return s.fault
	}
	return s.db.Save(ctx, func(ctx context.Context, t *sqlitestore.Tx) error { return fn(tx{ctx: ctx, Tx: t}) })
}

// pieces runs the deletion query with args in saves of their own until one
// deletes nothing, so that no other save waits long. Each changes list, "" for none.
func (s *Store) pieces(ctx context.Context, list, query string, args ...any) error {
	for {
		var n int64
		err := s.save(ctx, func(t tx) (err error) {
			if n, err = t.change(query, args...); err != nil || n == 0 || list == "" {
				return err
			}
			return t.moved(list)
		})
		if err != nil || n == 0 {
			return err
		}
	}
}

// ms is t in whole milliseconds, NULL for the zero time.
func ms(t time.Time) sql.NullInt64 {
	return sql.NullInt64{Int64: t.UnixMilli(), Valid: !t.IsZero()}
}

func timeOf(v sql.NullInt64) time.Time {
	if !v.Valid {
		return time.Time{}
	}
	return time.UnixMilli(v.Int64).UTC()
}

// text is v as JSON.
func text(v any) (string, error) {
	b, err := json.Marshal(v)
	return string(b), err
}
