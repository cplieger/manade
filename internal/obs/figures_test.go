package obs

import (
	"bytes"
	"context"
	"fmt"
	"log/slog"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"github.com/cplieger/go/apptest/alertrules"
	"github.com/cplieger/go/core/slogx"
	"github.com/cplieger/go/health/v2"
	"github.com/cplieger/go/measure/v3"
	"github.com/cplieger/manade/internal/pool"
	"github.com/cplieger/manade/internal/status"
)

// startLines are what the start of the control plane writes, by cmd/manade.
var startLines = []string{"lifecycle.app.started", "controlplane.service.still_starting", "controlplane.service.started"}

// logged answers the lines that a control plane writes in form: those of a start, and two
// records of figures.
func logged(t *testing.T, form slogx.Format) (lines []string) {
	t.Helper()
	synctest.Test(t, func(t *testing.T) {
		var out bytes.Buffer
		h, _ := slogx.NewHandler(slogx.Options{Output: &out, Format: form})
		log := slog.New(h)
		for _, msg := range startLines {
			log.Info(msg)
		}
		said, err := health.NewConditionLog(status.Codes, health.ConditionLogOptions{Logger: log, Detail: status.Detail})
		if err != nil {
			t.Fatal(err)
		}
		said.Record([]health.Condition{{Code: "no_connection"}, {Code: "backup_failed"}, {Code: "runner_outdated", ID: "default"}})
		snap := fixture()
		m, err := New("v1.0.0-test", log)
		if err != nil {
			t.Fatal(err)
		}
		m.Generation(settings(), time.Now())
		m.Ready(&Sources{Pool: func() pool.Snapshot { return snap }, Store: &fakeStore{size: 1, free: 1}, Housekeeping: time.Now})
		ctx, stop := context.WithCancel(t.Context())
		ended := make(chan struct{})
		go func() {
			defer close(ended)
			m.RecordFigures(ctx)
		}()
		time.Sleep(figuresEvery + time.Second)
		stop()
		<-ended
		lines = strings.Split(strings.TrimSpace(out.String()), "\n")
	})
	return lines
}

// Each rule over the log reads lines that manade writes, in both forms of the log, and has
// the name of the rule over the figures.
func TestTheRulesOverTheLogReadWhatIsWritten(t *testing.T) {
	released := map[string]string{"ManadeScopeNotServing": "ManadeProblem"}
	for _, r := range alertrules.Load(t, "alerts/logql.yaml") {
		released[r.Alert] = ""
	}
	alertrules.CheckLogQL(t, "alerts", alertrules.LogQL{
		Lines: append(logged(t, slogx.JSON), logged(t, slogx.Text)...), Codes: status.Codes, Released: released, Alternative: true,
	})
}

// The record says the worst of each family, what never was from the start of the record on,
// and of what only grows what is new.
func TestTheFiguresAreTheWorstOfEach(t *testing.T) {
	sample := func(v float64, labels ...string) measure.Sample {
		s := measure.Sample{Value: v}
		for _, l := range labels {
			s.Labels = append(s.Labels, measure.Label{Name: "l", Value: l})
		}
		return s
	}
	got := reduce([]measure.Family{
		{Name: "manade_poll_last_success_timestamp_seconds", Samples: []measure.Sample{sample(940), sample(0), sample(990)}},
		{Name: "manade_queue_read_deadline_timestamp_seconds", Samples: []measure.Sample{sample(1030)}},
		{Name: "manade_reconcile_deadline_timestamp_seconds", Samples: []measure.Sample{sample(0), sample(995)}},
		{Name: "manade_housekeeping_deadline_timestamp_seconds", Samples: []measure.Sample{sample(0)}},
		{Name: "manade_jobs_assigned_unstarted", Samples: []measure.Sample{sample(1, "a"), sample(2, "b")}},
		{Name: "manade_queue_head_wait_seconds", Samples: []measure.Sample{sample(7)}},
		{Name: "manade_runner_starts_total", Samples: []measure.Sample{sample(4, "a", "ok"), sample(3, "a", "error")}},
		{Name: "manade_runner_exits_total", Samples: []measure.Sample{sample(5, "a", "completed"), sample(2, "a", "oom"), sample(9, "a", "idle")}},
	}, 900, 1000)
	want := figures{pollAge: 100, reconcileLate: 5, headWait: 7, unstarted: 3, starts: 4, startErrors: 3, completed: 5, oom: 2}
	if got != want {
		t.Errorf("the figures are %+v, want %+v", got, want)
	}
	last := figures{starts: 1, startErrors: 3, completed: 5, oom: 1}
	if text := fmt.Sprintln(got.after(&last)...); !strings.Contains(text, "runner_starts 3 runner_start_errors 0 completed_exits 0 oom_exits 1") {
		t.Errorf("the record is %s, want of what grows only what is new", text)
	}
}
