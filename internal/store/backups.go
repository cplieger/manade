package store

import (
	"errors"
	"path/filepath"

	"github.com/cplieger/go/sqlitestore"
	"github.com/cplieger/go/sqlitestore/backup"
	storedsettings "github.com/cplieger/go/sqlitestore/settings"
	"github.com/cplieger/manade/internal/settings"
)

// BackupConfig is what the backups of the store under dataDir are made with and brought
// back by, in the control plane and in the command on the server.
func BackupConfig(dataDir string, o *Options) (backup.Config, error) {
	sections, err := settings.NewSections()
	if e := errors.Join(err, o.complete()); e != nil {
		return backup.Config{}, e
	}
	return backup.Config{Store: configOf(dataDir, o, sections), App: File, Dir: filepath.Join(dataDir, backups), Settings: map[string]*storedsettings.Settings{File: sections.All, AccountsFile: o.SignIn.Stored()}, Logger: o.Log}, nil
}

// Set answers both files, for their backups.
func (s *Store) Set() *sqlitestore.Set { return s.set }
