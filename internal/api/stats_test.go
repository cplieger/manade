package api_test

import (
	"errors"
	"fmt"
	"net/http"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/cplieger/go/httpwire"
	"github.com/cplieger/go/httpwire/httpwiretest"
	"github.com/cplieger/go/storewire/backupapi"
	"github.com/cplieger/go/storewire/settingsapi"
	"github.com/cplieger/manade/internal/store"
	"github.com/cplieger/manade/internal/wire"
)

// counted puts finished jobs of today into the history: three of alice/app, one of them
// out of memory, one that never got a machine, and a longer one of alice/web on another
// machine.
func (a *app) counted(t *testing.T) {
	t.Helper()
	at := time.Now()
	if err := a.store.UpdateHistory(t.Context(), func(h *store.HistoryTx) (err error) {
		for i, r := range []store.Run{
			{Repository: "alice/app", Job: "test", Host: "nas", Result: "succeeded", DurationMS: 1000, WaitMS: 100},
			{Repository: "alice/app", Job: "test", Host: "nas", Result: "failed", Exit: "oom", DurationMS: 3000, WaitMS: 300},
			{Repository: "alice/app", Job: "lint", Host: "nas", DurationMS: 500},
			{Repository: "alice/web", Job: "build", Host: "pi", Result: "succeeded", DurationMS: 60000, Profile: "gone"},
			{Repository: "alice/app", Job: "never", Result: "cancelled"},
			{Repository: "alice/app", Job: "test", Host: "nas", Result: "succeeded", DurationMS: 1000, EndedAt: at.AddDate(0, 0, -40)},
		} {
			r.ID, r.SeenAt, r.QueuedAt, r.StartedAt = uint64(i+1), at, at, at
			if r.EndedAt.IsZero() {
				r.EndedAt = at
			}
			if r.Profile == "" {
				r.Profile = "default"
			}
			if r.Job == "never" {
				r.StartedAt = time.Time{}
			} else if r.Job != "lint" {
				r.Usage = &store.Usage{CPUMS: r.DurationMS / 2, RanMS: r.DurationMS, PeakMemory: 1 << 30}
			}
			err = errors.Join(err, h.PutRun(&r))
		}
		return err
	}); err != nil {
		t.Fatal(err)
	}
}

// The finished jobs are counted by day, told apart by what is asked for.
func TestTheJobsOfEachDay(t *testing.T) {
	a := newApp(t)
	a.counted(t)
	for query, wants := range map[string]map[string]float64{
		"":                                     {"succeeded": 2, "failed": 1, "unknown": 1, "cancelled": 1},
		"?by=repository":                       {"alice/app": 4, "alice/web": 1},
		"?by=host&days=1":                      {"nas": 3, "pi": 1, "(none)": 1},
		"?by=profile&repository=alice/web":     {"gone": 1},
		"?by=repository&days=60":               {"alice/app": 5, "alice/web": 1},
		"?by=result&host=pi&zone=Europe/Paris": {"succeeded": 1},
	} {
		got := want[wire.DayStats](t, a.serve(a.request(t, http.MethodGet, "/stats/days"+query, "")), http.StatusOK)
		sum := map[string]float64{}
		for _, s := range got.Jobs.Series {
			for _, v := range s.Values {
				sum[s.Key] += *v
			}
		}
		for k, n := range wants {
			if sum[k] != n || len(sum) != len(wants) {
				t.Errorf("%q: %v, want %v", query, sum, wants)
			}
		}
	}
	for _, zone := range []string{"Nowhere", "Local", "../etc/passwd"} {
		refused(t, a.serve(a.request(t, http.MethodGet, "/stats/days?zone="+zone, "")), http.StatusBadRequest, "zone_unknown")
		refused(t, a.serve(a.request(t, http.MethodGet, "/stats/jobs?zone="+zone, "")), http.StatusBadRequest, "zone_unknown")
	}
}

// A day is one of the zone in the settings, for the backups too, where nobody asks for
// another. The two zones are 25 hours apart, so they never have the same day.
func TestADayIsOneOfTheZoneInTheSettings(t *testing.T) {
	a := newApp(t)
	today := func(query string) string {
		days := want[wire.DayStats](t, a.serve(a.request(t, http.MethodGet, "/stats/days?days=1"+query, "")), http.StatusOK).Jobs.X1
		if len(days) != 1 {
			t.Fatalf("%q answers the days %v, want one", query, days)
		}
		return fmt.Sprint(days[0])
	}
	y, m, d := time.Now().Date()
	if got, here := today(""), fmt.Sprint(float64(time.Date(y, m, d, 0, 0, 0, 0, time.Local).UnixMilli())); got != here {
		t.Errorf("today is %s before anybody has set a zone, want %s by the clock of this machine", got, here)
	}
	for _, zone := range []string{"Pacific/Kiritimati", "Pacific/Pago_Pago"} {
		now := want[settingsapi.View[settingsapi.GeneralSettings]](t, a.serve(a.request(t, http.MethodGet, "/settings/general", "")), http.StatusOK)
		want[settingsapi.View[settingsapi.GeneralSettings]](t, a.serve(a.tagged(t, http.MethodPut, "/settings/general", now.Tag, `{"value":{"time_zone":"`+zone+`"}}`)), http.StatusOK)
		if got := today(""); got != today("&zone="+zone) {
			t.Errorf("today is %s, want that of %s", got, zone)
		}
		if s := want[backupapi.State](t, a.serve(a.request(t, http.MethodGet, "/backups/state", "")), http.StatusOK); s.TimeZone != zone {
			t.Errorf("the hour of the backup is one of %q, want %s", s.TimeZone, zone)
		}
		if s := want[wire.StatusView](t, a.serve(a.request(t, http.MethodGet, "/status", "")), http.StatusOK); s.TimeZone != zone {
			t.Errorf("the status names the zone %q, want %s", s.TimeZone, zone)
		}
		if _, at := a.backups.Night(); at.String() != zone {
			t.Errorf("the next backup is made by the clock of %s, want %s", at, zone)
		}
	}
	if east, west := today("&zone=Pacific/Kiritimati"), today("&zone=Pacific/Pago_Pago"); east == west {
		t.Errorf("both zones have the day %s", east)
	}
}

// Each job has its row, the one that took the most time first, with what its kind has.
func TestTheRunsOfEachJob(t *testing.T) {
	a := newApp(t)
	a.counted(t)
	got := want[httpwire.List[wire.JobStats]](t, a.serve(a.request(t, http.MethodGet, "/stats/jobs", "")), http.StatusOK)
	if len(got.Items) != 4 || got.Items[0].Job != "build" || got.Items[1].Job != "test" || got.Items[2].Job != "lint" || got.Items[3].Job != "never" {
		t.Fatalf("%+v, want build, test, lint and never", got.Items)
	}
	build, test, lint := got.Items[0], got.Items[1], got.Items[2]
	if test.Runs != 2 || test.Failed != 1 || test.OutOfMemory != 1 || test.RunnerTime != 4000 || *test.Waited != (wire.Times{Median: 100, P95: 300}) || *test.Ran != (wire.Times{Median: 1000, P95: 3000}) {
		t.Errorf("%+v", test)
	}
	kind := a.profile(t, "default").Value
	if u := test.Used; u == nil || u.Measured != 2 || u.Memory != 1<<30 || u.OfMemory != kind.Memory || u.Processors != 500 || u.OfProcessors != kind.MilliCPUs {
		t.Errorf("used %+v of %+v", test.Used, kind)
	}
	if build.Used == nil || build.Used.OfMemory != 0 || lint.Used != nil {
		t.Errorf("a kind that is gone has %+v, a machine that said nothing %+v", build.Used, lint.Used)
	}
	if never := got.Items[3]; never.Runs != 1 || never.Waited != nil || never.Ran != nil || never.Used != nil {
		t.Errorf("a job that never got a machine has %+v, want nothing that nobody knows", never)
	}
	one := want[httpwire.List[wire.JobStats]](t, a.serve(a.request(t, http.MethodGet, "/stats/jobs?limit=1", "")), http.StatusOK)
	next := want[httpwire.List[wire.JobStats]](t, a.serve(a.request(t, http.MethodGet, "/stats/jobs?limit=1&cursor="+one.NextCursor, "")), http.StatusOK)
	if one.Total != 4 || len(next.Items) != 1 || next.Items[0].Job != "test" {
		t.Errorf("the second page %+v", next)
	}
	for query, tc := range map[string]struct {
		jobs   []string
		counts string
	}{
		"q=BUILD":              {[]string{"build"}, ``},
		"q=nobody":             {nil, ``},
		"host=nas":             {[]string{"test", "lint"}, ``},
		"host=nas&counts=true": {[]string{"test", "lint"}, `"counts":{"account":{"alice":2},"host":{"nas":2,"pi":1},"profile":{"default":2},"repository":{"alice/app":2}}`},
		"q=alice+t&profile=gone&profile=default&counts=true": {[]string{"test", "lint"}, `"counts":{"account":{"alice":2},"host":{"nas":2},"profile":{"default":2},"repository":{"alice/app":2}}`},
	} {
		w := a.serve(a.request(t, http.MethodGet, "/stats/jobs?"+query, ""))
		body := w.Body.String()
		var jobs []string
		for _, j := range want[wire.Rows[wire.JobStats]](t, w, http.StatusOK).Items {
			jobs = append(jobs, j.Job)
		}
		if !slices.Equal(jobs, tc.jobs) || !strings.Contains(body, tc.counts) || strings.Contains(body, `"counts"`) != (tc.counts != "") {
			t.Errorf("%s: %q, want %q with %s: %s", query, jobs, tc.jobs, tc.counts, body)
		}
	}
	httpwiretest.Contract(t, a.api.API, []httpwiretest.Case{
		{Row: "stats.days", Request: a.request(t, http.MethodGet, "/stats/days?by=host", "")},
		{Row: "stats.jobs", Request: a.request(t, http.MethodGet, "/stats/jobs", "")},
	})
}
