//go:build integration

package hostit

import (
	"errors"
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
			h := startHost(t, newControlPlane(t), []string{"MANADE_ALLOW_OPEN=true"})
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
			if got := forgedArrived(t, lan); got != tc.arrives {
				t.Errorf("the forged answer arrived: %v, want %v", got, tc.arrives)
			}
		})
	}
}

// forgedArrived reads what reached lan until forge's payload or two silent
// seconds; any other failure to read is no answer.
func forgedArrived(t *testing.T, lan net.PacketConn) bool {
	t.Helper()
	if err := lan.SetReadDeadline(time.Now().Add(2 * time.Second)); err != nil {
		t.Fatal(err)
	}
	buf := make([]byte, 64)
	for {
		n, from, err := lan.ReadFrom(buf)
		switch {
		case errors.Is(err, os.ErrDeadlineExceeded):
			return false
		case err != nil:
			t.Fatal(err)
		case string(buf[:n]) == "forged":
			return true
		default:
			t.Logf("%q from %v", buf[:n], from)
		}
	}
}
