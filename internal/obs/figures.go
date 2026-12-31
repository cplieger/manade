package obs

import (
	"context"
	"strings"
	"time"

	"github.com/cplieger/go/measure/v3"
	"github.com/cplieger/manade/internal/pool"
)

// figuresEvery is the gap between two records of figures. The LogQL rules read ranges of ten
// minutes, so one that is lost ends no alert.
const figuresEvery = 150 * time.Second

// figuresMeasured is the line that has them.
const figuresMeasured = "controlplane.figures.measured"

// RecordFigures writes what the LogQL rules read, at once and every figuresEvery until ctx
// ends: the same series that the PromQL rules read, each reduced to its worst value.
func (m *Metrics) RecordFigures(ctx context.Context) {
	tick := time.NewTicker(figuresEvery)
	defer tick.Stop()
	began, last := unixSeconds(time.Now()), figures{}
	for {
		fams, _ := m.reg.Gather(ctx) // measure logs a dropped sample itself
		now := reduce(fams, began, unixSeconds(time.Now()))
		m.log.Info(figuresMeasured, now.after(&last)...)
		last = now
		select {
		case <-ctx.Done():
			return
		case <-tick.C:
		}
	}
}

// figures are the reduced series. The last four grow from the start on.
type figures struct {
	pollAge, queueLate, reconcileLate, housekeepingLate, imageLate, headWait, unstarted int64
	starts, startErrors, completed, oom                                                 int64
}

// after answers the fields of a record whose last one was that of last.
func (f *figures) after(last *figures) []any {
	return []any{
		"poll_age_seconds", f.pollAge, "queue_read_late_seconds", f.queueLate, "reconcile_late_seconds", f.reconcileLate,
		"housekeeping_late_seconds", f.housekeepingLate, "image_check_late_seconds", f.imageLate, "head_wait_seconds", f.headWait,
		"assigned_unstarted", f.unstarted, "runner_starts", f.starts - last.starts, "runner_start_errors", f.startErrors - last.startErrors,
		"completed_exits", f.completed - last.completed, "oom_exits", f.oom - last.oom,
	}
}

// reduce answers the worst of each family now. What never was counts from began.
func reduce(fams []measure.Family, began, now float64) (f figures) {
	for _, fam := range fams {
		for _, s := range fam.Samples {
			f.take(strings.TrimPrefix(fam.Name, "manade_"), s, int64(now-max(s.Value, began)))
		}
	}
	return f
}

// take takes one series, whose value was age seconds ago where it is a time.
func (f *figures) take(name string, s measure.Sample, age int64) {
	switch name {
	case "poll_last_success_timestamp_seconds":
		f.pollAge = max(f.pollAge, age)
	case "queue_read_deadline_timestamp_seconds":
		f.queueLate = max(f.queueLate, age)
	case "host_image_check_deadline_timestamp_seconds":
		f.imageLate = max(f.imageLate, age)
	case "reconcile_deadline_timestamp_seconds":
		f.reconcileLate = max(f.reconcileLate, ifDue(s, age))
	case "housekeeping_deadline_timestamp_seconds":
		f.housekeepingLate = max(f.housekeepingLate, ifDue(s, age))
	case "queue_head_wait_seconds":
		f.headWait = int64(s.Value)
	case "jobs_assigned_unstarted":
		f.unstarted += int64(s.Value)
	case "runner_starts_total":
		if lastLabel(s) == "ok" {
			f.starts += int64(s.Value)
		} else {
			f.startErrors += int64(s.Value)
		}
	case "runner_exits_total":
		switch lastLabel(s) {
		case string(pool.ExitCompleted):
			f.completed += int64(s.Value)
		case string(pool.ExitOOM):
			f.oom += int64(s.Value)
		}
	}
}

// ifDue is age, and 0 for a loop that waits for nothing and so has no time.
func ifDue(s measure.Sample, age int64) int64 {
	if s.Value == 0 {
		return 0
	}
	return age
}

func lastLabel(s measure.Sample) string { return s.Labels[len(s.Labels)-1].Value }
