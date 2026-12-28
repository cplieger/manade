package store

import (
	"errors"
	"reflect"
	"slices"
	"testing"
	"time"

	"github.com/cplieger/manade/internal/serving"
)

func TestWhatAMachineDid(t *testing.T) {
	s := newStore(t)
	event := func(host string, after time.Duration, kind string) *HostEvent {
		return &HostEvent{Host: host, At: at.Add(after), Kind: kind, Count: 1<<63 - 1}
	}
	probe := Probe{Host: "nas", At: at, Instance: "i", Checks: []ProbeCheck{{Name: "dns", Leg: "job", Pass: true}}, Proven: true}
	seen := HostSeen{Instance: "i", Digests: map[string]string{"small": "sha256:1"}, Restored: 4}
	history(t, s, func(h *HistoryTx) error {
		return errors.Join(
			h.PutHostEvent(event("nas", time.Second, "second")), h.PutHostEvent(event("nas", 0, "first")), h.PutHostEvent(event("nas", time.Second, "third")),
			h.PutHostEvent(event("nas", -time.Second, "before")), h.PutHostEvent(event("nas2", 0, "other")),
			h.PutProbe(&probe), h.PutProbe(&Probe{Host: "nas", At: at, Failure: "newer"}), h.PutProbe(&Probe{Host: "nas2", At: at}),
			h.PutHostSeen("nas", &HostSeen{}), h.PutHostSeen("nas", &seen),
		)
	})
	history(t, s, func(h *HistoryTx) error {
		evs, err := h.HostEvents("nas", at, 10)
		if err != nil || len(evs) != 3 || !reflect.DeepEqual(evs[0], *event("nas", 0, "first")) || evs[1].Kind != "second" || evs[2].Kind != "third" {
			t.Errorf("events = %+v, %v; want first, second, third", evs, err)
		}
		ps, err := h.Probes("nas", 10)
		if err != nil || len(ps) != 2 || ps[0].Failure != "newer" || !reflect.DeepEqual(ps[1], probe) {
			t.Errorf("probes = %+v, %v; want the newest first", ps, err)
		}
		if evs, err := h.HostEvents("nas", at, 1); err != nil || len(evs) != 1 {
			t.Errorf("%d events with a limit of 1, %v", len(evs), err)
		}
		if ps, err := h.Probes("nas", 1); err != nil || len(ps) != 1 || ps[0].Failure != "newer" {
			t.Errorf("probes with a limit of 1 = %+v, %v", ps, err)
		}
		if got, found, err := h.HostSeen("nas"); err != nil || !found || !reflect.DeepEqual(got, seen) {
			t.Errorf("seen = %+v, %v, %v", got, found, err)
		}
		if _, found, err := h.HostSeen("nas2"); found || err != nil {
			t.Errorf("a machine nobody saw = %v, %v", found, err)
		}
		return nil
	})
}

func TestARouteIsKeptOncePerScope(t *testing.T) {
	s := newStore(t)
	want := []Route{
		{Scope: "repo/11", Variable: "MANADE_RUNNER", WrittenAt: at},
		{Scope: "repo/12", Variable: "MANADE_RUNNER", Value: "small", WrittenAt: at.Add(time.Hour)},
	}
	for _, r := range []*Route{{Scope: "repo/12", Variable: "OLD", Value: "large", WrittenAt: at}, &want[1], &want[0]} {
		if err := s.RecordRoute(t.Context(), r); err != nil {
			t.Fatal(err)
		}
	}
	if got, err := s.Routes(t.Context()); err != nil || !reflect.DeepEqual(got, want) {
		t.Errorf("routes = %+v, %v\nwant %+v", got, err, want)
	}
}

func TestAScaleSetIsDroppedWithItsJournalRow(t *testing.T) {
	s := newStore(t)
	first := []ScaleSet{{Scope: "repo/11", Profile: "small", ID: 1, EnsuredAt: at}, {Scope: "repo/11", Profile: "large", ID: 2, EnsuredAt: at}}
	moved := ScaleSet{Scope: "repo/11", Profile: "small", ID: 3, EnsuredAt: at.Add(time.Hour)}
	if err := errors.Join(s.RecordScaleSets(t.Context(), first), s.RecordScaleSets(t.Context(), []ScaleSet{moved})); err != nil {
		t.Fatal(err)
	}
	want := []ScaleSet{first[1], moved}
	if got, err := s.ScaleSets(t.Context()); err != nil || !reflect.DeepEqual(got, want) {
		t.Errorf("scale sets = %+v, %v\nwant %+v", got, err, want)
	}
	if err := s.DropScaleSet(t.Context(), first[0], at); err != nil || count(t, s, "scale_sets") != 2 || count(t, s, "journal") != 0 {
		t.Errorf("dropping one that has moved on: %v, %d sets, %d journal rows; want both kept and none", err, count(t, s, "scale_sets"), count(t, s, "journal"))
	}
	if err := s.DropScaleSet(t.Context(), moved, at); err != nil {
		t.Fatal(err)
	}
	if n := count(t, s, `journal where action = 'scale_set_record_dropped' and actor_kind = 'pool' and subject = 'repo/11' and facts ->> 'profile' = 'small' and facts ->> 'scale_set_id' = '3' and done_at = 1766800000123`); n != 1 || count(t, s, "scale_sets") != 1 {
		t.Errorf("%d journal rows of the drop, %d sets left", n, count(t, s, "scale_sets"))
	}
}

func TestWhomThePoolServesIsKeptWhole(t *testing.T) {
	s := newStore(t)
	first := []serving.Row{{Account: 1, Repository: 11, Profile: "small", Since: at}, {Account: 1, Repository: 12, Profile: "small", Since: at}}
	leaves := []serving.Row{{Account: 1, Repository: 12, Profile: "small", Since: at, Leaving: at.Add(time.Hour)}, {Account: 2, Repository: 11, Profile: "large", Since: at}}
	for _, want := range [][]serving.Row{first, leaves, nil} {
		if err := s.SaveServes(t.Context(), want); err != nil {
			t.Fatal(err)
		}
		if got, err := s.Serves(t.Context()); err != nil || !slices.Equal(got, want) {
			t.Errorf("serves = %+v, %v\nwant %+v", got, err, want)
		}
	}
}

func TestWhatJoiningKeeps(t *testing.T) {
	s := newStore(t)
	if holds, err := s.HoldsSealedValue(t.Context()); holds || err != nil {
		t.Errorf("an empty store holds a sealed value: %v, %v", holds, err)
	}
	ca := CA{CreatedAt: at, SealedKey: "sealed", Cert: []byte("der")}
	join := Join{Name: "nas", CreatedAt: at, ExpiresAt: at.Add(10 * time.Minute)}
	pin := Pin{Name: "nas", EnrolledAt: at, Key: []byte("key")}
	if err := s.UpdateEnrol(t.Context(), func(e *EnrolTx) error {
		return errors.Join(e.PutCA(&ca), e.PutJoin([]byte{0, 1}, &join), e.PutPin(&Pin{Name: "nas", EnrolledAt: at}), e.PutPin(&pin), e.JournalJoinTokenCreated(Actor{Kind: ActorAdminSocket}, &join))
	}); err != nil {
		t.Fatal(err)
	}
	pending := func(e *EnrolView, name string, now time.Time) bool {
		held, err := e.PendingJoin(name, now)
		if err != nil {
			t.Error(err)
		}
		return held
	}
	if err := s.ViewEnrol(t.Context(), func(e *EnrolView) error {
		if got, found, err := e.CA(); err != nil || !found || !reflect.DeepEqual(got, ca) {
			t.Errorf("CA = %+v, %v, %v", got, found, err)
		}
		if got, found, err := e.Join([]byte{0, 1}); err != nil || !found || !reflect.DeepEqual(got, join) {
			t.Errorf("join = %+v, %v, %v", got, found, err)
		}
		if _, found, err := e.Join([]byte{0}); found || err != nil {
			t.Errorf("another token = %v, %v", found, err)
		}
		if got, found, err := e.Pin("nas"); err != nil || !found || !reflect.DeepEqual(got, pin) {
			t.Errorf("pin = %+v, %v, %v", got, found, err)
		}
		if !pending(e, "nas", at) || pending(e, "nas", join.ExpiresAt) || pending(e, "other", at) {
			t.Error("want a join pending for nas alone, until it expires")
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	if holds, err := s.HoldsSealedValue(t.Context()); !holds || err != nil {
		t.Errorf("the pool CA's key is not seen: %v, %v", holds, err)
	}
	join.UsedAt = at
	if err := s.UpdateEnrol(t.Context(), func(e *EnrolTx) error {
		if err := e.PutJoin([]byte{0, 1}, &join); err != nil {
			return err
		}
		if pending(&e.EnrolView, "nas", at) {
			t.Error("a used join is pending")
		}
		return e.JournalEnrolled(&join, false)
	}); err != nil {
		t.Fatal(err)
	}
	if n := count(t, s, `journal where (action = 'join_token_created' and actor_kind = 'admin_socket') or (action = 'host_enrolled' and actor_id = 'nas' and facts ->> 'rejoin' = 'false')`); n != 2 {
		t.Errorf("%d of the two journal rows", n)
	}
}
