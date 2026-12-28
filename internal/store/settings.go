package store

import (
	"context"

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
		st, err := s.settings.Save(t.ctx, t.Tx, c)
		if err != nil {
			return err
		}
		*t.wrote = true
		return s.serve(t, st.Settings)
	})
}
