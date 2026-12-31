package settings

import (
	"context"
	"reflect"
	"slices"
	"strings"

	"github.com/cplieger/go/core/errcode"
	"github.com/cplieger/go/health/v2"
	"github.com/cplieger/go/httpwire"
	"github.com/cplieger/go/sqlitestore"
	"github.com/cplieger/go/sqlitestore/settings"
	"github.com/cplieger/go/storewire/backupapi"
	"github.com/cplieger/go/storewire/settingsapi"
	"github.com/cplieger/manade/internal/config"
	"github.com/cplieger/manade/internal/hostapi"
)

// CodePartTooLarge is a host whose network and profiles are more than it takes.
const CodePartTooLarge errcode.Code = "part_too_large"

// Sections are the settings as the store keeps them, each what a person saves with
// one button. The JSON name of its member in config.Settings is its name.
type Sections struct {
	All          *settings.Settings
	General      *settings.Section[settingsapi.GeneralSettings]
	Pool         *settings.Section[config.Pool]
	Hosts        *settings.Section[map[string]config.Host]
	Profiles     *settings.Section[map[string]config.Profile]
	Repositories *settings.Section[map[string]config.Repository]
	Accounts     *settings.Section[map[string]config.Repository]
	History      *settings.Section[config.History]
	Installation *settings.Section[config.Installation]
	Log          *settings.Section[config.Log]
	// Backups is not in config.Settings: only the backups read it.
	Backups *settings.Section[backupapi.Settings]
}

// NewSections answers the settings. None of them is a secret.
func NewSections() (*Sections, error) {
	s := &Sections{
		General:      settingsapi.General(),
		Pool:         &settings.Section[config.Pool]{Name: "pool", Default: func() config.Pool { return config.Defaults().Pool }},
		Hosts:        &settings.Section[map[string]config.Host]{Name: "hosts", Default: func() map[string]config.Host { return config.Defaults().Hosts }},
		Profiles:     &settings.Section[map[string]config.Profile]{Name: "profiles", Default: func() map[string]config.Profile { return config.Defaults().Profiles }},
		Repositories: &settings.Section[map[string]config.Repository]{Name: "repositories"},
		Accounts:     &settings.Section[map[string]config.Repository]{Name: "accounts"},
		History:      &settings.Section[config.History]{Name: "history", Default: func() config.History { return config.Defaults().History }},
		Installation: &settings.Section[config.Installation]{Name: "installation", Local: true},
		Log:          &settings.Section[config.Log]{Name: "log", Local: true, Default: func() config.Log { return config.Defaults().Log }},
		Backups:      backupapi.Section(),
	}
	var err error
	s.All, err = settings.New("manade", nil, httpwire.FieldsRefused, s.General, s.Pool, s.Hosts, s.Profiles, s.Repositories, s.Accounts, s.History, s.Installation, s.Log, s.Backups)
	return s, err
}

// Part is the settings' part of the store's file.
func (s *Sections) Part() sqlitestore.Part { return s.All.Part() }

// State are the settings at one moment.
type State struct {
	Settings *config.Settings
	// Lost is what this version does not take of them: a field that it cannot read, which
	// has its default now, or a value outside a limit that an update has moved. Invalid says
	// so for each section.
	Lost    []config.Finding
	Invalid []health.Condition
	// Sections are the names of all of them.
	Sections []string
	// Revision is 1 before the first save and grows with each.
	Revision uint64
	// Unconfirmed says that somebody has to confirm the settings, as after a restore, and
	// Held that no job starts before, and that GitHub stays as it is.
	Unconfirmed []health.Condition
	Held        bool
}

// Read answers the settings of q.
func (s *Sections) Read(ctx context.Context, q sqlitestore.Queryer) (*State, error) {
	st := &State{Settings: &config.Settings{}, Sections: s.All.Names(), Revision: 1}
	for _, one := range []func() error{
		func() error { return read(ctx, q, s.General, &st.Settings.General, st) },
		func() error { return read(ctx, q, s.Pool, &st.Settings.Pool, st) },
		func() error { return read(ctx, q, s.Hosts, &st.Settings.Hosts, st) },
		func() error { return read(ctx, q, s.Profiles, &st.Settings.Profiles, st) },
		func() error { return read(ctx, q, s.Repositories, &st.Settings.Repositories, st) },
		func() error { return read(ctx, q, s.Accounts, &st.Settings.Accounts, st) },
		func() error { return s.readHistory(ctx, q, st) },
		func() error { return read(ctx, q, s.Installation, &st.Settings.Installation, st) },
		func() error { return read(ctx, q, s.Log, &st.Settings.Log, st) },
	} {
		if err := one(); err != nil {
			return nil, err
		}
	}
	newest, err := s.All.Changes(ctx, q, 0, 1)
	if err != nil {
		return nil, err
	}
	if len(newest) > 0 {
		st.Revision += uint64(newest[0].ID) //nolint:gosec // G115: SQLite counts it from 1
	}
	if st.Invalid, err = s.All.Conditions(ctx, q); err != nil {
		return nil, err
	}
	if st.Unconfirmed, err = settingsapi.Conditions(ctx, q); err != nil {
		return nil, err
	}
	may, err := settingsapi.Confirmed(ctx, q, settingsapi.Starts)
	st.Held = !may
	return st, err
}

// readHistory reads how long the history stays. With a field that was lost nothing is
// deleted, since the usual time can be shorter than the one somebody chose.
func (s *Sections) readHistory(ctx context.Context, q sqlitestore.Queryer, st *State) error {
	had := len(st.Lost)
	err := read(ctx, q, s.History, &st.Settings.History, st)
	if len(st.Lost) > had {
		st.Settings.History = config.History{}
	}
	return err
}

func read[T any](ctx context.Context, q sqlitestore.Queryer, sec *settings.Section[T], into *T, st *State) error {
	got, err := sec.Stored(ctx, q)
	if err != nil {
		return err
	}
	*into = got.Value
	for _, f := range got.Invalid {
		if f.Path == "body" && slices.Contains(got.Unread, f.Path) && reflect.TypeFor[T]().Kind() == reflect.Map {
			*into = *new(T) // nobody chose the usual host or profile
		}
		st.Lost = append(st.Lost, config.Unread(settings.Join(sec.Name, f.Path), f.Code))
	}
	return nil
}

// Edit lets do change the settings and saves the sections that differ then. It answers
// the settings before and after, and the fields that are new. What the rules have
// against them is the caller's to ask. Each entry that at names, "hosts[nas]", all of one
// section, is saved whole: what this version could not read of it counts as chosen from
// then on.
func (s *Sections) Edit(ctx context.Context, tx *sqlitestore.Tx, who string, at []string, do func(*config.Settings) error) (before, after *State, changed []string, err error) {
	if before, err = s.Read(ctx, tx); err != nil {
		return nil, nil, nil, err
	}
	next, err := s.Read(ctx, tx) // of its own, for do to change
	if err == nil {
		err = do(next.Settings)
	}
	if err != nil {
		return nil, nil, nil, err
	}
	whole := ""
	for _, entry := range at {
		if slices.ContainsFunc(before.Lost, func(f config.Finding) bool { return within(f.Path, entry) }) {
			whole, _, _ = strings.Cut(entry, "[")
		}
	}
	w := &writing{ctx: ctx, tx: tx, who: who, whole: whole}
	was, now := before.Settings, next.Settings
	put(w, s.General, &was.General, &now.General)
	put(w, s.Pool, &was.Pool, &now.Pool)
	put(w, s.Hosts, &was.Hosts, &now.Hosts)
	put(w, s.Profiles, &was.Profiles, &now.Profiles)
	put(w, s.Repositories, &was.Repositories, &now.Repositories)
	put(w, s.Accounts, &was.Accounts, &now.Accounts)
	put(w, s.History, &was.History, &now.History)
	put(w, s.Installation, &was.Installation, &now.Installation)
	put(w, s.Log, &was.Log, &now.Log)
	if w.err != nil {
		return nil, nil, nil, w.err
	}
	after, err = s.Read(ctx, tx)
	return before, after, w.changed, err
}

// writing is one save over the sections. Its first error ends it.
type writing struct {
	ctx context.Context
	tx  *sqlitestore.Tx
	err error
	// whole is a section to write also where nothing of it is new.
	who, whole string
	changed    []string
}

func put[T any](w *writing, sec *settings.Section[T], was, now *T) {
	if w.err != nil || sec.Name != w.whole && reflect.DeepEqual(was, now) {
		return
	}
	at, err := sec.Stored(w.ctx, w.tx)
	if err == nil {
		at, err = sec.Set(w.ctx, w.tx, w.who, settings.Input[T]{Tag: at.Tag, Value: *now})
	}
	w.err = err
	for _, path := range at.Changed {
		w.changed = append(w.changed, settings.Join(sec.Name, path))
	}
}

// Refused is what found has against a save that changed the fields at changed. A
// finding of before, none of whose grounds has changed, keeps nobody from saving
// another field.
func Refused(before, found []config.Finding, changed []string) (bad errcode.FieldErrors) {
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

// TooLarge names the hosts whose part is more than a host takes.
func TooLarge(set *config.Settings) (hosts []string, err error) {
	all := set.Config(nil, nil)
	for i := range all.Hosts {
		part, err := all.Part(&all.Hosts[i])
		if err != nil {
			return nil, err
		}
		if len(part) > partLimit {
			hosts = append(hosts, all.Hosts[i].Name)
		}
	}
	return hosts, nil
}

// within reports that path is at or below at.
func within(path, at string) bool {
	rest, ok := strings.CutPrefix(path, at)
	return ok && (rest == "" || rest[0] == '.' || rest[0] == '[')
}
