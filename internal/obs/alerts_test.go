package obs

import (
	"cmp"
	"context"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/cplieger/go/apptest/alertrules"
	"github.com/cplieger/go/health/v2"
	"github.com/cplieger/go/measure/v3"
	"github.com/cplieger/manade/internal/pool"
	"github.com/cplieger/manade/internal/status"
)

// notAlerted are the codes that no rule reads.
var notAlerted = map[string]string{
	"host_waits_for_jobs": "it ends by itself with the jobs that it waits for",
	"queue_unread":        "ManadeQueueReadsStale reads the time by which it had to be read, which also passes while the loop hangs",
}

// quietErrors are the lines at ERROR whose trouble has an alert of its own.
var quietErrors = map[string]string{
	"api.certificates.open_failed":  "the condition api_closed",
	"backup.failed":                 "the conditions backup_failed and backup_late",
	"backup.remove_failed":          "the condition backup_old_stay",
	"condition.state.began":         "ManadeProblem and ManadeWarning read the conditions",
	"condition.state.changed":       "ManadeProblem and ManadeWarning read the conditions",
	"condition.state.stands":        "ManadeProblem and ManadeWarning read the conditions",
	"enrol.authority.open_failed":   "the condition host_listener_down",
	"github.session.held_elsewhere": "the condition place_not_served",
	"lifecycle.part.ended":          "app.run.failed, which follows once the other parts have ended",
	"pool.host.capacity_too_large":  "the condition host_room_too_large",
	"pool.host.proof_failed":        "the condition host_test_failed",
	"pool.host_settings.refused":    "the condition host_settings_not_applied",
	"pool.scale_set.name_taken":     "the condition name_taken",
	"pool.visibility.public":        "the condition place_not_served",
	"settings.host.invalid":         "the condition host_stopped",
	"settings.host.unreadable":      "the condition host_stopped",
	"settings.profile.invalid":      "the condition profile_stopped",
	"signin.accounts.open_failed":   "the condition api_closed",
	"sqlitestore.damage.found":      "the condition store_damaged",
	"sqlitestore.file.not_in_place": "the condition store_gone",
	"store.files.open_failed":       "the condition store_unreadable",
	"store.key_file.foreign":        "the condition key_file_foreign",
	"store.key_file.missing":        "the condition key_file_missing",
	"store.key_file.older":          "the condition key_file_older",
	"store.key_file.unusable":       "the condition key_file_unusable",
}

// alertedAs are the codes whose alert is another one than their level says.
var alertedAs = map[string]health.Level{
	"backup_failed": health.LevelWarning, // it is tried again in a quarter of an hour, and backup_late tells a night without one
}

// Every series and code that a rule reads is on the page, every code has a rule, and each
// rule a case in which it fires.
func TestTheAlertRulesReadWhatIsServed(t *testing.T) {
	alertrules.CheckPromQL(t, "alerts", alertrules.PromQL{
		Build: func(t testing.TB, read alertrules.ConditionRead) *measure.Registry {
			t.Helper()
			snap := fixture()
			m, err := New("v1.0.0-test", nil, measure.NewErrorsLogged())
			if err != nil {
				t.Fatal(err)
			}
			m.Generation(settings(), time.Now())
			m.Ready(&Sources{
				Pool: func() pool.Snapshot { return snap }, Store: &fakeStore{size: 1, free: 1}, Housekeeping: time.Now,
				Conditions: func(ctx context.Context) ([]health.Condition, map[string][]string) {
					wrong, things, err := read(ctx)
					if err != nil {
						t.Error(err)
					}
					return wrong, things
				},
			})
			return m.reg
		},
		Read: func(context.Context) ([]health.Condition, map[string][]string, error) {
			return []health.Condition{{Code: "no_connection", Level: health.LevelProblem, Since: time.Now().UTC().Truncate(time.Second)}}, map[string][]string{"host": {"default"}}, nil
		},
		Codes: status.Codes, NoRule: notAlerted, QuietErrors: quietErrors,
		Released: map[string]string{
			"ManadeDown": "", "ManadeBootStalled": "", "ManadeProblem": "", "ManadeWarning": "", "ManadeRunnerStartsFailing": "", "ManadeAssignedNotStarted": "",
			"ManadeQueueBackedUp": "", "ManadeRunnerOOMKilled": "", "ManadeReconcileStalled": "", "ManadeHousekeepingStalled": "", "ManadeImageStale": "",
			"ManadePollStalled": "", "ManadeQueueReadsStale": "", "ManadeScopeNotServing": "ManadeProblem", "ManadeErrorsLogged": "",
		},
	})
}

// A problem is an alert that wakes somebody, and a warning one that does not.
func TestTheAlertRulesTellProblemsFromWarnings(t *testing.T) {
	rules := alertrules.Load(t, "alerts/promql.yaml")
	for alert, level := range map[string]health.Level{"ManadeProblem": health.LevelProblem, "ManadeWarning": health.LevelWarning} {
		i := slices.IndexFunc(rules, func(r alertrules.Rule) bool { return r.Alert == alert })
		if i < 0 {
			t.Fatalf("there is no %s", alert)
		}
		_, list, _ := strings.Cut(rules[i].Expr, `code=~"`)
		list, _, _ = strings.Cut(list, `"`)
		codes := strings.Split(list, "|")
		for _, c := range status.Codes {
			want := cmp.Or(alertedAs[c.Name], c.Level) == level && notAlerted[c.Name] == ""
			if got := slices.Contains(codes, c.Name); got != want {
				t.Errorf("%s has %s: %v, want %v", alert, c.Name, got, want)
			}
		}
	}
}
