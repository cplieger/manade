package hostapi_test

import (
	"slices"
	"strings"
	"testing"

	"github.com/cplieger/go/errcode"
	"github.com/cplieger/go/httpwire"
	"github.com/cplieger/manade/internal/hostapi"
)

var wantRows = map[string][]errcode.Code{
	"status.get":     nil,
	"runners.start":  {"waiting_for_section", "starting", "unknown_profile", "profile_refused", "not_ready", "runner_refused", "invalid_body"},
	"runners.list":   {"waiting_for_section", "starting"},
	"runners.delete": {"waiting_for_section", "starting", "invalid_path"},
	"runners.logs":   {"waiting_for_section", "starting", "unknown_runner", "invalid_path", "bad_query"},
	"events.stream":  {"waiting_for_section", "starting"},
	"probe.run":      {"waiting_for_section", "starting", "probe_timeout", "probe_cancelled"},
	"section.put":    {"waiting_for_section", "starting", "applying", "section_refused", "invalid_body"},
}

func TestTheHostTableDerivesWithEachRowsCodes(t *testing.T) {
	d, err := httpwire.Derive(hostapi.Table(), nil)
	if err != nil {
		t.Fatal(err)
	}
	if d.Prefix != "/v1" {
		t.Errorf("prefix %q, want /v1", d.Prefix)
	}
	var names []string
	for i := range d.Endpoints {
		ep := &d.Endpoints[i]
		names = append(names, ep.Name)
		want, ok := wantRows[ep.Name]
		if !ok {
			t.Errorf("%s: a row the host API does not have", ep.Name)
			continue
		}
		for _, code := range want {
			if !slices.Contains(ep.Errors, code) {
				t.Errorf("%s: union %v lacks %s", ep.Name, ep.Errors, code)
			}
			if _, ok := d.Catalog.Lookup(code); !ok {
				t.Errorf("%s: %s is in no catalog", ep.Name, code)
			}
		}
		if ep.Access.Class != httpwire.Public || len(ep.Access.Schemes) != 0 {
			t.Errorf("%s: access %+v, want Public with no scheme: the link admits before any row runs", ep.Name, ep.Access)
		}
		if !strings.Contains(ep.Description, "authenticated by the listener") {
			t.Errorf("%s: description %q does not say the listener authenticates it", ep.Name, ep.Description)
		}
	}
	for name := range wantRows {
		if !slices.Contains(names, name) {
			t.Errorf("the table lacks %s", name)
		}
	}
}

// TestTheWireVersionMovesWithTheDocument holds the upgrade token to the
// document it was cut at: a wire change moves the document's Wire-Version
// and fails here until WireVersion's major is raised and the new
// Wire-Version recorded as wire.
func TestTheWireVersionMovesWithTheDocument(t *testing.T) {
	const major, wire = "manade-host/5", "bdb6e97660a8ac4a"
	if got := httpwire.WireVersion(hostapi.Document); hostapi.WireVersion != major || got != wire {
		t.Errorf("WireVersion %s with the document at Wire-Version %s; recorded %s at %s: raise the major and record the new Wire-Version", hostapi.WireVersion, got, major, wire)
	}
}

func TestTheStreamRowDeclaresItsEvents(t *testing.T) {
	for _, ep := range hostapi.Table().Endpoints {
		if ep.Name != "events.stream" {
			continue
		}
		var got []string
		for _, ev := range ep.Events {
			got = append(got, ev.Name)
		}
		if ep.Kind != httpwire.Stream || !slices.Equal(got, []string{"heartbeat", "runner", "restarting"}) {
			t.Errorf("events.stream kind %d events %v, want a Stream of heartbeat, runner, restarting", ep.Kind, got)
		}
		return
	}
	t.Error("no events.stream row")
}
