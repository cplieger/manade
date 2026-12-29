package github

import (
	"context"
	"log/slog"
	"net/http"
	"slices"
	"testing"
	"time"

	"github.com/cplieger/forgeapi/v3"
	"github.com/cplieger/forgeapi/v3/github/githubtest"
)

// The runner's releases as GitHub answered them on 29 December 2026: v2.338.1 was one to
// try. The draft is made up.
func runnerReleases(t *testing.T) (*Releases, *githubtest.Fake) {
	t.Helper()
	gh := githubtest.New(t, forgeapi.ProductGitHubCom)
	gh.AddRepo(&githubtest.Repo{ID: 1, Name: "runner", Owner: forgeapi.Owner{ForgeID: 2, Login: "actions", Kind: forgeapi.OwnerOrg}})
	for i, r := range []githubtest.Release{
		{TagName: "v2.340.0", Draft: true},
		{TagName: "v2.339.1", PublishedAt: day(2026, 12, 16)},
		{TagName: "v2.339.0", PublishedAt: day(2026, 12, 10)},
		{TagName: "v2.338.2", PublishedAt: day(2026, 10, 26)},
		{TagName: "v2.338.1", PublishedAt: day(2026, 10, 22), Prerelease: true},
		{TagName: "v2.338.0", PublishedAt: day(2026, 10, 6)},
	} {
		r.ID, r.CreatedAt = int64(i+1), day(2026, 12, 20).AddDate(0, 0, -i)
		gh.Releases.Add("actions/runner", &r)
	}
	conn, opts := gh.Connection()
	return NewReleases(&conn, append(opts, forgeapi.WithRetries(0)), slog.New(slog.DiscardHandler)), gh
}

func day(y int, m time.Month, d int) time.Time { return time.Date(y, m, d, 14, 0, 0, 0, time.UTC) }

func TestHowFarARunnerIsBehind(t *testing.T) {
	r, _ := runnerReleases(t)
	if err := r.read(t.Context()); err != nil {
		t.Fatal(err)
	}
	for range 2 { // in whatever order GitHub has them
		for running, want := range map[string]struct {
			newest string
			since  time.Time
		}{
			"2.339.1":  {},
			"2.340.0":  {}, // newer than all that is out
			"2.339.0":  {"2.339.1", day(2026, 12, 16)},
			"2.338.2":  {"2.339.1", day(2026, 12, 10)},
			"2.338.0":  {"2.339.1", day(2026, 10, 26)}, // not since the one to try
			"2.99.0":   {"2.339.1", day(2026, 10, 6)},  // by number and not by letter
			"2.339":    {},
			"nonsense": {},
		} {
			if newest, since := r.Behind(running); newest != want.newest || !since.Equal(want.since) {
				t.Errorf("%s: %q since %v, want %q since %v", running, newest, since, want.newest, want.since)
			}
		}
		slices.Reverse(*r.known.Load())
	}
}

// GitHub is asked once somebody wants to know, and what was known stays when a later
// read fails.
func TestTheReleasesAreReadWhenSomebodyAsks(t *testing.T) {
	r, gh := runnerReleases(t)
	ctx, stop := context.WithCancel(t.Context())
	ended := make(chan struct{})
	go func() {
		defer close(ended)
		r.Run(ctx)
	}()
	time.Sleep(50 * time.Millisecond)
	if n := len(gh.Requests()); n != 0 {
		t.Errorf("%d requests before anybody asked", n)
	}
	newest, _ := r.Behind("2.338.2")
	for wait := time.Now().Add(10 * time.Second); newest == "" && time.Now().Before(wait); newest, _ = r.Behind("2.338.2") {
		time.Sleep(5 * time.Millisecond)
	}
	if newest != "2.339.1" {
		t.Errorf("the newest is %q", newest)
	}
	stop()
	<-ended
	gh.Answer("GET /repos/actions/runner/releases", http.StatusForbidden, nil, `{"message":"API rate limit exceeded"}`)
	if err := r.read(t.Context()); err == nil {
		t.Error("a refused read is no error")
	}
	if newest, _ := r.Behind("2.338.2"); newest != "2.339.1" {
		t.Errorf("after a read that failed the newest is %q", newest)
	}
}
