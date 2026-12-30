package github

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"maps"
	"net/http"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/cplieger/go/core/urlform"
	"github.com/cplieger/go/httpclient/v2"
	"github.com/cplieger/manade/internal/config"
)

// Sweep timing, from GitHub's REST best practices
// (https://docs.github.com/en/rest/using-the-rest-api/best-practices-for-using-the-rest-api)
// and its rate-limit rules
// (https://docs.github.com/en/rest/using-the-rest-api/rate-limits-for-the-rest-api).
const (
	minSpacing  = 10 * time.Second
	coldRead    = time.Minute
	firstHold   = time.Minute
	maxBackoff  = 15 * time.Minute
	maxHold     = time.Hour // the primary limit's window; a longer server wait is cut to it
	runsWindow  = 1000      // GitHub lists at most this many results for a filtered search
	maxRunPages = runsWindow / 100
	maxJobPages = 50
)

// runStates are the run states whose runs can hold a queued job: a started
// run's later jobs, and a run held for an environment's approval, wait
// inside it.
var runStates = [...]string{"queued", "in_progress", "waiting"}

// QueuedJob is a queued job whose only label is a profile's name, or with no Profile one
// whose Labels no profile answers to. Name and Labels are GitHub's text.
type QueuedJob struct {
	Created time.Time
	Name    string
	Profile string
	Labels  []string
	// Repo is its repository's key.
	Repo  string
	RunID int64
}

// Queue is one repository's read in a sweep. Complete is false when a page
// was lost or its reads are held back: Jobs is then part of its queue at
// most, and funds nothing new. Next is when the sweep reads it again: the next sweep's start, or the end of its
// credential's hold when that is later.
type Queue struct {
	Next, hold time.Time
	Repo       string
	Jobs       []QueuedJob
	Complete   bool
}

// Sweep reads every repository's queued jobs, one request at a time, for
// the settings each Run names. It is not safe for concurrent use: one Run
// at a time is its caller.
type Sweep struct {
	rest *REST
	log  *slog.Logger
	now  func() time.Time
	// profiles maps each profile's name without case to its name, for the
	// sweep in progress.
	profiles map[string]string
	memo     map[memoKey]memo
	quotas   map[string]*quota
	failing  map[string]time.Time
	over     map[memoKey]time.Time
}

// memoKey names a repository's runs list in state, or else run's jobs list.
type memoKey struct {
	repo, state string
	run         int64
}

// memo is a list's last read: its run IDs or its jobs.
type memo struct {
	read, next time.Time
	runs       []int64
	jobs       []QueuedJob
}

// quota is one rate limit's standing (auth.limit): its last rate-limit
// headers, the billed reads of the current sweep, and a hold after a
// rate-limit error, which since marks as standing.
type quota struct {
	reset, since, until time.Time
	backoff             time.Duration
	remaining, limit    int
	billed              int
}

// NewSweep builds the sweep under r's credential.
func NewSweep(r *REST) *Sweep {
	return &Sweep{
		rest: r, log: r.log, now: time.Now, memo: map[memoKey]memo{},
		quotas: map[string]*quota{}, failing: map[string]time.Time{}, over: map[memoKey]time.Time{},
	}
}

// Run sweeps cfg's repositories until ctx ends, handing each sweep's reads
// to sink with the time the sweep ended. hot reports whether the pool has
// free budget, which reads every started run's jobs on every sweep. Each
// sweep starts at least 10 seconds after the previous one ended, later
// when a credential's rate limit needs it (spacing).
func (s *Sweep) Run(ctx context.Context, cfg *config.Config, hot func() bool, sink func(ended time.Time, qs []Queue)) {
	for ctx.Err() == nil {
		qs := s.sweep(ctx, cfg, hot())
		ended, wait := s.now(), s.spacing()
		for i := range qs {
			qs[i].Next = qs[i].hold
			if next := ended.Add(wait); next.After(qs[i].Next) {
				qs[i].Next = next
			}
		}
		sink(ended, qs)
		if sleep(ctx, wait) != nil {
			return
		}
	}
}

func (s *Sweep) sweep(ctx context.Context, cfg *config.Config, hot bool) []Queue {
	for _, q := range s.quotas {
		q.billed = 0
	}
	s.prepare(cfg)
	out := make([]Queue, 0, len(cfg.Repos))
	for i := range cfg.Repos {
		repo := &cfg.Repos[i].Place
		q := Queue{Repo: repo.Key}
		if !s.now().Before(s.quota(repo).until) {
			jobs, err := s.readRepo(ctx, repo, hot)
			q.Jobs, q.Complete = jobs, err == nil
			s.settle(repo, err)
		}
		q.hold = s.quota(repo).until
		out = append(out, q)
	}
	return out
}

// prepare reads cfg's profiles for this sweep, and drops what earlier sweeps
// kept of repositories cfg no longer holds.
func (s *Sweep) prepare(cfg *config.Config) {
	// GitHub matches runs-on labels without case.
	s.profiles = map[string]string{}
	for i := range cfg.Profiles {
		s.profiles[urlform.FoldHostASCII(cfg.Profiles[i].Name)] = cfg.Profiles[i].Name
	}
	held := map[string]bool{}
	for i := range cfg.Repos {
		held[cfg.Repos[i].Key] = true
	}
	maps.DeleteFunc(s.memo, func(k memoKey, _ memo) bool { return !held[k.repo] })
	maps.DeleteFunc(s.failing, func(k string, _ time.Time) bool { return !held[k] })
	maps.DeleteFunc(s.over, func(k memoKey, _ time.Time) bool { return !held[k.repo] })
}

// quota is sc's rate limit's standing, made on first use.
func (s *Sweep) quota(repo *config.Place) *quota {
	name := s.rest.auth.limit(repo)
	q := s.quotas[name]
	if q == nil {
		q = &quota{}
		s.quotas[name] = q
	}
	return q
}

// settle logs a scope's failing reads as a standing state.
func (s *Sweep) settle(repo *config.Place, err error) {
	since, failing := s.failing[repo.Key]
	switch {
	case err == nil && failing:
		s.log.Info("github.queue_read.recovered", "scope", repo.Name, "duration", s.now().Sub(since).Round(time.Second))
		delete(s.failing, repo.Key)
	case err != nil && !failing && !errors.Is(err, context.Canceled):
		s.log.Warn("github.queue_read.failed", "detail", "the scope gets no new funding until a read succeeds", "scope", repo.Name, "error", err)
		s.failing[repo.Key] = s.now()
	}
}

func (s *Sweep) readRepo(ctx context.Context, repo *config.Place, hot bool) ([]QueuedJob, error) {
	started := map[int64]bool{}
	for _, state := range runStates {
		ids, err := s.runs(ctx, repo, state)
		if err != nil {
			return nil, err
		}
		for _, id := range ids {
			started[id] = started[id] || state == "in_progress"
		}
	}
	var jobs []QueuedJob
	for _, id := range slices.Sorted(maps.Keys(started)) {
		js, err := s.jobs(ctx, repo, id, hot || !started[id])
		if err != nil {
			return nil, err
		}
		for _, j := range js {
			j.Repo = repo.Key
			jobs = append(jobs, j)
		}
	}
	maps.DeleteFunc(s.memo, func(k memoKey, _ memo) bool {
		_, listed := started[k.run]
		return k.repo == repo.Key && k.run != 0 && !listed
	})
	return jobs, nil
}

// runs lists the IDs of a scope's runs in state, newest first, up to
// GitHub's window.
func (s *Sweep) runs(ctx context.Context, repo *config.Place, state string) ([]int64, error) {
	key := memoKey{repo: repo.Key, state: state}
	if m, ok := s.memo[key]; ok && s.now().Before(m.next) {
		return m.runs, nil
	}
	var page struct {
		Runs []struct {
			ID int64 `json:"id"`
		} `json:"workflow_runs"`
		Total int `json:"total_count"`
	}
	m, total := memo{read: s.now()}, 0
	err := s.pages(ctx, repo, restPath(repo)+"/actions/runs?status="+state+"&per_page=100", maxRunPages, &m, func(body []byte) error {
		page.Runs = nil
		if err := json.Unmarshal(body, &page); err != nil {
			return err
		}
		for _, r := range page.Runs {
			m.runs = append(m.runs, r.ID)
		}
		total = page.Total
		return nil
	})
	// GitHub's window ends a longer list at its bound, but only a full
	// window is that cut: short pages before it would drop runs unseen.
	if errors.Is(err, errPages) && len(m.runs) >= runsWindow {
		err = nil
	}
	if err != nil {
		return nil, err
	}
	s.window(repo, state, total)
	s.memo[key] = m
	return m.runs, nil
}

// window logs a runs list past GitHub's window as a standing state.
func (s *Sweep) window(repo *config.Place, state string, total int) {
	key := memoKey{repo: repo.Key, state: state}
	since, was := s.over[key]
	switch over := total > runsWindow; {
	case over && !was:
		s.log.Warn("github.queue_read.limit_passed", "detail", "GitHub lists 1,000 runs at most, so the pool orders this scope by its newest 1,000",
			"scope", repo.Name, "state", state, "runs", total)
		s.over[key] = s.now()
	case !over && was:
		s.log.Info("github.queue_read.limit_kept", "scope", repo.Name, "state", state, "runs", total,
			"duration", s.now().Sub(since).Round(time.Second))
		delete(s.over, key)
	}
}

// ofProfile reports a job that a profile can take.
func ofProfile(j QueuedJob) bool { return j.Profile != "" }

// jobs lists run id's queued jobs. A run whose last read showed none that a profile can take, and that need not be fresh, is read again only after
// coldRead, because a started run's list changes with every step and each
// read is billed.
func (s *Sweep) jobs(ctx context.Context, repo *config.Place, id int64, fresh bool) ([]QueuedJob, error) {
	key := memoKey{repo: repo.Key, run: id}
	if m, ok := s.memo[key]; ok && (s.now().Before(m.next) || (!fresh && !slices.ContainsFunc(m.jobs, ofProfile) && s.now().Sub(m.read) < coldRead)) {
		return m.jobs, nil
	}
	m := memo{read: s.now()}
	err := s.pages(ctx, repo, restPath(repo)+"/actions/runs/"+strconv.FormatInt(id, 10)+"/jobs?filter=latest&per_page=100", maxJobPages, &m, func(body []byte) error {
		return s.queued(id, body, &m)
	})
	if err != nil {
		return nil, err
	}
	s.memo[key] = m
	return m.jobs, nil
}

var errNoCreated = errors.New("a queued job carries no created_at")

// githubsOwn are how the labels of GitHub's own runners begin.
var githubsOwn = []string{"ubuntu-", "windows-", "macos-"}

// others answers the labels of a job that no profile takes, nil for one of GitHub's own
// runners.
func others(labels []string) []string {
	if len(labels) == 0 || len(labels) == 1 && slices.ContainsFunc(githubsOwn, func(own string) bool { return strings.HasPrefix(urlform.FoldHostASCII(labels[0]), own) }) {
		return nil
	}
	return labels
}

// queued keeps a jobs page's queued jobs. One whose only label is a profile's
// and that has no created_at fails the page: its zero time would rank it
// oldest in the one queue. Of the others such a one is left out.
func (s *Sweep) queued(id int64, body []byte, m *memo) error {
	var page struct {
		Jobs []struct {
			Created time.Time `json:"created_at"`
			Name    string    `json:"name"`
			Status  string    `json:"status"`
			Labels  []string  `json:"labels"`
		} `json:"jobs"`
	}
	if err := json.Unmarshal(body, &page); err != nil {
		return err
	}
	for _, j := range page.Jobs {
		if j.Status != "queued" {
			continue
		}
		p, known := "", false
		if len(j.Labels) == 1 {
			p, known = s.profiles[urlform.FoldHostASCII(j.Labels[0])]
		}
		switch {
		case known && j.Created.IsZero():
			return errNoCreated
		case known:
			m.jobs = append(m.jobs, QueuedJob{Created: j.Created, Name: j.Name, Profile: p, RunID: id})
		default:
			if l := others(j.Labels); l != nil && !j.Created.IsZero() {
				m.jobs = append(m.jobs, QueuedJob{Created: j.Created, Name: j.Name, Labels: l, RunID: id})
			}
		}
	}
	return nil
}

var errPages = errors.New("github: the list did not end within its page bound")

// pages reads path and each page its Link header names next, up to most
// pages, handing each body to each. The longest x-poll-interval among the
// pages sets m.next. A list still going at its bound fails with errPages.
func (s *Sweep) pages(ctx context.Context, repo *config.Place, path string, most int, m *memo, each func([]byte) error) error {
	u := s.rest.api + path
	for n := 1; ; n++ {
		a, err := s.read(ctx, repo, u)
		if err != nil {
			return err
		}
		if secs, _ := strconv.Atoi(a.header.Get("X-Poll-Interval")); secs > 0 {
			if t := m.read.Add(min(time.Duration(secs)*time.Second, maxHold)); t.After(m.next) {
				m.next = t
			}
		}
		if derr := each(a.body); derr != nil {
			s.rest.rec.GitHubError(opQueue)
			return fmt.Errorf("github: decoding a queue page: %w", derr)
		}
		switch u, err = nextPage(s.rest.api, a.header); {
		case err != nil:
			s.rest.rec.GitHubError(opQueue)
			return err
		case u == "":
			return nil
		case n == most:
			return errPages
		}
	}
}

// read sends one queue read through the revalidation cache, counting its
// result and keeping its rate limit's headers. A rate-limit
// error holds every read on that rate limit (holdFor); any other refusal
// fails this scope's read alone.
func (s *Sweep) read(ctx context.Context, repo *config.Place, u string) (answer, error) {
	src, err := s.rest.auth.sourceFor(repo, readQueue)
	if err != nil {
		return answer{}, err
	}
	q := s.quota(repo)
	hits := s.rest.cache.State().Hits
	a, err := s.rest.get(ctx, s.rest.cached, src, u)
	if err == nil {
		q.track(a.header)
		if rateLimited(&a) {
			s.holdFor(repo, q, a.header)
		}
		err = a.err()
	}
	if err != nil {
		if s.rest.failure(ctx, opQueue) {
			s.rest.rec.QueueRead(readError)
		}
		return a, err
	}
	if !q.since.IsZero() {
		s.log.Info("github.rate_limit.ended", "scope", repo.Name, "wait", s.now().Sub(q.since).Round(time.Second))
		q.since, q.until, q.backoff = time.Time{}, time.Time{}, 0
	}
	if s.rest.cache.State().Hits > hits {
		s.rest.rec.QueueRead(ReadUnchanged)
	} else {
		s.rest.rec.QueueRead(readChanged)
		q.billed++
	}
	return a, nil
}

// holdFor holds q's reads for the answer's Retry-After, else until its
// reset when no request is left, else for a minute doubling on each repeat
// up to 15 minutes. A success ends the hold and its doubling.
func (s *Sweep) holdFor(repo *config.Place, q *quota, h http.Header) {
	now := s.now()
	wait := httpclient.ParseRetryAfterResponse(&http.Response{Header: h})
	if wait <= 0 && h.Get("X-RateLimit-Remaining") == "0" && !q.reset.IsZero() {
		wait = q.reset.Sub(now)
	}
	if wait <= 0 {
		q.backoff = min(max(2*q.backoff, firstHold), maxBackoff)
		wait = q.backoff
	}
	q.until = now.Add(min(wait, maxHold))
	if q.since.IsZero() {
		q.since = now
		s.log.Warn("github.rate_limit.reached", "detail", "queue reads wait until the reset time", "scope", repo.Name, "reset", q.until)
	}
}

// secondaryLimit matches the message of GitHub's secondary rate limit in a
// body lowered by FoldHostASCII; (?i) would fold U+017F to 's'.
var secondaryLimit = regexp.MustCompile(`\bsecondary rate\b`)

// rateLimited reports whether a is GitHub's rate-limit error: a 429, or a
// 403 with Retry-After, no request left, or the secondary limit's message
// (rate-limit rules, above). A 403 for SSO or a missing permission is none.
func rateLimited(a *answer) bool {
	switch a.status {
	case http.StatusTooManyRequests:
		return true
	case http.StatusForbidden:
		return a.header.Get("Retry-After") != "" || a.header.Get("X-RateLimit-Remaining") == "0" || secondaryLimit.MatchString(urlform.FoldHostASCII(string(a.body)))
	}
	return false
}

func (q *quota) track(h http.Header) {
	remaining, err1 := strconv.Atoi(h.Get("X-RateLimit-Remaining"))
	limit, err2 := strconv.Atoi(h.Get("X-RateLimit-Limit"))
	reset, err3 := strconv.ParseInt(h.Get("X-RateLimit-Reset"), 10, 64)
	if err1 == nil && err2 == nil && err3 == nil {
		q.remaining, q.limit, q.reset = remaining, limit, time.Unix(reset, 0)
	}
}

// spacing answers the wait before the next sweep: minSpacing, or longer so
// the billed reads one sweep cost fit before each rate limit's reset in what
// it has left, less a tenth of its limit kept for the other REST reads.
func (s *Sweep) spacing() time.Duration {
	wait, now := minSpacing, s.now()
	for _, q := range s.quotas {
		n, left, until := q.billed, q.remaining-q.limit/10, q.reset.Sub(now)
		switch {
		case n == 0 || until <= 0:
		case left < n:
			wait = max(wait, until)
		default:
			wait = max(wait, until*time.Duration(n)/time.Duration(left))
		}
	}
	return min(wait, maxHold)
}
