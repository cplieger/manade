//go:build integration

package hostit

import (
	"errors"
	"fmt"
	"net"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/cplieger/manade/internal/hostapi"
)

// listenOn is a TCP listener on this machine's address in a Docker network of
// its own, gateway, and its port.
func listenOn(t *testing.T, subnet, gateway string) (port string) {
	t.Helper()
	dockerNetwork(t, "--subnet", subnet)
	ln, err := net.Listen("tcp4", gateway+":0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = ln.Close() })
	go func() {
		for {
			c, err := ln.Accept()
			if err != nil {
				return
			}
			_ = c.Close()
		}
	}()
	return strconv.Itoa(ln.Addr().(*net.TCPAddr).Port)
}

// A job reaches GitHub alone until the settings open more: the internet, here
// an address of TEST-NET-3, and an address of the home network only where the
// machine's own line and the settings both name it. The first and the last
// hold after a restart too.
func TestAJobReachesOnlyWhatWasOpened(t *testing.T) {
	const public, home = "203.0.113.1", "10.213.0.1"
	publicPort, homePort := listenOn(t, "203.0.113.0/24", public), listenOn(t, "10.213.0.0/24", home)
	try := func(name, addr, port string) string {
		return `if out=$(timeout 20 bash -c '</dev/tcp/` + addr + `/` + port + `' 2>&1); then echo ` + name + `=open; ` +
			`elif [[ $out == *"No route to host"* ]]; then echo ` + name + `=refused; else echo "` + name + `=$out"; fi; `
	}
	profile := `"reach": {"image": "base", "milli_cpus": 1000, "memory_bytes": 536870912, "pids": 1024, "max_lifetime_ms": 7200000, "idle_timeout_ms": 600000, "command": ["/bin/bash", "-c", ` +
		strconv.Quote(try("github", "github.com", "443")+try("public", public, publicPort)+try("home", home, homePort)) + `]}`

	h := startHost(t, newControlPlane(t), []string{"MANADE_ALLOW_PRIVATE=" + home})
	if _, err := h.deliver(1, settings(`{}`)); err != nil {
		t.Fatal(err)
	}
	h.up(hashOf(t, settings(`{}`)))
	h.load("base")
	reaches := func(when, host, want string) {
		t.Helper()
		h.up(hashOf(t, settings(host, profile)))
		h.await(when+": profile reach ready", 5*time.Minute, func(st *hostapi.Status) bool {
			return slices.ContainsFunc(st.Profiles, func(p hostapi.ProfileStatus) bool { return p.Name == "reach" && p.Ready })
		})
		if _, logs := h.run(t, "reach", 3*time.Minute); strings.Join(strings.Fields(logs), " ") != want {
			t.Errorf("%s: the job's log = %q, want %s", when, logs, want)
		}
	}
	allow := func(addr string) string {
		return fmt.Sprintf(`{"egress": {"internet": true, "allow": [{"to": %q, "ports": ["%s"], "protocol": "tcp"}]}}`, addr, homePort)
	}
	for i, tc := range []struct {
		when, host, want string
		restart          bool
	}{
		{"nothing set", `{}`, "github=open public=refused home=refused", true},
		{"the internet switched on", `{"egress": {"internet": true}}`, "github=open public=open home=refused", false},
		{"the address opened", allow(home), "github=open public=open home=open", true},
	} {
		if _, err := h.deliver(uint64(i+2), settings(tc.host, profile)); err != nil {
			t.Fatalf("%s: %v", tc.when, err)
		}
		reaches(tc.when, tc.host, tc.want)
		if tc.restart {
			before := h.link("").Instance
			docker(t, "restart", h.ctr)
			h.link(before)
			reaches(tc.when+", after a restart", tc.host, tc.want)
		}
	}
	_, err := h.deliver(9, settings(allow("10.213.0.2"), profile))
	sr, ok := errors.AsType[*hostapi.SectionRefusedError](err)
	if !ok || !slices.ContainsFunc(sr.Errors, func(p hostapi.SectionProblem) bool { return p.Path == "network.egress.allow[0].to" }) {
		t.Errorf("an address the machine's own line does not name = %v, want it refused at its place", err)
	}
}
