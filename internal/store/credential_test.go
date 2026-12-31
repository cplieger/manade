package store

import "context"

// PutCredential saves c as it is in the place of the one with its key.
func (s *Store) PutCredential(ctx context.Context, c *Credential) error {
	return s.save(ctx, func(t tx) error { return putCredential(t, c) })
}
