package resolver

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"log/slog"
	"sync/atomic"
	"time"

	"github.com/cplieger/forgeapi/v3"
	"github.com/cplieger/forgeapi/v3/github/actions"
	"github.com/cplieger/go/core/filesafe"
	"github.com/cplieger/manade/internal/connerr"
)

// domainsRefresh is how often a host reads the list again.
const domainsRefresh = 6 * time.Hour

// savedLimit caps the saved list's size.
const savedLimit = 8 << 20

// Where a List came from.
const (
	SourceRead  = "read"
	SourceSaved = "saved"
)

// List is a domain list, when it was read from GitHub and whether this run
// read it or loaded the saved copy. The zero At is the bootstrap list.
type List struct {
	At     time.Time
	Source string
	Domains
}

type savedList struct {
	At time.Time `json:"read_at"`
	Domains
}

// errCrowded is GitHub's refusal of a read without a sign-in, of which it allows 60 an hour
// for each address, of whoever is behind it.
var errCrowded = connerr.Fixed("GitHub takes no more questions from this address for up to an hour")

// crowded names GitHub's limit where err is that, refused by GitHub or held back until it
// ends.
func crowded(err error) error {
	if fe, ok := errors.AsType[*forgeapi.Error](err); ok && (fe.Kind == forgeapi.KindRateLimited || fe.Kind == forgeapi.KindDeferred) {
		return fmt.Errorf("%w: %w", errCrowded, err)
	}
	return err
}

// Fetch answers GitHub's list of the names self-hosted runners reach.
type Fetch func(ctx context.Context) (Domains, error)

// FetchGitHub answers the Fetch that reads github.com's Actions inbound
// domains through one anonymous client with opts. A refused open is every
// read's error.
func FetchGitHub(opts ...forgeapi.Option) Fetch {
	conn := forgeapi.Connection{WebBaseURL: "https://github.com", Family: forgeapi.FamilyGitHub, Anonymous: true}
	c, openErr := forgeapi.Open(context.Background(), conn, opts...)
	return func(ctx context.Context) (Domains, error) {
		if openErr != nil {
			return Domains{}, openErr
		}
		d, err := actions.InboundDomains(ctx, c)
		if err != nil {
			return Domains{}, crowded(err)
		}
		return Domains{Full: d.Full, Wildcard: d.Wildcard}, nil
	}
}

type current struct {
	m    *Matcher
	list List
}

// Source holds a host's domain list: the bootstrap list until Start, then
// the last good read, saved at path after each one. Its methods are safe
// for concurrent use.
type Source struct {
	fetch Fetch
	log   *slog.Logger
	cur   atomic.Pointer[current]
	path  string
}

// NewSource answers a Source holding bootstrap.
func NewSource(fetch Fetch, path string, log *slog.Logger) *Source {
	s := &Source{fetch: fetch, path: path, log: log}
	s.cur.Store(&current{m: newMatcher(bootstrap), list: List{Domains: bootstrap}})
	return s
}

// Matcher answers the current list's Matcher.
func (s *Source) Matcher() *Matcher { return s.cur.Load().m }

// List answers the current list.
func (s *Source) List() List { return s.cur.Load().list }

// Start reads the list, through the host's resolver, which must be serving
// with this Source's Matcher; when the read fails it loads the saved copy.
// It fails only when neither gives a list, in fixed words and the read's
// class (connerr.Wrap).
func (s *Source) Start(ctx context.Context) error {
	err := s.refresh(ctx)
	if err == nil {
		return nil
	}
	if _, ok := errors.AsType[*saveError](err); ok {
		s.log.Warn("resolver.github_domains.save_failed", "detail", "a restart during a GitHub outage will not start", "error", err)
		return nil
	}
	l, found, lerr := s.load(ctx)
	switch {
	case lerr != nil:
		return connerr.Wrap("the saved copy did not load, and the read failed", err)
	case !found:
		return connerr.Wrap("there is no saved copy, and the read failed", err)
	}
	s.cur.Store(&current{m: newMatcher(l.Domains), list: l})
	s.log.Warn("resolver.github_domains.read_failed", "detail", "the saved copy is used", "error", err, "read_at", l.At)
	return nil
}

type saveError struct{ err error }

func (e *saveError) Error() string { return "saving GitHub's domain list: " + e.err.Error() }
func (e *saveError) Unwrap() error { return e.err }

// refresh reads the list once. A good read replaces the list, then is saved;
// a failed one keeps the last good list.
func (s *Source) refresh(ctx context.Context) error {
	d, err := s.fetch(ctx)
	if err != nil {
		return fmt.Errorf("reading GitHub's meta: %w", err)
	}
	if err = d.check(); err != nil {
		return fmt.Errorf("GitHub's meta domains.actions_inbound: %w", err)
	}
	l := List{At: time.Now(), Source: SourceRead, Domains: d}
	s.cur.Store(&current{m: newMatcher(d), list: l})
	b, err := json.Marshal(savedList{At: l.At, Domains: d})
	if err == nil {
		_, err = filesafe.WriteFile(ctx, s.path, b, filesafe.WithMode(0o600), filesafe.WithMkdirAll(true))
	}
	if err != nil {
		return &saveError{err: err}
	}
	return nil
}

func (s *Source) load(ctx context.Context) (List, bool, error) {
	b, err := filesafe.ReadBounded(ctx, s.path, savedLimit)
	if errors.Is(err, fs.ErrNotExist) {
		return List{}, false, nil
	}
	if err != nil {
		return List{}, false, fmt.Errorf("reading the saved copy: %w", err)
	}
	var sl savedList
	if err := json.Unmarshal(b, &sl); err != nil {
		return List{}, false, fmt.Errorf("the saved copy: %w", err)
	}
	if err := sl.check(); err != nil {
		return List{}, false, fmt.Errorf("the saved copy: %w", err)
	}
	return List{At: sl.At, Source: SourceSaved, Domains: sl.Domains}, true, nil
}

// Run reads the list every domainsRefresh until ctx ends, logging a failed
// read at WARN.
func (s *Source) Run(ctx context.Context) {
	t := time.NewTicker(domainsRefresh)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
			if err := s.refresh(ctx); err != nil && ctx.Err() == nil {
				s.log.Warn("resolver.github_domains.refresh_failed", "detail", "the last good list is kept", "error", err, "read_at", s.List().At)
			}
		}
	}
}
