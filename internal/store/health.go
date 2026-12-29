package store

import (
	"context"
	"errors"
	"io/fs"
	"path/filepath"
	"sync"
	"time"

	"github.com/cplieger/go/filesafe"
	"github.com/cplieger/go/sqlitestore"
)

// writeLease is how long the store's saves may keep failing before it reads
// unhealthy, so one failed save that the next one clears is no fault; a test
// seam.
var writeLease = 2 * time.Minute

// writes is how the saves ended.
type writes struct {
	failing  time.Time
	failures uint64
	mu       sync.Mutex
}

func (w *writes) note(err error, now time.Time) {
	if errors.Is(err, ErrClosed) || errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded) {
		return
	}
	w.mu.Lock()
	defer w.mu.Unlock()
	if err == nil {
		w.failing = time.Time{}
		return
	}
	w.failures++
	if w.failing.IsZero() {
		w.failing = now
	}
}

// Healthy reports false once the store's saves have failed for longer than
// writeLease with none done since.
func (s *Store) Healthy() bool {
	s.writes.mu.Lock()
	defer s.writes.mu.Unlock()
	return s.writes.failing.IsZero() || time.Since(s.writes.failing) <= writeLease
}

// WriteFailures counts the saves that failed since Open.
func (s *Store) WriteFailures() uint64 {
	s.writes.mu.Lock()
	defer s.writes.mu.Unlock()
	return s.writes.failures
}

// Files answers how each file of the store is, by its name.
func (s *Store) Files(ctx context.Context) (map[string]sqlitestore.State, error) {
	out := map[string]sqlitestore.State{}
	for name, db := range map[string]*sqlitestore.DB{file: s.db, accountsFile: s.people} {
		if db == nil {
			continue
		}
		st, err := db.State(ctx)
		if err != nil {
			return nil, err
		}
		out[name] = st
	}
	return out, nil
}

// Space answers the store's size and the room left on its disk, in bytes.
func (s *Store) Space(ctx context.Context) (size, free int64, err error) {
	st, err := s.db.State(ctx)
	return st.Bytes, st.DiskBytes, err
}

// The folders that hold what manade keeps, as Reach names them.
const (
	FolderStore   = "store"
	FolderBackups = "backups"
)

// Reach answers for each folder that holds what manade keeps who besides its own user can
// get at it, nil for nobody. A folder that is not there has none.
func (s *Store) Reach() map[string]*filesafe.Reach {
	out := map[string]*filesafe.Reach{}
	for name, folder := range map[string]string{FolderStore: Folder, FolderBackups: backups} {
		r, err := filesafe.CheckDataDir(filepath.Join(s.dir, folder))
		if err != nil && !errors.Is(err, fs.ErrNotExist) {
			r = &filesafe.Reach{Kind: filesafe.ReachUnproven}
		}
		out[name] = r
	}
	return out
}
