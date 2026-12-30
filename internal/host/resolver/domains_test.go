package resolver

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"

	"github.com/cplieger/forgeapi/v3"
	"github.com/cplieger/forgeapi/v3/github/githubtest"
	"github.com/cplieger/manade/internal/egress"
)

// inbound is GitHub's actions_inbound list, trimmed.
var inbound = Domains{
	Full:     []string{"github.com", "api.github.com", "codeload.github.com", "ghcr.io"},
	Wildcard: []string{"*.githubusercontent.com", "*.github.com", "ghcr.io"},
}

// fetcher answers its lists in turn, an error at a nil one and once they
// run out.
type fetcher struct {
	lists []*Domains
	calls atomic.Int32
}

func (f *fetcher) fetch(context.Context) (Domains, error) {
	i := int(f.calls.Add(1)) - 1
	if i < len(f.lists) && f.lists[i] != nil {
		return *f.lists[i], nil
	}
	return Domains{}, errors.New("403 rate limit exceeded")
}

func savedPath(t *testing.T) string {
	return filepath.Join(t.TempDir(), "manade", "github-domains.json")
}

func TestSourceStartReadsAndSaves(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		path := savedPath(t)
		s := NewSource((&fetcher{lists: []*Domains{&inbound}}).fetch, path, slog.New(slog.DiscardHandler))
		if s.Matcher().Match("codeload.github.com") || !s.Matcher().Match("api.github.com") {
			t.Error("before Start the list is not the bootstrap list")
		}
		start := time.Now()
		if err := s.Start(t.Context()); err != nil {
			t.Fatal(err)
		}
		if l := s.List(); l.Source != SourceRead || !l.At.Equal(start) || !s.Matcher().Match("codeload.github.com") {
			t.Errorf("List = %+v, want the read list", l)
		}
		fi, err := os.Stat(path)
		if err != nil {
			t.Fatal(err)
		}
		if fi.Mode().Perm() != 0o600 {
			t.Errorf("saved mode %v", fi.Mode().Perm())
		}
		var saved struct {
			At   time.Time `json:"read_at"`
			Full []string  `json:"full_domains"`
		}
		b, _ := os.ReadFile(path)
		if err := json.Unmarshal(b, &saved); err != nil || !saved.At.Equal(start) || !slices.Contains(saved.Full, "codeload.github.com") {
			t.Errorf("saved = %s (%v)", b, err)
		}
	})
}

func TestSourceStartFallsBackToTheSavedCopy(t *testing.T) {
	path := savedPath(t)
	first := NewSource((&fetcher{lists: []*Domains{&inbound}}).fetch, path, slog.New(slog.DiscardHandler))
	if err := first.Start(t.Context()); err != nil {
		t.Fatal(err)
	}
	readAt := first.List().At
	for _, tc := range []struct {
		list *Domains
		name string
	}{
		{name: "on a failed read"},
		{name: "on a read of an empty list", list: &Domains{}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var log bytes.Buffer
			s := NewSource((&fetcher{lists: []*Domains{tc.list}}).fetch, path, slog.New(slog.NewTextHandler(&log, nil)))
			if err := s.Start(t.Context()); err != nil {
				t.Fatal(err)
			}
			l := s.List()
			if l.Source != SourceSaved || !l.At.Equal(readAt) || !s.Matcher().Match("codeload.github.com") {
				t.Errorf("List = %+v, want the saved copy with its read time %v", l, readAt)
			}
			if !strings.Contains(log.String(), "saved copy") {
				t.Errorf("log = %q, want the fallback logged", log.String())
			}
		})
	}
}

func TestSourceStartRefusesWithNoList(t *testing.T) {
	path := savedPath(t)
	s := NewSource((&fetcher{}).fetch, path, slog.New(slog.DiscardHandler))
	err := s.Start(t.Context())
	if err == nil || !strings.HasPrefix(err.Error(), "there is no saved copy, and the read failed: ") || strings.Contains(err.Error(), "403") {
		t.Errorf("Start = %v, want a refusal naming the missing copy in fixed words", err)
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(`{"read_at":"2026-11-01T00:00:00Z","full_domains":[]}`), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := s.Start(t.Context()); err == nil || !strings.HasPrefix(err.Error(), "the saved copy did not load, and the read failed: ") || strings.Contains(err.Error(), path) {
		t.Errorf("Start = %v, want an empty saved copy refused in fixed words", err)
	}
}

func TestSourceRefusesABadRead(t *testing.T) {
	for _, tc := range []struct {
		list Domains
		name string
		want string
	}{
		{name: "an empty list", want: "empty"},
		{name: "a bad name", list: Domains{Full: []string{"a b"}}, want: "full domains[0]"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			s := NewSource((&fetcher{lists: []*Domains{&tc.list}}).fetch, savedPath(t), slog.New(slog.DiscardHandler))
			if err := s.Start(t.Context()); err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Errorf("Start = %v, want a refusal naming %s", err, tc.want)
			}
			if s.List().Source == SourceRead {
				t.Errorf("List = %+v, want the bad read not in use", s.List())
			}
		})
	}
}

func TestSourceStartsOnAnUnsavedRead(t *testing.T) {
	dir := t.TempDir()
	blocker := filepath.Join(dir, "file")
	if err := os.WriteFile(blocker, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	s := NewSource((&fetcher{lists: []*Domains{&inbound}}).fetch, filepath.Join(blocker, "github-domains.json"), slog.New(slog.DiscardHandler))
	if err := s.Start(t.Context()); err != nil || s.List().Source != SourceRead {
		t.Errorf("Start = %v, List %+v, want the read list in use though unsaved", err, s.List())
	}
}

func TestSourceRunRefreshesEverySixHours(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		f := &fetcher{lists: []*Domains{&inbound, nil, {Full: []string{"api.github.com", "github.com"}}}}
		s := NewSource(f.fetch, savedPath(t), slog.New(slog.DiscardHandler))
		if err := s.Start(t.Context()); err != nil {
			t.Fatal(err)
		}
		first := s.List().At
		ctx, cancel := context.WithCancel(t.Context())
		done := make(chan struct{})
		go func() { s.Run(ctx); close(done) }()
		time.Sleep(domainsRefresh + time.Second)
		if f.calls.Load() != 2 || !s.List().At.Equal(first) || !s.Matcher().Match("codeload.github.com") {
			t.Errorf("after a failed refresh: calls %d, list %+v, want the last good list kept", f.calls.Load(), s.List())
		}
		time.Sleep(domainsRefresh)
		if f.calls.Load() != 3 || s.Matcher().Match("codeload.github.com") || s.List().At.Equal(first) {
			t.Errorf("after a good refresh: calls %d, list %+v, want the new list", f.calls.Load(), s.List())
		}
		cancel()
		<-done
	})
}

// GitHub counts the questions without a sign-in by address, which many can share. A machine
// that starts for the first time then says so, and not that the cause is unknown.
func TestGitHubsLimitIsNamed(t *testing.T) {
	for i, tc := range []struct {
		name string
		wire metaWire
	}{
		{"GitHub refuses", metaWire{remaining: 50, refuses: true}},
		{"nothing is left to ask with", metaWire{remaining: 0}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) { // whose hour ends before that of the other tests begins
				time.Sleep(time.Duration(i) * 2 * time.Hour)
				fetch := FetchGitHub(forgeapi.WithRetries(0), forgeapi.WithLogger(slog.New(slog.DiscardHandler)), forgeapi.WithWireTransport(&tc.wire))
				err := NewSource(fetch, savedPath(t), slog.New(slog.DiscardHandler)).Start(t.Context())
				const want = "there is no saved copy, and the read failed: GitHub takes no more questions from this address for up to an hour"
				if asked := slices.Contains(tc.wire.sent, egress.GitHubAPI+" /meta"); err == nil || err.Error() != want || asked != tc.wire.refuses {
					t.Errorf("Start = %v after %q, want %q", err, tc.wire.sent, want)
				}
			})
		})
	}
}

func TestFetchGitHub(t *testing.T) {
	t.Run("reads the list anonymously over one client", func(t *testing.T) {
		f := githubtest.New(t, forgeapi.ProductGitHubCom)
		f.Actions.SetInboundDomains(inbound.Full, inbound.Wildcard)
		_, reach := f.Connection()
		fetch := FetchGitHub(append(reach, forgeapi.WithRetries(0), forgeapi.WithReadCache(0), forgeapi.WithLogger(slog.New(slog.DiscardHandler)))...)
		for range 2 {
			d, err := fetch(t.Context())
			if err != nil || !slices.Equal(d.Full, inbound.Full) || !slices.Equal(d.Wildcard, inbound.Wildcard) {
				t.Fatalf("FetchGitHub = %+v, %v, want %+v", d, err, inbound)
			}
		}
		if n := f.Sent("GET /versions"); n != 1 {
			t.Errorf("GET /versions sent %d times, want once on one client", n)
		}
		if n := f.Sent("GET /meta"); n != 2 {
			t.Errorf("GET /meta sent %d times, want 2", n)
		}
		for _, r := range f.Requests() {
			if r.Authorized {
				t.Errorf("%s carried a credential", r.Route)
			}
		}
	})
	t.Run("a metadata naming no list is an error", func(t *testing.T) {
		f := githubtest.New(t, forgeapi.ProductGitHubCom)
		_, reach := f.Connection()
		fetch := FetchGitHub(append(reach, forgeapi.WithRetries(0), forgeapi.WithLogger(slog.New(slog.DiscardHandler)))...)
		_, err := fetch(t.Context())
		if fe, ok := errors.AsType[*forgeapi.Error](err); !ok || fe.Kind != forgeapi.KindUnsupported {
			t.Errorf("FetchGitHub = %v, want KindUnsupported", err)
		}
	})
	t.Run("reads from the one host the bootstrap list admits", func(t *testing.T) {
		w := &metaWire{remaining: 59}
		fetch := FetchGitHub(forgeapi.WithRetries(0), forgeapi.WithLogger(slog.New(slog.DiscardHandler)), forgeapi.WithWireTransport(w))
		if _, err := fetch(t.Context()); err != nil {
			t.Fatalf("FetchGitHub = %v, want the list", err)
		}
		if !slices.Contains(w.sent, egress.GitHubAPI+" /meta") {
			t.Errorf("FetchGitHub sent %v, want GET /meta among them", w.sent)
		}
		for _, r := range w.sent {
			if h, _, _ := strings.Cut(r, " "); h != egress.GitHubAPI {
				t.Errorf("FetchGitHub reached %s, want only %s", r, egress.GitHubAPI)
			}
		}
	})
	t.Run("reads with half the anonymous hour spent", func(t *testing.T) {
		w := &metaWire{remaining: 30}
		fetch := FetchGitHub(forgeapi.WithRetries(0), forgeapi.WithLogger(slog.New(slog.DiscardHandler)), forgeapi.WithWireTransport(w))
		d, err := fetch(t.Context())
		if err != nil || !slices.Equal(d.Full, inbound.Full) || !slices.Equal(d.Wildcard, inbound.Wildcard) {
			t.Errorf("FetchGitHub = %+v, %v, want %+v", d, err, inbound)
		}
	})
	t.Run("a refused open is every read's error", func(t *testing.T) {
		fetch := FetchGitHub(forgeapi.WithReadConcurrency(0))
		for range 2 {
			_, err := fetch(t.Context())
			if fe, ok := errors.AsType[*forgeapi.Error](err); !ok || fe.Code != forgeapi.CodeBudgetInvalid {
				t.Errorf("FetchGitHub = %v, want the open's refusal", err)
			}
		}
	})
}

// metaWire answers GET /versions, reporting remaining of GitHub's anonymous
// hour, and GET /meta with inbound, recording each request's host and path.
type metaWire struct {
	sent      []string
	remaining int
	// refuses has it answer the list with GitHub's word on the limit.
	refuses bool
}

func (w *metaWire) RoundTrip(r *http.Request) (*http.Response, error) {
	w.sent = append(w.sent, r.URL.Hostname()+" "+r.URL.Path)
	body := `["2022-11-28"]`
	if strings.HasSuffix(r.URL.Path, "/meta") {
		b, err := json.Marshal(map[string]any{"domains": map[string]any{"actions_inbound": map[string]any{"full_domains": inbound.Full, "wildcard_domains": inbound.Wildcard}}})
		if err != nil {
			return nil, err
		}
		body = string(b)
	}
	status, left := http.StatusOK, w.remaining
	if w.refuses && strings.HasSuffix(r.URL.Path, "/meta") {
		status, left, body = http.StatusForbidden, 0, `{"message": "API rate limit exceeded for 203.0.113.7."}`
	}
	h := http.Header{}
	h.Set("Content-Type", "application/json")
	h.Set("X-GitHub-Request-Id", "1")
	h.Set("X-RateLimit-Resource", "core")
	h.Set("X-RateLimit-Limit", "60")
	h.Set("X-RateLimit-Remaining", strconv.Itoa(left))
	h.Set("X-RateLimit-Reset", strconv.FormatInt(time.Now().Add(time.Hour).Unix(), 10))
	return &http.Response{StatusCode: status, Header: h, Body: io.NopCloser(strings.NewReader(body)), Request: r}, nil
}
