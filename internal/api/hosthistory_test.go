package api_test

import (
	"errors"
	"net/http"
	"slices"
	"strconv"
	"testing"
	"time"

	"github.com/cplieger/go/httpwire"
	"github.com/cplieger/go/httpwire/httpwiretest"
	"github.com/cplieger/manade/internal/config"
	"github.com/cplieger/manade/internal/store"
	"github.com/cplieger/manade/internal/wire"
)

// Somebody asks in the morning why a machine took no job at night, and what its jobs could
// reach.
func TestWhatHappenedToAMachine(t *testing.T) {
	a := newApp(t)
	night := time.Date(2026, 12, 31, 2, 0, 0, 0, time.UTC)
	event := func(minute int, e store.HostEvent) error {
		return a.store.UpdateHistory(t.Context(), func(h *store.HistoryTx) error {
			e.Host, e.At = "default", night.Add(time.Duration(minute)*time.Minute)
			return h.PutHostEvent(&e)
		})
	}
	if err := errors.Join(
		event(0, store.HostEvent{Kind: store.HostEventState, State: "ready"}),
		event(1, store.HostEvent{Kind: store.HostEventProof, Outcome: store.ProofFailed, Detail: "check_not_passed", Instance: "i"}),
		event(2, store.HostEvent{Kind: store.HostEventState, State: "unproved", Detail: "check_not_passed"}),
		event(3, store.HostEvent{Kind: store.HostEventRulesRestored, Count: 2}),
		event(4, store.HostEvent{Kind: store.HostEventImagePulled, Profile: "default", Image: "ghcr.io/example/runner:1", Digest: "sha256:1"}),
		event(5, store.HostEvent{Kind: store.HostEventState, Detail: "control_plane_stopped"}),
		a.store.UpdateHistory(t.Context(), func(h *store.HistoryTx) error {
			return errors.Join(
				h.PutProbe(&store.Probe{Host: "default", At: night, Proven: true}),
				h.PutProbe(&store.Probe{Host: "default", At: night.Add(time.Minute), Code: "check_not_passed", Failure: "private (job leg, 192.168.1.1:80): an answer came", Dropped: 1, Checks: []store.ProbeCheck{
					{Name: "private", Leg: "job", Target: "192.168.1.1:80", Outcome: "answered", Reason: "an answer came", DurationMS: 3, Required: true},
				}}),
			)
		}),
	); err != nil {
		t.Fatal(err)
	}
	const events, tests = "/hosts/default/events", "/hosts/default/tests"
	httpwiretest.Contract(t, a.api.API, []httpwiretest.Case{
		{Row: "hosts.events", Request: a.request(t, http.MethodGet, events+"?counts=true", "")},
		{Row: "hosts.tests", Request: a.request(t, http.MethodGet, tests, "")},
		{Row: "hosts.events", Request: a.request(t, http.MethodGet, "/hosts/gone/events", "")},
	})
	got := want[wire.Rows[wire.HostEvent]](t, a.serve(a.request(t, http.MethodGet, events+"?limit=2", "")), http.StatusOK)
	if len(got.Items) != 2 || got.Total != 6 || got.Items[0].Is != "" || got.Items[0].Detail != "control_plane_stopped" || got.Items[1].Image == "" {
		t.Errorf("the newest two of %d are %+v", got.Total, got.Items)
	}
	next := want[wire.Rows[wire.HostEvent]](t, a.serve(a.request(t, http.MethodGet, events+"?limit=2&cursor="+got.NextCursor, "")), http.StatusOK)
	if len(next.Items) != 2 || next.Items[0].Times != 2 || next.Items[1].Is != "unproved" {
		t.Errorf("the next two are %+v", next.Items)
	}
	tested := want[wire.Rows[wire.HostEvent]](t, a.serve(a.request(t, http.MethodGet, events+"?kind=tested", "")), http.StatusOK).Items
	if len(tested) != 1 || tested[0].Passed == nil || *tested[0].Passed || tested[0].Detail != "check_not_passed" {
		t.Errorf("the tests with another result are %+v, want the one that failed", tested)
	}
	all := want[httpwire.List[wire.HostTest]](t, a.serve(a.request(t, http.MethodGet, tests, "")), http.StatusOK).Items
	if len(all) != 2 || all[0].Passed || all[0].Reason != "check_not_passed" || all[0].Said == "" || all[0].Checks != 2 || !all[1].Passed {
		t.Fatalf("the tests are %+v", all)
	}
	one := tests + "/" + strconv.FormatInt(int64(all[0].ID), 10)
	made := want[wire.HostTestView](t, a.serve(a.request(t, http.MethodGet, one, "")), http.StatusOK)
	check := wire.HostTestCheck{Name: "private", Leg: "job", Target: "192.168.1.1:80", Reason: "an answer came", Outcome: "answered", Duration: 3, Required: true}
	if made.HostTest != all[0] || !slices.Equal(made.Made, []wire.HostTestCheck{check}) {
		t.Errorf("the test is %+v", made)
	}
	httpwiretest.Contract(t, a.api.API, []httpwiretest.Case{
		{Row: "hosts.tests.get", Request: a.request(t, http.MethodGet, one, "")},
		{Row: "hosts.tests.get", Request: a.request(t, http.MethodGet, tests+"/99", "")},
	})
	// Another machine that comes under the name begins anew.
	a.saved(t, func(s *config.Settings) {
		s.Hosts["nas"] = s.Hosts["default"]
		delete(s.Hosts, "default")
		p := s.Profiles["default"]
		p.Hosts = []string{"nas"}
		s.Profiles["default"] = p
	})
	a.saved(t, func(s *config.Settings) { s.Hosts["default"] = s.Hosts["nas"] })
	if got := want[wire.Rows[wire.HostEvent]](t, a.serve(a.request(t, http.MethodGet, events, "")), http.StatusOK); got.Total != 0 {
		t.Errorf("a new machine of the name has %d events of the one before", got.Total)
	}
	if got := want[httpwire.List[wire.HostTest]](t, a.serve(a.request(t, http.MethodGet, tests, "")), http.StatusOK); got.Total != 0 {
		t.Errorf("a new machine of the name has %d tests of the one before", got.Total)
	}
	if w := a.serve(a.request(t, http.MethodGet, "/hosts/gone/tests", "")); w.Code != http.StatusNotFound {
		t.Errorf("the tests of a machine that is not there: %d %s", w.Code, w.Body)
	}
}
