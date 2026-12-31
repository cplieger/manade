package github

import (
	"bytes"
	"context"
	"crypto/tls"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"net/url"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/cplieger/forgeapi/v3"
	"github.com/cplieger/forgeapi/v3/creds"
	"github.com/cplieger/forgeapi/v3/github/actions"
	"github.com/cplieger/go/core/masked"
	"github.com/cplieger/go/httpclient/v2"
	"github.com/cplieger/manade/internal/config"
)

var patLayout = []config.Scope{
	served("acme/app", "small", "wide"), grouped("CI", served("acme", "wide")),
}

// wayOut is the control plane's way out where HTTPS_PROXY is proxy.
func wayOut(t *testing.T, proxy string) func(*http.Request) (*url.URL, error) {
	t.Helper()
	way, err := httpclient.ProxyFunc("", proxy, "")
	if err != nil {
		t.Fatal(err)
	}
	return way
}

// Only the way out that it is given counts, and GitHub is known by its certificate.
func TestNewTransport(t *testing.T) {
	t.Setenv("HTTPS_PROXY", "http://env-proxy.invalid:3128")
	for _, want := range []string{"", "http://proxy.invalid:3128"} {
		tr := NewTransport(wayOut(t, want))
		u, err := tr.Proxy(&http.Request{URL: &url.URL{Scheme: "https", Host: "api.github.com"}})
		if err != nil {
			t.Fatal(err)
		}
		if got := ""; u != nil {
			if got = u.String(); got != want {
				t.Errorf("the proxy is %q, want %q", got, want)
			}
		} else if want != "" {
			t.Errorf("no proxy, want %q", want)
		}
		if c := tr.TLSClientConfig; c.RootCAs != nil || c.InsecureSkipVerify || c.MinVersion != tls.VersionTLS12 {
			t.Errorf("TLS config = %+v, want the system trust store, verification on, TLS 1.2 or newer", c)
		}
	}
	f := newFake(t)
	req, _ := http.NewRequestWithContext(t.Context(), http.MethodGet, f.srv.URL, http.NoBody)
	if resp, err := (&http.Client{Transport: NewTransport(wayOut(t, ""))}).Do(req); err == nil {
		_ = resp.Body.Close()
		t.Error("a server outside the system trust store was accepted")
	}
}

// The connection is GitHub's and nobody else's, behind a proxy or not, and it is reached
// at whatever address the house's resolver gives. An App works behind a proxy in the house
// too, and the proxy's login stands beside its address, where no log shows it.
func TestConnectionIsGitHubsAtAnyAddress(t *testing.T) {
	_, gh := load(t, true, appLayout)
	for _, tc := range []struct{ proxy, address, user, password string }{
		{},
		{proxy: "http://10.1.2.3:3128", address: "http://10.1.2.3:3128"},
		{proxy: "http://proxy:3128", address: "http://proxy:3128"},
		{proxy: "http://ci:proxy-pass@proxy.lan:3128", address: "http://proxy.lan:3128", user: "ci", password: "proxy-pass"},
	} {
		conn, opts, err := Connection(wayOut(t, tc.proxy), slog.New(slog.DiscardHandler))
		if err != nil {
			t.Fatal(err)
		}
		if conn.WebBaseURL != "https://github.com" || conn.Proxy != tc.address || conn.ProxyUsername != tc.user || conn.ProxyPassword.Reveal() != tc.password {
			t.Errorf("by the proxy %q the connection is %s's by %q with the login %q, want GitHub's by %q with %q", tc.proxy, conn.WebBaseURL, conn.Proxy, conn.ProxyUsername, tc.address, tc.user)
		}
		conn.WebBaseURL = "https://127.0.0.2" // as a relay's address stands for GitHub's
		if _, err := creds.NewAppSource(conn, gh.App, creds.AppSourceConfig{Installation: creds.InstallationOfOrg("acme"), Grant: creds.AppGrant{Permissions: orgGrant}}, opts...); err != nil {
			t.Errorf("an address in the house by the proxy %q = %v, want it taken", tc.proxy, err)
		}
	}
}

// A proxy that forgeapi does not take ends the start by the name of its variable, and not
// later with each key for GitHub.
func TestConnectionRefusesAProxyThatNoKeyWorksBehind(t *testing.T) {
	for _, proxy := range []string{"socks5h://proxy.lan:1080", "http://:proxy-pass@proxy.lan:3128"} {
		if _, _, err := Connection(wayOut(t, proxy), slog.New(slog.DiscardHandler)); err == nil || !strings.Contains(err.Error(), "HTTPS_PROXY") || strings.Contains(err.Error(), "proxy-pass") {
			t.Errorf("by %s: %v, want a refusal that names the variable and no password", proxy, err)
		}
	}
}

// Both ways to GitHub ask a proxy with a login for the tunnel, and what they say of a
// refusal, in an error or a log line, has no password in it.
func TestBothWaysToGitHubTakeTheProxyWithItsLogin(t *testing.T) {
	const password = "proxy-pass-for-the-leak-check"
	asked := make(chan string, 8)
	proxy := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		user, pass, _ := (&http.Request{Header: http.Header{"Authorization": r.Header["Proxy-Authorization"]}}).BasicAuth()
		asked <- r.Method + " " + r.Host + " " + user + ":" + pass
		w.WriteHeader(http.StatusForbidden)
	}))
	t.Cleanup(proxy.Close)
	way := wayOut(t, "http://ci:"+password+"@"+proxy.Listener.Addr().String())
	var out bytes.Buffer
	log := slog.New(slog.NewTextHandler(&out, &slog.HandlerOptions{Level: slog.LevelDebug}))

	req, err := http.NewRequestWithContext(t.Context(), http.MethodGet, "https://api.github.com/meta", http.NoBody)
	if err != nil {
		t.Fatal(err)
	}
	resp, own := (&http.Client{Transport: NewTransport(way)}).Do(req)
	if own == nil {
		_ = resp.Body.Close()
	}
	conn, opts, err := Connection(way, log)
	if err != nil {
		t.Fatal(err)
	}
	conn.WebBaseURL = "https://127.0.0.2" // so that nothing looks a name up
	if conn.Credential, err = forgeapi.NewStaticSource(conn, masked.NewSecret(testToken), opts...); err != nil {
		t.Fatal(err)
	}
	c, err := forgeapi.Open(t.Context(), conn, append(opts, forgeapi.WithRetries(0))...)
	if err != nil {
		t.Fatal(err)
	}
	_, forge := actions.ListRunnerGroups(t.Context(), c, "acme")
	close(asked)
	var got []string
	for a := range asked {
		got = append(got, a)
	}
	if want := []string{"CONNECT api.github.com:443 ci:" + password, "CONNECT 127.0.0.2:443 ci:" + password}; !slices.Equal(got, want) {
		t.Errorf("the proxy was asked %q, want %q", got, want)
	}
	for _, said := range []string{fmt.Sprint(own), fmt.Sprint(forge), fmt.Sprintf("%+v", conn), out.String()} {
		if said == "<nil>" || strings.Contains(said, password) {
			t.Errorf("a refused tunnel says %q, want an error without the password", said)
		}
	}
}

func TestPrivate(t *testing.T) {
	for _, tc := range []struct {
		is                      error
		name, scope, path, body string
		want, fails             bool
	}{
		{name: "privateRepo", scope: "acme/app", path: "/repositories/11", body: `{"full_name":"Acme/App","private":true,"owner":{"id":1}}`, want: true},
		// Somebody can have made a public repository under the old name.
		{name: "renamedRepo", scope: "acme/app", path: "/repositories/11", body: `{"full_name":"acme/new","private":true,"owner":{"id":1}}`, fails: true, is: errRenamed},
		{name: "somebodyElsesRepo", scope: "acme/app", path: "/repositories/11", body: `{"private":true,"owner":{"id":2}}`},
		{name: "publicRepo", scope: "acme/app", path: "/repositories/11", body: `{"private":false,"owner":{"id":1}}`},
		{name: "noVisibility", scope: "acme/app", path: "/repositories/11", body: `{"owner":{"id":1}}`, fails: true},
		{name: "noOwner", scope: "acme/app", path: "/repositories/11", body: `{"private":true}`, fails: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := newFake(t)
			cfg, gh := load(t, false, patLayout)
			r, m, _ := newTestREST(t, f, gh)
			f.route(tc.path, jsonOK(tc.body))
			got, err := r.private(t.Context(), scope(t, cfg, tc.scope))
			if got != tc.want || (err != nil) != tc.fails || (tc.is != nil && !errors.Is(err, tc.is)) {
				t.Errorf("Private = %v, %v; want %v, error %v matching %v", got, err, tc.want, tc.fails, tc.is)
			}
			if errs := sample(t, m, `manade_github_errors_total{op="visibility"}`); (errs == 1) != tc.fails {
				t.Errorf("visibility errors = %v, want one per failed read", errs)
			}
			if c := f.seen(tc.path); len(c) != 1 || c[0].header.Get("Authorization") != "Bearer "+testToken {
				t.Errorf("calls = %+v, want one read with the PAT", c)
			}
		})
	}
}

// A read shutdown cancels mid-flight is no failure, so it counts no error;
// one its deadline ended still does.
func TestPrivateCutShortCountsOnlyADeadline(t *testing.T) {
	for _, tc := range []struct {
		ctx    func(*testing.T) (context.Context, context.CancelFunc)
		name   string
		errors float64
	}{
		{name: "cancelled", ctx: func(t *testing.T) (context.Context, context.CancelFunc) { return context.WithCancel(t.Context()) }},
		{name: "deadline", errors: 1, ctx: func(t *testing.T) (context.Context, context.CancelFunc) {
			return context.WithTimeout(t.Context(), 50*time.Millisecond)
		}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := newFake(t)
			cfg, gh := load(t, false, patLayout)
			r, m, _ := newTestREST(t, f, gh)
			ctx, cancel := tc.ctx(t)
			defer cancel()
			f.route("/repos/acme/app", func(w http.ResponseWriter, req *http.Request) {
				if tc.errors == 0 {
					cancel()
				}
				select {
				case <-req.Context().Done():
				case <-time.After(10 * time.Second):
				}
			})
			if _, err := r.private(ctx, scope(t, cfg, "acme/app")); err == nil {
				t.Fatal("Private answered a read cut short")
			}
			if got := sample(t, m, `manade_github_errors_total{op="visibility"}`); got != tc.errors {
				t.Errorf("visibility errors = %v, want %v", got, tc.errors)
			}
		})
	}
}

func scope(t *testing.T, cfg *config.Config, name string) *config.Scope {
	t.Helper()
	for i := range cfg.Scopes {
		if cfg.Scopes[i].Name == name {
			return &cfg.Scopes[i]
		}
	}
	t.Fatalf("no scope %s", name)
	return nil
}

// As GitHub answered on 30 December 2026, but for the last two.
func TestWhenARunnerEnds(t *testing.T) {
	f := newFake(t)
	cfg, gh := load(t, false, patLayout)
	r, m, _ := newTestREST(t, f, gh)
	path := "/repos/acme/app/actions/runners/deprecations/"
	f.route(path+"2.339.1", jsonOK(`{"runner_version":"2.339.1","registration_deprecates_at":null,"runtime_deprecates_at":null}`))
	f.route(path+"2.337.0", jsonOK(`{"runner_version":"2.337.0","registration_deprecates_at":null,"runtime_deprecates_at":"2026-12-25T15:32:22Z"}`))
	f.route(path+"2.300.0", jsonOK(`{"runner_version":"2.300.0","registration_deprecates_at":"2026-09-29T00:00:00Z","runtime_deprecates_at":"2025-01-15T17:39:44Z"}`))
	f.route(path+"2.301.0", jsonOK(`{"runner_version":"2.301.0","registration_deprecates_at":"2025-01-01T00:00:00Z","runtime_deprecates_at":"2026-01-15T00:00:00Z"}`))
	f.route("/orgs/acme/actions/runners/deprecations/2.337.0", jsonOK(`{"runner_version":"2.337.0","registration_deprecates_at":null,"runtime_deprecates_at":"2026-12-25T15:32:22Z"}`))
	f.route(path+"2.302.0", reply(http.StatusForbidden, `{}`))
	for _, tc := range []struct{ at, version, want string }{
		{"acme/app", "2.339.1", ""},
		{"acme/app", "2.337.0", "2026-12-25T15:32:22Z"},
		{"acme/app", "2.300.0", "2025-01-15T17:39:44Z"},
		{"acme/app", "2.301.0", "2025-01-01T00:00:00Z"},
		{"acme", "2.337.0", "2026-12-25T15:32:22Z"},
		{"acme/app", "2.302.0", "refused"},
		{"acme/app", "2.303.0", "refused"},
		{"acme/app", "2.339.1?page=2", "refused"},
	} {
		at, err := r.RunnerEnd(t.Context(), &scope(t, cfg, tc.at).Place, tc.version)
		got := ""
		switch {
		case err != nil:
			got = "refused"
		case !at.IsZero():
			got = at.Format(time.RFC3339)
		}
		if got != tc.want {
			t.Errorf("%s at %s: %q (%v), want %q", tc.version, tc.at, got, err, tc.want)
		}
	}
	if got := sample(t, m, `manade_github_errors_total{op="runner_end"}`); got != 3 {
		t.Errorf("errors = %v, want each refused one", got)
	}
}

func TestRunnerAtScopeURL(t *testing.T) {
	f := newFake(t)
	cfg, gh := load(t, false, patLayout)
	r, _, _ := newTestREST(t, f, gh)
	f.route("/repos/acme/app/actions/runners/5", jsonOK(`{"status":"online","busy":true}`))
	f.route("/orgs/acme/actions/runners/5", jsonOK(`{"status":"offline","busy":false}`))
	f.route("/repos/acme/app/actions/runners/8", jsonOK(`{"status":"online"}`))
	f.route("/orgs/acme/actions/runners/6", reply(http.StatusForbidden, `{}`))
	f.route("/orgs/acme/actions/runners", jsonOK(`{"total_count":0,"runners":[]}`))
	for _, tc := range []struct {
		name  string
		scope string
		id    int64
		want  Runner
		found bool
		fail  bool
	}{
		{name: "repoBusy", scope: "acme/app", id: 5, want: Runner{Busy: true}, found: true},
		{name: "orgOffline", scope: "acme", id: 5, found: true},
		{name: "orgGone", scope: "acme", id: 7},
		{name: "refusedKeeps", scope: "acme", id: 6, fail: true},
		{name: "noBusyKeeps", scope: "acme/app", id: 8, fail: true},
		// GitHub answers 404 for a repository the token cannot see.
		{name: "invisibleScopeKeeps", scope: "acme/app", id: 9, fail: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got, found, err := r.Runner(t.Context(), &scope(t, cfg, tc.scope).Place, tc.id)
			if got != tc.want || found != tc.found || (err != nil) != tc.fail {
				t.Errorf("Runner = %+v, %v, %v; want %+v, %v, error %v", got, found, err, tc.want, tc.found, tc.fail)
			}
		})
	}
	if c := f.seen("/orgs/acme/actions/runners"); len(c) != 1 || c[0].query != "per_page=1" {
		t.Errorf("runner list reads = %+v, want one, after the gone registration's 404 only", c)
	}
}

// discardSource is the PAT's static source with a Discard, which forgeapi's
// lacks, answering keep in turn.
type discardSource struct {
	forgeapi.CredentialSource
	keep      []bool
	discarded []string
	tokens    int
}

func (d *discardSource) Token(ctx context.Context) (string, error) {
	d.tokens++
	return d.CredentialSource.Token(ctx)
}

func (d *discardSource) Discard(token string) bool {
	d.discarded = append(d.discarded, token)
	keep := len(d.keep) > 0 && d.keep[0]
	if len(d.keep) > 0 {
		d.keep = d.keep[1:]
	}
	return keep
}

func TestGetResendsKeptTokenAfter401(t *testing.T) {
	for _, tc := range []struct {
		name     string
		keep     []bool
		waits    []time.Duration
		refusals int
		sends    int
		status   int
	}{
		{name: "replicationDelay", keep: []bool{true}, refusals: 1, sends: 2, waits: []time.Duration{time.Second}, status: 200},
		{name: "twoDelays", keep: []bool{true, true}, refusals: 2, sends: 3, waits: []time.Duration{time.Second, 2 * time.Second}, status: 200},
		{name: "dropped", keep: []bool{false}, refusals: 1, sends: 1, status: 401},
		{name: "keptThrice", keep: []bool{true, true, true}, refusals: 9, sends: 3, waits: []time.Duration{time.Second, 2 * time.Second}, status: 401},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := newFake(t)
			_, gh := load(t, false, patLayout)
			r, _, _ := newTestREST(t, f, gh)
			waits := noSleep(t)
			var n int
			f.route("/repos/acme/app", func(w http.ResponseWriter, _ *http.Request) {
				if n++; n <= tc.refusals {
					w.WriteHeader(http.StatusUnauthorized)
				}
			})
			src := &discardSource{CredentialSource: gh.Token, keep: tc.keep}
			a, err := r.get(t.Context(), r.plain, src, f.srv.URL+byNumber("/repos/acme/app"))
			if err != nil || a.status != tc.status {
				t.Fatalf("get = %d, %v; want %d", a.status, err, tc.status)
			}
			if got := len(f.seen("/repos/acme/app")); got != tc.sends || src.tokens != 1 {
				t.Errorf("sends = %d with %d token calls, want %d sends of one token", got, src.tokens, tc.sends)
			}
			if len(*waits) != len(tc.waits) || (len(tc.waits) > 0 && (*waits)[len(tc.waits)-1] != tc.waits[len(tc.waits)-1]) {
				t.Errorf("waits = %v, want %v", *waits, tc.waits)
			}
		})
	}
}

func TestGetRetryLeavesRateLimitsToCaller(t *testing.T) {
	f := newFake(t)
	_, gh := load(t, false, patLayout)
	r, _, _ := newTestREST(t, f, gh)
	f.route("/repos/acme/app", reply(http.StatusTooManyRequests, `{}`, "Retry-After", "1"))
	a, err := r.get(t.Context(), r.plain, gh.Token, f.srv.URL+byNumber("/repos/acme/app"))
	if err != nil || a.status != http.StatusTooManyRequests || !errors.Is(a.err(), httpclient.ErrRateLimited) {
		t.Errorf("get = %d, %v; want the 429 answered to the caller", a.status, err)
	}
	if got := len(f.seen("/repos/acme/app")); got != 1 {
		t.Errorf("sends = %d, want 1: a rate limit is not retried inside a request", got)
	}
}

var _ forgeapi.CredentialSource = (*discardSource)(nil)
