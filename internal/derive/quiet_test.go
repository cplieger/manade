package derive

import (
	"testing"
	"time"

	"github.com/cplieger/manade/internal/store"
)

// quiet_since is the pool's record of a drain's last held assignment, a
// realiser fact no derive clears, so a restore or a regrant leaves a stale
// one behind; the next departure's quiet day still runs a whole day from its
// own start (§9.5 "A drain ends after a quiet day").
func TestAStaleQuietDayNeverShortensTheNext(t *testing.T) {
	stale, t3 := t1.Add(30*time.Minute), t0.Add(3*time.Hour)
	noTeamCI := document(fourOwnersServing("github:11", "github:21", "github:31", "github:32", "github:41", "github:42"),
		with(fourOwnersProfiles, "team-ci", ""))
	quiet := func(rows []store.Binding, repo string) {
		for i := range rows {
			if b := &rows[i]; b.Profile == "team-ci" && b.State == store.StateDraining {
				b.QuietSince = stale
				for j := range b.Members {
					if b.Members[j].Repository == id(repo) {
						b.Members[j].QuietSince = stale
					}
				}
			}
		}
	}
	t.Run("before a restore", func(t *testing.T) {
		st, base := servedBound(t)
		next := afterSave(st, base, t1)
		drained := run(t, parse(t, noTeamCI, next.Inventory), &next)
		again := afterSave(next, drained, t2)
		quiet(again.Bindings, "github:41")
		restored := run(t, parse(t, fourOwners, again.Inventory), &again)
		b := teamCI(t, restored.Bindings, store.StateActive)
		if m := member(t, &b, "github:41"); b.QuietSince != stale || m.QuietSince != stale {
			t.Errorf("restored %s quiet since %v, github:41 %v; want the pool's %v kept", line(b), b.QuietSince, m.QuietSince, stale)
		}
		third := afterSave(again, restored, t3)
		b = teamCI(t, run(t, parse(t, noTeamCI, third.Inventory), &third).Bindings, store.StateDraining)
		if got, want := b.QuietUntil(), t3.Add(store.QuietDay); !got.Equal(want) {
			t.Errorf("%s quiet until %v, want %v", line(b), got, want)
		}
		if m := member(t, &b, "github:41"); !m.QuietUntil().Equal(t3.Add(store.QuietDay)) {
			t.Errorf("github:41 quiet until %v, want %v", m.QuietUntil(), t3.Add(store.QuietDay))
		}
	})
	t.Run("before a return to handoff", func(t *testing.T) {
		st, base := servedBound(t)
		next := afterSave(st, base, t1)
		narrowed := run(t, parse(t, narrowedTeamCI, next.Inventory), &next)
		again := afterSave(next, narrowed, t2)
		quiet(again.Bindings, "github:42")
		widened := run(t, parse(t, fourOwners, again.Inventory), &again)
		pred := teamCI(t, widened.Bindings, store.StateDraining)
		if m := member(t, &pred, "github:42"); m.Departure != store.DepartureHandoff || m.QuietSince != stale {
			t.Errorf("widened %s, github:42 quiet since %v; want a handoff keeping the pool's %v", line(pred), m.QuietSince, stale)
		}
		third := afterSave(again, widened, t3)
		pred = teamCI(t, run(t, parse(t, narrowedTeamCI, third.Inventory), &third).Bindings, store.StateDraining)
		if m := member(t, &pred, "github:42"); !m.QuietUntil().Equal(t3.Add(store.QuietDay)) {
			t.Errorf("%s, github:42 quiet until %v; want %v", line(pred), m.QuietUntil(), t3.Add(store.QuietDay))
		}
	})
}
