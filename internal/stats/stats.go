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
	// most is how many values the days are told apart by at most; the rest is Others.
	most = 4
	// Others is the key of the series of the rest. No repository, kind of job or machine
	// can have this name.
	Others = "(others)"
	// Nowhere is the key of the jobs that never came to a machine.
	Nowhere = "(none)"
	// Median is the key of the line that half of the jobs of a day stay within.
	Median = "p50"
	// P95 is the key of the one that 95 of 100 do.
	P95 = "p95"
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
		w.starts[i] = time.Date(y, m, d-n+1+i, 0, 0, 0, 0, zone)
	}
	return w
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
	split       map[string]*perDay
	waited, ran [][]int64
}

type perDay struct {
	jobs, seconds []float64
	total         float64
}

// NewDays counts the jobs of each day of w apart by what by says of one.
func NewDays(w *Window, by func(*store.Run) string) *Days {
	n := len(w.starts) - 1
	return &Days{window: w, by: by, split: map[string]*perDay{}, waited: make([][]int64, n), ran: make([][]int64, n)}
}

func (d *Days) of(key string) *perDay {
	p := d.split[key]
	if p == nil {
		n := len(d.window.starts) - 1
		p = &perDay{jobs: make([]float64, n), seconds: make([]float64, n)}
		d.split[key] = p
	}
	return p
}

// Add counts r.
func (d *Days) Add(r *store.Run) {
	i, ok := d.window.day(r.EndedAt)
	if !ok {
		return
	}
	p := d.of(cmp.Or(d.by(r), Nowhere))
	p.jobs[i]++
	p.seconds[i] += float64(r.DurationMS) / 1000
	p.total++
	d.waited[i] = append(d.waited[i], r.WaitMS)
	if !r.StartedAt.IsZero() {
		d.ran[i] = append(d.ran[i], r.DurationMS)
	}
}

// Frames are the charts of the days.
type Frames struct {
	Jobs, RunnerTime chartdata.BinsFrame
	Waited, Ran      chartdata.SeriesFrame
}

// Frames answers the charts of what was added. The values with the most jobs have a
// series each, the first with the most, and the rest is one together.
func (d *Days) Frames() (f Frames, err error) {
	keys := slices.SortedFunc(maps.Keys(d.split), func(a, b string) int {
		return cmp.Or(cmp.Compare(d.split[b].total, d.split[a].total), cmp.Compare(a, b))
	})
	if len(keys) > most+1 {
		rest := d.of(Others)
		for _, k := range keys[most:] {
			for i := range rest.jobs {
				rest.jobs[i] += d.split[k].jobs[i]
				rest.seconds[i] += d.split[k].seconds[i]
			}
		}
		keys = append(keys[:most:most], Others)
	}
	n := len(d.window.starts) - 1
	bins, at := make([]chartdata.Bin, n), make([]float64, n)
	for i := range bins {
		at[i] = float64(d.window.starts[i].UnixMilli())
		bins[i] = chartdata.Bin{From: at[i], To: float64(d.window.starts[i+1].UnixMilli())}
	}
	jobs, seconds := make([]chartdata.Series, len(keys)), make([]chartdata.Series, len(keys))
	for i, k := range keys {
		jobs[i], seconds[i] = chartdata.Series{Key: k, Values: d.split[k].jobs}, chartdata.Series{Key: k, Values: d.split[k].seconds}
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
	p50, p95 := make([]float64, len(days)), make([]float64, len(days))
	for i, ms := range days {
		p50[i], p95[i] = math.NaN(), math.NaN()
		if len(ms) > 0 {
			s := spread(ms)
			p50[i], p95[i] = float64(s.Median)/1000, float64(s.P95)/1000
		}
	}
	return []chartdata.Series{{Key: Median, Values: p50}, {Key: P95, Values: p95}}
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
	// RunnerMS is how long they ran together.
	RunnerMS    int64
	Waited, Ran Spread
	// Memory is the peaks of the runs whose machine said them, which are Measured, and
	// MilliCPUs what those used on average.
	Memory              Spread
	MostMemory          int64
	Measured, MilliCPUs int64

	waited, ran, memory []int64
	cpuMS, ranMS        int64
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
	one.waited = append(one.waited, r.WaitMS)
	if !r.StartedAt.IsZero() {
		one.ran = append(one.ran, r.DurationMS)
	}
	if u := r.Usage; u != nil && u.PeakMemory > 0 {
		one.memory = append(one.memory, u.PeakMemory)
	}
	if u := r.Usage; u != nil && u.RanMS > 0 {
		one.cpuMS += u.CPUMS
		one.ranMS += u.RanMS
	}
}

// All answers what was counted, in no order.
func (j Jobs) All() []Job {
	out := make([]Job, 0, len(j))
	for _, one := range j {
		one.Waited, one.Ran, one.Memory = spread(one.waited), spread(one.ran), spread(one.memory)
		if one.Measured = int64(len(one.memory)); one.Measured > 0 {
			one.MostMemory = one.memory[len(one.memory)-1]
		}
		if one.ranMS > 0 {
			one.MilliCPUs = one.cpuMS * 1000 / one.ranMS
		}
		out = append(out, *one)
	}
	return out
}
