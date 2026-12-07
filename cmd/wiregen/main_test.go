package main

import (
	"path/filepath"
	"testing"

	"github.com/cplieger/go/wiregen/v3"
	"github.com/cplieger/manade/internal/wirespec"
)

// TestGeneratedFilesFresh fails when a committed table document differs
// from what `go run ./cmd/wiregen` writes now.
func TestGeneratedFilesFresh(t *testing.T) {
	t.Chdir("../..")
	for name, tc := range map[string]struct {
		registry func() (*wiregen.Registry, error)
		document string
	}{
		"host":  {wirespec.Host, wirespec.HostDocument},
		"admin": {wirespec.Admin, wirespec.AdminDocument},
	} {
		t.Run(name, func(t *testing.T) {
			r, err := tc.registry()
			if err != nil {
				t.Fatal(err)
			}
			drift, err := r.Check(t.Context(), options(t.TempDir(), tc.document)...)
			if err != nil {
				t.Fatal(err)
			}
			for _, d := range drift {
				if filepath.Base(d.File) == filepath.Base(tc.document) {
					t.Errorf("%s; run go run ./cmd/wiregen and commit the result", d)
				}
			}
		})
	}
}
