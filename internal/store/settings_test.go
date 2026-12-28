package store

import (
	"errors"
	"maps"
	"reflect"
	"testing"

	"github.com/cplieger/go/errcode"
	"github.com/cplieger/manade/internal/config"
	"github.com/cplieger/manade/internal/settings"
)

// change saves what edit makes of the settings as they are, and answers the paths a
// rule refused.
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
		refused = append(refused, f.Path)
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
	if bad := change(t, s, renamed); !reflect.DeepEqual(bad, []string{"repositories[github:11].default_profile"}) {
		t.Errorf("a repository's profile taken away: %q, want the repository's field", bad)
	}
	if bad := change(t, s, func(now *settings.State, c *settings.Change) {
		c.Hosts = edited(now, "hosts", map[string]config.Host{"nas": now.Settings.Hosts["default"]})
	}); !reflect.DeepEqual(bad, []string{"profiles[default].hosts[0]"}) {
		t.Errorf("a profile's machine taken away: %q, want the profile's field", bad)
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
	if bad := change(t, s, history(2, 5)); !reflect.DeepEqual(bad, []string{"history.runs_days"}) {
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
