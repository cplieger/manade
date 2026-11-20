package main

import (
	"os"
	"path"
	"path/filepath"
	"strings"
	"testing"

	"github.com/cplieger/manade/internal/docker"
	"github.com/cplieger/manade/internal/github"
	"github.com/cplieger/manade/internal/hostapi"
)

// TestEveryRunnerImageDeclaresItsAgent reads each shipped runner image's
// Dockerfile for the labels the host's image check requires.
func TestEveryRunnerImageDeclaresItsAgent(t *testing.T) {
	dockerfiles, err := filepath.Glob(filepath.Join("..", "..", "images", "*", "Dockerfile"))
	if err != nil {
		t.Fatal(err)
	}
	runners := 0
	for _, f := range dockerfiles {
		labels := dockerfileLabels(t, f)
		name, ok := labels[docker.LabelRunnerImage]
		if !ok || name == "host" {
			continue
		}
		runners++
		t.Run(name, func(t *testing.T) {
			kind := labels[docker.LabelAgentKind]
			if err := hostapi.CheckAgentKind(kind); err != nil {
				t.Errorf("%s: %s: %v", f, docker.LabelAgentKind, err)
			}
			if want := (github.JIT{}).Agent().Kind; kind != want {
				t.Errorf("%s: %s = %q, want %q, the agent GitHub's adapter starts", f, docker.LabelAgentKind, kind, want)
			}
			if d := labels[docker.LabelAgentDiagnostics]; !path.IsAbs(d) || path.Clean(d) != d {
				t.Errorf("%s: %s = %q, want an absolute clean path", f, docker.LabelAgentDiagnostics, d)
			}
		})
	}
	if runners != 4 {
		t.Errorf("found %d runner images, want base, build, browser and docker", runners)
	}
}

// dockerfileLabels reads every LABEL key=value pair of a Dockerfile.
func dockerfileLabels(t *testing.T, file string) map[string]string {
	t.Helper()
	b, err := os.ReadFile(file)
	if err != nil {
		t.Fatal(err)
	}
	out := map[string]string{}
	for line := range strings.Lines(string(b)) {
		rest, ok := strings.CutPrefix(strings.TrimSpace(line), "LABEL ")
		if !ok {
			continue
		}
		for kv := range strings.FieldsSeq(rest) {
			if k, v, ok := strings.Cut(kv, "="); ok {
				out[k] = v
			}
		}
	}
	return out
}
