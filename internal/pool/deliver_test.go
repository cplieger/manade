package pool

import (
	"testing"

	"github.com/cplieger/manade/internal/hostapi"
)

// A host is sent its section when it holds another or none, and never the one
// it runs, holds pending or refuses.
func TestAHostIsSentItsSection(t *testing.T) {
	t.Parallel()
	for name, tc := range map[string]struct {
		set  func(f *fakeHost)
		want int
	}{
		"it runs it":                 {func(*fakeHost) {}, 0},
		"it waits for its first":     {func(f *fakeHost) { f.notUp, f.section = hostapi.ErrWaitingForSection, "" }, 1},
		"it runs another":            {func(f *fakeHost) { f.section = "another" }, 1},
		"it holds it pending":        {func(f *fakeHost) { f.section, f.pending = "another", sectionHash(1) }, 0},
		"it runs it, another waits":  {func(f *fakeHost) { f.pending = "another" }, 1},
		"it refuses it":              {func(f *fakeHost) { f.section, f.refused = "another", sectionHash(1) }, 0},
		"it refused an earlier one":  {func(f *fakeHost) { f.section, f.refused = "another", "earlier" }, 1},
		"it is starting on another":  {func(f *fakeHost) { f.section, f.notUp, f.delivery = "", hostapi.ErrStarting, hostapi.ErrStarting }, 2},
		"it is applying another":     {func(f *fakeHost) { f.section, f.delivery = "another", hostapi.ErrApplying }, 2},
		"its connection is cut then": {func(f *fakeHost) { f.section, f.delivery = "another", errCut }, 2},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			r := quietRig(t, oneHost())
			r.hosts[0].set(tc.set)
			r.pass()
			r.pass()
			if n := len(r.hosts[0].deliveries()); n != tc.want {
				t.Errorf("%d deliveries in two passes, want %d", n, tc.want)
			}
		})
	}
}

// A host that waits for its first section serves once it has been sent it.
func TestAHostServesOnceItHasItsSection(t *testing.T) {
	t.Parallel()
	r := quietRig(t, oneHost())
	r.hosts[0].set(func(f *fakeHost) { f.notUp, f.section = hostapi.ErrWaitingForSection, "" })
	b := r.small()
	r.assign(b, 1, 0)
	r.pass()
	if got := r.hosts[0].deliveries(); len(got) != 1 || got[0].Revision != 1 || string(got[0].Settings) != `"section-1"` {
		t.Fatalf("deliveries = %+v, want revision 1's section", got)
	}
	r.pass()
	r.pass()
	if n := len(r.hosts[0].running()); n != 1 {
		t.Errorf("%d runners after the host has its settings, want the job's", n)
	}
}
