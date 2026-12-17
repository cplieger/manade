package hostcheck_test

import (
	"bytes"
	"context"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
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

// A Host must be an IP literal, localhost or a listed name.
func TestPolicyAdmitsTheHostCheckRule(t *testing.T) {
	c := hostcheck.New([]string{"scrape.lan"}, slog.New(slog.DiscardHandler))
	for _, tc := range []struct {
		name, host string
		want       bool
	}{
		{"anIPv4Literal", "192.168.1.77:7465", true},
		{"anIPv6Literal", "[2001:db8::7]:7465", true},
		{"localhost", "localhost:7465", true},
		{"localhostUpperCaseWithATrailingDot", "LOCALHOST.:7465", true},
		{"aNameUnderLocalhost", "probe.localhost", false},
		{"anAllowedHostsName", "scrape.lan", true},
		{"aRebindingName", "attacker.example", false},
		{"aSubdomainOfAListedName", "x.scrape.lan", false},
		{"noHost", "", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if got := c.Policy().Allows(remote(tc.host)); got != tc.want {
				t.Errorf("Allows(Host %q) = %v, want %v", tc.host, got, tc.want)
			}
		})
	}
}

// With no ALLOWED_HOSTS the check still refuses a name, and admits an IP
// literal and localhost.
func TestPolicyRefusesANameWithNothingListed(t *testing.T) {
	c := hostcheck.New(nil, slog.New(slog.DiscardHandler))
	if c.Policy().Allows(remote("attacker.example")) {
		t.Error("Allows(attacker.example) = true, want false")
	}
	for _, host := range []string{"10.0.0.5", "localhost", "localhost:7465"} {
		if !c.Policy().Allows(remote(host)) {
			t.Errorf("Allows(%s) = false, want true", host)
		}
	}
}

// An ALLOWED_HOSTS entry no Host can match is dropped and named by its
// zero-based position, blanks counted, in one Warn line that never carries
// an entry's text; the other entries stay admitted.
func TestNewDropsAnUnusableEntry(t *testing.T) {
	var out bytes.Buffer
	c := hostcheck.New([]string{"", "https://u:CANARY@bad.lan", "scrape.lan"}, slog.New(slog.NewTextHandler(&out, nil)))
	for _, host := range []string{"scrape.lan", "localhost"} {
		if !c.Policy().Allows(remote(host)) {
			t.Errorf("Allows(%s) = false beside the dropped entry, want true", host)
		}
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

// The ops listener refuses an unlisted host with a remediation naming
// ALLOWED_HOSTS.
func TestOpsListenerRefusalNamesAllowedHosts(t *testing.T) {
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
	if resp.StatusCode != http.StatusForbidden || !strings.Contains(string(body), "host_not_allowed") ||
		!strings.Contains(string(body), "Add this request's host name to ALLOWED_HOSTS, or use a host name it lists.") {
		t.Errorf("%d %s, want 403 host_not_allowed naming ALLOWED_HOSTS", resp.StatusCode, body)
	}
}
