package github

import (
	"context"
	"log/slog"
	"slices"
	"strconv"
	"strings"
	"sync/atomic"
	"time"

	"github.com/cplieger/forgeapi/v3"
)

const (
	// readReleasesEvery is how often GitHub's releases of its runner are read, and
	// readReleasesRetry how soon where that failed: an address that others use too gets
	// its next 60 requests at some moment within the hour.
	readReleasesEvery, readReleasesRetry = 6 * time.Hour, 10 * time.Minute
	readReleasesWait                     = time.Minute
)

// Releases knows when each version of GitHub's runner came out. It asks with no key:
// everybody may read them, and four reads a day are far below what GitHub allows an
// address. It asks nothing before somebody wants to know.
type Releases struct {
	conn  forgeapi.Connection
	opts  []forgeapi.Option
	log   *slog.Logger
	asked chan struct{}
	// known is nil before the first read that worked.
	known atomic.Pointer[[]release]
}

type release struct {
	at      time.Time
	version version
}

// version is a version of the runner, which has three numbers.
type version [3]int

func (v version) String() string {
	return strconv.Itoa(v[0]) + "." + strconv.Itoa(v[1]) + "." + strconv.Itoa(v[2])
}

func parseVersion(s string) (v version, ok bool) {
	parts := strings.Split(s, ".")
	if len(parts) != len(v) {
		return v, false
	}
	for i, p := range parts {
		n, err := strconv.ParseUint(p, 10, 31)
		if err != nil {
			return v, false
		}
		v[i] = int(n)
	}
	return v, true
}

// NewReleases answers a Releases that asks GitHub by conn, which has no key.
func NewReleases(conn *forgeapi.Connection, opts []forgeapi.Option, log *slog.Logger) *Releases {
	r := &Releases{conn: *conn, opts: opts, log: log, asked: make(chan struct{}, 1)}
	r.conn.Anonymous = true
	return r
}

// Behind answers GitHub's newest runner, and when the first one came out that is newer
// than running: zero where none is, or where nobody knows yet.
func (r *Releases) Behind(running string) (newest string, since time.Time) {
	known := r.known.Load()
	if known == nil {
		select {
		case r.asked <- struct{}{}:
		default:
		}
		return "", time.Time{}
	}
	v, ok := parseVersion(running)
	if !ok {
		return "", time.Time{}
	}
	var best version
	for _, k := range *known {
		if slices.Compare(k.version[:], v[:]) <= 0 {
			continue
		}
		if since.IsZero() || k.at.Before(since) {
			since = k.at
		}
		if slices.Compare(k.version[:], best[:]) > 0 {
			best = k.version
		}
	}
	if since.IsZero() {
		return "", since
	}
	return best.String(), since
}

// Run reads the releases once Behind has been asked, and again and again from then on,
// until ctx ends. A read that fails leaves what was known.
func (r *Releases) Run(ctx context.Context) {
	select {
	case <-ctx.Done():
		return
	case <-r.asked:
	}
	for failed := false; ; {
		next := readReleasesEvery
		err := r.read(ctx)
		if err != nil {
			next = readReleasesRetry
		}
		if err != nil && !failed && ctx.Err() == nil {
			r.log.Warn("GitHub's list of runner versions could not be read, so it is read again every ten minutes until it can", "error", err)
		}
		failed = err != nil
		t := time.NewTimer(next)
		select {
		case <-ctx.Done():
			t.Stop()
			return
		case <-t.C:
		}
	}
}

// read reads the newest page, which goes back more than a year. Without a key GitHub
// lists no draft.
func (r *Releases) read(ctx context.Context) error {
	ctx, cancel := context.WithTimeout(ctx, readReleasesWait)
	defer cancel()
	c, err := forgeapi.Open(ctx, r.conn, r.opts...)
	if err != nil {
		return err
	}
	defer c.Close()
	page, err := c.ListReleases(ctx, forgeapi.RepoRef{Selector: "actions/runner"})
	if err != nil {
		return err
	}
	var known []release
	for i := range page.Items {
		rel := &page.Items[i]
		v, ok := parseVersion(strings.TrimPrefix(rel.TagName, "v"))
		if ok && !rel.Prerelease {
			known = append(known, release{at: rel.PublishedAt, version: v})
		}
	}
	r.known.Store(&known)
	return nil
}
