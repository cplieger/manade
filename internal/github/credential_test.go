package github

import (
	"net/http"
	"testing"
	"time"
)

// A scale set is its repository's, not the key's: one made under a token is found
// by its number under an App, and none is made.
func TestEnsureUnderASecondKeyFindsTheScaleSet(t *testing.T) {
	f := newFake(t)
	b := newBroker(t, f, "acme/app")
	f.app(42)
	f.route("/api/v3/app/installations/42/access_tokens", reply(http.StatusCreated,
		`{"token":"ghs_scaleset42","expires_at":"`+time.Now().Add(time.Hour).UTC().Format(time.RFC3339)+`"}`))
	made := map[string]ScaleSet{}
	var sets [2][]ScaleSet
	for i, app := range []bool{false, true} {
		cfg, key := load(t, app, sessionLayout)
		s, _, _ := newTestScaleSets(t, f, key, &clock{t: time.Now()})
		var err error
		if sets[i], _, err = s.Ensure(t.Context(), cfg, &Stand{Scope: scope(t, cfg, "acme/app"), Made: made}, func(ss ScaleSet) error {
			made[ss.Profile] = ss
			return nil
		}); err != nil || len(sets[i]) != 1 {
			t.Fatalf("Ensure with an App %v = %+v, %v", app, sets[i], err)
		}
	}
	if sets[0][0] != sets[1][0] || len(b.sets) != 1 {
		t.Errorf("under the App %+v, want the token's %+v; %d scale sets at GitHub, want that one", sets[1], sets[0], len(b.sets))
	}
}

// The sweep serves each revision's settings: a scope a revision drops is
// read no more and leaves nothing behind.
func TestSweepFollowsTheSettingsItIsGiven(t *testing.T) {
	f := newFake(t)
	s, _, _ := newTestSweep(t, f)
	f.route(listIP, etagged(runs(1, 7)))
	f.route(jobsPath(7), etagged(jobsPage(7, []string{"test", "queued", "small"})))
	if q := s.sweep(t.Context(), s.cfg, false); len(q) != 1 || names(q[0]) != "test:small" {
		t.Fatalf("sweep = %+v, want acme/app's job", q)
	}
	none, _ := load(t, false, nil)
	if q := s.sweep(t.Context(), none, false); len(q) != 0 {
		t.Errorf("sweep with no scope = %+v, want no read", q)
	}
	if len(s.memo) != 0 {
		t.Errorf("memo = %v after the scope was dropped, want empty", s.memo)
	}
}
