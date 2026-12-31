// Package github is manade's GitHub side: an actions/scaleset client per
// scope for its scale sets and JIT configs, and one per session loop, and
// the REST reads behind the one queue and the visibility proofs, sent
// through go/httpclient and go/httpcache with forgeapi's App token sources.
//
// Every GitHub request leaves through the one transport NewTransport builds.
// No job, run or runner name read from GitHub is trusted text: a caller logs
// it through textsafe and never puts it in a label or an argument.
package github

import (
	"bytes"
	"cmp"
	"context"
	"crypto/tls"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/cplieger/forgeapi/v3"
	"github.com/cplieger/go/core/masked"
	"github.com/cplieger/go/core/urlform"
	"github.com/cplieger/go/httpcache/v2"
	"github.com/cplieger/go/httpclient/v2"
	"github.com/cplieger/manade/internal/config"
	"github.com/cplieger/manade/internal/connerr"
)

const (
	apiBase = "https://api.github.com"
	// maxBody caps one REST answer: a page of 100 runs or jobs is well
	// under 1 MiB.
	maxBody = 8 << 20
	// requestTimeout bounds one REST read, its retries included.
	requestTimeout = 30 * time.Second
)

// discardDelays are the waits before a 401's token is sent again when its
// source keeps it: GitHub's replication delay after a mint, the waits
// forgeapi's own transport uses.
var discardDelays = []time.Duration{time.Second, 2 * time.Second}

// sleep is a test seam over the waits this package takes.
var sleep = httpclient.SleepCtx

// NewTransport builds the transport every GitHub request uses: the system
// trust store, TLS 1.2 or newer, and proxy, the control plane's way out.
func NewTransport(proxy func(*http.Request) (*url.URL, error)) *http.Transport {
	t := httpclient.Transport(httpclient.WithProxy(proxy))
	t.TLSClientConfig = &tls.Config{MinVersion: tls.VersionTLS12}
	return t
}

// REST is one credential's REST side: it makes each scope's token source
// on first use and sends the REST reads, every call naming its scope, so
// it serves every settings revision under that credential. It is safe for
// concurrent use; the queue sweep is its cache's only reader.
type REST struct {
	auth   *auth
	plain  *http.Client
	cached *http.Client
	cache  *httpcache.RoundTripper
	rec    Recorder
	log    *slog.Logger
	api    string
}

// NewREST builds the REST side under gh's credential over tr. It sends nothing.
func NewREST(gh *Key, tr http.RoundTripper, rec Recorder, log *slog.Logger) *REST {
	return newREST(gh, tr, apiBase, rec, log)
}

// wayTo is the proxy that proxy names for address, nil for none.
func wayTo(address string, proxy func(*http.Request) (*url.URL, error)) (*url.URL, error) {
	to, err := url.Parse(address)
	if err != nil || proxy == nil {
		return nil, err
	}
	u, err := proxy(&http.Request{URL: to})
	if err != nil {
		return nil, errors.New("github: the proxy of the environment cannot be used") // err can hold its password
	}
	return u, nil
}

// Connection is forgeapi's github.com connection with no credential, by the proxy
// that proxy names for GitHub's API. forgeapi refuses a proxy URL carrying a
// login, so the login moves to ProxyUsername and ProxyPassword.
func Connection(proxy func(*http.Request) (*url.URL, error), log *slog.Logger) (forgeapi.Connection, []forgeapi.Option, error) {
	conn := forgeapi.Connection{WebBaseURL: "https://github.com", Family: forgeapi.FamilyGitHub}
	u, err := wayTo(apiBase, proxy)
	if err != nil {
		return conn, nil, err
	}
	if u != nil {
		out := *u
		if out.User != nil {
			conn.ProxyUsername = out.User.Username()
			if p, ok := out.User.Password(); ok {
				conn.ProxyPassword = masked.NewSecret(p)
			}
			out.User = nil
		}
		conn.Proxy = out.String()
	}
	// GitHub is known by its certificate and no redirect leaves it, so its address may
	// be one of a relay in the house: a VPN's, or 127.0.0.2 on some of GitHub's own
	// runners.
	opts := []forgeapi.Option{forgeapi.WithLogger(log), forgeapi.WithPrivateAddresses(true)}
	if _, err := forgeapi.DestinationOf(conn, opts...); err != nil { // at the start, not with the first key
		return conn, nil, errors.New("github: HTTPS_PROXY or https_proxy: want an http, https or socks5 proxy, and a name before its password")
	}
	return conn, opts, nil
}

func newREST(gh *Key, tr http.RoundTripper, api string, rec Recorder, log *slog.Logger) *REST {
	// 401, 403 and 429 are never retried here: a 401 belongs to the token
	// source, and the queue's rate-limit waits are longer than any request.
	retry := httpclient.NewRetryRoundTripper(tr, httpclient.TransportConfig{CheckRetry: func(_ context.Context, resp *http.Response, err error) (bool, error) {
		if err != nil {
			return httpclient.IsTransient(err), nil
		}
		return resp.StatusCode >= 500 && httpclient.IsRetryableStatus(resp.StatusCode), nil
	}})
	cache := httpcache.NewRoundTripper(retry, httpcache.Config{Held: []httpcache.HeldField{{Name: "Link"}}, FreeNotModified: true})
	client := func(rt http.RoundTripper) *http.Client {
		return &http.Client{Transport: rt, Timeout: 3 * requestTimeout, CheckRedirect: httpclient.RefuseAllRedirects}
	}
	return &REST{auth: newAuth(gh), plain: client(retry), cached: client(cache), cache: cache, rec: rec, log: log, api: api}
}

// discarder is a token source told of a 401 (forgeapi.CredentialSource's
// optional Discard).
type discarder interface {
	Discard(token string) (retry bool)
}

// answer is one REST response, read in full.
type answer struct {
	header http.Header
	body   []byte
	status int
}

func (a *answer) err() error {
	if a.status/100 == 2 {
		return nil
	}
	return &httpclient.StatusError{Code: a.status}
}

// get sends one GET with the scope's token. A 401 is told to the source;
// when the source keeps the token, the same token is sent again after each
// of discardDelays, so a fresh token's replication delay costs no mint.
func (r *REST) get(ctx context.Context, c *http.Client, src forgeapi.CredentialSource, u string) (answer, error) {
	return r.request(ctx, c, src, http.MethodGet, u, nil)
}

// request is get for any method, with body sent as JSON when not nil.
func (r *REST) request(ctx context.Context, c *http.Client, src forgeapi.CredentialSource, method, u string, body []byte) (answer, error) {
	token, err := src.Token(ctx)
	if err != nil {
		return answer{}, fmt.Errorf("github: token: %w", err)
	}
	for i := 0; ; i++ {
		a, err := r.send(ctx, c, method, token, u, body)
		if err != nil || a.status != http.StatusUnauthorized {
			return a, err
		}
		d, ok := src.(discarder)
		if !ok || !d.Discard(token) || i == len(discardDelays) {
			return a, nil
		}
		if err := sleep(ctx, discardDelays[i]); err != nil {
			return a, err
		}
	}
}

// send sends one request with body as JSON, none when body is nil.
func (*REST) send(ctx context.Context, c *http.Client, method, token, u string, body []byte) (answer, error) {
	ctx, cancel := context.WithTimeout(ctx, requestTimeout)
	defer cancel()
	var rd io.Reader = http.NoBody
	if body != nil {
		rd = bytes.NewReader(body)
	}
	req, err := http.NewRequestWithContext(ctx, method, u, rd)
	if err != nil {
		return answer{}, connerr.Wrap("github: request", err)
	}
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	req.Header.Set("Authorization", "Bearer "+token)
	req.Header.Set("Accept", "application/vnd.github+json")
	req.Header.Set("X-GitHub-Api-Version", "2022-11-28")
	resp, err := c.Do(req)
	if err != nil {
		return answer{}, connerr.Wrap("github", err)
	}
	defer func() { _ = resp.Body.Close() }()
	got, err := httpclient.ReadLimitedBody(resp.Body, maxBody)
	if err != nil {
		return answer{}, connerr.Wrap("github: reading the answer", err)
	}
	return answer{status: resp.StatusCode, header: resp.Header, body: got}, nil
}

// getJSON reads u on the plain client into v; found is false on a 404.
func (r *REST) getJSON(ctx context.Context, s *config.Place, u string, v any) (found bool, err error) {
	src, err := r.auth.source(s)
	if err != nil {
		return false, err
	}
	a, err := r.get(ctx, r.plain, src, u)
	if err != nil {
		return false, err
	}
	if a.status == http.StatusNotFound {
		return false, nil
	}
	if err := a.err(); err != nil {
		return false, err
	}
	if err := json.Unmarshal(a.body, v); err != nil {
		return false, fmt.Errorf("github: decoding an answer: %w", err)
	}
	return true, nil
}

// nextPage answers the Link header's next page, which must stay on the API
// origin api: the request carries the token.
func nextPage(api string, h http.Header) (string, error) {
	for part := range strings.SplitSeq(h.Get("Link"), ",") {
		target, params, ok := strings.Cut(strings.TrimSpace(part), ";")
		if !ok || !strings.Contains(params, `rel="next"`) {
			continue
		}
		target = strings.TrimSuffix(strings.TrimPrefix(strings.TrimSpace(target), "<"), ">")
		if !strings.HasPrefix(target, api+"/") {
			return "", errors.New("github: a page link left the API origin")
		}
		return target, nil
	}
	return "", nil
}

// restPath is the REST path of a scope: a repository's by its number, as in the
// links GitHub gives itself, which a new name does not change.
func restPath(s *config.Place) string {
	if s.Kind == config.ScopeOrg {
		return "/orgs/" + s.Owner
	}
	return "/repositories/" + strconv.FormatInt(s.Repository, 10)
}

var errRenamed = errors.New("github: the place has another name now, so nothing is changed there until its account is read again")

// failure counts a failed call of op and reports true, or reports false
// once ctx was cancelled: a call shutdown cut short is no failure. A call
// a deadline ended is one, so only cancellation is spared.
func (r *REST) failure(ctx context.Context, op Op) bool {
	if errors.Is(ctx.Err(), context.Canceled) {
		return false
	}
	r.rec.GitHubError(op)
	return true
}

// private reports whether the repository of s is private and still the
// account's. One under another name than the scope's is an error, since runners
// register at the name, and somebody can have made a public repository under the
// old one. A failed read proves nothing and is counted as a visibility error.
func (r *REST) private(ctx context.Context, s *config.Scope) (bool, error) {
	private, name, err := r.repository(ctx, s)
	if err == nil && private && !urlform.EqualASCIIFold(name, s.Name) {
		err = errRenamed
	}
	if err != nil {
		r.failure(ctx, opVisibility)
	}
	return err == nil && private, err
}

// repository reads the repository of s by its number: its name now, and whether it
// is private and still the account's.
func (r *REST) repository(ctx context.Context, s *config.Scope) (private bool, name string, err error) {
	var repo struct {
		Name    string `json:"full_name"`
		Private *bool  `json:"private"`
		Owner   struct {
			ID int64 `json:"id"`
		} `json:"owner"`
	}
	found, err := r.getJSON(ctx, &s.Place, r.api+restPath(&s.Place), &repo)
	if err == nil && (!found || repo.Private == nil || repo.Owner.ID == 0) {
		err = errors.New("github: the repository answer carries no visibility or owner")
	}
	if err != nil {
		return false, "", err
	}
	return *repo.Private && repo.Owner.ID == s.Account, repo.Name, nil
}

// organization reads the number of the organization that has the name of s now.
func (r *REST) organization(ctx context.Context, s *config.Scope) (int64, error) {
	var org struct {
		ID int64 `json:"id"`
	}
	found, err := r.getJSON(ctx, &s.Place, r.api+restPath(&s.Place), &org)
	if err == nil && (!found || org.ID == 0) {
		err = errors.New("github: the organization answer carries no number")
	}
	return org.ID, err
}

// RunnerEnd answers when GitHub sends a runner of version no more jobs, asked at s: zero
// while no day is set
// (https://docs.github.com/en/rest/actions/self-hosted-runners#get-runner-version-end-of-life-schedule-for-a-repository).
func (r *REST) RunnerEnd(ctx context.Context, s *config.Place, version string) (time.Time, error) {
	var ends struct {
		Joins *time.Time `json:"registration_deprecates_at"` // manade's runners are new for each job
		Runs  *time.Time `json:"runtime_deprecates_at"`
	}
	found, err := r.getJSON(ctx, s, r.api+restPath(s)+"/actions/runners/deprecations/"+url.PathEscape(version), &ends)
	if err == nil && !found {
		err = errNoEnds
	}
	if err != nil {
		r.failure(ctx, opRunnerEnd)
		return time.Time{}, err
	}
	var end time.Time
	for _, at := range []*time.Time{ends.Joins, ends.Runs} {
		if at != nil && (end.IsZero() || at.Before(end)) {
			end = *at
		}
	}
	return end, nil
}

// Runner is a registration's state on GitHub.
type Runner struct {
	Busy bool
}

var (
	errUnseen = errors.New("github: the scope's runner list answers 404 too, so the token may not see the scope")
	errNoEnds = errors.New("github: no answer to when a version of the runner ends")
	errNoBusy = errors.New("github: the runner answer carries no busy flag")
)

// Runner reads registration id at the scope's own runners URL. found is
// false only on that URL's 404 while the scope's runner list still reads,
// so any other failure keeps the container.
func (r *REST) Runner(ctx context.Context, s *config.Place, id int64) (Runner, bool, error) {
	var w struct {
		Busy *bool `json:"busy"`
	}
	runners := r.api + restPath(s) + "/actions/runners"
	found, err := r.getJSON(ctx, s, runners+"/"+strconv.FormatInt(id, 10), &w)
	if err == nil && found && w.Busy == nil {
		err = errNoBusy
	}
	if err == nil && !found {
		// GitHub answers 404 for a scope the token cannot see
		// (https://docs.github.com/en/rest/using-the-rest-api/troubleshooting-the-rest-api).
		var list struct{}
		if seen, lerr := r.getJSON(ctx, s, runners+"?per_page=1", &list); lerr != nil || !seen {
			err = cmp.Or(lerr, errUnseen)
		}
	}
	if err != nil {
		r.failure(ctx, opScaleSet)
		return Runner{}, false, err
	}
	return Runner{Busy: w.Busy != nil && *w.Busy}, found, nil
}
