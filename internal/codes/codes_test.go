package codes

import (
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/cplieger/go/errcode"
	"github.com/cplieger/go/httpserver/v2"
	"github.com/cplieger/go/httpwire"
	"github.com/cplieger/go/sse/v3"
)

// manade's wantStatus codes and their statuses, from design §6 "The host API on
// httpwire".
var wantStatus = map[httpserver.ErrorCode]int{
	"host_version_mismatch": http.StatusUpgradeRequired,
	"certificate_required":  http.StatusForbidden,
	"name_mismatch":         http.StatusForbidden,
	"host_name_in_use":      http.StatusConflict,
	"token_unknown":         http.StatusForbidden,
	"token_expired":         http.StatusForbidden,
	"token_used":            http.StatusForbidden,
	"name_held":             http.StatusForbidden,
	"request_signature":     http.StatusBadRequest,
	"unavailable":           http.StatusServiceUnavailable,
	"unknown_profile":       http.StatusNotFound,
	"profile_refused":       http.StatusForbidden,
	"not_ready":             http.StatusConflict,
	"unknown_runner":        http.StatusNotFound,
	"probe_timeout":         http.StatusGatewayTimeout,
	"probe_cancelled":       http.StatusConflict,
	"section_refused":       http.StatusUnprocessableEntity,
	"waiting_for_section":   http.StatusServiceUnavailable,
	"starting":              http.StatusServiceUnavailable,
	"applying":              http.StatusServiceUnavailable,
	"join_token_refused":    http.StatusUnprocessableEntity,
}

func TestEveryCodeHasItsStatusAndARemediation(t *testing.T) {
	for code, status := range wantStatus {
		s, ok := Catalog.Lookup(code)
		if !ok || s.Status != status || s.Remediation == "" || !s.NoEffect {
			t.Errorf("%s = %+v (in the catalog %v), want status %d with a remediation and no effect", code, s, ok, status)
		}
	}
	for code, status := range map[httpserver.ErrorCode]int{
		"bad_request": 400, "method_not_allowed": 405, "rate_limited": 429, "not_found": 404,
		"internal_error": 500, "upgrade_required": 400,
	} {
		if s, ok := Catalog.Lookup(code); !ok || s.Status != status {
			t.Errorf("the library's %s = %+v (in the catalog %v), want status %d", code, s, ok, status)
		}
	}
}

func TestEveryCodeAnswersTheEnvelope(t *testing.T) {
	for code, status := range wantStatus {
		w := httptest.NewRecorder()
		Catalog.WriteError(w, httptest.NewRequest(http.MethodPost, "/enrol", http.NoBody), &httpwire.Error{Code: code, Message: "why", RetryAfter: 1500 * time.Millisecond})
		env, err := httpwire.DecodeEnvelope(w.Body.Bytes())
		if err != nil {
			t.Errorf("%s: %s does not decode: %v", code, w.Body, err)
			continue
		}
		spec, _ := Catalog.Lookup(code)
		if w.Code != status || env.Code != code || env.Message != "why" || env.Remediation != spec.Remediation ||
			env.RequestID == "" || env.RetryAfterMS != 1500 || w.Header().Get("Retry-After") != "2" {
			t.Errorf("%s = %d %+v, Retry-After %q", code, w.Code, env, w.Header().Get("Retry-After"))
		}
	}
}

func TestTheStreamRefusalIsSSEs(t *testing.T) {
	want := sse.CodeSpecs()[errcode.Code(StreamingUnsupported)]
	if got, ok := Catalog.Lookup(StreamingUnsupported); !ok || got != httpserver.CodeSpec(want) || got.Status != http.StatusInternalServerError {
		t.Errorf("streaming_unsupported = %+v (in the catalog %v), want sse's %+v", got, ok, want)
	}
}
