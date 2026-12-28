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
	"strconv"
	"strings"
	"time"

	"github.com/cplieger/forgeapi/v3"
	"github.com/cplieger/go/httpcache/v2"
	"github.com/cplieger/go/httpclient/v2"
	"github.com/cplieger/go/masked"
	"github.com/cplieger/go/urlform"
	"github.com/cplieger/manade/internal/config"
)

const (
	apiBase = "https://api.github.com"
	// maxBody caps one REST answer: a page of 100 runs or jobs is well
	// under 1 MiB.
	maxBody = 8 << 20
	// requestTimeout bounds one REST read, its retries included.
	requestTimeout = 30 * time.Second
	// maxGroupPages bounds the runner-group list at 1,000 groups.
	maxGroupPages = 10
)

// discardDelays are the waits before a 401's token is sent again when its
// source keeps it: GitHub's replication delay after a mint, the waits
// forgeapi's own transport uses.
var discardDelays = []time.Duration{time.Second, 2 * time.Second}

// sleep is a test seam over the waits this package takes.
var sleep = httpclient.SleepCtx

// NewTransport builds the transport every GitHub request uses: the system
// trust store, TLS 1.2 or newer, and proxy, GITHUB_PROXY's URL, as the
// only proxy. The environment's proxy variables are never read, so no
// process-wide setting can send GitHub traffic where the config does not.
func NewTransport(proxy masked.Secret) (*http.Transport, error) {
	t := httpclient.Transport()
	t.Proxy = nil
	if !proxy.IsZero() {
		u, err := config.ParseProxy(proxy.Reveal())
		if err != nil {
			return nil, fmt.Errorf("github: transport: GITHUB_PROXY: %w", err)
		}
		t.Proxy = http.ProxyURL(u)
	}
	t.TLSClientConfig = &tls.Config{MinVersion: tls.VersionTLS12}
	return t, nil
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

// NewREST builds the REST side under gh's credential over tr. It sends
// nothing: installations resolve on first use. It refuses a PAT forgeapi's
// static source refuses.
func NewREST(gh *config.GitHub, tr http.RoundTripper, rec Recorder, log *slog.Logger) (*REST, error) {
	conn, opts := connection(gh, log)
	return newREST(gh, tr, &conn, apiBase, rec, log, opts...)
}

// connection is forgeapi's github.com connection under gh, through
// GITHUB_PROXY when it is set. forgeapi refuses a proxy URL carrying a
// login, so the login moves to ProxyUsername and ProxyPassword.
func connection(gh *config.GitHub, log *slog.Logger) (forgeapi.Connection, []forgeapi.Option) {
	conn := forgeapi.Connection{WebBaseURL: "https://github.com", Family: forgeapi.FamilyGitHub, Proxy: gh.Proxy.Reveal()}
	if u, err := config.ParseProxy(conn.Proxy); err == nil && u.User != nil {
		conn.ProxyUsername = u.User.Username()
		if p, ok := u.User.Password(); ok {
			conn.ProxyPassword = masked.NewSecret(p)
		}
		u.User = nil
		conn.Proxy = u.String()
	}
	return conn, []forgeapi.Option{forgeapi.WithLogger(log)}
}

func newREST(gh *config.GitHub, tr http.RoundTripper, conn *forgeapi.Connection, api string, rec Recorder, log *slog.Logger, opts ...forgeapi.Option) (*REST, error) {
	a, err := newAuth(gh, conn, opts)
	if err != nil {
		return nil, err
	}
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
	return &REST{auth: a, plain: client(retry), cached: client(cache), cache: cache, rec: rec, log: log, api: api}, nil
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

// request is get for any method, with body sent as JSON when not nil. A
// token refused for a reinstall is counted as an installation error too.
func (r *REST) request(ctx context.Context, c *http.Client, src forgeapi.CredentialSource, method, u string, body []byte) (answer, error) {
	token, err := src.Token(ctx)
	if err != nil {
		if r.auth.reinstalled(src, err) {
			r.failure(ctx, opInstallation)
		}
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
		return answer{}, fmt.Errorf("github: request: %w", httpclient.LogSafeError(err))
	}
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	req.Header.Set("Authorization", "Bearer "+token)
	req.Header.Set("Accept", "application/vnd.github+json")
	req.Header.Set("X-GitHub-Api-Version", "2022-11-28")
	resp, err := c.Do(req)
	if err != nil {
		return answer{}, fmt.Errorf("github: %w", httpclient.RedactTransportError(err, "", httpclient.Secret(token)))
	}
	defer func() { _ = resp.Body.Close() }()
	got, err := httpclient.ReadLimitedBody(resp.Body, maxBody)
	if err != nil {
		return answer{}, fmt.Errorf("github: reading the answer: %w", httpclient.LogSafeError(err))
	}
	return answer{status: resp.StatusCode, header: resp.Header, body: got}, nil
}

// getJSON reads u on the plain client into v; found is false on a 404.
func (r *REST) getJSON(ctx context.Context, s *config.Place, u string, v any) (h http.Header, found bool, err error) {
	src, err := r.auth.source(s)
	if err != nil {
		return nil, false, err
	}
	a, err := r.get(ctx, r.plain, src, u)
	if err != nil {
		return nil, false, err
	}
	if a.status == http.StatusNotFound {
		return a.header, false, nil
	}
	if err := a.err(); err != nil {
		return nil, false, err
	}
	if err := json.Unmarshal(a.body, v); err != nil {
		return nil, false, fmt.Errorf("github: decoding an answer: %w", err)
	}
	return a.header, true, nil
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

var (
	errNoGroup      = errors.New("github: the scope's runner group is not among the account's runner groups")
	errGroupsUnseen = errors.New("github: the account's runner groups answer 404, so the token may not see the account")
	errRenamed      = errors.New("github: the repository has another name now, so nothing is registered until its account is read again")
	errGroupPublic  = errors.New("github: the runner group answer carries no public-repository setting")
)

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

// Private reports whether only private repositories of the scope's account reach
// it: a repo scope's repository is private and still the account's, or an
// organization scope's runner group admits no public repository. A repository
// under another name than the scope's is an error, since runners register at the
// name, and somebody can have made a public repository under the old one. A failed read proves nothing
// and is counted as a visibility error.
func (r *REST) Private(ctx context.Context, s *config.Scope) (bool, error) {
	ok, err := r.private(ctx, s)
	if err != nil {
		r.failure(ctx, opVisibility)
	}
	return ok, err
}

func (r *REST) private(ctx context.Context, s *config.Scope) (bool, error) {
	if s.Kind == config.ScopeRepo {
		var repo struct {
			Name    string `json:"full_name"`
			Private *bool  `json:"private"`
			Owner   struct {
				ID int64 `json:"id"`
			} `json:"owner"`
		}
		_, found, err := r.getJSON(ctx, &s.Place, r.api+restPath(&s.Place), &repo)
		if err == nil && (!found || repo.Private == nil || repo.Owner.ID == 0) {
			err = errors.New("github: the repository answer carries no visibility or owner")
		}
		if err == nil && *repo.Private && repo.Owner.ID == s.Account && !urlform.EqualASCIIFold(repo.Name, s.Name) {
			err = errRenamed
		}
		return err == nil && *repo.Private && repo.Owner.ID == s.Account, err
	}
	return r.privateGroup(ctx, s)
}

// privateGroup reads the scope's runner group through the list's pages.
func (r *REST) privateGroup(ctx context.Context, s *config.Scope) (bool, error) {
	u := r.api + restPath(&s.Place) + "/actions/runner-groups?per_page=100"
	for range maxGroupPages {
		var list struct {
			Groups []struct {
				Public *bool  `json:"allows_public_repositories"`
				Name   string `json:"name"`
			} `json:"runner_groups"`
		}
		h, found, err := r.getJSON(ctx, &s.Place, u, &list)
		if err != nil || !found {
			return false, cmp.Or(err, errGroupsUnseen)
		}
		for _, g := range list.Groups {
			switch {
			case !urlform.EqualASCIIFold(g.Name, s.RunnerGroup):
			case g.Public == nil:
				return false, errGroupPublic
			default:
				return !*g.Public, nil
			}
		}
		if u, err = nextPage(r.api, h); err != nil || u == "" {
			return false, cmp.Or(err, errNoGroup)
		}
	}
	return false, errPages
}

// Runner is a registration's state on GitHub.
type Runner struct {
	Busy bool
}

var (
	errUnseen = errors.New("github: the scope's runner list answers 404 too, so the token may not see the scope")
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
	_, found, err := r.getJSON(ctx, s, runners+"/"+strconv.FormatInt(id, 10), &w)
	if err == nil && found && w.Busy == nil {
		err = errNoBusy
	}
	if err == nil && !found {
		// GitHub answers 404 for a scope the token cannot see
		// (https://docs.github.com/en/rest/using-the-rest-api/troubleshooting-the-rest-api).
		var list struct{}
		if _, seen, lerr := r.getJSON(ctx, s, runners+"?per_page=1", &list); lerr != nil || !seen {
			err = cmp.Or(lerr, errUnseen)
		}
	}
	if err != nil {
		r.failure(ctx, opScaleSet)
		return Runner{}, false, err
	}
	return Runner{Busy: w.Busy != nil && *w.Busy}, found, nil
}
