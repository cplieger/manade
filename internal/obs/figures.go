package obs

import (
	"context"
	"slices"
	"strings"
	"time"

	"github.com/cplieger/go/measure/v3"
	"github.com/cplieger/manade/internal/pool"
)

// figuresEvery is the gap between two records of figures. The LogQL rules read ranges of ten
// minutes, so one that is lost ends no alert.
const figuresEvery = 150 * time.Second

// How many records a figure looks back for what has not happened: 15 minutes for a start that
// worked, and 10 for a job that ended.
const (
	startsBack = int(15 * time.Minute / figuresEvery)
	endsBack   = int(10 * time.Minute / figuresEvery)
)

// RecordFigures writes what the LogQL rules read, at once and every figuresEvery until ctx
// ends: the same series that the PromQL rules read, each reduced to its worst value.
func (m *Metrics) RecordFigures(ctx context.Context) {
	tick := time.NewTicker(figuresEvery)
	defer tick.Stop()
	began := unixSeconds(time.Now())
	var past []totals
	for {
		fams, _ := m.reg.Gather(ctx) // measure logs a dropped sample itself
		var f figures
		f, past = reduce(fams, past, began, unixSeconds(time.Now()))
		m.log.Info("controlplane.figures.measured",
			"poll_age_seconds", f.pollAge, "queue_read_late_seconds", f.queueLate, "reconcile_late_seconds", f.reconcileLate,
			"housekeeping_late_seconds", f.housekeepingLate, "image_check_late_seconds", f.imageLate, "head_wait_seconds", f.headWait,
			"assigned_unstarted", f.unstarted, "runner_starts_failing", f.startsFailing)
		select {
		case <-ctx.Done():
			return
		case <-tick.C:
		}
	}
}

// figures are the reduced series. unstarted leaves out the jobs of a kind of which one has
// just ended, and startsFailing is for how many kinds of job on a machine every start failed.
type figures struct {
	pollAge, queueLate, reconcileLate, housekeepingLate, imageLate, headWait, unstarted, startsFailing int64
}

// kind is a kind of job at one place, on one machine where host is set.
type kind struct{ host, scope, profile string }

// totals are the counters by kind since the start of the control plane.
type totals struct{ ok, failed, completed map[kind]float64 }

// grown is by how much a counter has grown since the record back records ago, or since the
// start where that is younger. A kind that was away counts from 0 again.
func grown(now float64, past []totals, back int, of func(totals) float64) float64 {
	if len(past) < back {
		return now
	}
	if was := of(past[len(past)-back]); was <= now {
		return now - was
	}
	return now
}

// families are the samples of each family, by its name without the prefix.
type families map[string][]measure.Sample

// reduce answers the worst of each family now, and the totals of this record behind those of
// past. What never was counts from began.
func reduce(fams []measure.Family, past []totals, began, now float64) (f figures, all []totals) {
	of := families{}
	for _, fam := range fams {
		of[strings.TrimPrefix(fam.Name, "manade_")] = fam.Samples
	}
	since := func(name string, counts func(measure.Sample) bool) (worst int64) {
		for _, s := range of[name] {
			if counts(s) {
				worst = max(worst, int64(now-max(s.Value, began)))
			}
		}
		return worst
	}
	always, once := func(measure.Sample) bool { return true }, func(s measure.Sample) bool { return s.Value > 0 }
	connected := map[string]bool{}
	for _, s := range of["host_connected"] {
		connected[s.Labels[0].Value] = s.Value == 1
	}
	f.pollAge = since("poll_last_success_timestamp_seconds", always)
	f.queueLate = since("queue_read_deadline_timestamp_seconds", always)
	f.reconcileLate = since("reconcile_deadline_timestamp_seconds", func(s measure.Sample) bool { return once(s) || connected[s.Labels[0].Value] })
	f.housekeepingLate = since("housekeeping_deadline_timestamp_seconds", once)
	for _, s := range of["host_image_check_deadline_timestamp_seconds"] { // one that never was is late at once
		f.imageLate = max(f.imageLate, int64(now-s.Value))
	}
	for _, s := range of["queue_head_wait_seconds"] {
		f.headWait = int64(s.Value)
	}
	sum := of.totals()
	f.unstarted, f.startsFailing = of.unstarted(&sum, past), sum.failing(past)
	all = slices.Concat(past, []totals{sum})
	return f, all[max(0, len(all)-startsBack):]
}

func (of families) totals() totals {
	sum := totals{ok: map[kind]float64{}, failed: map[kind]float64{}, completed: map[kind]float64{}}
	for _, s := range of["runner_starts_total"] {
		into := sum.failed
		if s.Labels[3].Value == startOK {
			into = sum.ok
		}
		into[kind{s.Labels[0].Value, s.Labels[1].Value, s.Labels[2].Value}] += s.Value
	}
	for _, s := range of["runner_exits_total"] {
		if s.Labels[3].Value == string(pool.ExitCompleted) {
			sum.completed[kind{scope: s.Labels[1].Value, profile: s.Labels[2].Value}] += s.Value
		}
	}
	return sum
}

// failing counts the kinds of job on a machine whose every start has failed lately.
func (t *totals) failing(past []totals) (n int64) {
	for k, failed := range t.failed {
		if grown(failed, past, startsBack, func(t totals) float64 { return t.failed[k] }) > 0 && grown(t.ok[k], past, startsBack, func(t totals) float64 { return t.ok[k] }) == 0 {
			n++
		}
	}
	return n
}

// unstarted counts the jobs that wait for a runner, of each kind of which none has ended
// lately.
func (of families) unstarted(sum *totals, past []totals) (n int64) {
	for _, s := range of["jobs_assigned_unstarted"] {
		k := kind{scope: s.Labels[0].Value, profile: s.Labels[1].Value}
		if grown(sum.completed[k], past, endsBack, func(t totals) float64 { return t.completed[k] }) == 0 {
			n += int64(s.Value)
		}
	}
	return n
}
