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

// No end of a hold helps a profile for another processor, so it says that alone.
func TestAHoldLeavesTheReasonOfAnotherProcessor(t *testing.T) {
	rt := newRunnersTest(t, nil)
	other := hostapi.ProfileStatus{Name: "small", Reason: hostapi.ReasonOtherArchitecture, Detail: "the jobs need arm64, and the machine is amd64"}
	rt.img.mu.Lock()
	rt.img.notReady["small"] = other
	rt.img.mu.Unlock()
	rt.r.hold = func() (hostapi.Reason, string) { return hostapi.ReasonOwnAddressUnknown, "not asked yet" }
	for _, p := range rt.r.profileStatus() {
		if p.Name != "small" {
			if p.Reason != hostapi.ReasonOwnAddressUnknown {
				t.Errorf("profile %s = %+v, want it held", p.Name, p)
			}
			continue
		}
		if p.Ready || p.Reason != other.Reason || p.Detail != other.Detail {
			t.Errorf("profile %+v, want its own reason alone", p)
		}
	}
}
