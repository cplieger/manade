package github

import (
	"bytes"
	"context"
	"crypto/rand"
	"crypto/rsa"
	"crypto/sha256"
	"crypto/x509"
	"encoding/json"
	"encoding/pem"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/cplieger/forgeapi/v3"
	"github.com/cplieger/go/slogx/capture"
	"github.com/cplieger/manade/internal/config"
)

const testToken = "test-token"

// testPEM is a throwaway App key generated per test binary, so no key is
// ever committed.
var testPEM = sync.OnceValue(func() string {
	k, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		panic(err)
	}
	der, err := x509.MarshalPKCS8PrivateKey(k)
	if err != nil {
		panic(err)
	}
	return string(pem.EncodeToMemory(&pem.Block{Type: "PRIVATE KEY", Bytes: der}))
})

// numbers are the tests' accounts and repositories at GitHub.
var numbers = map[string]int64{
	"acme": 1, "solo": 2, "other": 3, "acme/app": 11, "acme/web": 12, "solo/tool": 21, "other/web": 31,
}

// served is the scope of the repository or organization name with profiles.
func served(name string, profiles ...string) config.Scope {
	owner, _, repo := strings.Cut(name, "/")
	s := config.Scope{
		Key: fmt.Sprintf("org/%d/%s", numbers[owner], profiles[0]), Name: name, Owner: owner, Account: numbers[owner],
		RunnerGroup: "Default", Kind: config.ScopeOrg, Profiles: profiles,
	}
	if repo {
		s.Key, s.Repository, s.RunnerGroup, s.Kind = fmt.Sprintf("repo/%d", numbers[name]), numbers[name], "", config.ScopeRepo
		s.Repos = []string{s.Key}
	}
	return s
}

// repos are the repositories of scopes, one for each repository's scope.
func repos(scopes []config.Scope) []config.Repo {
	var out []config.Repo
	for i := range scopes {
		if s := &scopes[i]; s.Kind == config.ScopeRepo {
			out = append(out, config.Repo{Place: s.Place, Profiles: s.Profiles, DefaultProfile: s.Profiles[0], WriteVariable: true})
		}
	}
	return out
}

// byNumber is path with a repository's name as the number manade asks by.
func byNumber(path string) string {
	rest, ok := strings.CutPrefix(path, "/repos/")
	owner, rest, _ := strings.Cut(rest, "/")
	end := strings.IndexAny(rest+"/", "/?")
	id := numbers[owner+"/"+rest[:end]]
	if !ok || id == 0 || rest[end:] == "/installation" { // looked up by name
		return path
	}
	return fmt.Sprintf("/repositories/%d%s", id, rest[end:])
}

func installedAs(id int64, s config.Scope) config.Scope { s.InstallationID = id; return s }
func grouped(group string, s config.Scope) config.Scope { s.RunnerGroup = group; return s }

// load answers settings with each profile scopes serve, and the App key when
// app is set and testToken otherwise.
func load(t *testing.T, app bool, scopes []config.Scope) (*config.Config, *config.GitHub) {
	t.Helper()
	set := config.Defaults()
	usual := set.Profiles["default"]
	clear(set.Profiles)
	for i := range scopes {
		for _, name := range scopes[i].Profiles {
			set.Profiles[name] = usual
		}
	}
	cfg := set.Config(slices.Clone(scopes), repos(scopes))
	env := map[string]string{
		"GITHUB_TOKEN": testToken, "GITHUB_APP_CLIENT_ID": "", "GITHUB_APP_PRIVATE_KEY": "",
		"GITHUB_APP_PRIVATE_KEY_FILE": "", "GITHUB_TOKEN_FILE": "", "GITHUB_PROXY": "", "DATA_DIR": "",
	}
	if app {
		env["GITHUB_TOKEN"], env["GITHUB_APP_CLIENT_ID"], env["GITHUB_APP_PRIVATE_KEY"] = "", "Iv1.test", testPEM()
	}
	for k, v := range env {
		t.Setenv(k, v)
		if v == "" {
			_ = os.Unsetenv(k) // blank means unset; t.Setenv restores it
		}
	}
	cp, err := config.LoadControlPlane()
	if err != nil {
		t.Fatalf("config.LoadControlPlane: %v", err)
	}
	return cfg, &cp.GitHub
}

// call is one request the fake GitHub received.
type call struct {
	header http.Header
	path   string
	query  string
	body   string
}

// fakeGitHub is GitHub's REST API on a TLS server: routes answer by path,
// or by "path?query" first, then fallback, and anything else answers 404.
type fakeGitHub struct {
	srv      *httptest.Server
	routes   map[string]http.HandlerFunc
	fallback http.HandlerFunc
	calls    []call
	mu       sync.Mutex
}

// ghesAPI is the API root forgeapi holds an App credential to on a web
// base other than github.com's; a route answers under it too.
const ghesAPI = "/api/v3"

func newFake(t *testing.T) *fakeGitHub {
	t.Helper()
	f := &fakeGitHub{routes: map[string]http.HandlerFunc{}}
	f.srv = httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		r.Body = io.NopCloser(bytes.NewReader(body))
		f.mu.Lock()
		f.calls = append(f.calls, call{header: r.Header.Clone(), path: r.URL.Path, query: r.URL.RawQuery, body: string(body)})
		h, ok := f.handler(r.URL.Path, r.URL.RawQuery)
		if !ok && f.fallback != nil {
			h, ok = f.fallback, true
		}
		f.mu.Unlock()
		if !ok {
			http.NotFound(w, r)
			return
		}
		h(w, r)
	}))
	t.Cleanup(f.srv.Close)
	return f
}

// handler is the route for path and query, by "path?query" first, then
// path, each tried as sent and then without the ghesAPI prefix. Holds f.mu.
func (f *fakeGitHub) handler(path, query string) (http.HandlerFunc, bool) {
	for _, p := range []string{path, strings.TrimPrefix(path, ghesAPI)} {
		if h, ok := f.routes[p+"?"+query]; ok {
			return h, true
		}
		if h, ok := f.routes[p]; ok {
			return h, true
		}
	}
	return nil, false
}

func (f *fakeGitHub) route(key string, h http.HandlerFunc) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.routes[byNumber(key)] = h
}

// seen answers the calls whose path is path, under ghesAPI or not.
func (f *fakeGitHub) seen(path string) []call {
	path = byNumber(path)
	f.mu.Lock()
	defer f.mu.Unlock()
	var out []call
	for _, c := range f.calls {
		if c.path == path || strings.TrimPrefix(c.path, ghesAPI) == path {
			out = append(out, c)
		}
	}
	return out
}

// app serves an App installation: each lookup answers id, and each mint a
// new token.
func (f *fakeGitHub) app(id int64, lookups ...string) {
	for _, p := range lookups {
		f.route(p, jsonOK(fmt.Sprintf(`{"id":%d}`, id)))
	}
	n := 0
	f.route(fmt.Sprintf("/app/installations/%d/access_tokens", id), func(w http.ResponseWriter, _ *http.Request) {
		f.mu.Lock()
		n++
		tok := fmt.Sprintf("ghs_minted%d", n)
		f.mu.Unlock()
		w.WriteHeader(http.StatusCreated)
		_, _ = fmt.Fprintf(w, `{"token":%q,"expires_at":%q}`, tok, time.Now().Add(time.Hour).UTC().Format(time.RFC3339))
	})
}

func jsonOK(body string) http.HandlerFunc {
	return func(w http.ResponseWriter, _ *http.Request) { _, _ = io.WriteString(w, body) }
}

// etagged answers body with a strong ETag, and 304 to a request carrying it.
func etagged(body string, header ...string) http.HandlerFunc {
	tag := strconv.Quote(fmt.Sprintf("%x", sha256.Sum256([]byte(body))))
	return func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("ETag", tag)
		// A 304 carries none of header, as GitHub's omits Link.
		if r.Header.Get("If-None-Match") == tag {
			w.WriteHeader(http.StatusNotModified)
			return
		}
		for i := 0; i+1 < len(header); i += 2 {
			w.Header().Set(header[i], header[i+1])
		}
		_, _ = io.WriteString(w, body)
	}
}

// reply answers code and body with header's name and value pairs.
func reply(code int, body string, header ...string) http.HandlerFunc {
	return func(w http.ResponseWriter, _ *http.Request) {
		for i := 0; i+1 < len(header); i += 2 {
			w.Header().Set(header[i], header[i+1])
		}
		w.WriteHeader(code)
		_, _ = io.WriteString(w, body)
	}
}

// clock is a settable now, safe for concurrent use.
type clock struct {
	t  time.Time
	mu sync.Mutex
}

func (c *clock) now() time.Time {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.t
}

func (c *clock) advance(d time.Duration) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.t = c.t.Add(d)
}

func (c *clock) unix(d time.Duration) string { return strconv.FormatInt(c.now().Add(d).Unix(), 10) }

// newTestREST builds REST over the fake, with forgeapi trusting the fake's
// certificate as its connection's only CA.
func newTestREST(t *testing.T, f *fakeGitHub, gh *config.GitHub) (*REST, *recorder, *capture.Recorder) {
	t.Helper()
	return restOver(t, f, gh, f.srv.Client().Transport.(*http.Transport).Clone())
}

// newBubbleREST is newTestREST with every request, forgeapi's included,
// answered by the fake's handler in the calling goroutine, so a synctest
// bubble's clock runs through forgeapi's holds. Make f outside the bubble.
func newBubbleREST(t *testing.T, f *fakeGitHub, gh *config.GitHub) (*REST, *recorder) {
	t.Helper()
	wire := inProcess{f.srv.Config.Handler}
	r, m, _ := restOver(t, f, gh, wire, forgeapi.WithWireTransport(wire))
	return r, m
}

func restOver(t *testing.T, f *fakeGitHub, gh *config.GitHub, tr http.RoundTripper, opts ...forgeapi.Option) (*REST, *recorder, *capture.Recorder) {
	t.Helper()
	log, rec := capture.New()
	m := &recorder{values: map[string]float64{}}
	ca := pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: f.srv.Certificate().Raw})
	conn := forgeapi.Connection{WebBaseURL: f.srv.URL, APIBaseURL: f.srv.URL + ghesAPI, CABytes: ca, Family: forgeapi.FamilyGitHub}
	opts = append([]forgeapi.Option{forgeapi.WithPrivateAddresses(true), forgeapi.WithLogger(log)}, opts...)
	r, err := newREST(gh, tr, &conn, f.srv.URL, m, log, opts...)
	if err != nil {
		t.Fatalf("newREST: %v", err)
	}
	return r, m, rec
}

// inProcess answers each request with h, sending nothing on a network.
type inProcess struct{ h http.Handler }

func (p inProcess) RoundTrip(req *http.Request) (*http.Response, error) {
	w := httptest.NewRecorder()
	p.h.ServeHTTP(w, req.Clone(req.Context()))
	resp := w.Result()
	resp.Request = req
	return resp, nil
}

// recorder holds what the client recorded under each series' exposition
// name, so a test names the series it asserts.
type recorder struct {
	values map[string]float64
	mu     sync.Mutex
}

func (r *recorder) set(series string, v float64, add bool) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if add {
		v += r.values[series]
	}
	r.values[series] = v
}

func (r *recorder) GitHubError(op Op) {
	r.set(`manade_github_errors_total{op="`+string(op)+`"}`, 1, true)
}

func (r *recorder) QueueRead(res ReadResult) {
	r.set(`manade_rest_reads_total{result="`+string(res)+`"}`, 1, true)
}

var _ Recorder = (*recorder)(nil)

// sample reads one series from r: a counter never counted is 0, any other
// series never set -1.
func sample(t *testing.T, r *recorder, series string) float64 {
	t.Helper()
	r.mu.Lock()
	defer r.mu.Unlock()
	if v, ok := r.values[series]; ok {
		return v
	}
	if strings.Contains(series, "_total{") {
		return 0
	}
	return -1
}

// noSleep records the waits the package asks for and takes none.
func noSleep(t *testing.T) *[]time.Duration {
	t.Helper()
	var waits []time.Duration
	prev := sleep
	sleep = func(ctx context.Context, d time.Duration) error {
		waits = append(waits, d)
		return ctx.Err()
	}
	t.Cleanup(func() { sleep = prev })
	return &waits
}

// runs is a runs-list page holding ids.
func runs(total int, ids ...int64) string {
	parts := make([]string, len(ids))
	for i, id := range ids {
		parts[i] = fmt.Sprintf(`{"id":%d}`, id)
	}
	return fmt.Sprintf(`{"total_count":%d,"workflow_runs":[%s]}`, total, strings.Join(parts, ","))
}

// jobsPage is a jobs-list page; each job is name, status and its labels.
func jobsPage(runID int64, jobs ...[]string) string {
	parts := make([]string, len(jobs))
	for i, j := range jobs {
		labels, _ := json.Marshal(j[2:])
		parts[i] = fmt.Sprintf(`{"run_id":%d,"name":%q,"status":%q,"labels":%s,"created_at":"2026-11-10T08:00:0%dZ"}`, runID, j[0], j[1], labels, i)
	}
	return `{"total_count":` + strconv.Itoa(len(jobs)) + `,"jobs":[` + strings.Join(parts, ",") + `]}`
}
