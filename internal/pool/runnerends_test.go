package pool

import (
	"errors"
	"maps"
	"slices"
	"testing"
	"time"
)

// GitHub is asked once for each version in the images, again after six hours, and after
// ten minutes where it did not answer. What it said before stays meanwhile, and a version
// that no image has any more is forgotten.
func TestWhenARunnerEnds(t *testing.T) {
	t.Parallel()
	r := newRig(t, poolConfig([]hostSpec{{name: "a", cpus: 8, mem: 32}, {name: "b", cpus: 8, mem: 32}, {name: "c", cpus: 8, mem: 32}},
		[]profileSpec{{name: "small", hosts: []string{"a", "b", "c"}, cpus: 2, mem: 4}}, app))
	ends := map[string]time.Time{"2.337.0": epoch.AddDate(0, 0, 9)}
	r.gh.ends = ends
	for i, v := range []string{"2.337.0", "2.339.1", "2.337.0"} {
		r.hosts[i].set(func(f *fakeHost) { f.runner = v })
	}
	r.pass()
	look := func(what string, later time.Duration, asked int, want map[string]time.Time) {
		t.Helper()
		r.now = r.now.Add(later)
		r.gh.endsAsked = nil
		r.p.readEnds(t.Context())
		if got := r.reg.Snapshot().Ends; len(r.gh.endsAsked) != asked || !maps.Equal(got, want) {
			t.Errorf("%s: asked %q, want %d; the ends are %v, want %v", what, r.gh.endsAsked, asked, got, want)
		}
	}
	look("at first", 0, 2, ends)
	look("before six hours are over", 6*time.Hour-time.Second, 0, ends)
	r.gh.endsErr = errors.New("fake: not now")
	look("when it does not answer", time.Second, 2, ends)
	look("within ten minutes", 10*time.Minute-time.Second, 0, ends)
	r.gh.endsErr = nil
	later := map[string]time.Time{"2.337.0": epoch.AddDate(0, 0, 5)}
	r.gh.ends = later
	look("ten minutes later", time.Second, 2, later)
	for _, h := range r.hosts {
		h.set(func(f *fakeHost) { f.runner = "2.339.1" })
	}
	r.pass()
	look("once no image has it any more", 6*time.Hour, 1, map[string]time.Time{})
}

// One key that GitHub refuses leaves the question to the next, and a pool with none asks
// nobody.
func TestWhoIsAskedWhenARunnerEnds(t *testing.T) {
	t.Parallel()
	r, alice, bob := twoAccounts(t)
	ends := map[string]time.Time{"2.337.0": epoch.AddDate(0, 0, 9)}
	alice.endsErr, bob.ends = errors.New("fake: refused"), ends
	r.hosts[0].set(func(f *fakeHost) { f.runner = "2.337.0" })
	r.pass()
	r.p.readEnds(t.Context())
	if !slices.Equal(alice.endsAsked, []string{"the alice/app 2.337.0"}) || !slices.Equal(bob.endsAsked, []string{"the bob/app 2.337.0"}) || !maps.Equal(r.reg.Snapshot().Ends, ends) {
		t.Errorf("asked %q and %q; the ends are %v", alice.endsAsked, bob.endsAsked, r.reg.Snapshot().Ends)
	}
	// Where GitHub refuses a key a repository, the question goes to another one of it.
	cfg := cloneConfig(r.cfg)
	cfg.Repos = append(cfg.Repos, repoOf(cfg, "alice/web"))
	cfg.Repos[2].Account = 1
	seat(cfg)
	r.apply(cfg)
	r.now = r.now.Add(time.Minute)
	r.pass()
	r.p.scopes["alice/app"].failed = r.now
	r.now, alice.endsErr, alice.ends, alice.endsAsked = r.now.Add(24*time.Hour), nil, ends, nil
	bob.endsErr = errors.New("fake: refused")
	r.p.readEnds(t.Context())
	if !slices.Equal(alice.endsAsked, []string{"the alice/web 2.337.0"}) {
		t.Errorf("asked %q, want the repository that GitHub still shows the key", alice.endsAsked)
	}
	r.p.scopes["alice/app"].failed = time.Time{}
	r.now, alice.endsErr, alice.endsAsked = r.now.Add(24*time.Hour), errors.New("fake: refused"), nil
	r.p.readEnds(t.Context())
	if len(alice.endsAsked) != 1 {
		t.Errorf("asked %q, want one question for the key and not one for each repository", alice.endsAsked)
	}
	r.sides = map[int64]*GitHub{}
	r.apply(cloneConfig(r.cfg))
	r.now, alice.endsAsked = r.now.Add(24*time.Hour), nil
	r.p.readEnds(t.Context())
	if len(alice.endsAsked) != 0 || !maps.Equal(r.reg.Snapshot().Ends, ends) {
		t.Errorf("asked %q with no key; the ends are %v", alice.endsAsked, r.reg.Snapshot().Ends)
	}
}
