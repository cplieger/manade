package settings

import (
	"context"
	"slices"
	"strings"

	"github.com/cplieger/go/errcode"
	"github.com/cplieger/go/sqlitestore"
	"github.com/cplieger/go/sqlitestore/settings"
	"github.com/cplieger/manade/internal/config"
)

// Sections are the settings as the store keeps them, each what a person saves with
// one button. The JSON name of its member in config.Settings is its name.
type Sections struct {
	all          *settings.Settings
	pool         *settings.Section[config.Pool]
	hosts        *settings.Section[map[string]config.Host]
	profiles     *settings.Section[map[string]config.Profile]
	repositories *settings.Section[map[string]config.Repository]
	history      *settings.Section[config.History]
	installation *settings.Section[config.Installation]
}

// NewSections answers the settings. None of them is a secret.
func NewSections() (*Sections, error) {
	s := &Sections{
		pool:         &settings.Section[config.Pool]{Name: "pool", Default: func() config.Pool { return config.Defaults().Pool }},
		hosts:        &settings.Section[map[string]config.Host]{Name: "hosts", Default: func() map[string]config.Host { return config.Defaults().Hosts }},
		profiles:     &settings.Section[map[string]config.Profile]{Name: "profiles", Default: func() map[string]config.Profile { return config.Defaults().Profiles }},
		repositories: &settings.Section[map[string]config.Repository]{Name: "repositories"},
		history:      &settings.Section[config.History]{Name: "history", Default: func() config.History { return config.Defaults().History }},
		installation: &settings.Section[config.Installation]{Name: "installation", Local: true},
	}
	var err error
	s.all, err = settings.New("manade", nil, s.pool, s.hosts, s.profiles, s.repositories, s.history, s.installation)
	return s, err
}

// Part is the settings' part of the store's file.
func (s *Sections) Part() sqlitestore.Part { return s.all.Part() }

// State are the settings at one moment.
type State struct {
	Settings *config.Settings
	// Tags are the sections' own, by name: an Edit carries the one it was read
	// with.
	Tags map[string]string
	// Lost is what this version could not read of them: a field of another type,
	// which has its default now.
	Lost []config.Finding
	// Revision is 1 before the first save and grows with each.
	Revision uint64
}

// Read answers the settings of q.
func (s *Sections) Read(ctx context.Context, q sqlitestore.Queryer) (*State, error) {
	st := &State{Settings: &config.Settings{}, Tags: map[string]string{}, Revision: 1}
	for _, one := range []func() error{
		func() error { return read(ctx, q, s.pool, &st.Settings.Pool, st) },
		func() error { return read(ctx, q, s.hosts, &st.Settings.Hosts, st) },
		func() error { return read(ctx, q, s.profiles, &st.Settings.Profiles, st) },
		func() error { return read(ctx, q, s.repositories, &st.Settings.Repositories, st) },
		func() error { return read(ctx, q, s.history, &st.Settings.History, st) },
		func() error { return read(ctx, q, s.installation, &st.Settings.Installation, st) },
	} {
		if err := one(); err != nil {
			return nil, err
		}
	}
	newest, err := s.all.Changes(ctx, q, 0, 1)
	if err == nil && len(newest) > 0 {
		st.Revision += uint64(newest[0].ID) //nolint:gosec // G115: SQLite counts it from 1
	}
	return st, err
}

func read[T any](ctx context.Context, q sqlitestore.Queryer, sec *settings.Section[T], into *T, st *State) error {
	got, err := sec.Get(ctx, q)
	if err != nil {
		return err
	}
	*into, st.Tags[sec.Name] = got.Value, got.Tag
	for _, f := range got.Invalid {
		st.Lost = append(st.Lost, config.Unread(settings.Join(sec.Name, f.Path), f.Code))
	}
	return nil
}

// Edit is a section as somebody sends it, under the tag they read it with.
type Edit[T any] struct {
	Tag   string
	Value T
}

// Change is one save. A section that is nil stays as it is.
type Change struct {
	Pool         *Edit[config.Pool]
	Hosts        *Edit[map[string]config.Host]
	Profiles     *Edit[map[string]config.Profile]
	Repositories *Edit[map[string]config.Repository]
	History      *Edit[config.History]
	Installation *Edit[config.Installation]
	// Who saves, and what tells two sendings of one save from two saves.
	Who, Mark string
}

// Save sets the sections of c and answers the settings with them. Where a rule has
// something against them that was not there before it answers errcode.FieldErrors,
// and the caller's save takes all of it back.
func (s *Sections) Save(ctx context.Context, tx *sqlitestore.Tx, c *Change) (*State, error) {
	var changed []string
	for _, one := range []func() error{
		func() error { return set(ctx, tx, s.pool, c.Pool, c, &changed) },
		func() error { return set(ctx, tx, s.hosts, c.Hosts, c, &changed) },
		func() error { return set(ctx, tx, s.profiles, c.Profiles, c, &changed) },
		func() error { return set(ctx, tx, s.repositories, c.Repositories, c, &changed) },
		func() error { return set(ctx, tx, s.history, c.History, c, &changed) },
		func() error { return set(ctx, tx, s.installation, c.Installation, c, &changed) },
	} {
		if err := one(); err != nil {
			return nil, err
		}
	}
	st, err := s.Read(ctx, tx)
	if err != nil {
		return nil, err
	}
	if bad := refused(config.Check(st.Settings, nil), changed); len(bad) > 0 {
		return nil, bad
	}
	return st, nil
}

func set[T any](ctx context.Context, tx *sqlitestore.Tx, sec *settings.Section[T], e *Edit[T], c *Change, changed *[]string) error {
	if e == nil {
		return nil
	}
	got, err := sec.Set(ctx, tx, c.Who, settings.Input[T]{Tag: e.Tag, Mark: c.Mark, Value: e.Value})
	if err != nil {
		return err
	}
	for _, path := range got.Changed {
		*changed = append(*changed, settings.Join(sec.Name, path))
	}
	return nil
}

// refused is what found has against a save that changed the fields at changed. A
// finding none of whose grounds has changed was there before, and keeps nobody
// from saving another field.
func refused(found []config.Finding, changed []string) (bad errcode.FieldErrors) {
	for i := range found {
		f := &found[i]
		if slices.ContainsFunc(f.RestsOn, func(on string) bool {
			return slices.ContainsFunc(changed, func(path string) bool { return within(path, on) || within(on, path) })
		}) {
			bad = append(bad, f.Field)
		}
	}
	return bad
}

// within reports that path is at or below at.
func within(path, at string) bool {
	rest, ok := strings.CutPrefix(path, at)
	return ok && (rest == "" || rest[0] == '.' || rest[0] == '[')
}
