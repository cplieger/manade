package store

import (
	"os"
	"path/filepath"
	"testing"
)

// A folder that every user of the server can read is told, one that a group can is
// somebody's choice, and one that is not there has nobody.
func TestWhoCanGetAtTheFolders(t *testing.T) {
	s := newStore(t)
	if r := s.Reach(); r[FolderStore] != nil || r[FolderBackups] != nil || len(r) != 2 {
		t.Errorf("a new store is reached by %v, want nobody", r)
	}
	folder, kept := filepath.Join(s.dir, Folder), filepath.Join(s.dir, backups)
	if err := os.Chmod(folder, 0o750); err != nil {
		t.Fatal(err)
	}
	if r := s.Reach()[FolderStore]; r == nil || r.Anyone() {
		t.Errorf("a folder for a group is reached by %v, want the group alone", r)
	}
	if err := os.Chmod(folder, 0o755); err != nil { //nolint:gosec // G302: what the test is about
		t.Fatal(err)
	}
	if r := s.Reach()[FolderStore]; !r.Anyone() {
		t.Errorf("a folder for all is reached by %v", r)
	}
	if err := os.Symlink(folder, kept); err != nil {
		t.Fatal(err)
	}
	if r := s.Reach()[FolderBackups]; !r.Anyone() {
		t.Errorf("a folder that nobody can judge is reached by %v, want anyone", r)
	}
}
