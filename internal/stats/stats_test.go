package stats

import (
	"math"
	"slices"
	"testing"
	"time"

	"github.com/cplieger/go/chartdata/v2"
	"github.com/cplieger/manade/internal/store"
)

func paris(t *testing.T) *time.Location {
	t.Helper()
	l, err := time.LoadLocation("Europe/Paris")
	if err != nil {
		t.Fatal(err)
	}
	return l
}

// A day is one of the calendar, also the one that a change of the clocks makes longer.
func TestADayIsOneOfTheCalendar(t *testing.T) {
	zone := paris(t)
	w := NewWindow(time.Date(2026, 10, 26, 0, 30, 0, 0, zone), zone, 3)
	if want := time.Date(2026, 10, 24, 0, 0, 0, 0, zone); !w.From().Equal(want) {
		t.Errorf("from %v, want %v", w.From(), want)
	}
	for at, want := range map[string]int{
		"2026-10-23T21:59:59Z": -1, "2026-10-23T22:00:00Z": 0, "2026-10-24T21:59:59Z": 0, "2026-10-24T22:00:00Z": 1,
		"2026-10-25T22:59:59Z": 1, "2026-10-25T23:00:00Z": 2, "2026-10-26T22:59:59Z": 2, "2026-10-26T23:00:00Z": -1,
	} {
		end, err := time.Parse(time.RFC3339, at)
		if err != nil {
			t.Fatal(err)
		}
		if got, ok := w.day(end); ok != (want >= 0) || ok && got != want {
			t.Errorf("%s is day %d, %v; want %d", at, got, ok, want)
		}
	}
}

// Where the clocks change at midnight, a day begins at the first moment that has its date.
func TestADayBeginsAtItsFirstMoment(t *testing.T) {
	for name, year := range map[string]int{
		"America/Sao_Paulo": 2018, "America/Havana": 2026, "Asia/Beirut": 2026, "Africa/Cairo": 2026, "America/Santiago": 2026, "Asia/Amman": 2021,
		"Atlantic/Azores": 2026, "Europe/Paris": 2026, "Australia/Lord_Howe": 2026, "UTC": 2026,
	} {
		zone, err := time.LoadLocation(name)
		if err != nil {
			t.Fatal(err)
		}
		for d := 1; d <= 365; d++ {
			noon := time.Date(year, 1, d, 12, 0, 0, 0, zone)
			first := noon
			for at := noon; noon.Sub(at) < 14*time.Hour; at = at.Add(-time.Minute) {
				if at.Day() == noon.Day() {
					first = at
				}
			}
			if got := begin(year, 1, d, zone); !got.Equal(first) {
				t.Errorf("%s: %s begins at %v, want %v", name, noon.Format(time.DateOnly), got, first)
			}
		}
	}
}

func values(s []chartdata.FrameSeries) map[string][]float64 {
	out := map[string][]float64{}
	for _, one := range s {
		for _, v := range one.Values {
			if v == nil {
				out[one.Key] = append(out[one.Key], -1)
			} else {
				out[one.Key] = append(out[one.Key], *v)
			}
		}
	}
	return out
}

func keys(s []chartdata.FrameSeries) (out []string) {
	for _, one := range s {
		out = append(out, one.Key)
	}
	return out
}

// The jobs of a day are counted by what tells them apart, the four with the most by
// themselves, and nothing gets lost.
func TestTheDaysAreCounted(t *testing.T) {
	w := NewWindow(time.Date(2026, 12, 29, 12, 0, 0, 0, time.UTC), time.UTC, 2)
	d := NewDays(w, func(r *store.Run) string { return r.Host })
	add := func(host string, jobs, day int) {
		at := w.starts[day].Add(time.Hour)
		for range jobs {
			d.Add(&store.Run{Host: host, QueuedAt: at, StartedAt: at, EndedAt: at, DurationMS: 1500, WaitMS: 500})
		}
	}
	for host, jobs := range map[string]int{"a": 7, "b": 6, "c": 5, "d": 4} {
		add(host, jobs, 0)
	}
	add("e", 2, 1)
	f, err := d.Frames()
	if err != nil {
		t.Fatal(err)
	}
	if got := keys(f.Jobs.Series); !slices.Equal(got, []string{"a", "b", "c", "d", "e"}) {
		t.Errorf("five machines are %q, want each", got)
	}
	for range 3 { // which never came to a machine
		d.Add(&store.Run{QueuedAt: w.starts[1], EndedAt: w.starts[1], WaitMS: 9000})
	}
	d.Add(&store.Run{Host: "a", EndedAt: w.starts[0].Add(-time.Second)})
	if f, err = d.Frames(); err != nil {
		t.Fatal(err)
	}
	if got := keys(f.Jobs.Series); !slices.Equal(got, []string{"a", "b", "c", "d", others}) {
		t.Errorf("six are %q, want four and the rest", got)
	}
	jobs, seconds := values(f.Jobs.Series), values(f.RunnerTime.Series)
	if !slices.Equal(jobs["a"], []float64{7, 0}) || !slices.Equal(jobs[others], []float64{0, 5}) || !slices.Equal(seconds["a"], []float64{10.5, 0}) || !slices.Equal(seconds[others], []float64{0, 3}) {
		t.Errorf("jobs %v, seconds %v", jobs, seconds)
	}
	if !f.Jobs.Open || len(f.Jobs.X1) != 2 || f.Jobs.X2[1] != float64(w.starts[2].UnixMilli()) {
		t.Errorf("the days %v to %v, open %v", f.Jobs.X1, f.Jobs.X2, f.Jobs.Open)
	}
	if got := values(f.Waited.Series); !slices.Equal(got[median], []float64{0.5, 0.5}) || !slices.Equal(got[p95], []float64{0.5, 0.5}) {
		t.Errorf("waited %v, want nothing of those that got no runner", got)
	}
	if got := values(f.Ran.Series); !slices.Equal(got[median], []float64{1.5, 1.5}) {
		t.Errorf("ran %v, want nothing of the one that never did", got)
	}
}

// With nothing to count there are days, and gaps for their times.
func TestDaysWithoutJobs(t *testing.T) {
	f, err := NewDays(NewWindow(time.Now(), time.UTC, 3650), nil).Frames()
	if err != nil || len(f.Jobs.X1) != 3650 || len(f.Waited.X) != 3650 || f.Waited.Series[0].Values[0] != nil {
		t.Errorf("%d days, %v", len(f.Jobs.X1), err)
	}
}

func TestTheSpreadIsOfNumbersThatWere(t *testing.T) {
	for _, tc := range []struct {
		in   []int64
		want Spread
	}{
		{nil, Spread{}},
		{[]int64{7}, Spread{7, 7}},
		{[]int64{9, 1}, Spread{1, 9}},
		{[]int64{3, 1, 2}, Spread{2, 3}},
		{upTo(20), Spread{10, 19}},
		{upTo(100), Spread{50, 95}},
		{upTo(101), Spread{51, 96}},
	} {
		if got := spread(tc.in); got != tc.want {
			t.Errorf("of %d numbers %+v, want %+v", len(tc.in), got, tc.want)
		}
	}
}

func upTo(n int64) (out []int64) {
	for i := n; i > 0; i-- {
		out = append(out, i)
	}
	return out
}

// The runs of a job are counted together on every branch, and what a machine did not say
// is no zero among what it said.
func TestTheRunsOfAJobAreCountedTogether(t *testing.T) {
	at := time.Now()
	jobs := Jobs{}
	run := func(branch string, change func(*store.Run)) {
		r := &store.Run{Repository: "o/r", WorkflowRef: "o/r/.github/workflows/ci.yaml@" + branch, Job: "test", Profile: "small", Result: "succeeded", QueuedAt: at, StartedAt: at, EndedAt: at, DurationMS: 1000, WaitMS: 100}
		change(r)
		jobs.Add(r, "oom")
	}
	run("refs/heads/dev", func(r *store.Run) { r.Usage = &store.Usage{CPUMS: 3000, RanMS: 1000, PeakMemory: 50} })
	run("refs/pull/1/merge", func(r *store.Run) {
		r.Usage, r.Result, r.Exit, r.WaitMS = &store.Usage{CPUMS: 1000, RanMS: 3000, PeakMemory: 90}, "failed", "oom", 700
	})
	run("refs/heads/dev", func(r *store.Run) { r.Usage, r.DurationMS = &store.Usage{CPUMS: 100, RanMS: 1000}, 0 })
	for range 3 {
		run("refs/heads/dev", func(r *store.Run) { r.Result, r.StartedAt, r.DurationMS, r.WaitMS = "cancelled", time.Time{}, 0, 9000 })
	}
	run("refs/heads/dev", func(r *store.Run) { r.Profile = "big" })
	all := jobs.All()
	i := slices.IndexFunc(all, func(j Job) bool { return j.Profile == "small" })
	if len(all) != 2 || i < 0 {
		t.Fatalf("%+v, want one for each kind", all)
	}
	j := all[i]
	if j.Workflow != "o/r/.github/workflows/ci.yaml" || j.Runs != 6 || j.Failed != 1 || j.OutOfMemory != 1 || j.RunnerMS != 2000 {
		t.Errorf("%+v", j)
	}
	if j.Waited != (Spread{100, 700}) || j.Ran != (Spread{1000, 1000}) {
		t.Errorf("waited %+v, ran %+v", j.Waited, j.Ran)
	}
	if j.Measured != 2 || j.Memory != (Spread{50, 90}) || j.MostMemory != 90 || j.MilliCPUs != (Spread{1000, 3000}) {
		t.Errorf("used %+v", j)
	}
}

// What the days hold together is what there was, whatever tells the jobs apart.
func TestNoJobIsLostAmongTheRest(t *testing.T) {
	w := NewWindow(time.Date(2026, 12, 29, 12, 0, 0, 0, time.UTC), time.UTC, 7)
	d, n := NewDays(w, func(r *store.Run) string { return r.Repository }), 0
	for i := range 300 {
		d.Add(&store.Run{Repository: string(rune('a' + i*i%23)), EndedAt: w.starts[i%7].Add(time.Duration(i) * time.Minute), DurationMS: 1000})
		n++
	}
	f, err := d.Frames()
	if err != nil {
		t.Fatal(err)
	}
	var jobs, seconds float64
	for _, v := range values(f.Jobs.Series) {
		for _, x := range v {
			jobs += x
		}
	}
	for _, v := range values(f.RunnerTime.Series) {
		for _, x := range v {
			seconds += x
		}
	}
	if jobs != float64(n) || math.Abs(seconds-float64(n)) > 1e-6 || len(f.Jobs.Series) != most+1 {
		t.Errorf("%v jobs and %v seconds in %d series, want %d each", jobs, seconds, len(f.Jobs.Series), n)
	}
}
