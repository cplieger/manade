package store

import "context"

// HoldsSealedValue reports whether the store holds a value sealed under the
// key file: the pool CA's key. A new key file may be made only beside a
// store that holds none, since a new key leaves every sealed value
// unreadable.
func (s *Store) HoldsSealedValue(ctx context.Context) (holds bool, err error) {
	err = s.ViewEnrol(ctx, func(v *EnrolView) error {
		ca, found, caErr := v.CA()
		holds = found && ca.SealedKey != ""
		return caErr
	})
	return holds, err
}
