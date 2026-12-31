package store

import (
	"errors"
	"fmt"
	"net/netip"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/cplieger/go/core/errcode"
	library "github.com/cplieger/go/sqlitestore/settings"
	"github.com/cplieger/manade/internal/config"
	"github.com/cplieger/manade/internal/serving"
)

// change saves what edit makes of the settings as they are, and answers what a rule
// refused.
func change(t *testing.T, s *Store, edit func(set *config.Settings)) (refused []string) {
	t.Helper()
	err := s.Edit(t.Context(), "test", func(set *config.Settings) error { edit(set); return nil })
	bad, ok := errors.AsType[errcode.FieldErrors](err)
	if err != nil && !ok {
		t.Fatal(err)
	}
	for _, f := range bad {
		refused = append(refused, f.Path+": "+string(f.Code))
	}
	return refused
}

// stored writes value at path of a section's text, as another version saved it.
func stored(t *testing.T, s *Store, section, path, value string) {
	t.Helper()
	if err := s.save(t.Context(), func(t tx) error {
		_, err := t.ExecContext(t.ctx, `update settings_sections set body = json_set(body, ?, json(?)) where name = ?`, path, value, section)
		return err
	}); err != nil {
		t.Fatal(err)
	}
}

func TestARuleHoldsOverTheSections(t *testing.T) {
	s := newStore(t)
	if err := serve(t, s, 11); err != nil {
		t.Fatal(err)
	}
	renamed := func(set *config.Settings) {
		set.Profiles = map[string]config.Profile{"small": set.Profiles["default"]}
	}
	if bad := change(t, s, renamed); !reflect.DeepEqual(bad, []string{"profiles[default]: profile_in_use"}) {
		t.Errorf("a repository's profile taken away: %q, want it refused where it is taken away", bad)
	}
	if bad := change(t, s, func(set *config.Settings) {
		p := set.Profiles["default"]
		p.Hosts = []string{"default"}
		set.Profiles["default"], set.Profiles["large"] = p, p
	}); bad != nil {
		t.Fatal(bad)
	}
	if bad := change(t, s, func(set *config.Settings) {
		set.Hosts = map[string]config.Host{"nas": set.Hosts["default"]}
	}); !reflect.DeepEqual(bad, []string{"hosts[default]: host_in_use"}) {
		t.Errorf("a host taken away that two profiles list: %q, want it refused once, where it is taken away", bad)
	}
	if bad := change(t, s, func(set *config.Settings) {
		renamed(set)
		set.Repositories = map[string]config.Repository{config.RepositoryKey(11): {DefaultProfile: "small"}}
	}); bad != nil {
		t.Errorf("both in one save: %q, want it saved", bad)
	}
}

// What a rule has against a stored field keeps nobody from saving another one.
func TestAStoredFaultIsRefusedWhereItIsTouched(t *testing.T) {
	s := newStore(t)
	history := func(runs, evidence config.Days) func(*config.Settings) {
		return func(set *config.Settings) { set.History = config.History{Runs: runs, Evidence: evidence, Journal: 400} }
	}
	if bad := change(t, s, history(30, 7)); bad != nil {
		t.Fatal(bad)
	}
	if err := serve(t, s, 11); err != nil {
		t.Fatal(err)
	}
	stored(t, s, "repositories", `$."github:11".default_profile`, `"gone"`)
	if bad := change(t, s, func(set *config.Settings) { set.Profiles["small"] = set.Profiles["default"] }); bad != nil {
		t.Errorf("a new profile beside the one that is missing: %q, want it saved", bad)
	}
	stored(t, s, "history", "$.runs_days", "1")
	if bad := change(t, s, history(1, 5)); bad != nil {
		t.Errorf("the field beside it: %q, want it saved", bad)
	}
	if bad := change(t, s, history(2, 5)); !reflect.DeepEqual(bad, []string{"history.runs_days: range"}) {
		t.Errorf("the field itself: %q, want it refused", bad)
	}
}

// What a host's own start file does not allow is refused once the host has said so, and
// what was saved before that stands in no other save's way.
func TestASaveBeyondAHostsLimits(t *testing.T) {
	s := newStore(t)
	set := func(name string, ipv6 bool) func(*config.Settings) {
		return func(set *config.Settings) {
			h := set.Hosts[name]
			h.DNS, h.Egress = config.NewHost().DNS, config.Egress{Internet: true, IPv6: ipv6}
			set.Hosts[name] = h
		}
	}
	if bad := change(t, s, set("default", true)); bad != nil {
		t.Fatalf("before the host has said anything: %q, want it saved", bad)
	}
	history(t, s, func(h *HistoryTx) error { return h.PutHostSeen("default", &HostSeen{Ceiling: &config.Ceiling{}}) })
	if bad := change(t, s, func(set *config.Settings) {
		h := set.Hosts["default"]
		h.Accepting = false
		set.Hosts["default"] = h
	}); bad != nil {
		t.Errorf("a pause beside it: %q, want it saved", bad)
	}
	if bad := change(t, s, set("default", false)); bad != nil {
		t.Errorf("within the limits: %q, want it saved", bad)
	}
	if bad := change(t, s, set("default", true)); !reflect.DeepEqual(bad, []string{"hosts[default].network.egress.ipv6: host_forbids"}) {
		t.Errorf("beyond them: %q, want the field refused", bad)
	}
	if o, err := s.Overview(t.Context()); err != nil || !reflect.DeepEqual(o.Limits, map[string]*config.Ceiling{"default": {}}) {
		t.Errorf("the limits are %+v, %v; want those of default", o.Limits, err)
	}

	if err := s.UpdateEnrol(t.Context(), func(e *EnrolTx) error {
		return e.PutJoin([]byte("code"), &Join{Name: "default", CreatedAt: now(), ExpiresAt: now().Add(time.Hour)})
	}); err != nil {
		t.Fatal(err)
	}
	if bad := change(t, s, set("default", true)); bad != nil {
		t.Errorf("while another computer is about to take its name: %q, want it saved", bad)
	}

	history(t, s, func(h *HistoryTx) error { return h.PutHostSeen("nas", &HostSeen{Ceiling: &config.Ceiling{}}) })
	if bad := change(t, s, set("nas", true)); bad != nil {
		t.Errorf("a new host under the name of one that went: %q, want it saved", bad)
	}
	if bad := change(t, s, func(set *config.Settings) { delete(set.Hosts, "nas") }); bad != nil || count(t, s, "host_seen where host = 'nas'") != 0 {
		t.Errorf("taken away: %q, and what it had said stays", bad)
	}
}

// A field this version cannot read has its default, and its profile runs nowhere
// until somebody saves it again.
func TestAFieldThisVersionCannotRead(t *testing.T) {
	s := newStore(t)
	if bad := change(t, s, func(set *config.Settings) {
		p := set.Profiles["default"]
		p.MilliCPUs = 1500
		set.Profiles["default"] = p
	}); bad != nil {
		t.Fatal(bad)
	}
	stored(t, s, "profiles", "$.default.max_runners", `"many"`)
	now, err := s.Settings(t.Context())
	if err != nil || len(now.Lost) != 1 || now.Lost[0].Path != "profiles[default].max_runners" || now.Lost[0].Stops != "default" {
		t.Fatalf("Lost = %+v, %v; want the field, which stops its profile", now, err)
	}
	if err := s.EditEntry(t.Context(), &EntryEdit{Entry: "profiles[default]", Tag: tagOf(t, s, "profiles[default]"), By: Actor{Name: "test"}, Whole: true}, func(*config.Settings) error { return nil }); err != nil {
		t.Errorf("saved as it is shown: %v", err)
	}
	if again, err := s.Settings(t.Context()); err != nil || len(again.Lost) != 0 || again.Revision <= now.Revision {
		t.Errorf("after a new save: %+v, %v; want nothing lost, and a new revision", again, err)
	}
}

// A repository that is public is refused where somebody chooses it. One that was
// chosen before keeps nobody from saving, and the pool leaves it out.
func TestAPublicRepositoryIsNotChosen(t *testing.T) {
	s := newStoreWithKey(t)
	read := func(private bool) {
		t.Helper()
		if err := saved(s.SaveReading(t.Context(), reading(1, "alice", at), []serving.Repository{{ID: 11, Name: "app", Private: private}})); err != nil {
			t.Fatal(err)
		}
	}
	read(false)
	err := serve(t, s, 11)
	if bad, ok := errors.AsType[errcode.FieldErrors](err); !ok || len(bad) != 1 || bad[0].Path != "repositories[github:11]" || bad[0].Code != codeRepositoryPublic {
		t.Errorf("choosing a public repository = %v, want it refused", err)
	}
	read(true)
	if err := serve(t, s, 11); err != nil {
		t.Errorf("choosing it once it is private = %v", err)
	}
	read(false)
	if err := serve(t, s, 11, 12); err != nil {
		t.Errorf("choosing another one beside it = %v", err)
	}
}

func TestAHostsPartIsNoLargerThanItTakes(t *testing.T) {
	s := newStore(t)
	if bad := change(t, s, func(set *config.Settings) {
		all := set.Profiles
		p := all["default"]
		for i := range 60 {
			p.Mounts = append(p.Mounts, config.Mount{Source: strings.Repeat("s", 60), Target: fmt.Sprintf("/%s/%d", strings.Repeat("t", 200), i)})
		}
		p.Access = []string{"github:1"}
		for i := range 60 {
			all[fmt.Sprintf("p%d", i)] = p
		}
	}); !reflect.DeepEqual(bad, []string{"profiles[p0]: part_too_large"}) {
		t.Errorf("60 profiles of 60 folders: %q, want the first of them refused", bad)
	}
}

// A time zone that this version does not know is said, and the days go by the container's
// clock, as before anybody has set one.
func TestATimeZoneThatIsGone(t *testing.T) {
	s := newStore(t)
	if zone, err := s.Zone(t.Context()); err != nil || zone != time.Local {
		t.Errorf("the zone is %v, %v before anybody has set one; want the container's", zone, err)
	}
	if err := s.Edit(t.Context(), "test", func(set *config.Settings) error { set.General.TimeZone = "Europe/Paris"; return nil }); err != nil {
		t.Fatal(err)
	}
	if zone, err := s.Zone(t.Context()); err != nil || zone.String() != "Europe/Paris" {
		t.Fatalf("the zone is %v, %v; want the one that was set", zone, err)
	}
	stored(t, s, "general", "$.time_zone", `"Nowhere/Else"`)
	if zone, err := s.Zone(t.Context()); err != nil || zone != time.Local {
		t.Errorf("the zone is %v, %v; want the container's", zone, err)
	}
	if now, err := s.Settings(t.Context()); err != nil || len(now.Lost) != 1 || now.Lost[0].Path != "general.time_zone" {
		t.Errorf("lost is %+v, %v; want the zone", now, err)
	}
}

// Of a section that cannot be read as a whole nothing takes its place that nobody
// has chosen.
func TestASectionThatIsLostWhole(t *testing.T) {
	s := newStore(t)
	if bad := change(t, s, func(set *config.Settings) {
		set.Profiles["small"], set.Hosts["nas"] = set.Profiles["default"], set.Hosts["default"]
	}); bad != nil {
		t.Fatal(bad)
	}
	stored(t, s, "profiles", "$", "[]")
	stored(t, s, "hosts", "$", "[]")
	now, err := s.Settings(t.Context())
	if err != nil || len(now.Settings.Profiles) != 0 || len(now.Settings.Hosts) != 0 || len(now.Lost) != 2 {
		t.Errorf("%+v, %v; want no profile, no host and two findings", now, err)
	}
}

// A save that somebody else's or a rule refuses says nothing about the disk.
func TestARefusedSaveIsNoFaultOfTheDisk(t *testing.T) {
	s := newStore(t)
	if err := serve(t, s, 11); err != nil {
		t.Fatal(err)
	}
	stale := s.EditEntry(t.Context(), &EntryEdit{Entry: "repositories[github:11]", Tag: "old", By: Actor{Name: "test"}}, func(*config.Settings) error { return nil })
	ruled := s.Edit(t.Context(), "test", func(set *config.Settings) error { set.History = config.History{}; return nil })
	if !errors.Is(stale, library.ErrStale) || ruled == nil || failed(t, s) != 0 {
		t.Errorf("%v and %v count as %d failures, want none", stale, ruled, failed(t, s))
	}
}

// Every save is held against every rule, also where the rule rests on a field of
// another profile or host.
func TestARuleRestsOnEveryFieldThatBreaksIt(t *testing.T) {
	s := newStore(t)
	base := func(set *config.Settings) {
		h, p := set.Hosts["default"], set.Profiles["default"]
		open := h
		open.Egress = config.Egress{Open: true, Internet: true}
		open.DNS = append(slices.Clone(h.DNS), netip.MustParseAddr("2001:4860:4860::8888"))
		set.Hosts["nas"] = open
		p.Access, p.Hosts = []string{"github:1"}, []string{"default"}
		above, below := p, p
		above.Mounts = []config.Mount{{Source: "/srv", Target: "/srv"}}
		below.Mounts, below.Hosts = []config.Mount{{Source: "/srv/data", Target: "/data"}}, []string{"nas"}
		set.Profiles = map[string]config.Profile{"above": above, "below": below}
	}
	if bad := change(t, s, base); bad != nil {
		t.Fatal(bad)
	}
	for name, tc := range map[string]struct {
		edit func(set *config.Settings)
		want []string
	}{
		"a host with the job rules on again": {func(set *config.Settings) {
			h := set.Hosts["nas"]
			h.Egress = config.Egress{Internet: true}
			set.Hosts["nas"] = h
		}, []string{"hosts[nas].network.dns[2]: needs_ipv6"}},
		"two profiles on one host": {func(set *config.Settings) {
			p := set.Profiles["below"]
			p.Hosts = []string{"nas", "default"}
			set.Profiles["below"] = p
		}, []string{"profiles[above].container.mounts[0].source: writable_above"}},
	} {
		if bad := change(t, s, tc.edit); !reflect.DeepEqual(bad, tc.want) {
			t.Errorf("%s: %q, want %q", name, bad, tc.want)
		}
	}
}

// Nothing is deleted by a time nobody has chosen.
func TestAHistoryThatCannotBeReadDeletesNothing(t *testing.T) {
	s := newStore(t)
	if bad := change(t, s, func(set *config.Settings) { set.History = config.History{Runs: 400, Evidence: 30, Journal: 400} }); bad != nil {
		t.Fatal(bad)
	}
	stored(t, s, "history", "$.runs_days", `"long"`)
	if now, err := s.Settings(t.Context()); err != nil || now.Settings.History != (config.History{}) || len(now.Lost) != 1 {
		t.Errorf("%+v, %v; want no time and one finding", now, err)
	}
}

// While a repository leaves, nothing is given to its last jobs, by the save that
// takes it away neither, and its profile stays.
func TestNothingIsGivenWhileARepositoryLeaves(t *testing.T) {
	s := newStoreWithKey(t)
	if err := errors.Join(serve(t, s, 11, 12), saved(s.SaveReading(t.Context(), reading(1, "alice", at), []serving.Repository{{ID: 11, Name: "app", Private: true}, {ID: 12, Name: "web", Private: true}}))); err != nil {
		t.Fatal(err)
	}
	internet := func(on bool) func(*config.Settings) {
		return func(set *config.Settings) {
			h := set.Hosts["default"]
			h.Egress.Internet = on
			set.Hosts["default"] = h
		}
	}
	leave := func(set *config.Settings) { delete(set.Repositories, config.RepositoryKey(11)) }
	both := func(a, b func(*config.Settings)) func(*config.Settings) {
		return func(set *config.Settings) { a(set); b(set) }
	}
	refused := []string{"hosts[default].network.egress: repository_leaving"}
	renamed := func(set *config.Settings) {
		set.Profiles = map[string]config.Profile{"small": set.Profiles["default"]}
		set.Repositories = map[string]config.Repository{config.RepositoryKey(12): {DefaultProfile: "small"}}
	}
	for i, step := range []struct {
		do   func(*config.Settings)
		want []string
	}{
		{both(leave, internet(true)), refused},
		{leave, nil},
		{internet(true), refused},
		{renamed, []string{"profiles[default]: profile_in_use"}},
		{internet(false), nil},
	} {
		if bad := change(t, s, step.do); !reflect.DeepEqual(bad, step.want) {
			t.Errorf("step %d: %q, want %q", i, bad, step.want)
		}
	}
	app := []serving.Out{{Profile: "default", Repository: 11, Account: 1}}
	if err := s.Settle(t.Context(), app, nil, at); err != nil {
		t.Fatal(err)
	}
	if bad := change(t, s, internet(true)); !reflect.DeepEqual(bad, refused) {
		t.Errorf("while GitHub takes it out: %q, want %q", bad, refused)
	}
	if err := s.Settle(t.Context(), nil, app, at); err != nil {
		t.Fatal(err)
	}
	if bad := change(t, s, internet(true)); bad != nil {
		t.Errorf("once it is gone: %q, want it saved", bad)
	}
}

// The usual kind of job of a repository may be one for its whole account, and none for
// another account, which the settings alone cannot tell.
func TestTheUsualKindIsForTheRepositorysAccount(t *testing.T) {
	for access, refused := range map[string]bool{config.WholeAccount(1): false, config.WholeAccount(6): true} {
		t.Run(access, func(t *testing.T) {
			s := newStoreWithKey(t)
			if err := saved(s.SaveReading(t.Context(), reading(1, "alice", at), []serving.Repository{{ID: 11, Name: "app", Private: true}})); err != nil {
				t.Fatal(err)
			}
			err := s.Edit(t.Context(), "test", func(set *config.Settings) error {
				p := set.Profiles["default"]
				p.Access = []string{access}
				set.Profiles["default"] = p
				set.Repositories = map[string]config.Repository{config.RepositoryKey(11): {DefaultProfile: "default"}}
				return nil
			})
			bad, _ := errors.AsType[errcode.FieldErrors](err)
			if got := len(bad) == 1 && bad[0].Path == "repositories[github:11].default_profile" && bad[0].Code == "profile_refuses"; got != refused || err != nil && !refused {
				t.Errorf("%v, %+v; want it refused: %t", err, bad, refused)
			}
		})
	}
}

// A repository that moved to another account leaves its usual kind of job behind. Nobody
// saved that, so it is in the way of no other change.
func TestARepositoryThatMovedIsInTheWayOfNoSave(t *testing.T) {
	s := newStoreWithKey(t)
	read := func(account int64, name string) {
		t.Helper()
		if err := saved(s.SaveReading(t.Context(), reading(account, name, at), []serving.Repository{{ID: 11, Name: "app", Private: true}})); err != nil {
			t.Fatal(err)
		}
	}
	edit := func(access ...string) error {
		return s.Edit(t.Context(), "test", func(set *config.Settings) error {
			p := set.Profiles["default"]
			p.Access = access
			set.Profiles["default"] = p
			set.Repositories = map[string]config.Repository{config.RepositoryKey(11): {DefaultProfile: "default"}}
			return nil
		})
	}
	read(1, "alice")
	if err := edit(config.WholeAccount(1)); err != nil {
		t.Fatal(err)
	}
	read(6, "bob")
	if err := edit(config.WholeAccount(1), config.RepositoryKey(99)); err != nil {
		t.Errorf("another change of its kind: %v, want it saved", err)
	}
	if err := edit(config.WholeAccount(6)); err != nil {
		t.Errorf("the kind for the new account: %v, want it saved", err)
	}
	if err := edit(config.WholeAccount(1)); err == nil {
		t.Error("the kind taken from the account again was saved, want it refused")
	}
}
