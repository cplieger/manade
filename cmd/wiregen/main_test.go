package main

import (
	"path/filepath"
	"testing"

	"github.com/cplieger/manade/internal/wirespec"
)

// TestGeneratedFilesFresh fails when the committed host API document
// differs from what `go run ./cmd/wiregen` writes now.
func TestGeneratedFilesFresh(t *testing.T) {
	t.Chdir("../..")
	r, err := wirespec.Host()
	if err != nil {
		t.Fatal(err)
	}
	drift, err := r.Check(t.Context(), options(t.TempDir())...)
	if err != nil {
		t.Fatal(err)
	}
	for _, d := range drift {
		if filepath.Base(d.File) == filepath.Base(wirespec.HostDocument) {
			t.Errorf("%s; run go run ./cmd/wiregen and commit the result", d)
		}
	}
}
