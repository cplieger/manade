package obs

import (
	"os"
	"strings"
	"testing"

	"github.com/cplieger/go/apptest/alertrules"
	"github.com/cplieger/manade/internal/status"
)

// The monitoring page has every series, every code with what to do, and every alert.
func TestTheMonitoringPageIsWhole(t *testing.T) {
	b, err := os.ReadFile("../../docs/monitoring.md")
	if err != nil {
		t.Fatal(err)
	}
	page := string(b)
	m, err := New("v1.0.0-test", nil)
	if err != nil {
		t.Fatal(err)
	}
	want := []string{}
	for _, d := range m.reg.Declarations() {
		if strings.HasPrefix(d.Name, "manade_") {
			want = append(want, d.Name)
		}
	}
	for _, c := range status.Codes {
		want = append(want, c.Name)
	}
	for _, r := range alertrules.Load(t, "alerts/promql.yaml") {
		want = append(want, r.Alert)
	}
	for _, name := range want {
		if strings.Count(page, "\n| `"+name+"` |") != 1 {
			t.Errorf("the page has no row for %s, or several", name)
		}
	}
	if rows := strings.Count(page, "\n| `"); rows != len(want)+2 { // and the two routes
		t.Errorf("%d rows for %d names: one is of something that is gone", rows, len(want))
	}
}
