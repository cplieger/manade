package store

import (
	"os"
	"path/filepath"
	"testing"
)

// A folder that every user of the server can get at is told, and one that a group can is
// somebody's choice.
func TestWhoCanGetAtTheFolders(t *testing.T) {
	s := newStore(t)
	folder := filepath.Join(s.dir, Folder)
	for _, x := range []struct {
		what, folder string
		path         string
		mode         os.FileMode
		known, all   bool
	}{
		{"a new one", FolderStore, folder, 0o700, false, false},
		{"one for a group", FolderStore, folder, 0o750, true, false},
		{"one for all", FolderStore, folder, 0o755, true, true},
		{"what holds it, for all to read", FolderData, s.dir, 0o755, false, false},
		{"what holds it, for a group to write", FolderData, s.dir, 0o770, false, false},
		{"what holds it, for all to write", FolderData, s.dir, 0o777, true, true},
		{"what holds it, for all to add to", FolderData, s.dir, 0o777 | os.ModeSticky, false, false},
		{"what holds it", FolderData, s.dir, 0o700, false, false},
	} {
		if err := os.Chmod(x.path, x.mode); err != nil {
			t.Fatal(err)
		}
		if r := s.Reach()[x.folder]; (r != nil) != x.known || r.Anyone() != x.all {
			t.Errorf("%s is reached by %v, want somebody %v and anyone %v", x.what, r, x.known, x.all)
		}
	}
	gone := &Store{dir: filepath.Join(t.TempDir(), "gone")}
	if r := gone.Reach(); !r[FolderData].Anyone() || !r[FolderStore].Anyone() {
		t.Errorf("folders that nobody can judge are reached by %v, want anyone", r)
	}
}
