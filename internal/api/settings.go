package api

import (
	"cmp"
	"context"
	"strings"

	"github.com/cplieger/access"
	"github.com/cplieger/access/accesswire"
	"github.com/cplieger/go/core/errcode"
	"github.com/cplieger/go/httpwire"
	"github.com/cplieger/go/sqlitestore"
	"github.com/cplieger/go/sqlitestore/settings"
	"github.com/cplieger/go/storewire/settingsapi"
	"github.com/cplieger/manade/internal/config"
	"github.com/cplieger/manade/internal/signin"
	"github.com/cplieger/manade/internal/store"
)

// settingsSet is the settings of o.Store. Machines, kinds of job and repositories are
// each an entry of a map, with calls of their own.
func settingsSet(o *Options) settingsapi.Set {
	s := o.Store.Sections()
	return settingsapi.Set{
		Name: "settings", Settings: s.All, File: func() (*sqlitestore.DB, error) { return o.Store.DB(), nil },
		Read: scoped(access.RightView), Save: scoped(access.RightSettings), May: may, Who: who,
		Rows: []settingsapi.Row{
			section(o.Store, s.Pool, func(c *config.Settings) *config.Pool { return &c.Pool }, settingsapi.Section[config.Pool, settingsapi.NoSecrets]{Title: "Pool"}),
			section(o.Store, s.History, func(c *config.Settings) *config.History { return &c.History }, settingsapi.Section[config.History, settingsapi.NoSecrets]{Title: "History", SaveRight: signin.RightHistory, Codes: []errcode.Code{settingsapi.CodeRightMissing}}),
			section(o.Store, s.Installation, func(c *config.Settings) *config.Installation { return &c.Installation }, settingsapi.Section[config.Installation, settingsapi.NoSecrets]{Title: "This installation", Codes: store.Codes()}),
			section(o.Store, s.Log, func(c *config.Settings) *config.Log { return &c.Log }, settingsapi.Section[config.Log, settingsapi.NoSecrets]{Title: "Log"}),
			section(o.Store, s.Hosts, func(c *config.Settings) *map[string]config.Host { return &c.Hosts }, settingsapi.Section[map[string]config.Host, settingsapi.NoSecrets]{OwnCalls: true, SaveRight: signin.RightMachines, Codes: store.Codes()}),
			section(o.Store, s.Profiles, func(c *config.Settings) *map[string]config.Profile { return &c.Profiles }, settingsapi.Section[map[string]config.Profile, settingsapi.NoSecrets]{OwnCalls: true, SaveRight: access.RightCommands, Codes: store.Codes()}),
			section(o.Store, s.Repositories, func(c *config.Settings) *map[string]config.Repository { return &c.Repositories }, settingsapi.Section[map[string]config.Repository, settingsapi.NoSecrets]{OwnCalls: true, Codes: store.Codes()}),
			section(o.Store, s.Accounts, func(c *config.Settings) *map[string]config.Repository { return &c.Accounts }, settingsapi.Section[map[string]config.Repository, settingsapi.NoSecrets]{OwnCalls: true, Codes: store.Codes()}),
			o.Backups.Row(),
		},
		Landed: o.Backups.Apply,
	}
}

// section is row over sec, whose place in the settings is at, under the rules that
// hold for the settings as a whole.
func section[T any](st *store.Store, sec *settings.Section[T], at func(*config.Settings) *T, row settingsapi.Section[T, settingsapi.NoSecrets]) *settingsapi.Section[T, settingsapi.NoSecrets] {
	row.Section = sec
	row.Rule = func(ctx context.Context, q sqlitestore.Queryer, f *settingsapi.Findings, was *T, now T) error {
		all, err := st.Sections().Read(ctx, q)
		if err != nil {
			return err
		}
		before, after := *all.Settings, *all.Settings
		switch {
		case was != nil:
			*at(&before) = *was
		case sec.Default != nil:
			*at(&before) = sec.Default()
		default:
			*at(&before) = *new(T)
		}
		*at(&after) = now
		if e := cmp.Or(mayPause(ctx, before.Hosts, after.Hosts), mayDelete(ctx, before.History, after.History)); e != nil {
			return e
		}
		found, err := st.Against(ctx, q, &before, &after)
		for i := range found {
			refuse(f, sec.Name, &found[i])
		}
		return err
	}
	row.Saved = func(ctx context.Context, tx *sqlitestore.Tx, now settings.Stored[T]) error {
		changed := make([]string, len(now.Changed))
		for i, path := range now.Changed {
			changed[i] = settings.Join(sec.Name, path)
		}
		return st.Follow(ctx, tx, actor(ctx), changed)
	}
	return &row
}

// refuse says x where it rests on a field of the section name, whose paths f takes
// without the name.
func refuse(f *settingsapi.Findings, name string, x *config.Finding) {
	var on []string
	var field *errcode.Field
	for _, path := range x.RestsOn {
		in, ok := within(name, path)
		if !ok {
			continue
		}
		on = append(on, in)
		if field == nil {
			said := x.Against(path)
			field = &said
		}
	}
	if field == nil {
		return
	}
	path, _ := within(name, field.Path)
	if field.Range != nil {
		f.RefuseRange(path, *field.Range, on...)
		return
	}
	f.Refuse(path, field.Code, on...)
}

// within answers path inside the section name.
func within(name, path string) (string, bool) {
	rest, ok := strings.CutPrefix(path, name)
	if !ok || rest != "" && rest[0] != '.' && rest[0] != '[' {
		return "", false
	}
	return strings.TrimPrefix(rest, "."), true
}

// mayPause refuses a file of settings that pauses a machine, or lets one take jobs
// again, from somebody who could not do that by hand.
func mayPause(ctx context.Context, before, after map[string]config.Host) error {
	for name := range after {
		if h, had := before[name]; had && h.Accepting != after[name].Accepting && !may(ctx, signin.RightJobs) {
			return &httpwire.Error{Code: settingsapi.CodeRightMissing, Message: `this file pauses a machine or lets it take jobs again, for which you need the right "` + signin.RightJobs + `"`}
		}
	}
	return nil
}

// mayDelete refuses a shorter time from a key, since it deletes what is older.
func mayDelete(ctx context.Context, before, after config.History) error {
	if p, _ := accesswire.Principal(ctx); p.IsAPIKey() && (after.Runs < before.Runs || after.Evidence < before.Evidence) {
		return &httpwire.Error{Code: settingsapi.CodeRightMissing, Message: "a shorter time deletes the jobs and logs that are older, which no API key may do: set it signed in"}
	}
	return nil
}

func words(name string) []string { return strings.Split(name, ".") }
