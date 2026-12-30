package api

import (
	"testing"
	"time"
)

// KeepWaits are the times between the tries to keep a new App's key.
var KeepWaits = &keepWaits

// LookOften has the lists looked at every few milliseconds, and nobody count as listening
// for long.
func LookOften(t *testing.T) {
	every, long := lookEvery, listensFor
	lookEvery, listensFor = 5*time.Millisecond, 500*time.Millisecond
	t.Cleanup(func() { lookEvery, listensFor = every, long })
}
