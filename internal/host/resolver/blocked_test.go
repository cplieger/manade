package resolver

import (
	"fmt"
	"slices"
	"testing"
	"testing/synctest"
	"time"
)

func TestBlockedNamesWhileARunnerRan(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		var b Blocked
		start := time.Now()
		at := func(d time.Duration) time.Time { return start.Add(d) }
		b.add("before.example.com", at(0))
		b.add("registry.npmjs.org", at(2*time.Minute))
		b.add("pypi.org", at(3*time.Minute))
		b.add("registry.npmjs.org", at(4*time.Minute))
		b.add("<script>.example.com", at(5*time.Minute))
		b.add(`a\032b`, at(6*time.Minute))
		b.add("after.example.com", at(9*time.Minute))
		if got, want := b.During(at(time.Minute), at(8*time.Minute), 20), []string{"registry.npmjs.org", "pypi.org", UnreadableName}; !slices.Equal(got, want) {
			t.Errorf("During = %q, want %q", got, want)
		}
		if got, want := b.During(at(time.Minute), at(8*time.Minute), 1), []string{"registry.npmjs.org"}; !slices.Equal(got, want) {
			t.Errorf("During, one at most = %q, want %q", got, want)
		}
		time.Sleep(25 * time.Hour)
		if got := b.During(start, at(8*time.Minute), 20); len(got) != 0 {
			t.Errorf("a day later During = %q, want none", got)
		}
	})
}

// A job that asks for endless names pushes out the oldest and grows nothing.
func TestBlockedIsBounded(t *testing.T) {
	var b Blocked
	start := time.Now()
	for i := range blockedMax + 50 {
		b.add(fmt.Sprintf("n%d.example.com", i), start.Add(time.Duration(i)*time.Millisecond))
	}
	got := b.During(start, start.Add(time.Minute), 1000)
	if len(got) != blockedMax || got[0] != "n50.example.com" {
		t.Errorf("held %d names from %q, want the last %d", len(got), got[0], blockedMax)
	}
}
