//go:build integration

package hostit

import (
	"net"
	"net/netip"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
	"time"

	"github.com/cplieger/manade/internal/config"
	"github.com/cplieger/manade/internal/hostapi"
	"github.com/cplieger/manade/internal/jobspec"
)

// A job with a raw socket opens a connection between a private address and a
// public one and answers it as the public one. On a host without rules the
// answer arrives, so the way there is open; the rules of a host with
// internet stop it.
func TestAForgedSenderReachesNoPrivateAddress(t *testing.T) {
	bin := filepath.Join(t.TempDir(), "forge")
	build := exec.CommandContext(t.Context(), "go", "build", "-o", bin, "./testdata/forge")
	build.Env = append(os.Environ(), "CGO_ENABLED=0")
	if out, err := build.CombinedOutput(); err != nil {
		t.Fatalf("building forge: %v: %s", err, out)
	}
	for _, tc := range []struct {
		name, host string
		arrives    bool
	}{
		{"open", `{"egress": {"open": true}}`, true},
		{"internet", `{}`, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			h := startHost(t, newControlPlane(t), nil)
			if _, err := h.deliver(1, settings(tc.host)); err != nil {
				t.Fatal(err)
			}
			h.await("it to run its section", 5*time.Minute, func(st *hostapi.Status) bool {
				return st.Section.State == hostapi.SectionRunning && st.Section.Hash == hashOf(t, settings(tc.host))
			})
			h.load("base")
			lan, err := net.ListenUDP("udp4", net.UDPAddrFromAddrPort(netip.AddrPortFrom(bridgeGateway(t), 0)))
			if err != nil {
				t.Fatal(err)
			}
			defer lan.Close()
			docker(t, "cp", bin, h.ctr+":/forge")
			h.inner("run", "--rm", "--network", "manade", "--user", "0", "--cap-drop", "ALL", "--cap-add", "NET_RAW", "-v", "/forge:/forge:ro",
				"--entrypoint", "/forge", jobspec.ImageRef(&config.Profile{RunnerImage: "base"}, "dev"), lan.LocalAddr().String(), "9.9.9.9:7777")
			if err := lan.SetReadDeadline(time.Now().Add(2 * time.Second)); err != nil {
				t.Fatal(err)
			}
			buf := make([]byte, 64)
			n, from, err := lan.ReadFrom(buf)
			if arrived := err == nil && string(buf[:n]) == "forged"; arrived != tc.arrives {
				t.Errorf("arrived: %v (%q from %v, %v), want %v", arrived, buf[:n], from, err, tc.arrives)
			}
		})
	}
}
