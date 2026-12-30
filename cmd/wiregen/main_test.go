package main

import (
	"bytes"
	"os"
	"path/filepath"
	"testing"

	"github.com/cplieger/manade/internal/wirespec"
)

// The check of the generated files at GitHub looks at names with .gen. alone, so this test
// is what holds the documents to the tables.
func TestTheDocumentsAreThoseOfTheTables(t *testing.T) {
	root := t.TempDir()
	if err := os.Mkdir(filepath.Join(root, "docs"), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := run(root); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{
		wirespec.ProductDocument, wirespec.ProductReferenceHTML, wirespec.ProductReferenceMD,
		wirespec.HostDocument, wirespec.HostReferenceHTML, wirespec.HostReferenceMD,
	} {
		want, err1 := os.ReadFile(filepath.Join(root, name))
		got, err2 := os.ReadFile(filepath.Join("..", "..", name))
		if err1 != nil || err2 != nil || !bytes.Equal(got, want) {
			t.Errorf("%s is not what its table says (%v, %v): run go run ./cmd/wiregen", name, err1, err2)
		}
	}
}
