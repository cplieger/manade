package obs

import (
	"bytes"
	"context"
	"log/slog"
	"slices"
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
		h, _, _ := slogx.NewHandler(slogx.Options{Output: &out, Format: form})
		log := slog.New(h)
		for _, msg := range startLines {
			log.Info(msg)
		}
		log.Error("backup.restore.failed", "error", "made up")                          // by cmd/manade
		log.Warn("pool.runner.ended", "reason", string(pool.ExitOOM), "exit_code", 137) // by internal/pool
		said, err := health.NewConditionLog(status.Codes, health.ConditionLogOptions{Logger: log, Detail: status.Detail})
		if err != nil {
			t.Fatal(err)
		}
		said.Record([]health.Condition{{Code: "no_connection"}, {Code: "backup_failed"}, {Code: "runner_outdated", ID: "default"}})
		snap := fixture()
		m, err := New("v1.0.0-test", log, measure.NewErrorsLogged())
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
	for _, r := range alertrules.Load(t, "../../alerts/logql.yaml") {
		released[r.Alert] = ""
	}
	alertrules.CheckLogQL(t, "../../alerts", alertrules.LogQL{
		Lines: append(logged(t, slogx.JSON), logged(t, slogx.Text)...), Codes: status.Codes, Released: released, Alternative: true,
	})
}

// The rule over the log leaves out the same lines at ERROR as the one over the figures.
func TestBothRulesLeaveOutTheSameErrors(t *testing.T) {
	rules := alertrules.Load(t, "../../alerts/logql.yaml")
	i := slices.IndexFunc(rules, func(r alertrules.Rule) bool { return r.Alert == "ManadeErrorsLogged" })
	if i < 0 {
		t.Fatal("no rule over the log for the lines at ERROR")
	}
	var names []string
	for name := range quietErrors {
		names = append(names, strings.ReplaceAll(name, ".", "[.]"))
	}
	slices.Sort(names)
	if list := "(" + strings.Join(names, "|") + ")"; strings.Count(rules[i].Expr, list) != 2 {
		t.Errorf("the rule does not leave out %s in both forms of the log", list)
	}
}

func sample(v float64, labels ...string) measure.Sample {
	s := measure.Sample{Value: v}
	for _, l := range labels {
		s.Labels = append(s.Labels, measure.Label{Name: "l", Value: l})
	}
	return s
}

// The record says the worst of each family, and what never was from the start of the record on.
func TestTheFiguresAreTheWorstOfEach(t *testing.T) {
	got, _ := reduce([]measure.Family{
		{Name: "manade_poll_last_success_timestamp_seconds", Samples: []measure.Sample{sample(940), sample(0), sample(990)}},
		{Name: "manade_queue_read_deadline_timestamp_seconds", Samples: []measure.Sample{sample(1030)}},
		{Name: "manade_host_connected", Samples: []measure.Sample{sample(0, "off"), sample(1, "nas")}},
		{Name: "manade_reconcile_deadline_timestamp_seconds", Samples: []measure.Sample{sample(0, "off"), sample(995, "nas")}},
		{Name: "manade_housekeeping_deadline_timestamp_seconds", Samples: []measure.Sample{sample(0)}},
		{Name: "manade_host_image_check_deadline_timestamp_seconds", Samples: []measure.Sample{sample(970, "nas", "a")}},
		{Name: "manade_queue_head_wait_seconds", Samples: []measure.Sample{sample(7)}},
	}, nil, 900, 1000)
	if want := (figures{pollAge: 100, reconcileLate: 5, imageLate: 30, headWait: 7}); got != want {
		t.Errorf("the figures are %+v, want %+v", got, want)
	}
	got, _ = reduce([]measure.Family{
		{Name: "manade_host_connected", Samples: []measure.Sample{sample(1, "nas")}},
		{Name: "manade_reconcile_deadline_timestamp_seconds", Samples: []measure.Sample{sample(0, "nas")}},
		{Name: "manade_host_image_check_deadline_timestamp_seconds", Samples: []measure.Sample{sample(0, "nas", "a")}},
	}, nil, 900, 1000)
	if want := (figures{reconcileLate: 100, imageLate: 1000}); got != want {
		t.Errorf("of a machine that nobody has looked after the figures are %+v, want %+v", got, want)
	}
}

// A kind of job whose every start failed is counted however well another one starts, and jobs
// that wait for a runner are, until one of their kind has ended.
func TestTheFiguresLookAtEachKindOfJob(t *testing.T) {
	var past []totals
	for i, x := range []struct {
		failed, ok, completed float64 // of the kind a; b starts and ends one each time
		want                  figures
	}{
		{0, 0, 0, figures{unstarted: 2}},
		{1, 0, 0, figures{unstarted: 2, startsFailing: 1}},
		{2, 1, 0, figures{unstarted: 2}},
		{3, 1, 1, figures{}},
		{3, 1, 1, figures{}},
		{3, 1, 1, figures{}},
		{3, 1, 1, figures{}},
		{4, 1, 1, figures{unstarted: 2}},
		{4, 1, 1, figures{unstarted: 2, startsFailing: 1}}, // its last good start is over 15 minutes ago
		{1, 0, 0, figures{unstarted: 2, startsFailing: 1}}, // it was away and is there again
	} {
		n := float64(i + 1)
		var got figures
		got, past = reduce([]measure.Family{
			{Name: "manade_runner_starts_total", Samples: []measure.Sample{sample(x.ok, "nas", "acme", "a", "ok"), sample(x.failed, "nas", "acme", "a", "error"), sample(n, "nas", "acme", "b", "ok"), sample(0, "nas", "acme", "b", "error")}},
			{Name: "manade_runner_exits_total", Samples: []measure.Sample{sample(x.completed, "nas", "acme", "a", "completed"), sample(n, "nas", "acme", "a", "idle"), sample(n, "nas", "acme", "b", "completed")}},
			{Name: "manade_jobs_assigned_unstarted", Samples: []measure.Sample{sample(2, "acme", "a"), sample(1, "acme", "b")}},
		}, past, 0, 1000)
		if got != x.want {
			t.Errorf("record %d: %+v, want %+v", i, got, x.want)
		}
	}
}
