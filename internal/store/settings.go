package store

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/cplieger/go/core/errcode"
	"github.com/cplieger/go/sqlitestore"
	storedsettings "github.com/cplieger/go/sqlitestore/settings"
	"github.com/cplieger/manade/internal/config"
	"github.com/cplieger/manade/internal/serving"
	"github.com/cplieger/manade/internal/settings"
)

// Settings answers the settings as last saved.
func (s *Store) Settings(ctx context.Context) (st *settings.State, err error) {
	err = s.read(ctx, func(t tx) (err error) {
		st, err = s.settings.Read(t.ctx, t)
		return err
	})
	return st, err
}

// HasData says whether there is anything that the settings could delete, or let jobs onto.
func HasData(ctx context.Context, q sqlitestore.Queryer) (bool, error) {
	_, has, err := sqlitestore.One(ctx, q, one, `select 1 where exists(select 1 from connections) or exists(select 1 from accounts) or exists(select 1 from runs) or exists(select 1 from journal)`)
	return has, err
}

// Zone answers the time zone that somebody has set. Where nobody has, or this version does
// not know it any more, which Settings has among what is lost, it is the container's.
func (s *Store) Zone(ctx context.Context) (zone *time.Location, err error) {
	err = s.read(ctx, func(t tx) error {
		got, e := s.settings.General.Stored(t.ctx, t)
		if zone = time.Local; e == nil {
			if set, unknown := got.Value.TimeZone.Location(); unknown == nil {
				zone = set
			}
		}
		return e
	})
	return zone, err
}

// Edit lets do change the settings and saves them, and with them whom the pool serves
// then. It answers do's error, and errcode.FieldErrors where a rule refuses the change.
func (s *Store) Edit(ctx context.Context, who string, do func(*config.Settings) error) error {
	return s.save(ctx, func(t tx) error { return s.edit(t, &Actor{Kind: actorPool, Name: who}, "", nil, do) })
}

// edit has do change the settings for by, and with at the entry there alone. The entries at
// whole are saved whole.
func (s *Store) edit(t tx, by *Actor, at string, whole []string, do func(*config.Settings) error) error {
	before, after, changed, err := s.settings.Edit(t.ctx, t.Tx, by.Name, whole, do)
	if err != nil {
		return err
	}
	was, err := s.Against(t.ctx, t, before.Settings, before.Settings)
	if err != nil {
		return err
	}
	found, err := s.Against(t.ctx, t, before.Settings, after.Settings)
	if err != nil {
		return err
	}
	if bad := settings.Refused(was, found, changed); len(bad) > 0 {
		return bad
	}
	return errors.Join(s.follow(t, after.Settings, changed), journalSettings(t, by, at, after, changed))
}

// Follow saves in t what follows from settings of which the fields at changed are new.
func (s *Store) Follow(ctx context.Context, t *sqlitestore.Tx, changed []string) error {
	after, err := s.settings.Read(ctx, t)
	if err != nil {
		return err
	}
	return s.follow(tx{ctx: ctx, Tx: t}, after.Settings, changed)
}

// NoteSettings journals in t that by has changed section.
func (s *Store) NoteSettings(ctx context.Context, t *sqlitestore.Tx, by *Actor, section string) error {
	// A file changes several sections in one step, each with a line of its own in their history.
	const sections = 32 // more than there are
	newest, err := s.settings.All.Changes(ctx, t, 0, sections)
	if err != nil {
		return err
	}
	i := slices.IndexFunc(newest, func(c storedsettings.ChangeRow) bool { return c.Section == section })
	if i < 0 { // the library notes each change before it tells of it
		return fmt.Errorf("store: no line in the history of the settings for %s", section)
	}
	return noteChange(tx{ctx: ctx, Tx: t}, by, section, uint64(newest[i].ID)) //nolint:gosec // G115: SQLite counts it from 1
}

// journalSettings writes the line of a save of the settings: of the entry at, or of the
// sections with a field at changed.
func journalSettings(t tx, by *Actor, at string, after *settings.State, changed []string) error {
	if len(changed) == 0 {
		return nil
	}
	if at == "" {
		var sections []string
		for _, path := range changed {
			if i := strings.IndexAny(path, ".["); i > 0 {
				path = path[:i]
			}
			sections = append(sections, path)
		}
		slices.Sort(sections)
		at = strings.Join(slices.Compact(sections), ", ")
	}
	return noteChange(t, by, at, after.Revision-1)
}

// noteChange writes the line of the change that has the number change in the history of the
// settings.
func noteChange(t tx, by *Actor, at string, change uint64) error {
	return write(t, &JournalEntry{
		At: now(), Actor: *by, Action: actionSettingsSaved, Subject: at, Outcome: outcomeDone,
		Facts: map[string]string{"change": strconv.FormatUint(change, 10)},
	})
}

// follow takes the key, the join code and the past of each host that is no more, gives each
// entry that is new or changed a tag, and works out whom the pool serves.
func (s *Store) follow(t tx, after *config.Settings, changed []string) error {
	for _, path := range changed {
		name, _, _ := strings.Cut(strings.TrimPrefix(path, "hosts["), "]")
		if _, stays := after.Hosts[name]; stays || !strings.HasPrefix(path, "hosts[") {
			continue
		}
		if err := errors.Join(
			t.exec(`delete from hosts where name = ?`, name), t.exec(`delete from joins where host = ?`, name), t.exec(`delete from host_seen where host = ?`, name),
			t.exec(`delete from host_events where host = ?`, name), t.exec(`delete from probes where host = ?`, name), t.exec(`delete from early_exits where host = ? and `+broke, name),
		); err != nil {
			return err
		}
	}
	return s.serveNow(t, changed...)
}

// codeRepositoryPublic is a repository whose jobs anybody could have run here.
const codeRepositoryPublic errcode.Code = "repository_public"

// Codes are those a finding of Against can have.
func Codes() []errcode.Code {
	return append(config.Codes(), settings.CodePartTooLarge, codeRepositoryPublic)
}

// Against answers what every rule has against after in the place of before, by the
// repositories, the leavings and the limits of the hosts that q holds. A host that is
// added anew has none yet, whoever had its name.
func (*Store) Against(ctx context.Context, q sqlitestore.Queryer, before, after *config.Settings) ([]config.Finding, error) {
	known, err := repositories(ctx, q)
	if err != nil {
		return nil, err
	}
	rows, err := serves(ctx, q)
	if err != nil {
		return nil, err
	}
	limits, err := ceilings(ctx, q, now())
	if err != nil {
		return nil, err
	}
	maps.DeleteFunc(limits, func(host string, _ *config.Ceiling) bool { return !in(before.Hosts, host) })
	large, err := tooLarge(after)
	if err != nil {
		return nil, err
	}
	var leaving, used []string
	for _, r := range serving.Next(rows, after, known, now()) {
		used = append(used, r.Profile)
		if !r.Leaving.IsZero() {
			leaving = append(leaving, r.Profile)
		}
	}
	found := slices.Concat(config.Check(after, limits), large, elsewhere(before, after, known))
	for _, bad := range []errcode.FieldErrors{public(before, after, known), config.WhileLeaving(before, after, leaving, used)} {
		for _, f := range bad {
			found = append(found, config.Finding{Field: f, RestsOn: []string{f.Path}})
		}
	}
	return found, nil
}

// elsewhere refuses the usual kind of job of a repository of known that after makes one
// for other accounts alone. The settings themselves do not say whose a repository is, so
// one that moved to another account since before is no fault of after.
func elsewhere(before, after *config.Settings, known []serving.Repository) (found []config.Finding) {
	of := func(set *config.Settings, r *serving.Repository) (usual string, others bool) {
		usual = set.Repositories[config.RepositoryKey(r.ID)].DefaultProfile
		p, there := set.Profiles[usual]
		return usual, there && p.ForAccounts() && !p.Serves(r.ID, r.Account)
	}
	for i := range known {
		was, already := of(before, &known[i])
		if usual, others := of(after, &known[i]); others && (!already || usual != was) {
			found = append(found, config.OfOthers(known[i].ID, usual))
		}
	}
	return found
}

// tooLarge refuses the hosts of set that have more than a host takes, for each profile
// that they run too.
func tooLarge(set *config.Settings) (found []config.Finding, err error) {
	hosts, err := settings.TooLarge(set)
	for _, host := range hosts {
		on := []string{config.HostPath(host)}
		for name, p := range set.Profiles {
			if p.On(host) {
				on = append(on, config.ProfilePath(name))
			}
		}
		slices.Sort(on)
		found = append(found, config.Finding{Path: config.HostPath(host), Code: settings.CodePartTooLarge, RestsOn: on})
	}
	return found, err
}

// public refuses the repositories of known that are public and that set chooses anew.
// One that turned public since is left out of what the pool serves.
func public(before, set *config.Settings, known []serving.Repository) (bad errcode.FieldErrors) {
	for i := range known {
		key := config.RepositoryKey(known[i].ID)
		_, chosen := set.Repositories[key]
		if _, was := before.Repositories[key]; chosen && !was && !known[i].Private {
			bad = append(bad, errcode.Field{Path: config.RepositoryPath(key), Code: codeRepositoryPublic})
		}
	}
	return bad
}
