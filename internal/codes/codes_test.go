package codes

import (
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/cplieger/go/errcode"
	"github.com/cplieger/go/httpwire"
	"github.com/cplieger/go/sse/v3"
)

// wantStatus maps each error code manade's host API answers to its HTTP status.
var wantStatus = map[errcode.Code]int{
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
	"host_address_unusable": http.StatusConflict,
	"host_listener_down":    http.StatusConflict,
}

// counted are the refusals of a failed enrolment. Each one spends a try of
// its sender, so none may be called without effect.
var counted = map[errcode.Code]bool{
	"name_mismatch": true, "token_unknown": true, "token_expired": true, "token_used": true, "name_held": true, "request_signature": true,
}

func TestEveryCodeHasItsStatusAndARemediation(t *testing.T) {
	for code, status := range wantStatus {
		s, ok := Catalog.Lookup(code)
		if !ok || s.Status != status || s.Remediation == "" || s.NoEffect == counted[code] {
			t.Errorf("%s = %+v (in the catalog %v), want status %d with a remediation, and no effect %v", code, s, ok, status, !counted[code])
		}
	}
	for code, status := range map[errcode.Code]int{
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

func TestEverySSECodeIsSSEs(t *testing.T) {
	specs := sse.CodeSpecs()
	if _, ok := specs[StreamingUnsupported]; !ok {
		t.Errorf("%s is not one of sse's codes", StreamingUnsupported)
	}
	for code, want := range specs {
		if got, ok := Catalog.Lookup(code); !ok || got != want {
			t.Errorf("%s = %+v (in the catalog %v), want sse's %+v", code, got, ok, want)
		}
	}
}
