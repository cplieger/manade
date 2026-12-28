package settings

import (
	"context"
	"reflect"
	"slices"
	"strings"

	"github.com/cplieger/go/errcode"
	"github.com/cplieger/go/sqlitestore"
	"github.com/cplieger/go/sqlitestore/settings"
	"github.com/cplieger/manade/internal/config"
	"github.com/cplieger/manade/internal/hostapi"
)

// codePartTooLarge is a host whose network and profiles are more than it takes.
const codePartTooLarge errcode.Code = "part_too_large"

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
	log          *settings.Section[config.Log]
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
		log:          &settings.Section[config.Log]{Name: "log", Local: true, Default: func() config.Log { return config.Defaults().Log }},
	}
	var err error
	s.all, err = settings.New("manade", nil, s.pool, s.hosts, s.profiles, s.repositories, s.history, s.installation, s.log)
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
		func() error { return s.readHistory(ctx, q, st) },
		func() error { return read(ctx, q, s.installation, &st.Settings.Installation, st) },
		func() error { return read(ctx, q, s.log, &st.Settings.Log, st) },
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

// readHistory reads how long the history stays. With a field that was lost nothing is
// deleted, since the usual time can be shorter than the one somebody chose.
func (s *Sections) readHistory(ctx context.Context, q sqlitestore.Queryer, st *State) error {
	had := len(st.Lost)
	err := read(ctx, q, s.history, &st.Settings.History, st)
	if len(st.Lost) > had {
		st.Settings.History = config.History{}
	}
	return err
}

func read[T any](ctx context.Context, q sqlitestore.Queryer, sec *settings.Section[T], into *T, st *State) error {
	got, err := sec.Get(ctx, q)
	if err != nil {
		return err
	}
	*into, st.Tags[sec.Name] = got.Value, got.Tag
	for _, f := range got.Invalid {
		if f.Path == "body" && reflect.TypeFor[T]().Kind() == reflect.Map {
			*into = *new(T) // nobody chose the usual host or profile
		}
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
	Log          *Edit[config.Log]
	// Who saves, and what tells two sendings of one save from two saves.
	Who, Mark string
}

// Save sets the sections of c and answers the settings before and with them. Where a
// rule has something against them that was not there before it answers
// errcode.FieldErrors, and the caller's save takes all of it back.
func (s *Sections) Save(ctx context.Context, tx *sqlitestore.Tx, c *Change) (before, after *State, err error) {
	if before, err = s.Read(ctx, tx); err != nil {
		return nil, nil, err
	}
	var changed []string
	for _, one := range []func() error{
		func() error { return set(ctx, tx, s.pool, c.Pool, c, &changed) },
		func() error { return set(ctx, tx, s.hosts, c.Hosts, c, &changed) },
		func() error { return set(ctx, tx, s.profiles, c.Profiles, c, &changed) },
		func() error { return set(ctx, tx, s.repositories, c.Repositories, c, &changed) },
		func() error { return set(ctx, tx, s.history, c.History, c, &changed) },
		func() error { return set(ctx, tx, s.installation, c.Installation, c, &changed) },
		func() error { return set(ctx, tx, s.log, c.Log, c, &changed) },
	} {
		if fault := one(); fault != nil {
			return nil, nil, fault
		}
	}
	if after, err = s.Read(ctx, tx); err != nil {
		return nil, nil, err
	}
	large, err := tooLarge(after.Settings)
	if err != nil {
		return nil, nil, err
	}
	bad := refused(config.Check(before.Settings, nil), config.Check(after.Settings, nil), changed)
	if bad = append(bad, large...); len(bad) > 0 {
		return nil, nil, bad
	}
	return before, after, nil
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
// finding of before, none of whose grounds has changed, keeps nobody from saving
// another field.
func refused(before, found []config.Finding, changed []string) (bad errcode.FieldErrors) {
	for i := range found {
		on := slices.IndexFunc(found[i].RestsOn, func(on string) bool {
			return slices.ContainsFunc(changed, func(path string) bool { return within(path, on) || within(on, path) })
		})
		var f errcode.Field
		switch {
		case on >= 0:
			f = found[i].Against(found[i].RestsOn[on])
		case slices.ContainsFunc(before, func(old config.Finding) bool { return old.Path == found[i].Path && old.Code == found[i].Code }):
			continue
		default: // it rests on a field its rule does not name
			f = found[i].Field
		}
		if !slices.Contains(bad, f) { // two profiles can list one host
			bad = append(bad, f)
		}
	}
	return bad
}

// partLimit is the most bytes of a host's part, with room for what goes around it.
const partLimit = hostapi.SectionLimit - 1<<10

// tooLarge refuses the hosts whose part is more than a host takes.
func tooLarge(set *config.Settings) (bad errcode.FieldErrors, err error) {
	all := set.Config(nil, nil)
	for i := range all.Hosts {
		part, err := all.Part(&all.Hosts[i])
		if err != nil {
			return nil, err
		}
		if len(part) > partLimit {
			bad = append(bad, errcode.Field{Path: config.HostPath(all.Hosts[i].Name), Code: codePartTooLarge})
		}
	}
	return bad, nil
}

// within reports that path is at or below at.
func within(path, at string) bool {
	rest, ok := strings.CutPrefix(path, at)
	return ok && (rest == "" || rest[0] == '.' || rest[0] == '[')
}
