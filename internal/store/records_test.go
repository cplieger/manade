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
		{Repo: "repo/11", Variable: "MANADE_RUNNER", WrittenAt: at},
		{Repo: "repo/12", Variable: "MANADE_RUNNER", Value: "small", WrittenAt: at.Add(time.Hour)},
	}
	for _, r := range []*Route{{Repo: "repo/12", Variable: "OLD", Value: "large", WrittenAt: at}, &want[1], &want[0]} {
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

// answers is the next of a save that puts rows in the place of all before.
func answers(rows ...serving.Row) func([]serving.Row, []serving.Repository) []serving.Row {
	return func([]serving.Row, []serving.Repository) []serving.Row { return rows }
}

func TestWhomThePoolServesIsKeptWhole(t *testing.T) {
	s := newStore(t)
	first := []serving.Row{{Account: 1, Repository: 11, Profile: "small"}, {Account: 1, Repository: 12, Profile: "small"}}
	leaves := []serving.Row{{Account: 1, Repository: 12, Profile: "small", Leaving: at.Add(time.Hour)}, {Account: 2, Repository: 11, Profile: "large"}}
	var before []serving.Row
	for _, want := range [][]serving.Row{first, leaves, nil} {
		if err := s.Reserve(t.Context(), func(had []serving.Row, _ []serving.Repository) []serving.Row {
			if !slices.Equal(had, before) {
				t.Errorf("the rows before are %+v, want %+v", had, before)
			}
			return want
		}); err != nil {
			t.Fatal(err)
		}
		if got, err := s.GitHub(t.Context()); err != nil || !slices.Equal(got.Serves, want) {
			t.Errorf("serves = %+v, %v\nwant %+v", got.Serves, err, want)
		}
		before = want
	}
}

var errOthers = errors.New("the account has another key")

// saved is the error of a save that names a key, which must have the account.
func saved(own bool, err error) error {
	if err == nil && !own {
		return errOthers
	}
	return err
}

func reading(id int64, name string, began time.Time) *Account {
	return &Account{ID: id, Name: name, Credential: "key", ReadAt: began}
}

// A repository moves from alice to acme. Whichever reading comes in last, the one
// that began later counts.
func TestTheLaterReadingOfARepositoryCounts(t *testing.T) {
	later := at.Add(time.Second)
	repo := func(name string) []serving.Repository {
		return []serving.Repository{{ID: 11, Name: name, Private: true}}
	}
	for name, tc := range map[string]struct {
		readings []func(*Store) error
		want     []serving.Repository
	}{
		"in order": {[]func(*Store) error{
			func(s *Store) error {
				return saved(s.SaveReading(t.Context(), reading(1, "alice", at), repo("app"), answers()))
			},
			func(s *Store) error {
				return saved(s.SaveReading(t.Context(), reading(2, "acme", later), repo("moved"), answers()))
			},
			func(s *Store) error {
				return saved(s.SaveReading(t.Context(), reading(1, "alice", later.Add(1e9)), nil, answers()))
			},
		}, []serving.Repository{{ID: 11, Account: 2, Name: "moved", Private: true}}},
		"the older one last": {[]func(*Store) error{
			func(s *Store) error {
				return saved(s.SaveReading(t.Context(), reading(2, "acme", later), repo("moved"), answers()))
			},
			func(s *Store) error {
				return saved(s.SaveReading(t.Context(), reading(1, "alice", at), repo("app"), answers()))
			},
		}, []serving.Repository{{ID: 11, Account: 2, Name: "moved", Private: true}}},
		"an older one without it": {[]func(*Store) error{
			func(s *Store) error {
				return saved(s.SaveReading(t.Context(), reading(1, "alice", later), repo("app"), answers()))
			},
			func(s *Store) error {
				return saved(s.SaveReading(t.Context(), reading(1, "alice", at), nil, answers()))
			},
		}, []serving.Repository{{ID: 11, Account: 1, Name: "app", Private: true}}},
		"not to be seen any more": {[]func(*Store) error{
			func(s *Store) error {
				return saved(s.SaveReading(t.Context(), reading(1, "alice", at), repo("app"), answers()))
			},
			func(s *Store) error {
				return saved(s.SaveReading(t.Context(), reading(1, "alice", later), nil, answers()))
			},
		}, nil},
	} {
		t.Run(name, func(t *testing.T) {
			s := newStore(t)
			for _, read := range tc.readings {
				if err := read(s); err != nil {
					t.Fatal(err)
				}
			}
			if got, err := s.GitHub(t.Context()); err != nil || !slices.Equal(got.Repositories, tc.want) {
				t.Errorf("repositories %+v, %v\nwant %+v", got.Repositories, err, tc.want)
			}
		})
	}
}

// An account has one key, and another gets it only once that one is gone.
func TestAnAccountKeepsItsKey(t *testing.T) {
	s := newStore(t)
	put := func(key string) error {
		return s.PutCredential(t.Context(), &Credential{Key: key, Name: key, Kind: CredentialToken, Binding: 7, Sealed: "sealed"})
	}
	app := []serving.Repository{{ID: 11, Name: "app", Private: true}}
	if err := errors.Join(put("key"), put("second"), saved(s.SaveReading(t.Context(), reading(1, "alice", at), app, answers()))); err != nil {
		t.Fatal(err)
	}
	second := reading(1, "alice", at.Add(time.Hour))
	second.Credential = "second"
	noted := *second
	noted.Problem = "not_installed"
	check := func(when, key string, repos int, got ...error) {
		t.Helper()
		for _, err := range got {
			if want := key == "second"; (err == nil) != want || err != nil && !errors.Is(err, errOthers) {
				t.Errorf("%s: the second key's save = %v, want it taken: %v", when, err, want)
			}
		}
		if g, err := s.GitHub(t.Context()); err != nil || len(g.Accounts) != 1 || g.Accounts[0].Credential != key || g.Accounts[0].Problem != "" || len(g.Repositories) != repos {
			t.Errorf("%s: %+v, %v; want the account under %s with %d repositories", when, g, err, key, repos)
		}
	}
	check("both there", "key", 1, saved(s.NoteAccount(t.Context(), &noted)), saved(s.SaveReading(t.Context(), second, nil, answers())))
	if err := s.DropCredential(t.Context(), "key"); err != nil {
		t.Fatal(err)
	}
	check("the first gone", "second", 0, saved(s.NoteAccount(t.Context(), &noted)), saved(s.SaveReading(t.Context(), second, nil, answers())))
}

// A removed key leaves what it reached, for a new one of the same accounts.
func TestAKeyAndWhatItReached(t *testing.T) {
	s := newStore(t)
	key := Credential{Key: "key", Name: "my App", Kind: CredentialApp, Binding: 7, Sealed: "sealed"}
	if err := errors.Join(s.PutCredential(t.Context(), &key), saved(s.SaveReading(t.Context(), reading(1, "alice", at), nil, answers())), s.NoteCredential(t.Context(), "key", "reconnect")); err != nil {
		t.Fatal(err)
	}
	key.Problem = "reconnect"
	if got, err := s.Credentials(t.Context()); err != nil || !slices.Equal(got, []Credential{key}) {
		t.Errorf("keys %+v, %v\nwant %+v", got, err, key)
	}
	if ok, err := s.ResealCredential(t.Context(), "key", 8, "other"); ok || err != nil {
		t.Errorf("a text for another binding = %v, %v; want it refused", ok, err)
	}
	a := reading(1, "alice", at)
	a.Problem, a.Installation = "not_installed", 5
	if err := errors.Join(saved(s.NoteAccount(t.Context(), a)), s.DropCredential(t.Context(), "key")); err != nil {
		t.Fatal(err)
	}
	if got, err := s.Accounts(t.Context()); err != nil || !slices.Equal(got, []Account{*a}) {
		t.Errorf("accounts %+v, %v\nwant %+v", got, err, *a)
	}
	if _, found, err := s.Credential(t.Context(), "key"); found || err != nil {
		t.Errorf("the removed key is there: %v, %v", found, err)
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
