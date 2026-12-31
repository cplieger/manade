package api

import (
	"context"
	"errors"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/cplieger/access"
	"github.com/cplieger/go/core/errcode"
	"github.com/cplieger/go/health/v2"
	"github.com/cplieger/go/httpwire"
	"github.com/cplieger/go/sqlitestore"
	"github.com/cplieger/go/sqlitestore/settings"
	"github.com/cplieger/go/storewire/backupapi"
	"github.com/cplieger/go/storewire/settingsapi"
	"github.com/cplieger/manade/internal/config"
	"github.com/cplieger/manade/internal/signin"
	"github.com/cplieger/manade/internal/store"
	"github.com/cplieger/manade/internal/wire"
)

// settingsSet is the settings of o.Store. Machines, kinds of job and repositories are
// each an entry of a map, with calls of their own.
func settingsSet(o *Options) settingsapi.Set {
	s := o.Store.Sections()
	return settingsapi.Set{
		Name: "settings", Settings: s.All, File: func() (*sqlitestore.DB, error) { return o.Store.DB(), o.Store.Fault() },
		Read: scoped(access.RightView), Save: scoped(access.RightSettings), May: may, Who: who,
		Rows: []settingsapi.Row{
			section(o.Store, s.General, func(c *config.Settings) *settingsapi.GeneralSettings { return &c.General }, settingsapi.Section[settingsapi.GeneralSettings, settingsapi.NoSecrets]{Title: "General"}),
			section(o.Store, s.Pool, func(c *config.Settings) *config.Pool { return &c.Pool }, settingsapi.Section[config.Pool, settingsapi.NoSecrets]{Title: "Pool"}),
			section(o.Store, s.History, func(c *config.Settings) *config.History { return &c.History }, settingsapi.Section[config.History, settingsapi.NoSecrets]{Title: "History", Removes: shorter, RemoveRight: signin.RightHistory, RemoveAction: "shorten_history", RemoveByKey: true, Losses: historyLoss, Effects: []settingsapi.SectionEffect{{Effect: settingsapi.Deletes, Fields: historyFields}}}),
			section(o.Store, s.Installation, func(c *config.Settings) *config.Installation { return &c.Installation }, settingsapi.Section[config.Installation, settingsapi.NoSecrets]{Title: "This installation", Codes: store.Codes()}),
			section(o.Store, s.Log, func(c *config.Settings) *config.Log { return &c.Log }, settingsapi.Section[config.Log, settingsapi.NoSecrets]{Title: "Log"}),
			section(o.Store, s.Hosts, func(c *config.Settings) *map[string]config.Host { return &c.Hosts }, settingsapi.Section[map[string]config.Host, settingsapi.NoSecrets]{OwnCalls: true, SaveRight: signin.RightRunners, Codes: store.Codes()}),
			section(o.Store, s.Profiles, func(c *config.Settings) *map[string]config.Profile { return &c.Profiles }, settingsapi.Section[map[string]config.Profile, settingsapi.NoSecrets]{OwnCalls: true, SaveRight: access.RightCommands, Codes: store.Codes()}),
			section(o.Store, s.Repositories, func(c *config.Settings) *map[string]config.Repository { return &c.Repositories }, settingsapi.Section[map[string]config.Repository, settingsapi.NoSecrets]{OwnCalls: true, Effects: starts(), Codes: store.Codes()}),
			section(o.Store, s.Accounts, func(c *config.Settings) *map[string]config.Repository { return &c.Accounts }, settingsapi.Section[map[string]config.Repository, settingsapi.NoSecrets]{OwnCalls: true, Effects: starts(), Codes: store.Codes()}),
			backupsRow(o.Backups),
		},
		Tables: []settingsapi.Table{{
			Name: listConnections, SaveRight: access.RightConnections, IsSet: store.HasConnection,
			Give: store.GiveConnections,
			Take: func(ctx context.Context, tx *sqlitestore.Tx, rows []map[string]any) error {
				keys, err := keysOf(rows)
				if err != nil {
					return err
				}
				return store.TakeConnections(ctx, tx, actor(ctx), keys)
			},
		}},
		// Without one of each no job runs.
		Needs: [][]string{{listConnections}, {servedRepository}, {joinedHost}},
		Has: map[string]func(context.Context, *sqlitestore.Tx) (bool, error){
			joinedHost: store.HasHost,
			servedRepository: func(ctx context.Context, tx *sqlitestore.Tx) (bool, error) {
				ones, err1 := s.Repositories.Stored(ctx, tx)
				whole, err2 := s.Accounts.Stored(ctx, tx)
				return len(ones.Value)+len(whole.Value) > 0, errors.Join(err1, err2)
			},
		},
		Landed: func(ctx context.Context) error {
			o.Pool.Running(ctx)
			return o.Backups.Apply(ctx)
		},
	}
}

// starts is what the repositories and accounts do that are ticked: their jobs run.
func starts() []settingsapi.SectionEffect {
	return []settingsapi.SectionEffect{{Effect: settingsapi.Starts, Fields: []string{"default_profile", "write_variable"}}}
}

// Begin comes before the pool and the backups at each start: it has the settings of st
// wait for a person where they can be other ones than somebody has seen.
func Begin(ctx context.Context, st *store.Store, backups *backupapi.Calls) error {
	set := settingsSet(&Options{Store: st, Backups: backups})
	return st.DB().Save(ctx, func(ctx context.Context, tx *sqlitestore.Tx) error {
		has, err := store.HasData(ctx, tx)
		if err != nil {
			return err
		}
		return set.Begin(ctx, tx, has)
	})
}

// What manade cannot work without and no section or table of a file says by itself: a
// repository that is ticked, alone or with its account, and a machine that has joined.
const (
	servedRepository = "served_repository"
	joinedHost       = "joined_host"
)

// keysOf reads the keys for GitHub of a file of settings.
func keysOf(rows []map[string]any) ([]store.Credential, error) {
	var bad errcode.FieldErrors
	keys := make([]store.Credential, len(rows))
	least, most := wire.ConnectionName("").Bytes()
	for i, r := range rows {
		k := &keys[i]
		k.Key, _ = r["key"].(string)
		k.Name, _ = r[fieldName].(string)
		k.Kind, _ = r["kind"].(string)
		for _, f := range []struct {
			name string
			ok   bool
		}{
			{"key", health.ValidID(k.Key)},
			{fieldName, len(k.Name) >= least && len(k.Name) <= most},
			{"kind", slices.Contains(wire.ConnectionKind("").Values(), k.Kind)},
		} {
			if !f.ok {
				bad = append(bad, errcode.Field{Path: listConnections + "[" + strconv.Itoa(i) + "]." + f.name, Code: errcode.FieldMalformed})
			}
		}
	}
	if len(bad) != 0 {
		return nil, bad
	}
	return keys, nil
}

// historyFields are the times of the history, and daysOf what each of them says.
var historyFields = []string{"runs_days", "evidence_days", "journal_days"}

func daysOf(h config.History) []config.Days { return []config.Days{h.Runs, h.Evidence, h.Journal} }

// shorter names the times of a history that lose what is older now.
func shorter(was, now config.History) (fields []string) {
	before := daysOf(was)
	for i, days := range daysOf(now) {
		if days < before[i] {
			fields = append(fields, historyFields[i])
		}
	}
	return fields
}

// historyLoss counts what goes by the days of field, for the moment at which it does.
func historyLoss(ctx context.Context, q sqlitestore.Queryer, now config.History, field string) (settingsapi.Loss, error) {
	days := daysOf(now)[slices.Index(historyFields, field)]
	return store.HistoryLoss(ctx, q, field, time.Now().Add(settingsapi.SpareTime-days.Duration()))
}

// backupsRow is the settings of the backups, which the owner alone saves, as they alone
// bring one back: whoever chooses the hour and how many stay can have the good ones go.
// Reading them takes the right to bring one back too, as in every app.
func backupsRow(calls *backupapi.Calls) settingsapi.Row {
	row := calls.Row()
	if s, ok := row.(*settingsapi.Section[backupapi.Settings, settingsapi.NoSecrets]); ok {
		s.SaveAccess, s.ReadRight = byPerson(access.RightSettings), access.RightSettings
	}
	return row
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
		if e := mayPause(ctx, before.Hosts, after.Hosts); e != nil {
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

func words(name string) []string { return strings.Split(name, ".") }
