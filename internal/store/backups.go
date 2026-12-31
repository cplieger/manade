package store

import (
	"errors"
	"path/filepath"

	"github.com/cplieger/go/sqlitestore"
	"github.com/cplieger/go/sqlitestore/backup"
	"github.com/cplieger/manade/internal/settings"
)

// BackupConfig is what the backups of the store under dataDir are made with and brought
// back by, in the control plane and in the command on the server.
func BackupConfig(dataDir string, o *Options) (backup.Config, error) {
	sections, err := settings.NewSections()
	if err = errors.Join(err, o.complete()); err != nil {
		return backup.Config{}, err
	}
	return backup.Config{Store: configOf(dataDir, o, sections), App: File, Dir: filepath.Join(dataDir, backups), Logger: o.Log}, nil
}

// Set answers both files, for their backups.
func (s *Store) Set() *sqlitestore.Set { return s.set }
