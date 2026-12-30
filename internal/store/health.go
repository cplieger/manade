package store

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"time"

	"github.com/cplieger/go/core/filesafe"
	"github.com/cplieger/go/sqlitestore"
)

// writeLease is how long the disk may refuse the store's saves before it reads
// unhealthy, so one failed save that the next one clears is no fault; a test seam.
var writeLease = 2 * time.Minute

// Healthy reports false once the disk has refused the saves of manade's own rows for
// longer than writeLease, with none done since.
func (s *Store) Healthy() bool {
	st, _ := s.db.State(context.Background()) // what it counts is there whatever the file says
	return st.FailingSince.IsZero() || time.Since(st.FailingSince) <= writeLease
}

// Files answers how each file of the store is, by its name. Of one that cannot be read it
// still has what was counted since it was opened.
func (s *Store) Files(ctx context.Context) (out map[string]sqlitestore.State, err error) {
	out = map[string]sqlitestore.State{}
	for name, db := range map[string]*sqlitestore.DB{file: s.db, accountsFile: s.people} {
		if db == nil {
			continue
		}
		st, e := db.State(ctx)
		out[name], err = st, errors.Join(err, e)
	}
	return out, err
}

// The folders as Reach names them: DATA_DIR, and the one in it that holds the store.
const (
	folderData  = "data"
	folderStore = "store"
)

// Reach answers for each folder who besides manade's own user can get at it, nil for
// nobody. DATA_DIR may be read by others, since the store's folder may not, but whoever
// writes in it can put another folder in the place of that one. Both lie where the store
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
	r, err := filesafe.CheckDataDir(filepath.Join(s.dir, Folder))
	if err != nil {
		r = unknown
	}
	out[folderStore] = r
	return out
}
