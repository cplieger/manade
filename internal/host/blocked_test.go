package host

import (
	"fmt"
	"slices"
	"testing"

	"github.com/cplieger/manade/internal/hostapi"
)

// A name the host refused stands beside each runner that had not ended when
// it was asked for, and nowhere else, once that runner has ended.
func TestRefusedNamesStandBesideTheRunnersOfTheirTime(t *testing.T) {
	rt := newRunnersTest(t, nil)
	start := func(name string) {
		t.Helper()
		if _, err := rt.r.accept(t.Context(), request(name, "small")); err != nil {
			t.Fatal(err)
		}
		rt.waitState(t, name, hostapi.StateRunning)
	}
	end := func(name string, want ...string) {
		t.Helper()
		rt.d.exit(name, 1, false)
		if run := rt.waitState(t, name, hostapi.StateExited); !slices.Equal(run.BlockedNames, want) {
			t.Errorf("beside %s: %q, want %q", name, run.BlockedNames, want)
		}
	}
	rt.r.refused("before.example.com")
	start("r1")
	rt.r.refused("registry.npmjs.org")
	rt.r.refused("registry.npmjs.org")
	start("r2")
	if run, _ := rt.listed(t, "r1"); run.BlockedNames != nil {
		t.Errorf("a running runner shows %q", run.BlockedNames)
	}
	rt.r.refused("pypi.org")
	end("r1", "registry.npmjs.org", "pypi.org")
	rt.r.refused(`<b>\032x`)
	end("r2", "pypi.org", hostapi.UnreadableName)
	rt.r.refused("after.example.com")
	if run, _ := rt.listed(t, "r1"); len(run.BlockedNames) != 2 {
		t.Errorf("after its end r1 shows %q", run.BlockedNames)
	}
	if _, err := rt.r.remove(t.Context(), "r1", false); err != nil {
		t.Fatal(err)
	}
	rt.r.mu.Lock()
	defer rt.r.mu.Unlock()
	if _, held := rt.r.blocked["r1"]; held {
		t.Error("a deleted runner's names are still held")
	}
}

func TestRefusedNamesAreTwentyAtMost(t *testing.T) {
	rt := newRunnersTest(t, nil)
	if _, err := rt.r.accept(t.Context(), request("r1", "small")); err != nil {
		t.Fatal(err)
	}
	rt.waitState(t, "r1", hostapi.StateRunning)
	for i := range 100 {
		rt.r.refused(fmt.Sprintf("n%d.example.com", i))
	}
	rt.d.exit("r1", 0, false)
	if run := rt.waitState(t, "r1", hostapi.StateExited); len(run.BlockedNames) != 20 || run.BlockedNames[0] != "n0.example.com" {
		t.Errorf("shows %d names, %q; want the first 20", len(run.BlockedNames), run.BlockedNames)
	}
}
