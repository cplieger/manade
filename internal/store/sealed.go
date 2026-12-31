package store

import (
	"context"

	"github.com/cplieger/go/core/sealed"
	"github.com/cplieger/go/sqlitestore"
)

// CheckKey says how the key of k fits what the store has sealed. A new key file may be made
// only beside a store that holds nothing sealed, since a new key leaves all of it unreadable.
func (s *Store) CheckKey(ctx context.Context, k *sealed.Sealer) (sqlitestore.Key, error) {
	return s.set.CheckKey(ctx, k)
}

// NewKey notes the key of k as the store's own.
func (s *Store) NewKey(ctx context.Context, k *sealed.Sealer) error { return s.set.NewKey(ctx, k) }

// GiveUpCA takes away the pool CA, whose key no longer opens. The next start makes another
// one, and each machine on another computer needs a new join code.
func (s *Store) GiveUpCA(ctx context.Context) error {
	return s.save(ctx, func(t tx) error { return t.exec(`delete from ca`) })
}
