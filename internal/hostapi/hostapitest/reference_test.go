package hostapitest

import "testing"

// The reference host the client half calls is itself held to the contract,
// so the client half's answers are the contract's.
func TestTheReferenceHostKeepsTheContract(t *testing.T) {
	Host(t, reference)
}
