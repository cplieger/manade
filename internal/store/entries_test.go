package store

import (
	"errors"
	"testing"

	library "github.com/cplieger/go/sqlitestore/settings"
	"github.com/cplieger/manade/internal/config"
)

// pauses is a save that changes host name of the settings, under tag.
func pauses(t *testing.T, s *Store, tag, attempt string, accepting bool) error {
	t.Helper()
	return s.EditEntry(t.Context(), &EntryEdit{Entry: "hosts[nas]", Tag: tag, Attempt: attempt, By: Actor{Name: "test"}}, func(set *config.Settings) error {
		h := set.Hosts["nas"]
		h.Accepting = accepting
		set.Hosts["nas"] = h
		return nil
	})
}

// tagOf is the tag of the entry e, "" for none.
func tagOf(t *testing.T, s *Store, e Entry) string {
	t.Helper()
	o, err := s.Overview(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	return o.Tags[e]
}

// bornOf tells the entry e from another one of its name.
func bornOf(t *testing.T, s *Store, e Entry) string {
	t.Helper()
	g, err := s.GitHub(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	return g.Born[e]
}

// Two people who save one host do not write over each other, and a save whose answer
// was lost is known when it comes again. Another host's save is in nobody's way.
func TestAnEntryIsSavedUnderItsTag(t *testing.T) {
	s := newStore(t)
	if err := s.Serve(t.Context()); err != nil {
		t.Fatal(err)
	}
	if tagOf(t, s, "hosts[default]") == "" || tagOf(t, s, "profiles[default]") == "" {
		t.Error("the entries of a first start have no tags")
	}
	add := func(name string) {
		t.Helper()
		if err := s.EditEntry(t.Context(), &EntryEdit{Entry: Entry(config.HostPath(name)), By: Actor{Name: "test"}}, func(set *config.Settings) error {
			set.Hosts[name] = set.Hosts["default"]
			return nil
		}); err != nil {
			t.Fatal(err)
		}
	}
	add("nas")
	first, born := tagOf(t, s, "hosts[nas]"), bornOf(t, s, "hosts[nas]")
	add("nas2")
	if err := pauses(t, s, first, "one", false); err != nil {
		t.Fatalf("beside another host: %v", err)
	}
	second := tagOf(t, s, "hosts[nas]")
	if err := pauses(t, s, first, "one", false); err != nil {
		t.Errorf("the same save once more: %v, want it taken for done", err)
	}
	if got := tagOf(t, s, "hosts[nas]"); second == first || got != second {
		t.Errorf("tags %q, %q and %q; want a new one for the save and none for its repeat", first, second, got)
	}
	for name, err := range map[string]error{
		"somebody else's": pauses(t, s, first, "two", true),
		"one of no mark":  pauses(t, s, first, "", true),
	} {
		if !errors.Is(err, library.ErrStale) {
			t.Errorf("%s save under the old tag: %v, want it refused", name, err)
		}
	}
	if err := pauses(t, s, second, "three", false); err != nil || tagOf(t, s, "hosts[nas]") == second {
		t.Errorf("a save that changes nothing: %v, want a new tag all the same", err)
	}
	third := tagOf(t, s, "hosts[nas]")
	if err := pauses(t, s, third, "", false); err != nil {
		t.Fatal(err)
	}
	if err := pauses(t, s, third, "", true); !errors.Is(err, library.ErrStale) {
		t.Errorf("two saves of no mark under one tag: %v, want the second refused", err)
	}
	if got := bornOf(t, s, "hosts[nas]"); born == "" || got != born {
		t.Errorf("the host is %q after its saves and was %q, want the same one", got, born)
	}
	if now, err := s.Settings(t.Context()); err != nil || now.Settings.Hosts["nas"].Accepting {
		t.Errorf("%+v, %v; want the host paused", now.Settings.Hosts, err)
	}
}

// Whoever read a host that was taken away and added again saves nothing over the new
// one, whichever way it changed.
func TestATagIsOfOneHostAlone(t *testing.T) {
	s := newStore(t)
	put := func(edit func(set *config.Settings)) {
		t.Helper()
		if bad := change(t, s, edit); bad != nil {
			t.Fatal(bad)
		}
	}
	put(func(set *config.Settings) { set.Hosts["nas"] = set.Hosts["default"] })
	first, born := tagOf(t, s, "hosts[nas]"), bornOf(t, s, "hosts[nas]")
	put(func(set *config.Settings) { delete(set.Hosts, "nas") })
	if err := pauses(t, s, first, "one", false); !errors.Is(err, ErrNoEntry) || tagOf(t, s, "hosts[nas]") != "" {
		t.Errorf("a save of a host that is gone: %v, want ErrNoEntry", err)
	}
	put(func(set *config.Settings) { set.Hosts["nas"] = set.Hosts["default"] })
	second := tagOf(t, s, "hosts[nas]")
	if bornOf(t, s, "hosts[nas]") == born {
		t.Error("a host added again passes for the one before")
	}
	if err := pauses(t, s, first, "one", false); !errors.Is(err, library.ErrStale) || second == first {
		t.Errorf("a save of the one before: %v under %q, now %q; want it refused", err, first, second)
	}
	put(func(set *config.Settings) {
		h := set.Hosts["nas"]
		h.Accepting = false
		set.Hosts["nas"] = h
	})
	if err := pauses(t, s, second, "one", true); !errors.Is(err, library.ErrStale) {
		t.Errorf("a save after a file of settings changed the host: %v, want it refused", err)
	}
}

// What is saved beside an entry is saved with it or not at all.
func TestWhatIsSavedBesideAnEntry(t *testing.T) {
	s := newStore(t)
	refused := errors.New("refused")
	edit := &EntryEdit{Entry: "hosts[nas]", By: Actor{Name: "test"}, With: func(e *EnrolTx) error {
		return errors.Join(e.PutPin(&Pin{Name: "nas", EnrolledAt: at}), refused)
	}}
	add := func(set *config.Settings) error { set.Hosts["nas"] = set.Hosts["default"]; return nil }
	if err := s.EditEntry(t.Context(), edit, add); !errors.Is(err, refused) || tagOf(t, s, "hosts[nas]") != "" || count(t, s, "hosts") != 0 {
		t.Errorf("a save whose second half fails: %v; want nothing of it", err)
	}
}
