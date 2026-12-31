package accounts

import (
	"errors"
	"fmt"
	"testing"

	"github.com/cplieger/forgeapi/v3"
	"github.com/cplieger/forgeapi/v3/creds"
)

// What GitHub or the way to it refuses lasts until somebody does something, and what kept
// an answer passes by itself, whatever word forgeapi has for it.
func TestWhatARefusalSays(t *testing.T) {
	for name, tc := range map[string]struct {
		err    error
		want   string
		unread bool
	}{
		"a key that was revoked":           {&forgeapi.Error{Kind: forgeapi.KindUnauthorized, Status: 401}, "refused", false},
		"an account that forbids it":       {&forgeapi.Error{Kind: forgeapi.KindForbidden, Status: 403}, "refused", false},
		"one that says it knows nothing":   {&forgeapi.Error{Kind: forgeapi.KindNotFound, Code: forgeapi.CodeRepoOrPRNotVisible, Status: 404}, "refused", false},
		"a right that is missing":          {&forgeapi.Error{Kind: forgeapi.KindForbidden, Code: forgeapi.CodeScopeInsufficient, Status: 403}, "scope_insufficient", false},
		"a key with no text":               {fmt.Errorf("a: %w", creds.ErrRecordInvalid), "reconnect", false},
		"one that has to be made anew":     {&forgeapi.Error{Kind: forgeapi.KindUnauthorized, Code: forgeapi.CodeReconnectRequired}, "reconnect", false},
		"too many requests":                {&forgeapi.Error{Kind: forgeapi.KindRateLimited, Status: 429}, "rate_limited", true},
		"one held back for the same":       {&forgeapi.Error{Kind: forgeapi.KindDeferred, Code: forgeapi.CodeReserveHeld}, "rate_limited", true},
		"no network":                       {&forgeapi.Error{Kind: forgeapi.KindTransient, Code: forgeapi.CodeUnreachable}, "instance_unreachable", true},
		"an outage":                        {&forgeapi.Error{Kind: forgeapi.KindTransient, Status: 502}, "unread", true},
		"a proxy that takes no connection": {&forgeapi.Error{Kind: forgeapi.KindUpstream, Code: forgeapi.CodeProxyRefused}, "proxy_refused", false},
		"a certificate of somebody else":   {&forgeapi.Error{Kind: forgeapi.KindUpstream, Code: forgeapi.CodeTLSRefused}, "tls_refused", false},
		"something else":                   {errors.New("a test"), "unread", true},
	} {
		got := ProblemOf(fmt.Errorf("a reading: %w", tc.err))
		if got != tc.want || Unread(got) != tc.unread || Unused(got) {
			t.Errorf("%s: %q, unread %v; want %q, %v", name, got, Unread(got), tc.want, tc.unread)
		}
	}
	for _, lasting := range []string{"", problemSuspended, ProblemNotInstalled, problemNotReached, problemNobody} {
		if Unread(lasting) {
			t.Errorf("%q passes by itself", lasting)
		}
	}
}
