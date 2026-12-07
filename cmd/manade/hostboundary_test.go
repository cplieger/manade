package main

import (
	"bytes"
	"os/exec"
	"strings"
	"testing"
)

// forgeNeutral are the packages behind the forge boundary's contract side:
// none may depend on GitHub's adapter or its client library.
var forgeNeutral = []string{
	"./internal/store/...", "./internal/settings", "./internal/config",
	"./internal/hostapi/...", "./internal/hostlink", "./internal/host/...", "./internal/jobspec",
	"./internal/egress", "./internal/docker",
}

// forgeOnly are the import paths only the forge's own adapter may reach.
var forgeOnly = []string{
	"github.com/cplieger/manade/internal/github",
	"github.com/actions/scaleset",
}

func TestTheForgeNeutralPackagesImportNoForge(t *testing.T) {
	args := append([]string{"list", "-deps", "-test", "-f", "{{.ImportPath}}"}, forgeNeutral...)
	cmd := exec.Command("go", args...)
	cmd.Dir = "../.."
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	out, err := cmd.Output()
	if err != nil {
		t.Fatalf("go list: %v\n%s", err, stderr.Bytes())
	}
	deps := strings.Fields(string(out))
	if len(deps) < len(forgeNeutral) {
		t.Fatalf("go list named %d packages, want at least the forge-neutral ones", len(deps))
	}
	for _, d := range deps {
		for _, f := range forgeOnly {
			if d == f || strings.HasPrefix(d, f+"/") {
				t.Errorf("a forge-neutral package depends on %s", d)
			}
		}
	}
}
