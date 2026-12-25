package store

import "github.com/cplieger/bolttable/v2"

// PutBindingRaw writes b with none of WriteDerive's checks, as a hand-edited
// file or another build could hold it, for the tests that prove the derive
// never reads a stored projection.
func PutBindingRaw(tx *bolttable.Tx, b *Binding) error {
	return bindings.Put(tx, []byte(b.ID), b)
}
