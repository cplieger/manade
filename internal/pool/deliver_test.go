package pool

import (
	"errors"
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
	// Up on other settings and holding its own pending, it still takes none.
	r.hosts[0].set(func(f *fakeHost) { f.notUp, f.section, f.pending = nil, "another", sectionHash(1) })
	r.pass()
	r.pass()
	if n := len(r.hosts[0].running()); n != 0 {
		t.Fatalf("%d runners on a host that runs other settings", n)
	}
	r.hosts[0].set(func(f *fakeHost) { f.section, f.pending, f.delivery, f.delivered = "", "", nil, nil })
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
// sent again. The log tells the refusal once, whether the host refused the
// delivery or took the section and refused it at its boot.
func TestARefusedSectionIsSentAgainAfterAWhile(t *testing.T) {
	t.Parallel()
	for name, judged := range map[string]error{
		"refused as it was delivered": &hostapi.SectionRefusedError{Errors: []hostapi.SectionProblem{{Path: "hosts[default].dns", Message: "no resolver answers"}}},
		"refused at the boot":         nil,
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			r := newRig(t, oneHost())
			var answer error
			refuse := func(f *fakeHost) { f.section, f.refused, f.delivery = "", sectionHash(1), answer }
			sentAfter := func(d time.Duration) int {
				r.now = r.now.Add(d)
				r.hosts[0].set(refuse)
				r.pass()
				return len(r.hosts[0].deliveries())
			}
			// What this control plane has not sent itself it sends at once.
			for i, tc := range []struct {
				after  time.Duration
				answer error
				want   int
			}{
				{0, judged, 1},
				{0, judged, 1},
				{refusedAgain - time.Second, judged, 1},
				{time.Second, hostapi.ErrStarting, 2}, // judged nothing, so it is asked again
				{0, errors.New("the body was cut"), 3},
				{0, judged, 4},
				{0, judged, 4},
			} {
				answer = tc.answer
				if n := sentAfter(tc.after); n != tc.want {
					t.Errorf("pass %d: %d deliveries, want %d", i+1, n, tc.want)
				}
			}
			if n := strings.Count(r.log.String(), "pool.host_settings.refused"); n != 1 {
				t.Errorf("the log tells the refusal %d times, want once", n)
			}
		})
	}
}
