package hostapi_test

import (
	"encoding/json"
	"os"
	"slices"
	"strings"
	"testing"

	"github.com/cplieger/go/core/errcode"
	"github.com/cplieger/go/httpwire"
	"github.com/cplieger/go/wiregen/v3/apiversion"
	"github.com/cplieger/manade/docs"
	"github.com/cplieger/manade/internal/hostapi"
)

var wantRows = map[string][]errcode.Code{
	"status.get":      nil,
	"runners.launch":  {"waiting_for_section", "starting", "unknown_profile", "profile_refused", "not_ready", "invalid_body"},
	"runners.all":     {"waiting_for_section", "starting"},
	"runners.delete":  {"waiting_for_section", "starting", "invalid_path"},
	"runners.logs":    {"waiting_for_section", "starting", "unknown_runner", "invalid_path", "bad_query"},
	"events.stream":   {"waiting_for_section", "starting"},
	"probe.run":       {"waiting_for_section", "starting", "probe_timeout", "probe_cancelled"},
	"images.pull":     {"waiting_for_section", "starting", "unknown_profile", "invalid_body"},
	"section.deliver": {"waiting_for_section", "starting", "applying", "section_refused", "invalid_body"},
}

func TestTheHostTableDerivesWithEachRowsCodes(t *testing.T) {
	d, err := httpwire.Derive(hostapi.Table(), nil)
	if err != nil {
		t.Fatal(err)
	}
	if d.Prefix != "" {
		t.Errorf("prefix %q, want none", d.Prefix)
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

// The document as of the current version lies in testdata. A change that a
// control plane or a host of that version cannot live with raises Major, an
// addition raises Minor, and a text neither (httpwire's docs/api-version.md).
// apiversion.Unseen lists what the document cannot show.
func TestTheVersionFitsTheDocument(t *testing.T) {
	const file = "testdata/openapi.json"
	const update = "UPDATE_GOLDEN=1 go test ./internal/hostapi -run TestTheVersionFitsTheDocument"
	before, err := os.ReadFile(file)
	if err != nil {
		t.Fatal(err)
	}
	if err := apiversion.Check(before, docs.HostOpenAPI); err != nil {
		t.Fatalf("raise hostapi.Version, write the document (go run ./cmd/wiregen) and record it (%s): %v", update, err)
	}
	if versionOf(t, before) == versionOf(t, docs.HostOpenAPI) {
		return
	}
	if os.Getenv("UPDATE_GOLDEN") == "" {
		t.Fatalf("%s holds version %s: record today's document (%s)", file, versionOf(t, before), update)
	}
	if err := os.WriteFile(file, docs.HostOpenAPI, 0o644); err != nil {
		t.Fatal(err)
	}
}

func versionOf(t *testing.T, doc []byte) string {
	t.Helper()
	var d struct {
		Info struct {
			Version string `json:"version"`
		} `json:"info"`
	}
	if err := json.Unmarshal(doc, &d); err != nil {
		t.Fatal(err)
	}
	return d.Info.Version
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
