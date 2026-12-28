package main

import (
	"bytes"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

// allowedModules is the dependency rule: beyond the standard library and the
// firstPartyPrefixes modules, the module links only these. A first-party
// library's entries are the modules it brings, each commented with it.
var allowedModules = []string{
	"github.com/VictoriaMetrics/metrics",   // apptest
	"github.com/VictoriaMetrics/metricsql", // apptest
	"github.com/actions/scaleset",
	"github.com/golang-jwt/jwt/v5", // actions/scaleset
	"github.com/google/uuid",       // actions/scaleset
	"github.com/valyala/fastrand",  // apptest
	"github.com/valyala/histogram", // apptest
	"go.yaml.in/yaml/v4",
	"golang.org/x/crypto", "golang.org/x/mod", // wiregen/v3
	"golang.org/x/net", // httpserver/v3, which parses a page shell's HTML
	"golang.org/x/sync",
	"golang.org/x/sys",
	"modernc.org/sqlite", // sqlitestore, and the seven below with it
	"modernc.org/libc",
	"modernc.org/mathutil",
	"modernc.org/memory",
	"github.com/dustin/go-humanize",
	"github.com/mattn/go-isatty",
	"github.com/ncruces/go-strftime",
	"github.com/remyoudompheng/bigfft",
	"golang.org/x/text",  // httpclient/v2's proxy rules, through x/net's httpproxy and idna
	"golang.org/x/tools", // wiregen/v3, which reads the wire types from source
}

// firstPartyPrefixes are the module owners the fleet publishes from; the
// trailing slash keeps a lookalike host such as go.escarcelle.dev.evil out.
var firstPartyPrefixes = []string{"github.com/cplieger/", "go.escarcelle.dev/"}

func allowedModule(mod string) bool {
	for _, prefix := range firstPartyPrefixes {
		if strings.HasPrefix(mod, prefix) {
			return true
		}
	}
	return slices.Contains(allowedModules, mod)
}

func TestAllowedModule(t *testing.T) {
	for mod, want := range map[string]bool{
		"github.com/cplieger/go/jsonx": true,
		"go.escarcelle.dev/x":          true,
		"go.escarcelle.dev.evil/x":     false,
		"github.com/cplieger-evil/x":   false,
		"modernc.org/sqlite":           true,
		"modernc.org/sqlite-evil":      false,
	} {
		if got := allowedModule(mod); got != want {
			t.Errorf("allowedModule(%q) = %v, want %v", mod, got, want)
		}
	}
}

func TestNoThirdPartyModuleBeyondTheAllowedSet(t *testing.T) {
	gomod, err := exec.CommandContext(t.Context(), "go", "env", "GOMOD").Output()
	if err != nil {
		t.Fatalf("go env GOMOD: %v", err)
	}
	// The integration tag adds the imports of the integration tests' files.
	list := exec.CommandContext(t.Context(), "go", "list", "-deps", "-test", "-tags", "integration",
		"-f", "{{with .Module}}{{.Path}}{{end}}", "./...")
	list.Dir = filepath.Dir(strings.TrimSpace(string(gomod)))
	var stderr bytes.Buffer
	list.Stderr = &stderr
	out, err := list.Output()
	if err != nil {
		t.Fatalf("go list in %s: %v\n%s", list.Dir, err, stderr.Bytes())
	}
	mods := strings.Fields(string(out))
	if !slices.Contains(mods, "github.com/cplieger/manade") {
		t.Fatalf("go list in %s named no package of github.com/cplieger/manade:\n%s", list.Dir, out)
	}
	var extra []string
	for _, mod := range mods {
		if !allowedModule(mod) && !slices.Contains(extra, mod) {
			extra = append(extra, mod)
		}
	}
	if len(extra) > 0 {
		slices.Sort(extra)
		t.Errorf("go list -deps -test -tags integration ./... names modules outside the dependency rule: %s (allowed beyond %s: %s)",
			strings.Join(extra, ", "), strings.Join(firstPartyPrefixes, ", "), strings.Join(allowedModules, ", "))
	}
}
