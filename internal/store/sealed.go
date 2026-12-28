package store

import (
	"context"

	"github.com/cplieger/go/sqlitestore"
	"github.com/cplieger/manade/internal/signin"
)

// HoldsSealedValue reports whether the store holds a value sealed under the
// key file: the pool CA's key, a key for GitHub or that of the sign-in. A new key file may be made only beside a
// store that holds none, since a new key leaves every sealed value
// unreadable.
func (s *Store) HoldsSealedValue(ctx context.Context) (holds bool, err error) {
	err = s.read(ctx, func(t tx) error {
		_, holds, err = sqlitestore.One(t.ctx, t, one, `select 1 from ca where coalesce(sealed_key, '') <> ''
			union all select 1 from credentials where coalesce(sealed_text, '') <> '' limit 1`)
		return err
	})
	if err != nil || holds {
		return holds, err
	}
	if s.people == nil {
		return true, s.noPeople
	}
	key, err := signin.SealedKey(ctx, s.people)
	return key != "", err
}
