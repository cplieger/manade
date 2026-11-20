package store

import (
	"testing"
	"time"
)

// A store with no sealed value is the only one a new key file may be
// created beside: the pool CA's key is its one sealed value today.
func TestHoldsSealedValue(t *testing.T) {
	s := mustOpen(t, testPath(t), "v1")
	defer mustClose(t, s)
	holds, err := s.HoldsSealedValue(t.Context())
	if err != nil || holds {
		t.Fatalf("HoldsSealedValue on a new store = %v, %v; want false", holds, err)
	}
	err = s.UpdateEnrol(t.Context(), func(tx *EnrolTx) error {
		return tx.PutCA(&CA{CreatedAt: time.Date(2026, 11, 20, 9, 0, 0, 0, time.UTC), SealedKey: "sealed", Cert: []byte{1}})
	})
	if err != nil {
		t.Fatal(err)
	}
	if holds, err := s.HoldsSealedValue(t.Context()); err != nil || !holds {
		t.Errorf("HoldsSealedValue with the pool CA stored = %v, %v; want true", holds, err)
	}
}
