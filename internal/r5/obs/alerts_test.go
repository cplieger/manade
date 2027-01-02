package obs

import (
	"bytes"
	"context"
	"log/slog"
	"maps"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"github.com/cplieger/go/apptest/alertrules"
	"github.com/cplieger/go/core/slogx"
	"github.com/cplieger/go/measure/v3"
)

// shippedAlerts holds every alert name the rule files have carried: "" for
// one still in both files, else the alert now covering its condition or
// "removed: <why>". Deleting or renaming a rule fails the test until its
// entry here records the decision.
var shippedAlerts = map[string]string{
	"ManadeDown":                "",
	"ManadeBootStalled":         "",
	"ManadePollStalled":         "",
	"ManadeScopeNotServing":     "",
	"ManadeRunnerStartsFailing": "",
	"ManadeAssignedNotStarted":  "",
	"ManadeQueueBackedUp":       "",
	"ManadeQueueReadsStale":     "",
	"ManadeRunnerOOMKilled":     "",
	"ManadeReconcileStalled":    "",
	"ManadeImageStale":          "",
}

// rule is one alert rule: its expression and its for, "" when unset.
type rule struct{ expr, hold string }

var alertsDir = filepath.Join("..", "..", "..", "alerts")

// readRules returns alerts/<name>'s rules by alert name.
func readRules(t *testing.T, name string) map[string]rule {
	t.Helper()
	out := map[string]rule{}
	for _, r := range alertrules.Load(t, filepath.Join(alertsDir, name)) {
		if _, dup := out[r.Alert]; dup {
			t.Errorf("%s: alert %s twice", name, r.Alert)
		}
		out[r.Alert] = rule{r.Expr, r.For}
	}
	return out
}

func TestAlertParityPromQLReadsServedSeries(t *testing.T) {
	alertrules.CheckPromQL(t, alertsDir, alertrules.PromQL{
		Build:    func(tb testing.TB, _ alertrules.ConditionRead) *measure.Registry { return pageMetrics(tb).reg },
		Released: shippedAlerts,
	})
}

var (
	logfmtPairRe = regexp.MustCompile(`(\w+)=("(?:[^"\\]|\\.)*"|\S*)`)
	unwrapRe     = regexp.MustCompile(`\bunwrap (\w+)`)
)

// logLine is one line as slogx's text handler writes it, with its fields
// other than time, level and msg.
type logLine struct {
	fields map[string]string
	text   string
}

// recordLines answers, in order, the lines Boot, Booted and Pass write
// through slogx's text handler for a boot of 2.5 minutes and a second, then
// five passes: the start record, one boot record, the end line and one pass
// record.
func recordLines(t *testing.T) []logLine {
	t.Helper()
	var lines []logLine
	synctest.Test(t, func(t *testing.T) {
		var buf bytes.Buffer
		h, _, _ := slogx.NewHandler(slogx.Options{Output: &buf, Format: slogx.Text})
		m, err := newAt(load(t, defaultCapacity), testVersion, slog.New(h), time.Now)
		if err != nil {
			t.Fatal(err)
		}
		ctx, cancel := context.WithCancel(t.Context())
		done := make(chan struct{})
		go func() {
			defer close(done)
			m.Boot(ctx)
		}()
		time.Sleep(bootEvery + time.Second)
		cancel()
		<-done
		m.Booted()
		for range passEvery {
			time.Sleep(30 * time.Second)
			m.Pass(t.Context(), true)
		}
		for text := range strings.SplitSeq(strings.TrimSpace(buf.String()), "\n") {
			l := logLine{text: text, fields: map[string]string{}}
			for _, kv := range logfmtPairRe.FindAllStringSubmatch(text, -1) {
				if k := kv[1]; k != "time" && k != "level" && k != "msg" {
					l.fields[k] = kv[2]
				}
			}
			lines = append(lines, l)
		}
	})
	if len(lines) != 4 {
		t.Fatalf("want the start record, a boot record, the end line and a pass record, got %v", lines)
	}
	return lines
}

// TestAlertParityLogQLReadsTheRecords binds alerts/logql.yaml to the lines
// Boot, Booted and Pass write: alertrules checks each rule against them and
// its names against alerts/promql.yaml, each line carries the pool's
// POOL_NAME as pool, which every rule groups by, and every field on the pass
// record is read by a rule.
func TestAlertParityLogQLReadsTheRecords(t *testing.T) {
	lines := recordLines(t)
	texts := make([]string, 0, len(lines))
	for _, l := range lines {
		texts = append(texts, l.text)
		if l.fields["pool"] != testPool {
			t.Errorf("%q carries pool %q, want the POOL_NAME %s", l.text, l.fields["pool"], testPool)
		}
	}
	alertrules.CheckLogQL(t, alertsDir, alertrules.LogQL{Lines: texts, Released: shippedAlerts, Alternative: true})

	read := map[string]bool{"pool": true}
	for _, r := range readRules(t, "logql.yaml") {
		for _, u := range unwrapRe.FindAllStringSubmatch(r.expr, -1) {
			read[u[1]] = true
		}
	}
	// boot_seconds is for the reader of the boot lines; the pass record
	// exists for the rules, so each of its fields must be read.
	for _, l := range lines {
		if !strings.Contains(l.text, `msg="pass record"`) {
			continue
		}
		for _, k := range slices.Sorted(maps.Keys(l.fields)) {
			if !read[k] {
				t.Errorf("field %s of %q is read by no rule in alerts/logql.yaml", k, l.text)
			}
		}
	}
}

// pageMetrics builds Metrics as cmd/manade does, with a disk budget, a
// Source and one observation per histogram, since a family with no sample
// prints no series.
func pageMetrics(tb testing.TB) *Metrics {
	tb.Helper()
	m, err := New(load(tb, "capacity: {cpus: 16, memory: 64GiB, disk: 100GiB}"), testVersion, slog.New(slog.DiscardHandler))
	if err != nil {
		tb.Fatal(err)
	}
	m.SetSource(func() Snapshot {
		return Snapshot{HeadSince: time.Now(), Counts: []Counts{{ScaleSet: appSmall}}}
	})
	m.JobAssigned("small", time.Second)
	m.JobFinished("small", JobSucceeded, time.Minute)
	return m
}
