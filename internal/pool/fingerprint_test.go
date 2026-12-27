package pool

import (
	"net/netip"
	"testing"

	"github.com/cplieger/manade/internal/hostapi"
)

// A host is proved again once it knows an address its jobs are kept from,
// and not because two lines of its house take turns.
func TestTheProofStandsForTheOwnAddresses(t *testing.T) {
	of := func(own ...string) string {
		st := &hostapi.Status{OwnAddress: &hostapi.OwnAddressStatus{Blocked: []netip.Addr{}}}
		for _, a := range own {
			st.OwnAddress.Blocked = append(st.OwnAddress.Blocked, netip.MustParseAddr(a))
		}
		return fingerprint(st)
	}
	if of() == of("198.51.100.7") || of("198.51.100.7") == of("198.51.100.7", "198.51.100.8") {
		t.Error("an address learned leaves the proof standing")
	}
	if of("198.51.100.7", "198.51.100.8") != of("198.51.100.8", "198.51.100.7") {
		t.Error("the order of the same addresses asks for a new proof")
	}
}
