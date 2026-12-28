package store

import (
	"context"

	"github.com/cplieger/go/errcode"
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
		before, st, err := s.settings.Save(t.ctx, t.Tx, c)
		if err != nil {
			return err
		}
		known, err := repositories(t)
		if err != nil {
			return err
		}
		if bad := public(before.Settings, st.Settings, known); len(bad) > 0 {
			return bad
		}
		*t.wrote = true
		rows, err := s.serve(t, st.Settings, known)
		if err != nil {
			return err
		}
		var leaving, used []string
		for i := range rows {
			used = append(used, rows[i].Profile)
			if !rows[i].Leaving.IsZero() {
				leaving = append(leaving, rows[i].Profile)
			}
		}
		if bad := config.WhileLeaving(before.Settings, st.Settings, leaving, used); len(bad) > 0 {
			return bad
		}
		return nil
	})
}

// codeRepositoryPublic is a repository whose jobs anybody could have run here.
const codeRepositoryPublic errcode.Code = "repository_public"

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
