package store

import (
	"context"
	"errors"
	"slices"
	"strings"

	"github.com/cplieger/go/errcode"
	"github.com/cplieger/go/sqlitestore"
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

// SaveSettings saves c, and with it whom the pool serves then. It answers
// errcode.FieldErrors where a rule refuses c, and settings.ErrStale of the library
// where somebody else has saved one of its sections since it was read.
func (s *Store) SaveSettings(ctx context.Context, c *settings.Change) error {
	return s.save(ctx, func(t tx) error {
		before, after, changed, err := s.settings.Save(t.ctx, t.Tx, c)
		if err != nil {
			return err
		}
		*t.wrote = true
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
		return s.follow(t, after.Settings, changed)
	})
}

// Follow saves in t what follows from settings of which the fields at changed are new.
func (s *Store) Follow(ctx context.Context, t *sqlitestore.Tx, changed []string) error {
	after, err := s.settings.Read(ctx, t)
	if err != nil {
		return err
	}
	return s.follow(tx{ctx: ctx, Tx: t, wrote: new(bool)}, after.Settings, changed)
}

// follow takes the key and the join code of each host that is no more, and works out
// whom the pool serves.
func (s *Store) follow(t tx, after *config.Settings, changed []string) error {
	for _, path := range changed {
		name, _, _ := strings.Cut(strings.TrimPrefix(path, "hosts["), "]")
		if _, stays := after.Hosts[name]; stays || !strings.HasPrefix(path, "hosts[") {
			continue
		}
		if err := errors.Join(t.exec(`delete from hosts where name = ?`, name), t.exec(`delete from joins where host = ?`, name)); err != nil {
			return err
		}
	}
	return s.serveNow(t)
}

// codeRepositoryPublic is a repository whose jobs anybody could have run here.
const codeRepositoryPublic errcode.Code = "repository_public"

// Codes are those a finding of Against can have.
func Codes() []errcode.Code {
	return append(config.Codes(), settings.CodePartTooLarge, codeRepositoryPublic)
}

// Against answers what every rule has against after in the place of before, by the
// repositories and the leavings q holds.
func (*Store) Against(ctx context.Context, q sqlitestore.Queryer, before, after *config.Settings) ([]config.Finding, error) {
	known, err := repositories(ctx, q)
	if err != nil {
		return nil, err
	}
	rows, err := serves(ctx, q)
	if err != nil {
		return nil, err
	}
	large, err := settings.TooLarge(after)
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
	found := config.Check(after, nil)
	for _, f := range large {
		on := []string{f.Path}
		for name, p := range after.Profiles {
			if slices.ContainsFunc(p.Hosts, func(h string) bool { return config.HostPath(h) == f.Path }) {
				on = append(on, config.ProfilePath(name))
			}
		}
		slices.Sort(on)
		found = append(found, config.Finding{Field: f, RestsOn: on})
	}
	for _, bad := range []errcode.FieldErrors{public(before, after, known), config.WhileLeaving(before, after, leaving, used)} {
		for _, f := range bad {
			found = append(found, config.Finding{Field: f, RestsOn: []string{f.Path}})
		}
	}
	return found, nil
}

// public refuses the repositories of known that are public and that set chooses anew.
// One that turned public since is left out of what the pool serves.
func public(before, set *config.Settings, known []serving.Repository) (bad errcode.FieldErrors) {
	for i := range known {
		key := config.RepositoryKey(known[i].ID)
		_, chosen := set.Repositories[key]
		if _, was := before.Repositories[key]; chosen && !was && !known[i].Private {
			bad = append(bad, errcode.Field{Path: "repositories[" + key + "]", Code: codeRepositoryPublic})
		}
	}
	return bad
}
