package hostapi

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/cplieger/go/httpwire"
)

func TestTheHostTableAnswersOnlyOnAMarkedConnection(t *testing.T) {
	bodies := map[string]string{"runners.start": requestJSON(t, validRequest()), "section.put": `{}`}
	b := &fakeBackend{}
	off := httptest.NewServer(NewServer(b, "inst-1", nil).Handler())
	t.Cleanup(off.Close)
	for _, ep := range Table().Endpoints {
		t.Run(ep.Name, func(t *testing.T) {
			url := off.URL + "/v1" + strings.ReplaceAll(ep.Path, "{name}", "r1")
			resp, body := do(t, ep.Method, url, bodies[ep.Name])
			env, err := httpwire.DecodeEnvelope(body)
			if resp.StatusCode != http.StatusInternalServerError || err != nil || env.Code != "internal_not_run" {
				t.Errorf("off the link: %d %s, want 500 internal_not_run", resp.StatusCode, body)
			}
		})
	}
	if len(b.created) != 0 || len(b.deleted) != 0 || len(b.sections) != 0 || b.deadlineAsks != 0 {
		t.Errorf("a request off the link reached the backend: created %v, deleted %v, sections %d, probe deadline read %d times", b.created, b.deleted, len(b.sections), b.deadlineAsks)
	}
	on := serve(t, &fakeBackend{})
	if resp, body := do(t, http.MethodGet, on.URL+"/v1/status", ""); resp.StatusCode != http.StatusOK {
		t.Errorf("status.get on a marked connection: %d %s", resp.StatusCode, body)
	}
}
