package host

import (
	"errors"
	"testing"

	"github.com/cplieger/manade/internal/hostapi"
)

// While the host's network waits for something, every profile is not ready
// for that reason and no runner is accepted.
func TestNoRunnerStartsWhileTheNetworkWaits(t *testing.T) {
	rt := newRunnersTest(t, nil)
	rt.r.hold = func() (hostapi.Reason, string) { return hostapi.ReasonOwnAddressUnknown, "not asked yet" }
	for _, p := range rt.r.profileStatus() {
		if p.Ready || p.Reason != hostapi.ReasonOwnAddressUnknown || p.Detail != "not asked yet" {
			t.Errorf("profile %s = %+v, want it held", p.Name, p)
		}
	}
	_, err := rt.r.accept(t.Context(), request("r1", "small"))
	if nr, ok := errors.AsType[*hostapi.NotReadyError](err); !ok || nr.Reason != hostapi.ReasonOwnAddressUnknown {
		t.Errorf("accept = %v, want the hold's refusal", err)
	}
}
