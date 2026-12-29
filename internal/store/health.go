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

// The folders as Reach names them: DATA_DIR, and those in it that hold what manade keeps.
const (
	FolderData    = "data"
	FolderStore   = "store"
	FolderBackups = "backups"
)

// Reach answers for each folder who besides manade's own user can get at it, nil for
// nobody. DATA_DIR may be read by others, since the two in it may not, but whoever writes
// in it or above it can put folders of their own in the place of these.
func (s *Store) Reach() map[string]*filesafe.Reach {
	out := map[string]*filesafe.Reach{FolderData: writers(s.dir)}
	for name, folder := range map[string]string{FolderStore: Folder, FolderBackups: backups} {
		r, err := filesafe.CheckDataDir(filepath.Join(s.dir, folder))
		if err != nil && !errors.Is(err, fs.ErrNotExist) { // one that is not there has nobody
			r = &filesafe.Reach{Kind: filesafe.ReachUnproven}
		}
		out[name] = r
	}
	return out
}

func writers(dir string) *filesafe.Reach {
	err := filesafe.Trust{}.CheckCustody(dir, false)
	if err == nil {
		return nil
	}
	e, ok := errors.AsType[*filesafe.CustodyError](err)
	switch {
	case !ok || e.Principal == 0:
		return &filesafe.Reach{Kind: filesafe.ReachUnproven}
	case e.Mode&0o002 != 0: // it names the first that it finds, such as the group
		return &filesafe.Reach{Kind: filesafe.ReachDir, Principals: filesafe.PrincipalOtherBits}
	}
	return &filesafe.Reach{Kind: filesafe.ReachDir, Principals: e.Principal}
}
