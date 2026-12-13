package hostlink

import (
	"net/http"
	"strings"
	"testing"
	"time"
)

func TestARefusalIsReadByItsShape(t *testing.T) {
	for name, tc := range map[string]struct {
		body   string
		status int
		want   RefusedError
	}{
		"the envelope": {
			`{"code":"token_used","message":"this join token was already spent","remediation":"Give the host a new join token.","request_id":"r1"}`,
			http.StatusForbidden,
			RefusedError{Status: 403, Code: "token_used", Message: "this join token was already spent", Remediation: "Give the host a new join token."},
		},
		"a throttled enrolment": {
			`{"code":"rate_limited","message":"too many failed enrolments from this address","remediation":"Wait, then try again.","request_id":"r1","retry_after_ms":40000}`,
			http.StatusTooManyRequests,
			RefusedError{Status: 429, Code: "rate_limited", Message: "too many failed enrolments from this address", Remediation: "Wait, then try again.", RetryAfter: 40 * time.Second},
		},
		"a version refusal": {
			`{"code":"host_version_mismatch","message":"speaks another version","remediation":"Upgrade one.","want":"manade-host/4","got":"manade-host/3"}`,
			http.StatusUpgradeRequired,
			RefusedError{Status: 426, Code: "host_version_mismatch", Message: "speaks another version", Remediation: "Upgrade one.", Want: "manade-host/4", Got: "manade-host/3"},
		},
		"an envelope missing its remediation": {
			`{"code":"token_used","message":"spent","request_id":"r1"}`,
			http.StatusForbidden,
			RefusedError{Status: 403, Code: "unknown", Message: `{"code":"token_used","message":"spent","request_id":"r1"}`},
		},
		"not JSON": {"<html>bad gateway</html>", http.StatusBadGateway, RefusedError{Status: 502, Code: "unknown", Message: "<html>bad gateway</html>"}},
	} {
		t.Run(name, func(t *testing.T) {
			if got := refusedFrom(tc.status, []byte(tc.body)); *got != tc.want {
				t.Errorf("= %+v, want %+v", *got, tc.want)
			}
		})
	}
}

func TestARefusalNamesItsRemediation(t *testing.T) {
	e := &RefusedError{Status: 403, Code: "token_used", Message: "this join token was already spent", Remediation: "Give the host a new join token."}
	for _, part := range []string{"403", "token_used", e.Message, e.Remediation} {
		if !strings.Contains(e.Error(), part) {
			t.Errorf("%q does not name %q", e.Error(), part)
		}
	}
}

func TestHasTokenReadsTheConnectionHeaderInASCII(t *testing.T) {
	for _, tc := range []struct {
		values []string
		want   bool
	}{
		{[]string{"keep-alive, Upgrade"}, true},
		{[]string{"close", "\tUPGRADE "}, true},
		{[]string{"\u00a0upgrade"}, false},
		{[]string{"keep-alive"}, false},
	} {
		if got := hasToken(tc.values, "upgrade"); got != tc.want {
			t.Errorf("hasToken(%q) = %v, want %v", tc.values, got, tc.want)
		}
	}
}
