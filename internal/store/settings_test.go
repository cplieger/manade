package store

import (
	"errors"
	"fmt"
	"maps"
	"net/netip"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/cplieger/go/errcode"
	library "github.com/cplieger/go/sqlitestore/settings"
	"github.com/cplieger/manade/internal/config"
	"github.com/cplieger/manade/internal/serving"
	"github.com/cplieger/manade/internal/settings"
)

// change saves what edit makes of the settings as they are, and answers what a rule
// refused.
func change(t *testing.T, s *Store, edit func(now *settings.State, c *settings.Change)) (refused []string) {
	t.Helper()
	now, err := s.Settings(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	c := &settings.Change{Who: "test"}
	edit(now, c)
	err = s.SaveSettings(t.Context(), c)
	bad, ok := errors.AsType[errcode.FieldErrors](err)
	if err != nil && !ok {
		t.Fatal(err)
	}
	for _, f := range bad {
		refused = append(refused, f.Path+": "+string(f.Code))
	}
	return refused
}

func edited[T any](now *settings.State, section string, v T) *settings.Edit[T] {
	return &settings.Edit[T]{Tag: now.Tags[section], Value: v}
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
	renamed := func(now *settings.State, c *settings.Change) {
		c.Profiles = edited(now, "profiles", map[string]config.Profile{"small": now.Settings.Profiles["default"]})
	}
	if bad := change(t, s, renamed); !reflect.DeepEqual(bad, []string{"profiles[default]: profile_in_use"}) {
		t.Errorf("a repository's profile taken away: %q, want it refused where it is taken away", bad)
	}
	if bad := change(t, s, func(now *settings.State, c *settings.Change) {
		all := maps.Clone(now.Settings.Profiles)
		all["large"] = all["default"]
		c.Profiles = edited(now, "profiles", all)
	}); bad != nil {
		t.Fatal(bad)
	}
	if bad := change(t, s, func(now *settings.State, c *settings.Change) {
		c.Hosts = edited(now, "hosts", map[string]config.Host{"nas": now.Settings.Hosts["default"]})
	}); !reflect.DeepEqual(bad, []string{"hosts[default]: host_in_use"}) {
		t.Errorf("a host taken away that two profiles list: %q, want it refused once, where it is taken away", bad)
	}
	if bad := change(t, s, func(now *settings.State, c *settings.Change) {
		renamed(now, c)
		c.Repositories = edited(now, "repositories", map[string]config.Repository{config.RepositoryKey(11): {DefaultProfile: "small"}})
	}); bad != nil {
		t.Errorf("both in one save: %q, want it saved", bad)
	}
}

// What a rule has against a stored field keeps nobody from saving another one.
func TestAStoredFaultIsRefusedWhereItIsTouched(t *testing.T) {
	s := newStore(t)
	history := func(runs, evidence config.Days) func(*settings.State, *settings.Change) {
		return func(now *settings.State, c *settings.Change) {
			c.History = edited(now, "history", config.History{Runs: runs, Evidence: evidence})
		}
	}
	if bad := change(t, s, history(30, 7)); bad != nil {
		t.Fatal(bad)
	}
	if err := serve(t, s, 11); err != nil {
		t.Fatal(err)
	}
	stored(t, s, "repositories", `$."github:11".default_profile`, `"gone"`)
	if bad := change(t, s, func(now *settings.State, c *settings.Change) {
		all := maps.Clone(now.Settings.Profiles)
		all["small"] = all["default"]
		c.Profiles = edited(now, "profiles", all)
	}); bad != nil {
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

// A field this version cannot read has its default, and its profile runs nowhere
// until somebody saves it again.
func TestAFieldThisVersionCannotRead(t *testing.T) {
	s := newStore(t)
	again := func(now *settings.State, c *settings.Change) {
		all := maps.Clone(now.Settings.Profiles)
		p := all["default"]
		p.MilliCPUs = 1500
		all["default"] = p
		c.Profiles = edited(now, "profiles", all)
	}
	if bad := change(t, s, again); bad != nil {
		t.Fatal(bad)
	}
	stored(t, s, "profiles", "$.default.max_runners", `"many"`)
	now, err := s.Settings(t.Context())
	if err != nil || len(now.Lost) != 1 || now.Lost[0].Path != "profiles[default].max_runners" || now.Lost[0].Stops != "default" {
		t.Fatalf("Lost = %+v, %v; want the field, which stops its profile", now, err)
	}
	if bad := change(t, s, func(now *settings.State, c *settings.Change) {
		c.Profiles = edited(now, "profiles", now.Settings.Profiles)
	}); bad != nil {
		t.Errorf("saved as it is shown: %q", bad)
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
	if bad := change(t, s, func(now *settings.State, c *settings.Change) {
		all := maps.Clone(now.Settings.Profiles)
		p := all["default"]
		for i := range 60 {
			p.Mounts = append(p.Mounts, config.Mount{Source: strings.Repeat("s", 60), Target: fmt.Sprintf("/%s/%d", strings.Repeat("t", 200), i)})
		}
		p.Access = []string{"github:1"}
		for i := range 60 {
			all[fmt.Sprintf("p%d", i)] = p
		}
		c.Profiles = edited(now, "profiles", all)
	}); !reflect.DeepEqual(bad, []string{"profiles[p0]: part_too_large"}) {
		t.Errorf("60 profiles of 60 folders: %q, want the first of them refused", bad)
	}
}

// Of a section that cannot be read as a whole nothing takes its place that nobody
// has chosen.
func TestASectionThatIsLostWhole(t *testing.T) {
	s := newStore(t)
	if bad := change(t, s, func(now *settings.State, c *settings.Change) {
		c.Profiles, c.Hosts = edited(now, "profiles", now.Settings.Profiles), edited(now, "hosts", now.Settings.Hosts)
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
	now, err := s.Settings(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	if err := serve(t, s, 11); err != nil {
		t.Fatal(err)
	}
	stale := s.SaveSettings(t.Context(), &settings.Change{Who: "test", Repositories: edited(now, "repositories", map[string]config.Repository{})})
	ruled := s.SaveSettings(t.Context(), &settings.Change{Who: "test", History: edited(now, "history", config.History{})})
	if !errors.Is(stale, library.ErrStale) || ruled == nil || s.WriteFailures() != 0 {
		t.Errorf("%v and %v count as %d failures, want none", stale, ruled, s.WriteFailures())
	}
}

// Every save is held against every rule, also where the rule rests on a field of
// another profile or host.
func TestARuleRestsOnEveryFieldThatBreaksIt(t *testing.T) {
	s := newStore(t)
	base := func(now *settings.State, c *settings.Change) {
		h, p := now.Settings.Hosts["default"], now.Settings.Profiles["default"]
		open := h
		open.Egress = config.Egress{Open: true, Internet: true}
		open.DNS = append(slices.Clone(h.DNS), netip.MustParseAddr("2001:4860:4860::8888"))
		c.Hosts = edited(now, "hosts", map[string]config.Host{"default": h, "nas": open})
		p.Access = []string{"github:1"}
		above, below := p, p
		above.Mounts = []config.Mount{{Source: "/srv", Target: "/srv"}}
		below.Mounts, below.Hosts = []config.Mount{{Source: "/srv/data", Target: "/data"}}, []string{"nas"}
		c.Profiles = edited(now, "profiles", map[string]config.Profile{"above": above, "below": below})
	}
	if bad := change(t, s, base); bad != nil {
		t.Fatal(bad)
	}
	for name, tc := range map[string]struct {
		edit func(now *settings.State, c *settings.Change)
		want []string
	}{
		"a host with the job rules on again": {func(now *settings.State, c *settings.Change) {
			all := maps.Clone(now.Settings.Hosts)
			h := all["nas"]
			h.Egress = config.Egress{Internet: true}
			all["nas"] = h
			c.Hosts = edited(now, "hosts", all)
		}, []string{"hosts[nas].network.dns[2]: needs_ipv6"}},
		"two profiles on one host": {func(now *settings.State, c *settings.Change) {
			all := maps.Clone(now.Settings.Profiles)
			p := all["below"]
			p.Hosts = []string{"nas", "default"}
			all["below"] = p
			c.Profiles = edited(now, "profiles", all)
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
	if bad := change(t, s, func(now *settings.State, c *settings.Change) {
		c.History = edited(now, "history", config.History{Runs: 400, Evidence: 30})
	}); bad != nil {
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
	internet := func(on bool) func(*settings.State, *settings.Change) {
		return func(now *settings.State, c *settings.Change) {
			h := now.Settings.Hosts["default"]
			h.Egress.Internet = on
			c.Hosts = edited(now, "hosts", map[string]config.Host{"default": h})
		}
	}
	leave := func(now *settings.State, c *settings.Change) {
		c.Repositories = edited(now, "repositories", map[string]config.Repository{config.RepositoryKey(12): {DefaultProfile: "default"}})
	}
	both := func(a, b func(*settings.State, *settings.Change)) func(*settings.State, *settings.Change) {
		return func(now *settings.State, c *settings.Change) { a(now, c); b(now, c) }
	}
	refused := []string{"hosts[default].network.egress: repository_leaving"}
	renamed := func(now *settings.State, c *settings.Change) {
		c.Profiles = edited(now, "profiles", map[string]config.Profile{"small": now.Settings.Profiles["default"]})
		c.Repositories = edited(now, "repositories", map[string]config.Repository{config.RepositoryKey(12): {DefaultProfile: "small"}})
	}
	for i, step := range []struct {
		do   func(*settings.State, *settings.Change)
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
