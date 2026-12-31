package store

import (
	"errors"
	"fmt"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/cplieger/go/core/errcode"
	"github.com/cplieger/go/core/sealed"
	"github.com/cplieger/manade/internal/config"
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
	kinds := func(got Listed[HostEvent]) (out string) {
		for i := range got.Rows {
			out += " " + got.Rows[i].Kind
		}
		return fmt.Sprint(out[min(1, len(out)):], ", ", got.Before, " of ", got.Total)
	}
	read := func(from *Place, backward bool, limit int, of ...string) Listed[HostEvent] {
		t.Helper()
		got, err := s.HostEvents(t.Context(), "nas", of, from, backward, limit, true)
		if err != nil {
			t.Fatal(err)
		}
		return got
	}
	all := read(nil, false, 10)
	if got, want := kinds(all), "third second first before, 0 of 4"; got != want || all.Counts["kind"]["first"] != 1 {
		t.Errorf("the events are %s with %v, want %s", got, all.Counts, want)
	}
	first := all.Rows[2]
	if first.ID = 0; !reflect.DeepEqual(first, *event("nas", 0, "first")) {
		t.Errorf("an event is %+v", first)
	}
	if got, want := kinds(read(new(all.Rows[1].Place()), false, 1)), "first, 2 of 4"; got != want {
		t.Errorf("the page after the second is %s, want %s", got, want)
	}
	if got, want := kinds(read(new(all.Rows[2].Place()), true, 10)), "third second, 0 of 4"; got != want {
		t.Errorf("the page before the first is %s, want %s", got, want)
	}
	if got, want := kinds(read(nil, false, 10, "first", "third")), "third first, 0 of 2"; got != want {
		t.Errorf("the events of two kinds are %s, want %s", got, want)
	}
	tests, err := s.Probes(t.Context(), "nas", nil, false, 10)
	if err != nil || len(tests.Rows) != 2 || tests.Rows[0].Failure != "newer" {
		t.Fatalf("the tests are %+v, %v; want the newest first", tests, err)
	}
	if got, err := s.Probes(t.Context(), "nas", new(tests.Rows[0].Place()), false, 1); err != nil || got.Before != 1 || len(got.Rows) != 1 || got.Rows[0].ID != tests.Rows[1].ID {
		t.Errorf("the page after the newest test is %+v, %v", got, err)
	}
	one, found, err := s.Probe(t.Context(), "nas", tests.Rows[1].ID)
	if one.ID = 0; err != nil || !found || tests.Rows[1].Made != 1 || !reflect.DeepEqual(one.Checks, probe.Checks) || one.Instance != "i" || !one.Proven {
		t.Errorf("a test is %+v, %v, %v; want %+v", one, found, err, probe)
	}
	if _, found, err := s.Probe(t.Context(), "nas2", tests.Rows[1].ID); found || err != nil {
		t.Errorf("another machine has the test too: %v, %v", found, err)
	}
	history(t, s, func(h *HistoryTx) error {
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

func TestATakenNameIsRecordedWithWhoAsked(t *testing.T) {
	s := newStore(t)
	by := &Actor{Kind: "account", ID: "1", Name: "alice"}
	want := []ScaleSet{{Scope: "org/7/small", Profile: "small", Group: 4, EnsuredAt: at}, {Scope: "repo/11", Profile: "small", ID: 9, EnsuredAt: at}}
	if err := errors.Join(s.TakeOver(t.Context(), by, &want[0], "acme"), s.TakeOver(t.Context(), by, &want[1], "alice/app")); err != nil {
		t.Fatal(err)
	}
	if got, err := s.ScaleSets(t.Context()); err != nil || !reflect.DeepEqual(got, want) {
		t.Errorf("scale sets = %+v, %v\nwant %+v", got, err, want)
	}
	for place, number := range map[string]string{"acme": "4", "alice/app": "9"} {
		if n := count(t, s, `journal where action = 'name_taken_over' and actor_name = 'alice' and subject = '`+place+`' and facts ->> 'profile' = 'small' and facts ->> 'number' = '`+number+`'`); n != 1 {
			t.Errorf("%d lines for %s with number %s, want one", n, place, number)
		}
	}
}

// The runs of the last days are found without a look at all of them.
func TestTheRunsOfTheLastDaysAreReadByTheIndex(t *testing.T) {
	s := newStore(t)
	var plan []string
	if err := s.read(t.Context(), func(tx tx) error {
		rows, err := tx.QueryContext(tx.ctx, `explain query plan `+eachRun, (&RunsQuery{From: at}).args()...)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			var id, parent, unused int
			var step string
			if err := rows.Scan(&id, &parent, &unused, &step); err != nil {
				return err
			}
			plan = append(plan, step)
		}
		return rows.Err()
	}); err != nil {
		t.Fatal(err)
	}
	if len(plan) == 0 || !strings.Contains(plan[0], "SEARCH runs USING INDEX runs_age") {
		t.Errorf("the plan is %q, want the index of the end", plan)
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

// serve saves settings that serve the repositories ids with the usual profile.
func serve(t *testing.T, s *Store, ids ...int64) error {
	t.Helper()
	return s.Edit(t.Context(), "test", func(set *config.Settings) error {
		set.Repositories = map[string]config.Repository{}
		for _, id := range ids {
			set.Repositories[config.RepositoryKey(id)] = config.Repository{DefaultProfile: "default"}
		}
		return nil
	})
}

func stateOf(r *serving.Row) string {
	switch {
	case !r.Out.IsZero():
		return "is out"
	case !r.Leaving.IsZero():
		return "leaves"
	}
	return "serves"
}

// What the pool has read moves a row on by one state, and one that came back since
// stays.
func TestARepositoryLeavesInSteps(t *testing.T) {
	s := newStoreWithKey(t)
	if err := errors.Join(serve(t, s, 11, 12), saved(s.SaveReading(t.Context(), reading(1, "alice", at), []serving.Repository{{ID: 11, Name: "app", Private: true}, {ID: 12, Name: "web", Private: true}}))); err != nil {
		t.Fatal(err)
	}
	app := []serving.Out{{Profile: "default", Repository: 11, Account: 1}}
	settle := func(ran, gone []serving.Out) func() error {
		return func() error { return s.Settle(t.Context(), ran, gone, at) }
	}
	for i, step := range []struct {
		do   func() error
		want string
	}{
		{settle(app, app), "11 serves, 12 serves"},
		{func() error { return serve(t, s, 12) }, "11 leaves, 12 serves"},
		{settle(nil, app), "11 leaves, 12 serves"},
		{settle(app, nil), "11 is out, 12 serves"},
		{func() error { return s.Serve(t.Context()) }, "11 is out, 12 serves"},
		{func() error { return serve(t, s, 11, 12) }, "11 serves, 12 serves"},
		{func() error { return serve(t, s, 12) }, "11 leaves, 12 serves"},
		{settle(app, nil), "11 is out, 12 serves"},
		{settle(nil, app), "12 serves"},
	} {
		if err := step.do(); err != nil {
			t.Fatal(err)
		}
		known, err := s.GitHub(t.Context())
		if err != nil {
			t.Fatal(err)
		}
		var got []string
		for i := range known.Serves {
			got = append(got, fmt.Sprintf("%d %s", known.Serves[i].Repository, stateOf(&known.Serves[i])))
		}
		if got := strings.Join(got, ", "); got != step.want {
			t.Errorf("step %d: %s, want %s", i, got, step.want)
		}
	}
}

// Whom the pool serves follows from the settings and the readings, and is saved with
// whichever of them changed.
func TestWhomThePoolServesIsSavedWithItsGrounds(t *testing.T) {
	s := newStoreWithKey(t)
	read := func(private bool) func() error {
		return func() error {
			return saved(s.SaveReading(t.Context(), reading(1, "alice", at), []serving.Repository{{ID: 11, Name: "app", Private: private}, {ID: 12, Name: "web", Private: true}}))
		}
	}
	for i, step := range []struct {
		do   func() error
		want []string
	}{
		{func() error { return serve(t, s, 11) }, nil},
		{read(true), []string{"11 serves"}},
		{func() error { return serve(t, s, 11, 12) }, []string{"11 serves", "12 serves"}},
		{func() error { return serve(t, s, 12) }, []string{"11 leaves", "12 serves"}},
		{func() error { return s.Serve(t.Context()) }, []string{"11 leaves", "12 serves"}},
		{read(false), []string{"11 is out", "12 serves"}},
	} {
		if err := step.do(); err != nil {
			t.Fatal(err)
		}
		known, err := s.GitHub(t.Context())
		if err != nil {
			t.Fatal(err)
		}
		var got []string
		for _, r := range known.Serves {
			got = append(got, fmt.Sprintf("%d %s", r.Repository, stateOf(&r)))
		}
		if !slices.Equal(got, step.want) {
			t.Errorf("step %d: %q, want %q", i, got, step.want)
		}
	}
}

// A save that a rule refuses leaves everything as it was, what follows from it too.
func TestARefusedSaveChangesNothing(t *testing.T) {
	s := newStoreWithKey(t)
	if err := errors.Join(serve(t, s, 11), saved(s.SaveReading(t.Context(), reading(1, "alice", at), []serving.Repository{{ID: 11, Name: "app", Private: true}}))); err != nil {
		t.Fatal(err)
	}
	before, err := s.GitHub(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	err = s.Edit(t.Context(), "test", func(set *config.Settings) error {
		set.Repositories, set.History = nil, config.History{Runs: 1, Evidence: 7, Journal: 400}
		return nil
	})
	if bad, ok := errors.AsType[errcode.FieldErrors](err); !ok || len(bad) != 1 || bad[0].Path != "history.runs_days" {
		t.Errorf("SaveSettings = %v, want history.runs_days refused", err)
	}
	if after, err := s.GitHub(t.Context()); err != nil || !reflect.DeepEqual(after, before) {
		t.Errorf("after the refusal %+v, %v\nwant %+v", after, err, before)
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
	return &Account{ID: id, Name: name, Credential: "key", Binding: 7, ReadAt: began}
}

// newStoreWithKey is a store with the key that reading reads with.
func newStoreWithKey(t *testing.T) *Store {
	t.Helper()
	s := newStore(t)
	if err := s.PutCredential(t.Context(), &Credential{Key: "key", Name: "key", Kind: CredentialToken, Binding: 7, Sealed: "sealed"}); err != nil {
		t.Fatal(err)
	}
	return s
}

// The last reading of an account stands for it, and a repository that moved is the
// account's that was read last.
func TestAReadingTakesThePlaceOfTheOneBefore(t *testing.T) {
	s := newStoreWithKey(t)
	for i, step := range []struct {
		account int64
		repos   []serving.Repository
		want    []serving.Repository
	}{
		{1, []serving.Repository{{ID: 11, Name: "app", Private: true}, {ID: 12, Name: "web"}}, []serving.Repository{{ID: 11, Account: 1, Name: "app", Private: true}, {ID: 12, Account: 1, Name: "web"}}},
		{2, []serving.Repository{{ID: 11, Name: "moved", Private: true}}, []serving.Repository{{ID: 11, Account: 2, Name: "moved", Private: true}, {ID: 12, Account: 1, Name: "web"}}},
		{1, nil, []serving.Repository{{ID: 11, Account: 2, Name: "moved", Private: true}}},
	} {
		if err := saved(s.SaveReading(t.Context(), reading(step.account, "anybody", at), step.repos)); err != nil {
			t.Fatal(err)
		}
		if got, err := s.GitHub(t.Context()); err != nil || !slices.Equal(got.Repositories, step.want) {
			t.Errorf("reading %d: %+v, %v\nwant %+v", i, got.Repositories, err, step.want)
		}
	}
}

// An account has one key, and another gets it only once that one is gone.
func TestAnAccountKeepsItsKey(t *testing.T) {
	s := newStore(t)
	put := func(key string) error {
		return s.PutCredential(t.Context(), &Credential{Key: key, Name: key, Kind: CredentialToken, Binding: 7, Sealed: "sealed"})
	}
	app := []serving.Repository{{ID: 11, Name: "app", Private: true}}
	if err := errors.Join(put("key"), put("second"), saved(s.SaveReading(t.Context(), reading(1, "alice", at), app))); err != nil {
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
	check("both there", "key", 1, saved(s.NoteAccount(t.Context(), &noted)), saved(s.SaveReading(t.Context(), second, nil)))
	if err := saved(s.RemoveConnection(t.Context(), &Actor{}, "key", 7)); err != nil {
		t.Fatal(err)
	}
	check("the first gone", "second", 0, saved(s.NoteAccount(t.Context(), &noted)), saved(s.SaveReading(t.Context(), second, nil)))
}

// What GitHub answers after a key has another text, or is gone, is not saved.
func TestAReadingThatEndsAfterItsKeyIsDropped(t *testing.T) {
	app := []serving.Repository{{ID: 11, Name: "app", Private: true}}
	for name, change := range map[string]func(s *Store) error{
		"another text": func(s *Store) error {
			return saved(s.SaveConnection(t.Context(), &Actor{}, &Credential{Key: "key", Name: "key", Kind: CredentialToken, Binding: 8, Sealed: "other"}, 7))
		},
		"gone": func(s *Store) error { return saved(s.RemoveConnection(t.Context(), &Actor{}, "key", 7)) },
	} {
		t.Run(name, func(t *testing.T) {
			s := newStoreWithKey(t)
			other := reading(2, "acme", at)
			if err := errors.Join(serve(t, s, 11), saved(s.SaveReading(t.Context(), reading(1, "alice", at), app)), s.NoteReached(t.Context(), "key", 7, "", []Account{*other}), change(s)); err != nil {
				t.Fatal(err)
			}
			before, err := s.GitHub(t.Context())
			if err != nil {
				t.Fatal(err)
			}
			late := reading(1, "alice", at.Add(time.Hour))
			late.Problem = "not_installed"
			_, noted := s.NoteAccount(t.Context(), late)
			_, read := s.SaveReading(t.Context(), late, nil)
			took, take := s.TakeAccount(t.Context(), &Actor{}, other, nil)
			if err := errors.Join(noted, read, take, s.NoteCredential(t.Context(), "key", 7, "revoked"), s.NoteReached(t.Context(), "key", 7, "revoked", []Account{*other})); err != nil || took {
				t.Errorf("the late saves: %v, the account taken: %v; want them left out", err, took)
			}
			if after, err := s.GitHub(t.Context()); err != nil || !reflect.DeepEqual(after, before) {
				t.Errorf("after the late saves %+v, %v\nwant %+v", after, err, before)
			}
			if c, err := s.Connections(t.Context()); err != nil || len(c.Also) != 0 {
				t.Errorf("it still reaches %+v, %v", c.Also, err)
			}
		})
	}
}

// A reading that began before somebody handed the account over knows nothing of that,
// and takes nothing back, also once the key that got it is gone.
func TestAnOlderReadingTakesNothingBack(t *testing.T) {
	s := newStoreWithKey(t)
	app := []serving.Repository{{ID: 11, Name: "app", Private: true}}
	taken := func() int64 {
		t.Helper()
		n, err := s.Taken(t.Context())
		if err != nil {
			t.Fatal(err)
		}
		return n
	}
	old := reading(1, "alice", at.Add(time.Hour)) // by a clock that was set back since
	old.Problem, old.Taken = "not_installed", taken()
	second := reading(1, "alice", at)
	second.Credential = "second"
	if err := errors.Join(
		serve(t, s, 11), saved(s.SaveReading(t.Context(), reading(1, "alice", at), nil)),
		s.PutCredential(t.Context(), &Credential{Key: "second", Name: "second", Kind: CredentialToken, Binding: 7, Sealed: "sealed"}),
		saved(s.TakeAccount(t.Context(), &Actor{}, second, app)), saved(s.RemoveConnection(t.Context(), &Actor{}, "second", 7)),
	); err != nil {
		t.Fatal(err)
	}
	before, err := s.GitHub(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	if err := errors.Join(saved(s.NoteAccount(t.Context(), old)), saved(s.SaveReading(t.Context(), old, nil))); err != nil {
		t.Fatal(err)
	}
	if after, err := s.GitHub(t.Context()); err != nil || !reflect.DeepEqual(after, before) {
		t.Errorf("after the older reading %+v, %v\nwant %+v", after, err, before)
	}
	later := reading(1, "alice", at)
	later.Taken = taken()
	if err := saved(s.SaveReading(t.Context(), later, nil)); err != nil {
		t.Fatal(err)
	}
	if after, err := s.GitHub(t.Context()); err != nil || len(after.Repositories) != 0 || after.Accounts[0].Credential != "key" {
		t.Errorf("after a later one %+v, %v; want the account with the key again, and no repository", after, err)
	}
}

// An account goes to another key together with what that one reaches there, and the key
// before reaches it too only where it still worked.
func TestAnAccountGoesToAnotherKey(t *testing.T) {
	for name, tc := range map[string]struct {
		key, account string
		also         bool
	}{
		"both work":                       {"", "", true},
		"the key before does not":         {"revoked", "", false},
		"the key before is not there any": {"", "not_installed", false},
	} {
		t.Run(name, func(t *testing.T) {
			s := newStoreWithKey(t)
			taken := reading(1, "alice", at.Add(time.Hour))
			taken.Credential, taken.Binding, taken.Installation, taken.Missing = "second", 9, 5, []string{"actions:read"}
			noted := reading(1, "alice", at)
			noted.Problem = tc.account
			if err := errors.Join(
				serve(t, s, 11, 12),
				s.PutCredential(t.Context(), &Credential{Key: "second", Name: "second", Kind: CredentialApp, Binding: 9, Sealed: "sealed"}),
				saved(s.SaveReading(t.Context(), reading(1, "alice", at), []serving.Repository{{ID: 11, Name: "app", Private: true}, {ID: 12, Name: "web", Private: true}})),
				saved(s.NoteAccount(t.Context(), noted)),
				s.NoteCredential(t.Context(), "key", 7, tc.key),
				s.NoteReached(t.Context(), "second", 9, "accounts_have_a_key", []Account{*taken}),
			); err != nil {
				t.Fatal(err)
			}
			for range 2 { // the second time it has it
				if err := saved(s.TakeAccount(t.Context(), &Actor{}, taken, []serving.Repository{{ID: 11, Name: "app", Private: true}})); err != nil {
					t.Fatal(err)
				}
			}
			check := func(when string) {
				t.Helper()
				c, err := s.Connections(t.Context())
				if err != nil || len(c.Accounts) != 1 || c.Accounts[0].Credential != "second" || c.Accounts[0].Installation != 5 || c.Accounts[0].Problem != "" || c.Credentials[1].Problem != "" {
					t.Fatalf("%s: %+v, %v; want the account with the second key and no problem", when, c, err)
				}
				if also := len(c.Also) == 1 && c.Also[0].Credential == "key"; also != tc.also || len(c.Also) > 1 {
					t.Errorf("%s: reached too: %+v; want the key before there: %v", when, c.Also, tc.also)
				}
			}
			check("taken")
			if err := s.NoteReached(t.Context(), "second", 9, ProblemOthers, []Account{*taken}); err != nil {
				t.Fatal(err)
			}
			check("after a reading of its key from before")
			known, err := s.GitHub(t.Context())
			if err != nil || len(known.Repositories) != 1 || len(known.Serves) != 2 || stateOf(&known.Serves[0]) != "serves" || stateOf(&known.Serves[1]) == "serves" {
				t.Errorf("repositories %+v, served %+v, %v; want those of the second key alone", known.Repositories, known.Serves, err)
			}
		})
	}
}

// A removed key leaves what it reached, for a new one of the same accounts.
func TestAKeyAndWhatItReached(t *testing.T) {
	s := newStore(t)
	key := Credential{Key: "key", Name: "my App", Kind: CredentialApp, Binding: 7, Sealed: "sealed"}
	a := reading(1, "alice", at)
	a.Missing = []string{"actions:read", "administration:write"}
	if err := errors.Join(s.PutCredential(t.Context(), &key), saved(s.SaveReading(t.Context(), a, nil)), s.NoteCredential(t.Context(), "key", 7, "reconnect")); err != nil {
		t.Fatal(err)
	}
	key.Problem = "reconnect"
	if got, err := s.Credentials(t.Context()); err != nil || !slices.Equal(got, []Credential{key}) {
		t.Errorf("keys %+v, %v\nwant %+v", got, err, key)
	}
	if key, err := s.CheckKey(t.Context(), &sealed.Sealer{}); key.Sealed == 0 || err != nil {
		t.Errorf("CheckKey with a key for GitHub = %+v, %v; want it counted", key, err)
	}
	if ok, err := s.ResealCredential(t.Context(), "key", 8, "other"); ok || err != nil {
		t.Errorf("a text for another binding = %v, %v; want it refused", ok, err)
	}
	later := *a // nobody could read its rights then
	later.Problem, later.Installation, later.Missing = "not_installed", 5, nil
	a.Problem, a.Installation = later.Problem, later.Installation
	if err := errors.Join(saved(s.NoteAccount(t.Context(), &later)), saved(s.RemoveConnection(t.Context(), &Actor{}, "key", key.Binding))); err != nil {
		t.Fatal(err)
	}
	a.Binding, a.Credential = 0, "" // the reading's, and the key is gone
	if got, err := s.Accounts(t.Context()); err != nil || !reflect.DeepEqual(got, []Account{*a}) {
		t.Errorf("accounts %+v, %v\nwant %+v", got, err, *a)
	}
	if _, found, err := s.Credential(t.Context(), "key"); found || err != nil {
		t.Errorf("the removed key is there: %v, %v", found, err)
	}
}

func TestWhatJoiningKeeps(t *testing.T) {
	s := newStore(t)
	if key, err := s.CheckKey(t.Context(), &sealed.Sealer{}); key.Sealed > 0 || err != nil {
		t.Errorf("an empty store holds a sealed value: %+v, %v", key, err)
	}
	ca := CA{CreatedAt: at, SealedKey: "sealed", Cert: []byte("der")}
	join := Join{Name: "nas", CreatedAt: at, ExpiresAt: at.Add(10 * time.Minute)}
	pin := Pin{Name: "nas", EnrolledAt: at, Key: []byte("key")}
	if err := s.UpdateEnrol(t.Context(), func(e *EnrolTx) error {
		return errors.Join(e.PutCA(&ca), e.PutJoin([]byte{0, 1}, &join), e.PutPin(&Pin{Name: "nas", EnrolledAt: at}), e.PutPin(&pin), e.JournalJoinTokenCreated(Actor{Kind: ActorKey}, &join))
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
	if key, err := s.CheckKey(t.Context(), &sealed.Sealer{}); key.Sealed == 0 || err != nil {
		t.Errorf("the pool CA's key is not seen: %+v, %v", key, err)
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
	if n := count(t, s, `journal where (action = 'join_token_created' and actor_kind = 'api_key') or (action = 'host_enrolled' and actor_id = 'nas' and facts ->> 'rejoin' = 'false')`); n != 2 {
		t.Errorf("%d of the two journal rows", n)
	}
}
