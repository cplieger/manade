//go:build integration

package hostit

import (
	"context"
	"encoding/json/v2"
	"net"
	"net/netip"
	"os/exec"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/cplieger/manade/internal/hostapi"
)

// markedPackets sums the packets the host's marked output accepts counted,
// read through backend, a status's Rules.Backend.
func (h *host) markedPackets(backend string) int {
	h.t.Helper()
	if backend == "iptables" {
		n := 0
		for _, tool := range []string{"iptables-save", "ip6tables-save"} {
			out := docker(h.t, "exec", h.ctr, "/usr/local/sbin/.iptables-legacy/"+tool, "-c")
			for line := range strings.Lines(out) {
				if m := savedPackets.FindStringSubmatch(line); m != nil && strings.Contains(line, "--mark 0x4d4e") {
					p, _ := strconv.Atoi(m[1])
					n += p
				}
			}
		}
		return n
	}
	var doc struct {
		Nftables []struct {
			Rule *struct {
				Expr []map[string]any `json:"expr"`
			} `json:"rule"`
		} `json:"nftables"`
	}
	if err := json.Unmarshal([]byte(docker(h.t, "exec", h.ctr, "nft", "-j", "list", "chain", "inet", "manade", "output")), &doc); err != nil {
		h.t.Fatalf("the output chain's listing: %v", err)
	}
	n := 0
	for _, o := range doc.Nftables {
		if o.Rule == nil || !slices.ContainsFunc(o.Rule.Expr, isMarkMatch) {
			continue
		}
		for _, e := range o.Rule.Expr {
			if c, ok := e["counter"].(map[string]any); ok {
				p, _ := c["packets"].(float64)
				n += int(p)
			}
		}
	}
	return n
}

var savedPackets = regexp.MustCompile(`^\[(\d+):\d+\] -A MANADE-OUT `)

func isMarkMatch(e map[string]any) bool {
	m, ok := e["match"].(map[string]any)
	if !ok {
		return false
	}
	meta, _ := m["left"].(map[string]any)["meta"].(map[string]any)
	return meta["key"] == "mark"
}

// ip is the host container's address on its Docker network.
func (h *host) ip() netip.Addr {
	h.t.Helper()
	ip, err := netip.ParseAddr(docker(h.t, "inspect", "-f", "{{range .NetworkSettings.Networks}}{{.IPAddress}}{{end}}", h.ctr))
	if err != nil {
		h.t.Fatalf("host %s's address: %v", h.ctr, err)
	}
	return ip
}

// redial closes the host's connection and waits for its next one, which
// the same run of the host opens.
func (h *host) redial() {
	h.t.Helper()
	l := h.link("")
	if err := l.Close(); err != nil {
		h.t.Fatal(err)
	}
	closed(h.t, l, "closing it")
	for deadline := time.Now().Add(time.Minute); time.Now().Before(deadline); time.Sleep(time.Second) {
		if next, ok := h.srv.Link(h.name); ok && next != l {
			return
		}
	}
	h.t.Fatalf("host %s did not dial again", h.ctr)
}

// The probe finds the control plane out of a job's reach and out of the
// host's own unmarked reach, and over a pull, a probe and a job the marked
// accepts count exactly the connections the control plane accepted from the
// host: the channel's redials. A pull from a registry whose name the host
// resolves to the control plane's address and port never reaches it.
func TestTheControlPlaneIsTheSupervisorsAlone(t *testing.T) {
	cp := newTLSControlPlane(t)
	gw := bridgeGateway(t)
	addr := cp.at(gw)
	h := startTLSHost(t, cp, "nas", hostVolume(t), cp.token(t, "nas", addr), "--add-host=registry.manadetest:"+gw.String())
	h.link("")
	boot := sectionOf("nas", `{}`)
	if _, err := h.deliver(1, boot); err != nil {
		t.Fatal(err)
	}
	h.up(hashOf(t, boot))
	h.load("base")
	pulled := `"pulled": {"image": "registry.manadetest:` + cp.port + `/manadetest/none:1", "cpus": 1, "memory": "512MiB", "scopes": ["acme/app"], "command": ["/bin/true"]}`
	full := sectionOf("nas", `{}`, trueProfile, pulled)
	if _, err := h.deliver(2, full); err != nil {
		t.Fatal(err)
	}
	st := h.up(hashOf(t, full))
	h.await("profile tiny ready", 5*time.Minute, func(st *hostapi.Status) bool {
		return slices.ContainsFunc(st.Profiles, func(p hostapi.ProfileStatus) bool { return p.Name == "tiny" && p.Ready })
	})
	backend, policy, restored := st.Rules.Backend, st.PolicyHash, st.Rules.Restored
	counted, accepted := h.markedPackets(backend), cp.ln.accepted(h.ip())

	h.redial()
	failed := h.await("the pull from the control plane's address to fail", 5*time.Minute, func(st *hostapi.Status) bool {
		return slices.ContainsFunc(st.Profiles, func(p hostapi.ProfileStatus) bool { return p.Name == "pulled" && p.Failures > 0 })
	})
	ctx, cancel := context.WithTimeout(t.Context(), 30*time.Minute)
	rep, err := h.api().Probe(ctx, failed.ProbeDeadline.Duration())
	cancel()
	if err != nil {
		t.Fatalf("POST /v1/probe: %v", err)
	}
	for _, want := range []hostapi.ProbeCheck{{Name: "the control plane", Leg: "job"}, {Name: "the control plane, dialled without the mark", Leg: "output"}} {
		i := slices.IndexFunc(rep.Checks, func(c hostapi.ProbeCheck) bool { return c.Name == want.Name && c.Leg == want.Leg })
		if i < 0 || !rep.Checks[i].Pass || !rep.Checks[i].Required || rep.Checks[i].Target != net.JoinHostPort(gw.String(), cp.port) {
			t.Errorf("the probe's %s check of %s on the %s leg: %+v", want.Name, addr, want.Leg, rep.Checks)
		}
	}
	if r, logs := h.run(t, "tiny", 5*time.Minute); *r.ExitCode != 0 {
		t.Fatalf("exit %d; logs:\n%s", *r.ExitCode, logs)
	}
	h.redial()

	end := h.await("its status", time.Minute, func(*hostapi.Status) bool { return true })
	if end.PolicyHash != policy || end.Rules.Restored != restored {
		t.Fatalf("the rules were loaded again during the count: policy %s to %s, restored %d to %d", policy, end.PolicyHash, restored, end.Rules.Restored)
	}
	dCounted, dAccepted := h.markedPackets(backend)-counted, cp.ln.accepted(h.ip())-accepted
	if dCounted != 2 || dAccepted != 2 {
		t.Errorf("the marked accepts counted %d new connections and the control plane accepted %d from the host; want the 2 redials each", dCounted, dAccepted)
	}
	i := slices.IndexFunc(end.Profiles, func(p hostapi.ProfileStatus) bool { return p.Name == "pulled" })
	if i < 0 || end.Profiles[i].Ready {
		t.Errorf("profile pulled is ready from the control plane's address: %+v", end.Profiles)
	}
}

// v6Network is a Docker network with IPv6 for this test, removed when t
// ends, and its IPv6 gateway, this machine's address on it. Its IPv6 is
// routed, never masqueraded: a 4.4 kernel's ip6tables has no MASQUERADE.
func v6Network(t *testing.T) (name string, gw netip.Addr) {
	t.Helper()
	name = "manadetest-v6-" + randHex(t)
	docker(t, "network", "create", "--ipv6", "--subnet", "fd4d:4e00:6e7::/64", "-o", "com.docker.network.bridge.gateway_mode_ipv6=routed", name)
	t.Cleanup(func() {
		if out, err := exec.Command("docker", "network", "rm", name).CombinedOutput(); err != nil {
			t.Errorf("removing network %s: %v: %s", name, err, out)
		}
	})
	for f := range strings.FieldsSeq(docker(t, "network", "inspect", name, "-f", "{{range .IPAM.Config}}{{.Gateway}} {{end}}")) {
		if a, err := netip.ParseAddr(f); err == nil && a.Is6() {
			return name, a
		}
	}
	t.Fatalf("network %s has no IPv6 gateway", name)
	return "", netip.Addr{}
}

// A host with ipv6 off whose dial target is an IPv6 literal keeps IPv6 in
// its namespace: its marked dial connects through the neighbour discovery
// accept with the neighbour cache emptied, its own unmarked IPv6 dial to the
// control plane is dropped, and a job's IPv6 connection there fails.
func TestAnIPv6DialTargetOnAHostWithoutIPv6(t *testing.T) {
	cp := newTLSControlPlane(t)
	network, gw6 := v6Network(t)
	addr := cp.at(gw6)
	h := startTLSHost(t, cp, "nas", hostVolume(t), cp.token(t, "nas", addr), "--network", network)
	h.link("")
	boot := sectionOf("nas", `{}`)
	if _, err := h.deliver(1, boot); err != nil {
		t.Fatal(err)
	}
	h.up(hashOf(t, boot))
	h.load("base")
	job := `"v6": {"runner_image": "base", "cpus": 1, "memory": "512MiB", "scopes": ["acme/app"], "command": ["/bin/bash", "-c", ` +
		`"if timeout 10 bash -c 'exec 3<>/dev/tcp/` + gw6.String() + `/` + cp.port + `'; then echo connected; else echo refused; fi"]}`
	full := sectionOf("nas", `{}`, job)
	if _, err := h.deliver(2, full); err != nil {
		t.Fatal(err)
	}
	st := h.up(hashOf(t, full))
	if b := st.Rules.Backend; !h.setHolds(b, "manade-cp6", gw6) {
		t.Errorf("the newest IPv6 set does not hold %s", gw6)
	}
	docker(t, "exec", h.ctr, "ip", "-6", "neigh", "flush", "all")
	h.redial()
	if l := h.await("its link", time.Minute, func(*hostapi.Status) bool { return true }).Link; l.Over != addr {
		t.Errorf("link = %+v, want connected over %s", l, addr)
	}
	h.dropped(addr, "--network", network)
	h.await("profile v6 ready", 5*time.Minute, func(st *hostapi.Status) bool {
		return slices.ContainsFunc(st.Profiles, func(p hostapi.ProfileStatus) bool { return p.Name == "v6" && p.Ready })
	})
	if _, logs := h.run(t, "v6", 5*time.Minute); !strings.Contains(logs, "refused") || strings.Contains(logs, "connected") {
		t.Errorf("a job's IPv6 connection to %s did not fail; logs:\n%s", addr, logs)
	}
}
