// Package hostcheck is the ops listener's host check against DNS rebinding:
// a request's Host must be an IP literal, localhost or an ALLOWED_HOSTS name.
package hostcheck

import (
	"log/slog"
	"slices"

	"github.com/cplieger/go/httpserver/v3"
)

// Check holds the policy. The zero value is not usable; build one with New.
type Check struct {
	policy *httpserver.HostPolicy
}

// allowedHosts names the setting env comes from in a refusal's remediation.
const allowedHosts = "ALLOWED_HOSTS"

// New answers a check admitting env, ALLOWED_HOSTS's entries as
// httpserver.SplitHostSetting splits them. An env entry no Host can match is
// dropped, and one Warn line names its zero-based position, never its text;
// refusals log to log.
func New(env []string, log *slog.Logger) *Check {
	// localhost goes last, so a refused position counts only the operator's
	// own entries.
	p, refused := httpserver.ParseHostSetting(allowedHosts, slices.Concat(env, []string{"localhost"}),
		httpserver.WithIPLiteralHosts(true), httpserver.WithHostAllowlistLogger(log))
	if len(refused.Setting) > 0 {
		log.Warn("ALLOWED_HOSTS holds entries no Host can match, so the host check dropped them and stays active",
			"setting", allowedHosts, "positions", refused.Setting)
	}
	return &Check{policy: p}
}

// Policy answers the policy, never nil, and is safe to call concurrently.
func (c *Check) Policy() *httpserver.HostPolicy { return c.policy }
