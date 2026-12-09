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

// New answers a check admitting env, the ALLOWED_HOSTS names, with nothing
// saved yet; refusals log to log.
func New(env []string, log *slog.Logger) *Check {
	c := &Check{log: log, env: slices.Clone(env)}
	c.Set(nil, nil)
	return c
}

// Policy answers the policy in force, never nil, and is safe to call
// concurrently with Set.
func (c *Check) Policy() *httpserver.HostPolicy { return c.cur.Load() }

// Set replaces the saved hosts: publicURL (nil for none) and names, the
// security settings' extra host names. The settings save validates both;
// an entry no Host can match is never admitted.
func (c *Check) Set(publicURL *url.URL, names []string) {
	entries := slices.Concat([]string{"localhost"}, c.env, names)
	if publicURL != nil {
		entries = append(entries, publicURL.Host)
	}
	p, _ := httpserver.ParseHostList(entries, httpserver.WithIPLiteralHosts(true), httpserver.WithHostAllowlistLogger(c.log))
	c.cur.Store(p)
}
