package hostcheck_test

import (
	"bytes"
	"context"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"

	"github.com/cplieger/go/httpserver/v3"
	"github.com/cplieger/manade/internal/hostcheck"
)

// remote is a request from a peer on another machine, so no loopback rule
// admits it.
func remote(host string) *http.Request {
	r := httptest.NewRequest(http.MethodGet, "/", http.NoBody)
	r.RemoteAddr = "192.0.2.50:41000"
	r.Host = host
	return r
}

func mustURL(t *testing.T, raw string) *url.URL {
	t.Helper()
	u, err := url.Parse(raw)
	if err != nil {
		t.Fatal(err)
	}
	return u
}

// A Host must be an IP literal, localhost, the public URL's
// host or a listed name.
func TestPolicyAdmitsTheHostCheckRule(t *testing.T) {
	c := hostcheck.New([]string{"scrape.lan"}, slog.New(slog.DiscardHandler))
	c.Set(mustURL(t, "https://manade.example.com"), []string{"saved.example.net"})
	for _, tc := range []struct {
		name, host string
		want       bool
	}{
		{"anIPv4Literal", "192.168.1.77:7465", true},
		{"anIPv6Literal", "[2001:db8::7]:7465", true},
		{"localhost", "localhost:7465", true},
		{"anAllowedHostsName", "scrape.lan", true},
		{"thePublicURLsHost", "manade.example.com", true},
		{"thePublicURLsHostWithAPort", "manade.example.com:8443", true},
		{"aSavedName", "SAVED.example.net", true},
		{"aRebindingName", "attacker.example", false},
		{"aSubdomainOfThePublicHost", "x.manade.example.com", false},
		{"noHost", "", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if got := c.Policy().Allows(remote(tc.host)); got != tc.want {
				t.Errorf("Allows(Host %q) = %v, want %v", tc.host, got, tc.want)
			}
		})
	}
}

// With nothing saved and no ALLOWED_HOSTS the check still refuses a name.
func TestPolicyRefusesANameWithNothingListed(t *testing.T) {
	c := hostcheck.New(nil, slog.New(slog.DiscardHandler))
	if c.Policy().Allows(remote("attacker.example")) {
		t.Error("Allows(attacker.example) = true, want false")
	}
	if !c.Policy().Allows(remote("10.0.0.5")) {
		t.Error("Allows(10.0.0.5) = false, want true")
	}
}

// An ALLOWED_HOSTS entry no Host can match is dropped and named by its
// zero-based position, blanks counted, in one Warn line that never carries
// an entry's text; the other entries stay admitted.
func TestNewDropsAnUnusableEntry(t *testing.T) {
	var out bytes.Buffer
	c := hostcheck.New([]string{"", "https://u:CANARY@bad.lan", "scrape.lan"}, slog.New(slog.NewTextHandler(&out, nil)))
	if !c.Policy().Allows(remote("scrape.lan")) || !c.Policy().Allows(remote("localhost")) {
		t.Error("the entries beside the dropped one are refused")
	}
	if c.Policy().Allows(remote("bad.lan")) {
		t.Error("Allows(bad.lan) = true, want false")
	}
	log := out.String()
	if strings.Count(log, "\n") != 1 || !strings.Contains(log, "level=WARN") ||
		!strings.Contains(log, "setting=ALLOWED_HOSTS") || !strings.Contains(log, "positions=[1]") {
		t.Errorf("log = %q, want one Warn naming ALLOWED_HOSTS and position 1", log)
	}
	if strings.Contains(log, "CANARY") || strings.Contains(log, "bad.lan") {
		t.Errorf("log = %q, which carries the entry's text", log)
	}
}

// A usable ALLOWED_HOSTS logs nothing at start.
func TestNewLogsNothingForUsableEntries(t *testing.T) {
	var out bytes.Buffer
	hostcheck.New([]string{"scrape.lan", " ", "192.168.1.77"}, slog.New(slog.NewTextHandler(&out, nil)))
	if out.Len() != 0 {
		t.Errorf("log = %q, want nothing", out.String())
	}
}

// A later Set replaces the saved names and public URL; the environment's
// stay.
func TestSetReplacesTheSavedHosts(t *testing.T) {
	c := hostcheck.New([]string{"scrape.lan"}, slog.New(slog.DiscardHandler))
	c.Set(mustURL(t, "https://old.example.com"), []string{"old-name.example"})
	c.Set(mustURL(t, "https://new.example.com"), nil)
	for _, tc := range []struct {
		host string
		want bool
	}{
		{"new.example.com", true},
		{"old.example.com", false},
		{"old-name.example", false},
		{"scrape.lan", true},
	} {
		if got := c.Policy().Allows(remote(tc.host)); got != tc.want {
			t.Errorf("Allows(Host %q) = %v, want %v", tc.host, got, tc.want)
		}
	}
	c.Set(nil, nil)
	if c.Policy().Allows(remote("new.example.com")) {
		t.Error("Allows(new.example.com) after the public URL was cleared = true, want false")
	}
}

// The ops listener reads Policy on each request, so a public URL saved
// while it serves is admitted with no restart.
func TestOpsListenerFollowsAPublicURLSavedAtRunTime(t *testing.T) {
	c := hostcheck.New(nil, slog.New(slog.DiscardHandler))
	ok := http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { _, _ = io.WriteString(w, "ok") })
	ctx, cancel := context.WithCancel(t.Context())
	ops, err := httpserver.ListenOps(ctx, httpserver.OpsConfig{
		Metrics: ok, Healthz: ok, Readyz: ok, Logger: slog.New(slog.DiscardHandler),
		Addr: "127.0.0.1:0", HostPolicy: c.Policy,
	})
	if err != nil {
		t.Fatal(err)
	}
	done := make(chan error, 1)
	go func() { done <- httpserver.RunWithOps(ctx, ops) }()
	t.Cleanup(func() {
		cancel()
		if err := <-done; err != nil {
			t.Errorf("RunWithOps = %v", err)
		}
	})
	get := func() (int, string) {
		t.Helper()
		req, err := http.NewRequestWithContext(t.Context(), http.MethodGet, "http://"+ops.Addr().String()+"/healthz", http.NoBody)
		if err != nil {
			t.Fatal(err)
		}
		req.Host = "manade.example.com"
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer resp.Body.Close()
		body, err := io.ReadAll(resp.Body)
		if err != nil {
			t.Fatal(err)
		}
		return resp.StatusCode, string(body)
	}
	if code, body := get(); code != http.StatusForbidden || !strings.Contains(body, "host_not_allowed") ||
		!strings.Contains(body, "Add this request's host name to ALLOWED_HOSTS, or use a host name it lists.") {
		t.Errorf("before the save: %d %s, want 403 host_not_allowed naming ALLOWED_HOSTS", code, body)
	}
	c.Set(mustURL(t, "https://manade.example.com"), nil)
	if code, body := get(); code != http.StatusOK {
		t.Errorf("after the save: %d %s, want 200", code, body)
	}
	c.Set(nil, nil)
	if code, body := get(); code != http.StatusForbidden ||
		!strings.Contains(body, "Add this request's host name to ALLOWED_HOSTS or the security settings, or use a host name they list.") {
		t.Errorf("after the public URL was cleared: %d %s, want 403 naming ALLOWED_HOSTS and the security settings", code, body)
	}
}
