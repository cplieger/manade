// Package store is the control plane's bolttable file, DATA_DIR/manade.db:
// every namespace it keeps on one handle, which holds the file's lock for
// the store's life and refuses a file whose stored contract this build does
// not meet.
package store

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"io/fs"
	"log/slog"
	"os"
	"path/filepath"
	"time"

	"github.com/cplieger/bolttable/v2"
)

// File is the store's name under DATA_DIR.
const File = "manade.db"

// part is the store's part name, which bolttable's closed errors carry.
const part = "product"

// closeWait bounds Close's wait for the calls in flight.
const closeWait = 30 * time.Second

// ErrClosed reports a call on a store whose file is not open: before Open,
// after a failed Open or Close. A writer on its own schedule reads it as a
// skipped write.
var ErrClosed = errors.New("store: the file is not open")

// withFaults is a test seam over the open's options.
var withFaults = func(o bolttable.Options) bolttable.Options { return o }

// Options configures New.
type Options struct {
	// Log is slog.Default() when nil.
	Log *slog.Logger
	// Build is the running build, recorded in the file at its creation.
	Build string
}

// Store is the file's one handle.
type Store struct {
	// live is nil until Open builds it.
	live *bolttable.Live
	lock *bolttable.Lock
	path string
	// dir is the directory holding the file.
	dir  string
	opts bolttable.Options
}

// New takes the lock of the file at path and holds it until Close; it
// opens nothing. Another holder of the lock fails it with an error matching
// bolttable.ErrLocked.
func New(path string, o Options) (*Store, error) {
	lock, err := bolttable.TryLockPath(path)
	if err != nil {
		return nil, fmt.Errorf("store: %w", err)
	}
	opts := withFaults(bolttable.Options{Logger: cmp.Or(o.Log, slog.Default()), Name: part, Build: o.Build, Lock: lock})
	return &Store{opts: opts, lock: lock, path: path, dir: filepath.Dir(path)}, nil
}

// Open opens the file, creating it when absent. A file whose stored
// contract this build does not meet is refused and left as it was;
// bolttable.OutageClass classes every failure, after which the store stays
// closed.
func (s *Store) Open() error {
	if err := s.open(context.Background()); err != nil {
		return fmt.Errorf("store: %w", err)
	}
	return nil
}

func (s *Store) open(ctx context.Context) error {
	if s.live != nil {
		return s.live.Open(ctx)
	}
	if _, err := os.Lstat(s.path); errors.Is(err, fs.ErrNotExist) {
		db, err := bolttable.Create(ctx, s.path, schema, s.opts, nil)
		if err != nil {
			return err
		}
		if err := closeWithin(db.Close); err != nil {
			return err
		}
	}
	live, err := bolttable.NewLive(ctx, s.path, schema, s.opts)
	if err != nil {
		return err
	}
	s.live = live
	return live.Open(ctx)
}

// Close closes the file and releases its lock; it is final.
func (s *Store) Close() error {
	var err error
	if s.live != nil {
		err = closeWithin(s.live.Close)
	}
	return errors.Join(err, s.lock.Release())
}

// closeWithin runs a close whose drain closeWait bounds.
func closeWithin(closeFn func(context.Context) error) error {
	ctx, cancel := context.WithTimeout(context.Background(), closeWait)
	defer cancel()
	return closeFn(ctx)
}

// handle answers the open's handle, ErrClosed before one is built.
func (s *Store) handle() (*bolttable.Live, error) {
	if s.live == nil {
		return nil, ErrClosed
	}
	return s.live, nil
}

// view runs fn in one read transaction.
func (s *Store) view(ctx context.Context, fn func(*bolttable.ReadTx) error) error {
	live, err := s.handle()
	if err != nil {
		return err
	}
	return closedAs(live.View(ctx, fn))
}

// closedAs translates bolttable's closed handle to ErrClosed.
func closedAs(err error) error {
	if errors.Is(err, bolttable.ErrClosed) {
		return fmt.Errorf("%w: %w", ErrClosed, err)
	}
	return err
}
