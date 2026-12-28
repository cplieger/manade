package pool

import (
	"testing"
	"time"

	"github.com/cplieger/manade/internal/config"
	"github.com/cplieger/manade/internal/github"
)

// Two accounts have a key each. A change of one leaves the other alone, and an
// account with no key stands still by itself.
func TestEachAccountGoesByItsOwnKey(t *testing.T) {
	t.Parallel()
	cfg := poolConfig([]hostSpec{{name: "default", cpus: 8, mem: 32}},
		[]profileSpec{{name: "small", hosts: []string{"default"}, cpus: 2, mem: 4}}, "alice/app", "bob/app")
	cfg.Repos[0].Account, cfg.Repos[1].Account = 1, 2
	seat(cfg)
	r := quietRig(t, cfg)
	alice, bob := newFakeGitHub(cfg), newFakeGitHub(cfg)
	keys := func(sides map[int64]*GitHub) {
		r.sides = sides
		r.apply(cloneConfig(r.cfg))
		r.now = r.now.Add(time.Second)
	}
	first := map[int64]*GitHub{1: sideOf(alice), 2: sideOf(bob)}
	keys(first)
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
		if want := map[string]string{"alice/app": "", "bob/app": detailNotConnected}[sc.Scope]; sc.Detail != want {
			t.Errorf("%s reads %q, want %q", sc.Scope, sc.Detail, want)
		}
	}
	r.poll(r.book("alice/app", "small"), github.Stats{Assigned: 2})
	r.starts()
	if got := len(r.hosts[0].running()); got != 3 {
		t.Errorf("%d runners, want alice served as before", got)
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
	if len(r.gh.regs) != 0 || r.renamed == 0 {
		t.Fatalf("%d registrations and %d calls for a reading, want none and one", len(r.gh.regs), r.renamed)
	}
	next, asked := cloneConfig(r.cfg), r.gh.privateReads
	next.Scopes[0].Name, next.Repos[0].Name = "the new name", "the new name"
	r.apply(next)
	r.starts()
	if len(r.gh.regs) != 1 || r.gh.privateReads == asked {
		t.Errorf("%d registrations after %d more reads, want one under the new name at once", len(r.gh.regs), r.gh.privateReads-asked)
	}
}
