package store

import (
	"context"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"sync"
	"time"

	"github.com/cplieger/go/core/filesafe"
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

// The folders as Reach names them: DATA_DIR, and those in it that hold the store and its
// backups.
const (
	folderData    = "data"
	folderStore   = "store"
	folderBackups = "backups"
)

// Reach answers for each folder who besides manade's own user can get at it, nil for
// nobody. DATA_DIR may be read by others, since the store's folder may not, but whoever
// writes in it can put another folder in the place of that one. All lie where the store
// does, so a look at them waits for nothing that the store does not wait for.
func (s *Store) Reach() map[string]*filesafe.Reach {
	unknown := &filesafe.Reach{Kind: filesafe.ReachUnproven}
	out := map[string]*filesafe.Reach{folderData: nil}
	switch fi, err := os.Stat(s.dir); {
	case err != nil:
		out[folderData] = unknown
	case fi.Mode()&0o002 != 0 && fi.Mode()&os.ModeSticky == 0:
		out[folderData] = &filesafe.Reach{Kind: filesafe.ReachDir, Principals: filesafe.PrincipalOtherBits}
	}
	for name, folder := range map[string]string{folderStore: Folder, folderBackups: backups} {
		r, err := filesafe.CheckDataDir(filepath.Join(s.dir, folder))
		switch {
		case name == folderBackups && errors.Is(err, fs.ErrNotExist): // none was made yet
			r = nil
		case err != nil:
			r = unknown
		}
		out[name] = r
	}
	return out
}
