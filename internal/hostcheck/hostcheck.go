// Package hostcheck is the control plane's one host check, which every
// listener runs against DNS rebinding: a request's Host must be an IP
// literal, localhost, the saved public URL's host, a saved name or an
// ALLOWED_HOSTS name.
package hostcheck

import (
	"log/slog"
	"net/url"
	"slices"
	"sync/atomic"

	"github.com/cplieger/go/httpserver/v3"
)

// Check holds the live policy. The zero value is not usable; build one
// with New.
type Check struct {
	log *slog.Logger
	cur atomic.Pointer[httpserver.HostPolicy]
	env []string
}

// allowedHosts names the setting env comes from, and savedHosts the place
// Set's hosts come from, in a refusal's remediation.
const (
	allowedHosts = "ALLOWED_HOSTS"
	savedHosts   = "the security settings"
)

// New answers a check admitting env, ALLOWED_HOSTS's entries as
// httpserver.SplitHostSetting splits them, with nothing saved yet. An env
// entry no Host can match is dropped, and one Warn line names its zero-based
// position, never its text; refusals log to log.
func New(env []string, log *slog.Logger) *Check {
	c := &Check{log: log, env: slices.Clone(env)}
	p, refused := httpserver.ParseHostSetting(allowedHosts, c.entries(), c.options()...)
	if len(refused.Setting) > 0 {
		log.Warn("ALLOWED_HOSTS holds entries no Host can match, so the host check dropped them and stays active",
			"setting", allowedHosts, "positions", refused.Setting)
	}
	c.cur.Store(p)
	return c
}

// Policy answers the policy in force, never nil, and is safe to call
// concurrently with Set.
func (c *Check) Policy() *httpserver.HostPolicy { return c.cur.Load() }

// Set replaces the saved hosts: publicURL (nil for none) and names, the
// security settings' extra host names. The settings save validates both;
// an entry no Host can match is never admitted.
func (c *Check) Set(publicURL *url.URL, names []string) {
	saved := slices.Clone(names)
	if publicURL != nil {
		saved = append(saved, publicURL.Host)
	}
	p, _ := httpserver.ParseHostSetting(allowedHosts, c.entries(), append(c.options(), httpserver.WithHostSource(savedHosts, saved))...)
	c.cur.Store(p)
}

// entries is env with localhost last, so a refused position counts only
// the operator's own entries.
func (c *Check) entries() []string { return slices.Concat(c.env, []string{"localhost"}) }

func (c *Check) options() []httpserver.HostAllowlistOption {
	return []httpserver.HostAllowlistOption{httpserver.WithIPLiteralHosts(true), httpserver.WithHostAllowlistLogger(c.log)}
}
