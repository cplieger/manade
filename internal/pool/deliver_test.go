package pool

import (
	"strings"
	"testing"
	"time"

	"github.com/cplieger/manade/internal/hostapi"
)

// A host is sent its section when it holds another or none, never the one it
// runs or holds pending, unless it refused another since.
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
		"it refused an earlier one":  {func(f *fakeHost) { f.section, f.refused = "another", "earlier" }, 1},
		"it runs it, refused since":  {func(f *fakeHost) { f.refused = "earlier" }, 1},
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
	r.hosts[0].set(func(f *fakeHost) { f.delivery = hostapi.ErrStarting })
	b := r.small()
	r.assign(b, 1, 0)
	r.pass()
	r.pass()
	if n := len(r.hosts[0].running()); n != 0 {
		t.Fatalf("%d runners on a host without its settings", n)
	}
	r.hosts[0].set(func(f *fakeHost) { f.delivery, f.delivered = nil, nil })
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

// A refusal can have been the network's or GitHub's fault, so the section is
// sent again, and what the log says of it, it says once.
func TestARefusedSectionIsSentAgainAfterAWhile(t *testing.T) {
	t.Parallel()
	r := newRig(t, oneHost())
	refusal := &hostapi.SectionRefusedError{Errors: []hostapi.SectionProblem{{Path: "hosts[default].dns", Message: "no resolver answers"}}}
	r.hosts[0].set(func(f *fakeHost) { f.section, f.refused, f.delivery = "", sectionHash(1), refusal })
	sent := func() int { return len(r.hosts[0].deliveries()) }
	r.pass() // what this control plane has not sent itself it sends at once
	r.pass()
	if n := sent(); n != 1 {
		t.Fatalf("%d deliveries, want 1", n)
	}
	r.now = r.now.Add(refusedAgain - time.Second)
	r.pass()
	if n := sent(); n != 1 {
		t.Errorf("%d deliveries before the wait is over, want 1", n)
	}
	r.now = r.now.Add(time.Second)
	r.pass()
	if n := sent(); n != 2 {
		t.Errorf("%d deliveries once the wait is over, want 2", n)
	}
	if n := strings.Count(r.log.String(), "refuses its settings"); n != 1 {
		t.Errorf("the log tells the refusal %d times, want once", n)
	}
}
