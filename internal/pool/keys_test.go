package pool

import (
	"slices"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"github.com/cplieger/manade/internal/config"
	"github.com/cplieger/manade/internal/github"
)

// twoAccounts is a pool with one machine for alice and bob, each with a key and a
// repository.
func twoAccounts(t *testing.T) (r *rig, alice, bob *fakeGitHub) {
	t.Helper()
	cfg := poolConfig([]hostSpec{{name: "default", cpus: 8, mem: 32}},
		[]profileSpec{{name: "small", hosts: []string{"default"}, cpus: 2, mem: 4}}, "alice/app", "bob/app")
	cfg.Repos[0].Account, cfg.Repos[1].Account = 1, 2
	seat(cfg)
	r = newRig(t, cfg)
	alice, bob = newFakeGitHub(cfg), newFakeGitHub(cfg)
	r.sides = map[int64]*GitHub{1: sideOf(alice), 2: sideOf(bob)}
	r.apply(cloneConfig(r.cfg))
	r.now = r.now.Add(time.Second)
	return r, alice, bob
}

// Two accounts have a key each. A change of one leaves the other alone, and an
// account with no key stands still by itself.
func TestEachAccountGoesByItsOwnKey(t *testing.T) {
	t.Parallel()
	r, alice, bob := twoAccounts(t)
	cfg, first := r.cfg, r.sides
	keys := func(sides map[int64]*GitHub) {
		r.sides = sides
		r.apply(cloneConfig(r.cfg))
		r.now = r.now.Add(time.Second)
	}
	if alice.privateReads == 0 || bob.privateReads == 0 || len(r.p.servedSets()) != 2 {
		t.Fatalf("reads %d and %d, sessions %v; want both accounts served, each under its key", alice.privateReads, bob.privateReads, r.p.servedSets())
	}
	r.assign(r.book("alice/app", "small"), 1, 0)
	r.assign(r.book("bob/app", "small"), 1, 0)
	if len(alice.regs) != 1 || len(bob.regs) != 1 {
		t.Errorf("registrations %v and %v, want one under each key", alice.regs, bob.regs)
	}
	asked, ensured := alice.privateReads, alice.ensures
	next := newFakeGitHub(cfg)
	keys(map[int64]*GitHub{1: first[1], 2: sideOf(next)})
	if alice.ensures != ensured || alice.privateReads != asked || next.ensures != 1 {
		t.Errorf("bob's new key: %d and %d more calls for alice, %d scopes looked for under the new key; want none and one",
			alice.ensures-ensured, alice.privateReads-asked, next.ensures)
	}
	keys(map[int64]*GitHub{1: first[1]})
	snap := r.reg.Snapshot()
	for _, sc := range snap.Scopes {
		if want := map[string]string{"alice/app": "", "bob/app": DetailNotConnected}[sc.Scope]; sc.Detail != want {
			t.Errorf("%s reads %q, want %q", sc.Scope, sc.Detail, want)
		}
	}
	r.poll(r.book("alice/app", "small"), github.Stats{Assigned: 2})
	r.starts()
	if got := len(r.hosts[0].running()); got != 2 {
		t.Errorf("%d runners, want alice's two and bob's waiting one gone with his key", got)
	}
}

// Each key reads the queues of its own accounts, and one key of two accounts
// reads both.
func TestEachKeyReadsItsOwnQueues(t *testing.T) {
	t.Parallel()
	cfg := poolConfig([]hostSpec{{name: "default", cpus: 8, mem: 32}},
		[]profileSpec{{name: "small", hosts: []string{"default"}, cpus: 2, mem: 4}}, "alice/app", "bob/app", "carol/app")
	for i := range cfg.Repos {
		cfg.Repos[i].Account = int64(i + 1)
	}
	seat(cfg)
	r := quietRig(t, cfg)
	both, own := sideOf(r.gh), sideOf(r.gh)
	r.sides = map[int64]*GitHub{1: both, 2: both, 3: own}
	r.apply(cloneConfig(cfg))
	if got := r.p.distinct(); len(got) != 2 {
		t.Fatalf("%d sides, want each once", len(got))
	}
	names := func(c *config.Config) (out []string) {
		for i := range c.Repos {
			out = append(out, c.Repos[i].Key)
		}
		return out
	}
	if a, b := names(r.p.under(both)), names(r.p.under(own)); len(a) != 2 || len(b) != 1 || b[0] != "carol/app" {
		t.Errorf("one key reads %v, the other %v", a, b)
	}
}

// A repository with another name than the readings know gets no runner under the
// old one, somebody is asked to read again, and under its new name it is looked
// at in the same moment.
func TestARepositoryUnderAnotherNameIsAskedAboutAgain(t *testing.T) {
	t.Parallel()
	r := quietRig(t, oneHost())
	b := r.small()
	r.gh.set(func(g *fakeGitHub) { g.renamed = r.cfg.Scopes[0].Name })
	r.now = r.now.Add(proofAge + time.Second)
	r.assign(b, 1, 0)
	if len(r.gh.regs) != 0 || r.rereads == 0 {
		t.Fatalf("%d registrations and %d calls for a reading, want none and one", len(r.gh.regs), r.rereads)
	}
	next, asked := cloneConfig(r.cfg), r.gh.privateReads
	next.Scopes[0].Name, next.Repos[0].Name = "the new name", "the new name"
	r.apply(next)
	r.starts()
	if len(r.gh.regs) != 1 || r.gh.privateReads == asked {
		t.Errorf("%d registrations after %d more reads, want one under the new name at once", len(r.gh.regs), r.gh.privateReads-asked)
	}
}

// A repository that was public is looked at again with every pass over all of
// them, since the accounts' next reading can have missed that it ever was, and it
// is served once it is private.
func TestARepositoryThatIsPrivateAgainIsServed(t *testing.T) {
	t.Parallel()
	r := quietRig(t, oneHost())
	pass := func(public bool) {
		r.gh.set(func(g *fakeGitHub) { g.public[app] = public })
		r.now = r.now.Add(recheckEvery + time.Second)
		r.pass()
		r.pass()
	}
	pass(true)
	r.assign(r.small(), 1, 0)
	if len(r.p.servedSets()) != 0 || len(r.gh.regs) != 0 || r.rereads != 1 {
		t.Fatalf("public: %d sessions, %d registrations, %d calls for a reading; want none, none and one", len(r.p.servedSets()), len(r.gh.regs), r.rereads)
	}
	pass(true)
	pass(false)
	if len(r.p.servedSets()) != 1 || r.rereads != 1 {
		t.Fatalf("private again: %d sessions, %d calls for a reading, want one each", len(r.p.servedSets()), r.rereads)
	}
	r.assign(r.small(), 1, 0)
	if len(r.gh.regs) != 1 {
		t.Errorf("%d registrations, want one", len(r.gh.regs))
	}
}

// An App that is installed anew has another installation, so its accounts'
// sessions close and open again there.
func TestAnotherInstallationReopensTheSessions(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		c, stop := startCredentialRun(t)
		defer stop()
		synctest.Wait()
		next := cloneConfig(c.cfg)
		next.Scopes[0].InstallationID = 43
		c.reg.Apply(&Settings{Config: next, Sides: c.reg.current().sides, Revision: 1, Sections: c.sections})
		time.Sleep(time.Second)
		synctest.Wait()
		at := next.Scopes[0].Key
		if got, want := c.log.all()[len(next.Scopes):], []string{"close old " + at, "open old " + at}; !slices.Equal(got, want) {
			t.Errorf("after the first sessions: %v, want %v", got, want)
		}
	})
}

// Two accounts share a machine. One key is refused after a restart: the runner
// that nobody can be asked about keeps its room, the other account's jobs go on,
// and it is taken back once GitHub answers.
func TestARefusedKeyStopsOnlyItsOwnAccount(t *testing.T) {
	t.Parallel()
	r, alice, bob := twoAccounts(t)
	r.assign(r.book("alice/app", "small"), 1, 0)
	alice.set(func(g *fakeGitHub) { g.refuses, g.busy[1] = true, true })
	r.restart()
	r.pass()
	r.pass()
	r.assign(r.book("bob/app", "small"), 1, 0)
	if got := r.hosts[0].running(); len(got) != 2 || len(bob.regs) != 1 {
		t.Fatalf("runners %v, bob's registrations %v; want bob's job beside alice's runner", got, bob.regs)
	}
	if used := r.p.l.used()[0]; used != 2 {
		t.Errorf("room is held for %d runners, want 2", used)
	}
	if said := r.logged("pool.runner.held"); said != "" {
		t.Errorf("the log says %q of a runner whose scale set is there", said)
	}
	alice.set(func(g *fakeGitHub) { g.refuses = false })
	r.pass()
	r.pass()
	if b := r.book("alice/app", "small"); len(b.runners) != 1 || len(r.p.l.strays) != 0 || r.p.l.used()[0] != 2 {
		t.Errorf("once GitHub answers: %d of alice's, %d strays, room for %d; want 1, none and 2", len(b.runners), len(r.p.l.strays), r.p.l.used()[0])
	}
}

// A runner that GitHub never answered for since the restart can have a job, so it
// stays when its key is removed.
func TestARunnerNobodyKnowsOutlivesItsKey(t *testing.T) {
	t.Parallel()
	r, alice, bob := twoAccounts(t)
	r.assign(r.book("alice/app", "small"), 1, 0)
	alice.set(func(g *fakeGitHub) { g.refuses = true })
	r.restart()
	r.pass()
	r.sides = map[int64]*GitHub{2: sideOf(bob)}
	r.apply(cloneConfig(r.cfg))
	r.pass()
	r.pass()
	if got := len(r.hosts[0].running()); got != 1 {
		t.Errorf("%d runners after the refused key went, want the one kept", got)
	}
}

// While GitHub does not answer nobody knows whether a scale set holds the runner. Once
// its repository is taken out of the settings the log says that none does, once.
func TestTheLogNamesARunnerThatNothingHoldsOnce(t *testing.T) {
	t.Parallel()
	r, alice, _ := twoAccounts(t)
	r.assign(r.book("alice/app", "small"), 1, 0)
	alice.set(func(g *fakeGitHub) { g.refuses, g.busy[1] = true, true })
	r.restart()
	r.pass()
	if said := r.logged("pool.runner.held"); said != "" {
		t.Fatalf("the log says %q before anybody knows", said)
	}
	next := cloneConfig(r.cfg)
	next.Scopes = slices.DeleteFunc(next.Scopes, func(s config.Scope) bool { return s.Key == "alice/app" })
	r.apply(next)
	for range 3 {
		r.pass()
	}
	if n := strings.Count(r.log.String(), "msg=pool.runner.held "); n != 1 || len(r.hosts[0].running()) != 1 {
		t.Errorf("the log names it %d times and %d run, want it named once and running", n, len(r.hosts[0].running()))
	}
}

// A start reads a repository's visibility beside the loop. Its answer from before
// comes in after the loop found the repository public.
func TestAnOlderReadingDoesNotUndoANewerOne(t *testing.T) {
	t.Parallel()
	r := quietRig(t, oneHost())
	sc := r.p.scopes[app]
	r.p.mu.Lock()
	r.p.verdict(sc, false, nil, r.now.Add(2*time.Second))
	r.p.verdict(sc, true, nil, r.now.Add(time.Second))
	served := !sc.public
	r.p.mu.Unlock()
	if served {
		t.Error("the older reading has the public repository served again")
	}
}

// With a key gone nobody reads any more whether its repositories are private, so
// its waiting runners go, and one with a job ends it.
func TestARemovedKeyTakesItsWaitingRunnersAlong(t *testing.T) {
	t.Parallel()
	for _, working := range []bool{false, true} {
		r, _, bob := twoAccounts(t)
		r.assign(r.book("alice/app", "small"), 1, 0)
		if working {
			for _, rr := range r.book("alice/app", "small").runners {
				rr.state = busy
			}
		}
		r.sides = map[int64]*GitHub{2: sideOf(bob)}
		r.apply(cloneConfig(r.cfg))
		r.pass()
		r.pass()
		if got := len(r.hosts[0].running()); got != map[bool]int{false: 0, true: 1}[working] {
			t.Errorf("with a job %v: %d runners after the key went", working, got)
		}
	}
}

// A save changes a profile while GitHub does not answer. Nothing starts by the old
// settings any more, and nobody waits for GitHub.
func TestAChangeOverDoesNotWaitForGitHub(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		c, stop := startCredentialRun(t)
		defer stop()
		synctest.Wait()
		old := c.reg.current()
		hold := make(chan struct{})
		c.next.ensureHold = func() { <-hold }
		running := c.reg.Apply(&Settings{Config: cloneConfig(c.cfg), Sides: map[int64]*GitHub{0: sideOf(c.next)}, Revision: 2, Sections: c.sections})
		began := time.Now()
		<-running
		if g := c.reg.current(); g == old || g.rev != 2 || time.Since(began) > time.Second {
			t.Errorf("revision %d after %s, want the new one at once", g.rev, time.Since(began))
		}
		close(hold)
		time.Sleep(closeAfter)
		synctest.Wait()
		if n := c.count("open new"); n != 2 {
			t.Errorf("%d sessions under the new settings once GitHub answers, want 2", n)
		}
	})
}

// Settings that take the place of the first ones before the pool runs say so too,
// once it does.
func TestSettingsBeforeTheFirstRunSayWhenTheyRun(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		c := newCredentialRun()
		running := c.reg.Apply(&Settings{Config: cloneConfig(c.cfg), Sides: map[int64]*GitHub{0: sideOf(c.next)}, Revision: 2, Sections: c.sections})
		defer c.start(t)()
		synctest.Wait()
		select {
		case <-running:
		default:
			t.Error("the pool runs and nobody has said so")
		}
		if g := c.reg.current(); g.rev != 2 {
			t.Errorf("revision %d runs, want 2", g.rev)
		}
	})
}
