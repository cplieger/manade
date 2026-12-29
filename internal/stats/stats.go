// Package stats counts the finished jobs of the history: day by day for charts, and job
// by job for a table.
package stats

import (
	"cmp"
	"maps"
	"math"
	"slices"
	"strings"
	"time"
	_ "time/tzdata" // the image has no zones of its own

	"github.com/cplieger/go/chartdata/v2"
	"github.com/cplieger/go/measure/v3"
	"github.com/cplieger/manade/internal/store"
)

// The numbers of the charts. Only charts have them: what Prometheus reads is internal/obs's.
var (
	jobsEnded  = declared("jobs_ended", "Jobs that ended, by day.", measure.UnitCount)
	runnerTime = declared("runner_time_seconds", "How long the jobs that ended ran, together, by day.", measure.UnitSeconds)
	waited     = declared("job_waited_seconds", "How long a job waited for its runner, by day.", measure.UnitSeconds)
	ran        = declared("job_ran_seconds", "How long a job ran, by day.", measure.UnitSeconds)
)

func declared(name, help string, unit measure.Unit) *measure.Desc {
	return measure.NewGaugeDesc(name, help, unit, nil, measure.WithExport(measure.ExportChartdata))
}

const (
	// most is how many values the days are told apart by at most; the rest is others.
	most = 4
	// others is the key of the series of the rest. No repository, kind of job or machine
	// can have this name.
	others = "(others)"
	// nowhere is the key of the jobs that never came to a machine.
	nowhere = "(none)"
	// median is the key of the line that half of the jobs of a day stay within.
	median = "p50"
	// p95 is the key of the one that 95 of 100 do.
	p95 = "p95"
)

// Window is the last days of a calendar, today among them, which is not over yet.
type Window struct {
	starts []time.Time // of each day, and of tomorrow
}

// NewWindow is the last n days in zone at now.
func NewWindow(now time.Time, zone *time.Location, n int) *Window {
	y, m, d := now.In(zone).Date()
	w := &Window{starts: make([]time.Time, n+1)}
	for i := range w.starts {
		w.starts[i] = begin(y, m, d-n+1+i, zone)
	}
	return w
}

// begin is the first moment of a day in zone. Where the clocks change at midnight there is
// none, or two of them.
func begin(y int, m time.Month, d int, zone *time.Location) time.Time {
	t := time.Date(y, m, d, 0, 0, 0, 0, zone)
	since, until := t.ZoneBounds()
	if t.Hour() > 12 { // none, and this is the evening before
		return until
	}
	if since.IsZero() {
		return t
	}
	_, now := t.Zone()
	_, before := since.Add(-1).Zone()
	if first := t.Add(time.Duration(now-before) * time.Second); first.Before(since) && first.Day() == t.Day() {
		return first
	}
	return t
}

// From is when the first day begins.
func (w *Window) From() time.Time { return w.starts[0] }

// day is the number of the day that t is in, false for none.
func (w *Window) day(t time.Time) (int, bool) {
	i, found := slices.BinarySearchFunc(w.starts, t, time.Time.Compare)
	if !found {
		i--
	}
	return i, i >= 0 && i < len(w.starts)-1
}

// Days counts jobs by the day that they ended on.
type Days struct {
	window      *Window
	by          func(*store.Run) string
	split       map[string]map[int]cell // of the days with jobs
	waited, ran [][]int64
}

// cell is the jobs of a day, and how long they ran together.
type cell struct{ jobs, seconds float64 }

// NewDays counts the jobs of each day of w apart by what by says of one.
func NewDays(w *Window, by func(*store.Run) string) *Days {
	n := len(w.starts) - 1
	return &Days{window: w, by: by, split: map[string]map[int]cell{}, waited: make([][]int64, n), ran: make([][]int64, n)}
}

// Add counts r.
func (d *Days) Add(r *store.Run) {
	i, ok := d.window.day(r.EndedAt)
	if !ok {
		return
	}
	key := cmp.Or(d.by(r), nowhere)
	if d.split[key] == nil {
		d.split[key] = map[int]cell{}
	}
	c := d.split[key][i]
	d.split[key][i] = cell{c.jobs + 1, c.seconds + float64(r.DurationMS)/1000}
	if waitKnown(r) {
		d.waited[i] = append(d.waited[i], r.WaitMS)
	}
	if r.DurationMS > 0 {
		d.ran[i] = append(d.ran[i], r.DurationMS)
	}
}

// waitKnown reports that GitHub said when r began to wait and that it got a runner.
func waitKnown(r *store.Run) bool { return !r.QueuedAt.IsZero() && !r.StartedAt.IsZero() }

// Frames are the charts of the days.
type Frames struct {
	Jobs, RunnerTime chartdata.BinsFrame
	Waited, Ran      chartdata.SeriesFrame
}

// Frames answers the charts of what was added, with at most five series: the values with
// the most jobs come first, and where there are more than five, the fifth is the rest.
func (d *Days) Frames() (f Frames, err error) {
	total := map[string]float64{}
	for k, days := range d.split {
		for _, c := range days {
			total[k] += c.jobs
		}
	}
	keys := slices.SortedFunc(maps.Keys(d.split), func(a, b string) int {
		return cmp.Or(cmp.Compare(total[b], total[a]), cmp.Compare(a, b))
	})
	n := len(d.window.starts) - 1
	jobs, seconds := make([]chartdata.Series, min(len(keys), most+1)), make([]chartdata.Series, min(len(keys), most+1))
	for i := range jobs {
		jobs[i], seconds[i] = chartdata.Series{Key: keys[i], Values: make([]float64, n)}, chartdata.Series{Key: keys[i], Values: make([]float64, n)}
	}
	if len(keys) > most+1 {
		jobs[most].Key, seconds[most].Key = others, others
	}
	for i, k := range keys {
		for day, c := range d.split[k] {
			jobs[min(i, most)].Values[day] += c.jobs
			seconds[min(i, most)].Values[day] += c.seconds
		}
	}
	bins, at := make([]chartdata.Bin, n), make([]float64, n)
	for i := range bins {
		at[i] = float64(d.window.starts[i].UnixMilli())
		bins[i] = chartdata.Bin{From: at[i], To: float64(d.window.starts[i+1].UnixMilli())}
	}
	open := chartdata.WithOpen(true)
	if f.Jobs, err = chartdata.NewBinsFrame(jobsEnded, chartdata.AxisTime, bins, jobs, open); err != nil {
		return f, err
	}
	if f.RunnerTime, err = chartdata.NewBinsFrame(runnerTime, chartdata.AxisTime, bins, seconds, open); err != nil {
		return f, err
	}
	if f.Waited, err = chartdata.NewSeriesFrame(waited, at, lines(d.waited), open); err != nil {
		return f, err
	}
	f.Ran, err = chartdata.NewSeriesFrame(ran, at, lines(d.ran), open)
	return f, err
}

// lines are the median and the 95th percentile of each day in seconds, a gap for a day
// with none.
func lines(days [][]int64) []chartdata.Series {
	half, most := make([]float64, len(days)), make([]float64, len(days))
	for i, ms := range days {
		half[i], most[i] = math.NaN(), math.NaN()
		if len(ms) > 0 {
			s := spread(ms)
			half[i], most[i] = float64(s.Median)/1000, float64(s.P95)/1000
		}
	}
	return []chartdata.Series{{Key: median, Values: half}, {Key: p95, Values: most}}
}

// Spread is the middle of some numbers and what 95 of 100 stay within, both numbers that
// are among them. Zero for none.
type Spread struct{ Median, P95 int64 }

// spread sorts all.
func spread(all []int64) Spread {
	if len(all) == 0 {
		return Spread{}
	}
	slices.Sort(all)
	at := func(percent int) int64 { return all[(len(all)*percent+99)/100-1] }
	return Spread{Median: at(50), P95: at(95)}
}

// JobKey tells one job of the workflows from another. Workflow is its file, whatever
// branch it ran on.
type JobKey struct{ Repository, Workflow, Job, Profile string }

// Job is how the runs of one job went.
type Job struct {
	JobKey
	Runs, Failed, OutOfMemory int32
	// RunnerMS is how long they ran together, as far as that is known.
	RunnerMS int64
	// Each spread is zero where nobody knows any. Memory is the peaks, and MilliCPUs what a
	// run used on average while it ran.
	Waited, Ran, Memory, MilliCPUs Spread
	MostMemory                     int64
	// Measured is how many had their memory measured.
	Measured int32

	waited, ran, memory, cpus []int64
}

// Jobs counts jobs one by one.
type Jobs map[JobKey]*Job

// Add counts r. outOfMemory is how the history writes that a runner had too little.
func (j Jobs) Add(r *store.Run, outOfMemory string) {
	file, _, _ := strings.Cut(r.WorkflowRef, "@")
	k := JobKey{r.Repository, file, r.Job, r.Profile}
	one := j[k]
	if one == nil {
		one = &Job{JobKey: k}
		j[k] = one
	}
	one.Runs++
	if r.Result == "failed" {
		one.Failed++
	}
	if r.Exit == outOfMemory {
		one.OutOfMemory++
	}
	one.RunnerMS += r.DurationMS
	if waitKnown(r) {
		one.waited = append(one.waited, r.WaitMS)
	}
	if r.DurationMS > 0 {
		one.ran = append(one.ran, r.DurationMS)
	}
	if u := r.Usage; u != nil {
		if u.PeakMemory > 0 {
			one.memory = append(one.memory, u.PeakMemory)
			one.Measured++
		}
		// By the job's own time, since a runner can wait for its job, else by the runner's.
		if ms := cmp.Or(r.DurationMS, u.RanMS); ms > 0 && u.CPUMS > 0 {
			one.cpus = append(one.cpus, u.CPUMS*1000/ms)
		}
	}
}

// All answers what was counted, in no order.
func (j Jobs) All() []Job {
	out := make([]Job, 0, len(j))
	for _, one := range j {
		one.Waited, one.Ran, one.Memory, one.MilliCPUs = spread(one.waited), spread(one.ran), spread(one.memory), spread(one.cpus)
		if one.Measured > 0 {
			one.MostMemory = one.memory[len(one.memory)-1]
		}
		out = append(out, *one)
	}
	return out
}
