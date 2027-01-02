//go:build integration

package obs

import (
	"bytes"
	"context"
	"log/slog"
	"maps"
	"net"
	"net/http"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/cplieger/go/apptest/alertrules"
	"github.com/cplieger/go/core/slogx"
	"github.com/cplieger/go/health/v2"
)

// lokiImage is the version whose answers the rules are held to.
const lokiImage = "docker.io/grafana/loki:3.7.11@sha256:4c86f2ad5003304c8da84d29da2279b04eb999d716f8089c88e4fa4a44b0781e"

// wrote is one line of the log, so long ago.
type wrote struct {
	figures map[string]int64 // for a record of figures, those that are not 0
	fields  []any
	msg     string
	ago     time.Duration
	failed  bool // at ERROR
}

func (w *wrote) in(form slogx.Format, now time.Time) alertrules.Entry {
	var out bytes.Buffer
	h, _, _ := slogx.NewHandler(slogx.Options{Output: &out, Format: form})
	args := w.fields
	if w.msg == "controlplane.figures.measured" {
		for _, name := range []string{"poll_age_seconds", "queue_read_late_seconds", "reconcile_late_seconds", "housekeeping_late_seconds", "image_check_late_seconds", "head_wait_seconds", "assigned_unstarted", "runner_starts_failing"} {
			args = append(args, name, w.figures[name])
		}
	}
	level := slog.LevelInfo
	if w.failed {
		level = slog.LevelError
	}
	slog.New(h).Log(context.Background(), level, w.msg, args...)
	return alertrules.Entry{Time: now.Add(-w.ago), Line: strings.TrimSpace(out.String())}
}

// measured is a record of figures so long ago, all of them 0 but these.
func measured(ago time.Duration, figures map[string]int64) wrote {
	return wrote{msg: "controlplane.figures.measured", ago: ago, figures: figures}
}

// ended is a line about a runner that ended for reason so long ago, as internal/pool writes it.
func ended(ago time.Duration, reason string) wrote {
	return wrote{msg: "pool.runner.ended", ago: ago, fields: []any{"host", "nas", "reason", reason, "exit_code", 137}}
}

// condition is a line about a condition so long ago, as health.ConditionLog writes it.
func condition(ago time.Duration, code string, level health.Level, standing int) wrote {
	return wrote{msg: "condition.state.stands", ago: ago, fields: []any{"code", code, "id", "", "condition_level", string(level), "standing", standing, "stood_seconds", 60}}
}

// Each rule over the log fires on a real Loki in the case it is for, and is silent in one
// where nothing is wrong, in both forms of the log.
func TestEachRuleOverTheLogFires(t *testing.T) {
	loki := startLoki(t)
	cases := map[string]struct{ wrong, right []wrote }{
		"ManadeDown":        {[]wrote{measured(20*time.Minute, nil)}, []wrote{condition(4*time.Minute, "store_unreadable", health.LevelProblem, 1)}},
		"ManadeBootStalled": {[]wrote{{msg: "lifecycle.app.started", ago: time.Minute}}, []wrote{{msg: "lifecycle.app.started", ago: 2 * time.Minute}, {msg: "controlplane.service.started", ago: time.Minute}}},
		"ManadeProblem": {
			[]wrote{condition(22*time.Minute, "no_connection", health.LevelProblem, 1)},
			[]wrote{condition(22*time.Minute, "no_connection", health.LevelProblem, 1), condition(time.Minute, "no_connection", health.LevelProblem, 0), condition(time.Minute, "backup_failed", health.LevelProblem, 1)},
		},
		"ManadeWarning": {
			[]wrote{condition(22*time.Minute, "backup_failed", health.LevelProblem, 1)},
			[]wrote{condition(time.Minute, "no_connection", health.LevelProblem, 1), condition(time.Minute, "host_waits_for_jobs", health.LevelWarning, 1)},
		},
		"ManadeErrorsLogged": {
			[]wrote{{msg: "backup.restore.failed", ago: 10 * time.Minute, failed: true}},
			[]wrote{{msg: "backup.restore.failed", ago: 20 * time.Minute, failed: true}, {msg: "store.key_file.missing", ago: time.Minute, failed: true}, {msg: "backup.restore.failed", ago: time.Minute}, {msg: "host.link.failed", ago: time.Minute, fields: []any{"error", "it answered level=ERROR msg=x"}}},
		},
		"ManadeRunnerOOMKilled": {[]wrote{ended(50*time.Minute, "oom")}, []wrote{ended(time.Minute, "completed")}},
	}
	for alert, late := range map[string]struct {
		figure string
		most   int64
	}{
		"ManadePollStalled": {"poll_age_seconds", 300}, "ManadeQueueReadsStale": {"queue_read_late_seconds", 300}, "ManadeQueueBackedUp": {"head_wait_seconds", 1800},
		"ManadeReconcileStalled": {"reconcile_late_seconds", 0}, "ManadeHousekeepingStalled": {"housekeeping_late_seconds", 3600}, "ManadeImageStale": {"image_check_late_seconds", 172800},
		"ManadeRunnerStartsFailing": {"runner_starts_failing", 0}, "ManadeAssignedNotStarted": {"assigned_unstarted", 0},
	} {
		over, at := map[string]int64{late.figure: late.most + 1}, map[string]int64{late.figure: late.most}
		cases[alert] = struct{ wrong, right []wrote }{[]wrote{measured(4*time.Minute, at), measured(time.Minute, over)}, []wrote{measured(4*time.Minute, over), measured(time.Minute, at)}}
	}
	for _, r := range alertrules.Load(t, "../../alerts/logql.yaml") {
		c, ok := cases[r.Alert]
		if !ok {
			t.Errorf("no case in which %s fires", r.Alert)
			continue
		}
		delete(cases, r.Alert)
		for _, form := range []slogx.Format{slogx.JSON, slogx.Text} {
			for want, lines := range map[bool][]wrote{true: c.wrong, false: c.right} {
				now := time.Now().UTC().Truncate(time.Second)
				entries := make([]alertrules.Entry, len(lines))
				for i := range lines {
					entries[i] = lines[i].in(form, now)
				}
				got := loki.Push(t, alertrules.Stream{Labels: map[string]string{"service_name": "manade"}, Entries: entries}).Query(t, r.Expr, now)
				if (len(got) > 0) != want {
					t.Errorf("%s over %s fires: %v, want %v; it answers %+v", r.Alert, form, len(got) > 0, want, got)
				}
			}
		}
	}
	if len(cases) > 0 {
		t.Errorf("no rule for %v", slices.Sorted(maps.Keys(cases)))
	}
}

// startLoki runs one for this test, by the settings that alertrules needs.
func startLoki(t *testing.T) alertrules.Loki {
	t.Helper()
	docker := func(args ...string) string {
		out, err := exec.CommandContext(t.Context(), "docker", args...).CombinedOutput()
		if err != nil {
			t.Fatalf("docker %s: %v: %s", args[0], err, out)
		}
		return strings.TrimSpace(string(out))
	}
	module, err := exec.CommandContext(t.Context(), "go", "list", "-m", "-f", "{{.Dir}}", "github.com/cplieger/go/apptest").Output()
	if err != nil {
		t.Fatal(err)
	}
	config := filepath.Join(strings.TrimSpace(string(module)), "alertrules", "testdata", "loki", "config.yaml")
	docker("pull", "--quiet", lokiImage)
	name := docker("run", "--detach", "--publish", "127.0.0.1::3100", "--volume", config+":/etc/loki/test.yaml:ro", lokiImage, "-config.file=/etc/loki/test.yaml")
	t.Cleanup(func() { _ = exec.Command("docker", "rm", "--force", "--volumes", name).Run() })
	_, port, err := net.SplitHostPort(docker("port", name, "3100/tcp"))
	if err != nil {
		t.Fatal(err)
	}
	url := "http://127.0.0.1:" + port
	for from := time.Now(); time.Since(from) < 2*time.Minute; time.Sleep(time.Second) {
		if r, err := http.Get(url + "/ready"); err == nil { //nolint:gosec,noctx // the test's own
			_ = r.Body.Close()
			if r.StatusCode == http.StatusOK {
				return alertrules.Loki{URL: url}
			}
		}
	}
	t.Fatalf("Loki does not get ready:\n%s", docker("logs", "--tail", "40", name))
	return alertrules.Loki{}
}
