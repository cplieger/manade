package main

import (
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// hostSide are the packages of the host API's two ends below the control
// plane: they name no forge, so another forge's agent changes none of them.
var hostSide = []string{"internal/hostapi", "internal/host", "internal/jobspec"}

// forgeTerms are the forge's own names the host side never holds, matched
// case-insensitively anywhere in a file: the runner agent's one-time
// configuration and its variables.
var forgeTerms = []string{"jit", "actions_runner"}

func TestTheHostSideNamesNoForge(t *testing.T) {
	root := filepath.Join("..", "..")
	files := 0
	for _, dir := range hostSide {
		err := filepath.WalkDir(filepath.Join(root, dir), func(p string, d fs.DirEntry, err error) error {
			if err != nil || d.IsDir() || filepath.Ext(p) != ".go" {
				return err
			}
			b, err := os.ReadFile(p)
			if err != nil {
				return err
			}
			files++
			text := strings.ToLower(string(b))
			for _, term := range forgeTerms {
				if before, _, found := strings.Cut(text, term); found {
					t.Errorf("%s:%d names %q", p, strings.Count(before, "\n")+1, term)
				}
			}
			return nil
		})
		if err != nil {
			t.Fatal(err)
		}
	}
	if files < 3 {
		t.Fatalf("read %d files under %v, want the host side's sources", files, hostSide)
	}
}
