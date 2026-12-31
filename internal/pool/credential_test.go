package pool

import (
	"context"
	"log/slog"
	"slices"
	"strings"
	"sync"
	"testing"
	"testing/synctest"
	"time"

	"github.com/cplieger/manade/internal/config"
	"github.com/cplieger/manade/internal/github"
)

// With no credential the settings boot a generation that serves no scope,
// and naming one serves them at the next revision.
func TestNoCredentialBootsAndACredentialServes(t *testing.T) {
	r := newRig(t, oneHost())
	r.side = nil
	r.restart()
	r.listed(app, "small", 1)
	snap := r.reg.Snapshot()
	if w := waitingRun(t, &snap, 1); w.Reason != jobScopeNotServed || w.Detail != DetailNotConnected {
		t.Errorf("job %+v, want scope_not_served (github_not_connected)", w)
	}
	r.p.unconfirmed = true
	snap = r.reg.Snapshot()
	if w := waitingRun(t, &snap, 1); w.Detail != DetailUnconfirmed || snap.Scopes[0].Detail != DetailUnconfirmed {
		t.Errorf("job %+v in %+v, want both to wait for the settings to be confirmed", w, snap.Scopes[0])
	}
	if h := r.reg.Health(); !h.Booted {
		t.Errorf("health %+v, want a booted pool with no credential", h)
	}
	if n := len(r.p.servedSets()); n != 0 {
		t.Errorf("sessions wanted = %d, want none with no credential", n)
	}
	if strings.Contains(r.log.String(), "pool.scale_sets.ensure_failed") {
		t.Error("a missing credential was logged as a failed ensure")
	}
	r.side = sideOf(r.gh)
	r.apply(cloneConfig(r.cfg))
	if r.small() == nil || len(r.p.servedSets()) != 1 {
		t.Fatalf("scale set %v, sessions %d; want the scope served once a credential is set", r.small(), len(r.p.servedSets()))
	}
	r.listed(app, "small", 1)
	snap = r.reg.Snapshot()
	if w := waitingRun(t, &snap, 1); w.Reason == jobScopeNotServed {
		t.Errorf("job %+v, want it served under the credential", w)
	}
}

// sessionLog orders the session opens and closes of every credential.
type sessionLog struct {
	events []string
	mu     sync.Mutex
}

func (l *sessionLog) add(e string) {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.events = append(l.events, e)
}

func (l *sessionLog) all() []string {
	l.mu.Lock()
	defer l.mu.Unlock()
	return slices.Clone(l.events)
}

// credentialGitHub is one credential's fake: its sessions take closeAfter
// to close, as a real close's round trip does, and it counts its ensures.
type credentialGitHub struct {
	*fakeGitHub
	log      *sessionLog
	name     string
	ensures  int
	ensureMu sync.Mutex
}

const closeAfter = 50 * time.Millisecond

func (g *credentialGitHub) Ensure(ctx context.Context, cfg *config.Config, at *github.Stand, save func(github.ScaleSet) error) (sets []github.ScaleSet, taken map[string]github.Taken, err error) {
	g.ensureMu.Lock()
	g.ensures++
	g.ensureMu.Unlock()
	return g.fakeGitHub.Ensure(ctx, cfg, at, save)
}

func (g *credentialGitHub) Listen(ctx context.Context, _ *config.Scope, ss github.ScaleSet, _ string, _ github.Handler) {
	g.log.add("open " + g.name + " " + ss.Scope)
	<-ctx.Done()
	time.Sleep(closeAfter)
	g.log.add("close " + g.name + " " + ss.Scope)
}

func (g *credentialGitHub) ensured() int {
	g.ensureMu.Lock()
	defer g.ensureMu.Unlock()
	return g.ensures
}

// credentialRun is a registry run serving app and acme/web under the old
// credential's fake, which change hands over to next's.
type credentialRun struct {
	reg      *Registry
	cfg      *config.Config
	log      *sessionLog
	next     *credentialGitHub
	sections map[string]Section
}

// startCredentialRun runs the registry inside the test's bubble; stop ends
// the run and waits for it.
func startCredentialRun(t *testing.T) (c *credentialRun, stop func()) {
	t.Helper()
	c = newCredentialRun()
	return c, c.start(t)
}

func newCredentialRun() *credentialRun {
	cfg := poolConfig([]hostSpec{{name: "default", cpus: 8, mem: 32}},
		[]profileSpec{{name: "small", hosts: []string{"default"}, cpus: 2, mem: 4}}, app, "acme/web")
	log := &sessionLog{}
	old := &credentialGitHub{fakeGitHub: newFakeGitHub(cfg), log: log, name: "old"}
	c := &credentialRun{
		cfg: cfg, log: log, next: &credentialGitHub{fakeGitHub: newFakeGitHub(cfg), log: log, name: "new"},
		sections: map[string]Section{"default": section(1)},
	}
	h := newFakeHost(cfg, "default", sectionHash(1))
	c.reg = NewRegistry(&Settings{Config: cfg, Sides: map[int64]*GitHub{0: sideOf(old)}, Revision: 1, Sections: c.sections}, &Deps{
		Links: &fakeLinks{hosts: []*fakeHost{h}}, Metrics: newFakeMetrics(), Runs: newFakeRuns(), Hosts: newFakeHostLog(), Settle: &fakeSettler{},
		Records: newRecords(), Routes: newRecords(), Reread: func() {}, Log: slog.New(slog.DiscardHandler),
	})
	return c
}

func (c *credentialRun) start(t *testing.T) (stop func()) {
	t.Helper()
	ctx, cancel := context.WithCancel(t.Context())
	done := make(chan struct{})
	go func() {
		defer close(done)
		c.reg.Run(ctx)
	}()
	return func() { cancel(); <-done }
}

func (c *credentialRun) change() {
	c.reg.Apply(&Settings{Config: cloneConfig(c.cfg), Sides: map[int64]*GitHub{0: sideOf(c.next)}, Revision: 2, Sections: c.sections})
}

func (c *credentialRun) count(prefix string) int {
	n := 0
	for _, e := range c.log.all() {
		if strings.HasPrefix(e, prefix) {
			n++
		}
	}
	return n
}

// GitHub holds one session per scale set whatever the credential, so a
// Replace that opened a session before the old one closed would get a 409.
func TestCredentialChangeClosesEverySessionBeforeOneOpens(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		c, stop := startCredentialRun(t)
		defer stop()
		synctest.Wait()
		if n := c.count("open old"); n != 2 {
			t.Fatalf("%d sessions open under the old credential once the registry runs, want 2", n)
		}
		c.change()
		time.Sleep(closeAfter)
		synctest.Wait()
		if n := c.count("open new"); n != 2 {
			t.Fatalf("%d sessions open under the new credential once the old ones closed, want 2", n)
		}
		events := c.log.all()
		firstNew := slices.IndexFunc(events, func(e string) bool { return strings.HasPrefix(e, "open new") })
		if closed := c.count("close old"); closed != 2 || slices.ContainsFunc(events[firstNew:], func(e string) bool { return strings.HasPrefix(e, "close old") }) {
			t.Errorf("events %v, want both old sessions closed before the first new one opens", events)
		}
		if n := c.next.ensured(); n != 2 {
			t.Errorf("ensures under the new credential = %d, want one per scope, finding its scale sets by name", n)
		}
	})
}

// The new credential's first read proves a scope public while the change's
// sync waits for the old sessions to close, so that sync's served sets
// still name it.
func TestAScopeProvenPublicDuringASyncOpensNoSession(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		c, stop := startCredentialRun(t)
		defer stop()
		c.next.public[app] = true
		synctest.Wait()
		c.change()
		time.Sleep(closeAfter)
		synctest.Wait()
		if events := c.log.all(); slices.Contains(events, "open new "+app) || !slices.Contains(events, "open new acme/web") {
			t.Errorf("events %v, want a session under the new credential for acme/web only", events)
		}
	})
}

// A proof read under one credential says nothing of what the next one
// reaches, so a credential change reads every scope at once.
func TestCredentialChangeReadsEveryScopeAgain(t *testing.T) {
	r := quietRig(t, oneHost())
	if len(r.p.servedSets()) != 1 {
		t.Fatal("the scope is not served under the first credential")
	}
	next := newFakeGitHub(r.cfg)
	next.public[app] = true
	r.side = sideOf(next)
	r.apply(cloneConfig(r.cfg))
	if n := len(r.p.servedSets()); n != 0 {
		t.Errorf("sessions wanted = %d right after the change, want none: the new credential reads the scope public", n)
	}
}
