package store

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/cplieger/go/filesafe"
)

// A folder that every user of the server can get at is told, one that a group can is
// somebody's choice, and one that is not there has nobody.
func TestWhoCanGetAtTheFolders(t *testing.T) {
	s := newStore(t)
	folder, kept := filepath.Join(s.dir, Folder), filepath.Join(s.dir, backups)
	for _, x := range []struct {
		what, folder string
		path         string
		mode         os.FileMode
		known, all   bool
	}{
		{"a new one", FolderStore, folder, 0o700, false, false},
		{"one for a group", FolderStore, folder, 0o750, true, false},
		{"one for all", FolderStore, folder, 0o755, true, true},
		{"none", FolderBackups, folder, 0o700, false, false},
		{"what holds them, for all to read", FolderData, s.dir, 0o755, false, false},
		{"what holds them, for a group to write", FolderData, s.dir, 0o770, true, false},
		{"what holds them, for all to write", FolderData, s.dir, 0o777, true, true},
		{"what holds them, for all to add to", FolderData, s.dir, 0o777 | os.ModeSticky, false, false},
		{"what holds them", FolderData, s.dir, 0o700, false, false},
	} {
		if err := os.Chmod(x.path, x.mode); err != nil {
			t.Fatal(err)
		}
		if r := s.Reach()[x.folder]; (r != nil) != x.known || r.Anyone() != x.all {
			t.Errorf("%s is reached by %v, want somebody %v and anyone %v", x.what, r, x.known, x.all)
		}
	}
	if err := os.Symlink(folder, kept); err != nil {
		t.Fatal(err)
	}
	if r := s.Reach()[FolderBackups]; r == nil || r.Kind != filesafe.ReachUnproven {
		t.Errorf("a link is reached by %v, want that nobody can tell", r)
	}
}
