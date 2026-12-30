// Package store is the control plane's database in DATA_DIR/sqlite-live: manade.db,
// and accounts.db for who may use it. Every query of manade stands in this package.
package store

import (
	"cmp"
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"io/fs"
	"log/slog"
	"os"
	"path/filepath"
	"time"

	"github.com/cplieger/access/accessdb"
	"github.com/cplieger/go/sqlitestore"
	"github.com/cplieger/manade/internal/settings"
	"github.com/cplieger/manade/internal/signin"
)

// Folder is the store's folder under DATA_DIR. It holds nothing else, and a
// backup of the machine leaves it out.
const Folder = "sqlite-live"

const (
	file         = "manade"
	accountsFile = "accounts"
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
}

// Store is the open database.
type Store struct {
	// dir is DATA_DIR.
	dir string
	set *sqlitestore.Set
	db  *sqlitestore.DB
	// people is nil, and why in noPeople, where only their file does not open: the
	// jobs run without it.
	people   *sqlitestore.DB
	noPeople error
	settings *settings.Sections
	writes   writes
}

// Open opens the store under dataDir. It makes a new one only where nothing of
// one is left and no backup lies: otherwise a missing file is a loss, and the
// error is sqlitestore.ErrMissing. An error leaves the files as they were.
func Open(ctx context.Context, dataDir string, o Options) (*Store, error) {
	sections, err := settings.NewSections()
	if err != nil {
		return nil, err
	}
	c := configOf(dataDir, &o, sections)
	set, err := sqlitestore.Open(ctx, c)
	if errors.Is(err, sqlitestore.ErrMissing) {
		set, err = first(ctx, &c, filepath.Join(dataDir, backups), err)
	}
	if err != nil {
		return nil, err
	}
	db, err := set.DB(file)
	if err != nil {
		return nil, errors.Join(err, set.Close(ctx))
	}
	s := &Store{set: set, db: db, settings: sections, dir: dataDir}
	s.people, s.noPeople = set.DB(accountsFile)
	return s, nil
}

func configOf(dataDir string, o *Options, sections *settings.Sections) sqlitestore.Config {
	return sqlitestore.Config{
		Dir: filepath.Join(dataDir, Folder), Version: cmp.Or(o.Build, "unstamped"), Logger: cmp.Or(o.Log, slog.Default()),
		Files: []sqlitestore.File{
			{Name: accountsFile, Parts: []sqlitestore.Part{accessdb.Part(), signin.Part}},
			{Name: file, Parts: []sqlitestore.Part{sections.Part(), part}},
		},
	}
}

// first makes the store of a first start; missing is why it did not open.
func first(ctx context.Context, c *sqlitestore.Config, backups string, missing error) (*sqlitestore.Set, error) {
	switch kept, err := os.ReadDir(backups); {
	case err != nil && !errors.Is(err, fs.ErrNotExist):
		return nil, err
	case len(kept) > 0:
		return nil, missing
	}
	set, err := sqlitestore.Create(ctx, *c)
	switch {
	case errors.Is(err, sqlitestore.ErrExists): // something of a store is still there
		return nil, missing
	case err == nil:
		c.Logger.Info("A new store was made", "folder", c.Dir)
	}
	return set, err
}

// closeWait is how long Close waits for saves and reads to end.
const closeWait = 30 * time.Second

// Close waits for every save and read, then closes the store for good.
func (s *Store) Close() error {
	ctx, cancel := context.WithTimeout(context.Background(), closeWait)
	defer cancel()
	return s.set.Close(ctx)
}

// Stopped is closed once nobody knows whether a save is on the disk. Every
// call fails from then on, and only a new start helps.
func (s *Store) Stopped() <-chan struct{} { return s.db.Stopped() }

// People answers the file of who may use manade, or why it is not open.
func (s *Store) People() (*sqlitestore.DB, error) { return s.people, s.noPeople }

// DB answers the file of manade's own rows, for the calls over its settings.
func (s *Store) DB() *sqlitestore.DB { return s.db }

// Sections answers the settings as the file holds them.
func (s *Store) Sections() *settings.Sections { return s.settings }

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
	// wrote is set once a statement has changed a row.
	wrote *bool
}

// change runs a statement and answers how many rows it changed.
func (t tx) change(query string, args ...any) (int64, error) {
	res, err := t.ExecContext(t.ctx, query, args...)
	if err != nil {
		return 0, err
	}
	n, err := res.RowsAffected()
	if n > 0 {
		*t.wrote = true
	}
	return n, err
}

func (t tx) exec(query string, args ...any) error {
	_, err := t.change(query, args...)
	return err
}

// The lists of the history, as a save says that one has changed ([sqlitestore.DB.OnSaved]).
const (
	ListRuns    = "runs"
	ListJournal = "journal"
)

// moved says that the save changes list.
func (t tx) moved(list string) error {
	_, err := t.Changed(t.ctx, list)
	return err
}

func (s *Store) read(ctx context.Context, fn func(tx) error) error {
	return s.db.Read(ctx, func(ctx context.Context, t *sqlitestore.Tx) error { return fn(tx{ctx: ctx, Tx: t}) })
}

// save runs fn in one save and records how it ended. One that changed nothing
// says nothing about the disk, nor does one that fn refused.
func (s *Store) save(ctx context.Context, fn func(tx) error) error {
	wrote, refused := false, false
	err := s.db.Save(ctx, func(ctx context.Context, t *sqlitestore.Tx) error {
		err := fn(tx{ctx: ctx, Tx: t, wrote: &wrote})
		if err != nil {
			// A transaction is dead once a statement of it has failed.
			_, dead := t.ExecContext(context.WithoutCancel(ctx), `select 1`)
			refused = dead == nil
		}
		return err
	})
	if !refused && (err != nil || wrote) {
		s.writes.note(err, time.Now())
	}
	return err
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
