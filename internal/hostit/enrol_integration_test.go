//go:build integration

package hostit

import (
	"bytes"
	"context"
	"crypto/sha256"
	"crypto/x509"
	"encoding/json/v2"
	"io"
	"log/slog"
	"net"
	"net/netip"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/cplieger/go/keylock"
	"github.com/cplieger/go/sealed"
	"github.com/cplieger/manade/internal/enrol"
	"github.com/cplieger/manade/internal/github"
	"github.com/cplieger/manade/internal/hostapi"
	"github.com/cplieger/manade/internal/hostlink"
	atrest "github.com/cplieger/manade/internal/settings"
	"github.com/cplieger/manade/internal/store"
)

// tlsControlPlane is the test's TLS host listener on every address of this
// machine, with the enrolment and store behind it.
type tlsControlPlane struct {
	e    *enrol.Enrol
	srv  *hostlink.Server
	st   *store.Store
	ln   *countingListener
	port string
}

var testActor = store.Actor{Kind: "test"}

func newTLSControlPlane(t *testing.T) *tlsControlPlane {
	t.Helper()
	log := slog.New(slog.NewTextHandler(os.Stderr, nil))
	st, err := store.New(filepath.Join(t.TempDir(), store.File), store.Options{Build: "test", Log: log})
	if err != nil {
		t.Fatal(err)
	}
	if err := st.Open(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = st.Close() })
	keys, err := sealed.OpenKeyFile(t.Context(), filepath.Join(t.TempDir(), "keys", "key"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = keys.Close() })
	if err := keys.Create(t.Context()); err != nil {
		t.Fatal(err)
	}
	// The listener outlives the test's context, which is cancelled before
	// cleanups run.
	ctx, cancel := context.WithCancel(context.Background())
	lim, err := enrol.NewLimiter(ctx)
	if err != nil {
		cancel()
		t.Fatal(err)
	}
	cp := &tlsControlPlane{st: st, srv: hostlink.NewServer(&hostlink.ServerOptions{Log: log})}
	cp.e, err = enrol.New(&enrol.Options{
		Store: st, Secrets: atrest.NewSecrets(keys.Sealer()), Locks: keylock.New(strings.Compare), Limiter: lim, Record: nopRecorder{},
		CloseHost: cp.srv.CloseHost, TLSServing: cp.srv.AcceptingTLS, Log: log,
	})
	if err != nil {
		cancel()
		t.Fatal(err)
	}
	if err := cp.e.Start(ctx); err != nil {
		cancel()
		t.Fatal(err)
	}
	raw, err := net.Listen("tcp", ":0")
	if err != nil {
		cancel()
		t.Fatal(err)
	}
	cp.ln = &countingListener{Listener: raw, from: map[netip.Addr]int{}}
	_, cp.port, _ = net.SplitHostPort(raw.Addr().String())
	done := make(chan error, 1)
	go func() { done <- cp.srv.ServeTLS(ctx, cp.ln, cp.e) }()
	t.Cleanup(func() {
		cancel()
		if err := <-done; err != nil {
			t.Errorf("the TLS host listener: %v", err)
		}
		_ = lim.Shutdown(context.Background())
	})
	for deadline := time.Now().Add(10 * time.Second); !cp.srv.AcceptingTLS(); time.Sleep(50 * time.Millisecond) {
		if time.Now().After(deadline) {
			t.Fatal("the TLS host listener never accepted")
		}
	}
	return cp
}

// countingListener counts the connections it accepts by their source
// address.
type countingListener struct {
	net.Listener
	from map[netip.Addr]int
	mu   sync.Mutex
}

func (l *countingListener) Accept() (net.Conn, error) {
	c, err := l.Listener.Accept()
	if err == nil {
		if ap, perr := netip.ParseAddrPort(c.RemoteAddr().String()); perr == nil {
			l.mu.Lock()
			l.from[ap.Addr().Unmap()]++
			l.mu.Unlock()
		}
	}
	return c, err
}

// accepted answers the connections accepted from ip so far.
func (l *countingListener) accepted(ip netip.Addr) int {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.from[ip]
}

type nopRecorder struct{}

func (nopRecorder) EnrolmentRefused(enrol.Reason) {}

// relay answers on addr from now on, copying each connection to the
// listener's loopback address, until t ends.
func (cp *tlsControlPlane) relay(t *testing.T, addr string) {
	t.Helper()
	ln, err := net.Listen("tcp", addr)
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
			go func() {
				u, err := net.Dial("tcp", net.JoinHostPort("127.0.0.1", cp.port))
				if err != nil {
					_ = c.Close()
					return
				}
				end := func() { _ = c.Close(); _ = u.Close() }
				go func() { _, _ = io.Copy(u, c); end() }()
				_, _ = io.Copy(c, u)
				end()
			}()
		}
	}()
}

// answering accepts and closes connections on addr until the returned func
// is called.
func answering(t *testing.T, addr string) (stop func()) {
	t.Helper()
	ln, err := net.Listen("tcp", addr)
	if err != nil {
		t.Fatal(err)
	}
	go func() {
		for {
			c, err := ln.Accept()
			if err != nil {
				return
			}
			_ = c.Close()
		}
	}()
	return func() { _ = ln.Close() }
}

// freeAddr is an address on ip with a port nothing listens on.
func freeAddr(t *testing.T, ip netip.Addr) string {
	t.Helper()
	ln, err := net.Listen("tcp", net.JoinHostPort(ip.String(), "0"))
	if err != nil {
		t.Fatal(err)
	}
	addr := ln.Addr().String()
	if err := ln.Close(); err != nil {
		t.Fatal(err)
	}
	return addr
}

// at is the listener's address on ip.
func (cp *tlsControlPlane) at(ip netip.Addr) string { return net.JoinHostPort(ip.String(), cp.port) }

// token makes a join token for name whose address is address.
func (cp *tlsControlPlane) token(t *testing.T, name, address string) string {
	t.Helper()
	s, err := cp.e.CreateToken(t.Context(), &enrol.TokenRequest{By: testActor, Name: name, Address: address})
	if err != nil {
		t.Fatalf("CreateToken(%s, %s): %v", name, address, err)
	}
	return s
}

// pin answers the pinned key's hash of the host named name.
func (cp *tlsControlPlane) pin(t *testing.T, name string) []byte {
	t.Helper()
	var key []byte
	err := cp.st.ViewEnrol(t.Context(), func(v *store.EnrolView) error {
		return v.Pins(func(p *store.Pin) (bool, error) {
			if p.Name == name {
				key = p.Key
			}
			return true, nil
		})
	})
	if err != nil {
		t.Fatal(err)
	}
	return key
}

// bridgeGateway is this machine's address on Docker's default bridge, the
// address a host container reaches it at.
func bridgeGateway(t *testing.T) netip.Addr {
	t.Helper()
	ip, err := netip.ParseAddr(docker(t, "network", "inspect", "bridge", "-f", "{{(index .IPAM.Config 0).Gateway}}"))
	if err != nil {
		t.Fatalf("the default bridge's gateway: %v", err)
	}
	return ip
}

// otherAddress is a private IPv4 address of this machine other than not
// that host h reaches through its default route: an address inside one of
// h's own networks, such as its daemon's bridge, would never leave h.
func otherAddress(t *testing.T, h *host, not netip.Addr) netip.Addr {
	t.Helper()
	var local []netip.Prefix
	for line := range strings.Lines(docker(t, "exec", h.ctr, "ip", "-4", "route", "show")) {
		if p, err := netip.ParsePrefix(strings.Fields(line)[0]); err == nil {
			local = append(local, p)
		}
	}
	addrs, err := net.InterfaceAddrs()
	if err != nil {
		t.Fatal(err)
	}
	for _, a := range addrs {
		p, err := netip.ParsePrefix(a.String())
		if err != nil {
			continue
		}
		ip := p.Addr()
		if ip.Is4() && ip.IsPrivate() && ip != not && !slices.ContainsFunc(local, func(l netip.Prefix) bool { return l.Contains(ip) }) {
			return ip
		}
	}
	t.Fatalf("this machine has no private IPv4 address besides %s outside host %s's routes %v (it has %v)", not, h.ctr, local, addrs)
	return netip.Addr{}
}

// hostVolume is a named volume for a host's /var/lib/docker, which keeps its
// identity across a replaced container; it is removed when t ends.
func hostVolume(t *testing.T) string {
	t.Helper()
	v := docker(t, "volume", "create", "manadetest-hostdata-"+randHex(t))
	t.Cleanup(func() {
		if out, err := exec.Command("docker", "volume", "rm", v).CombinedOutput(); err != nil {
			t.Errorf("removing volume %s: %v: %s", v, err, out)
		}
	})
	return v
}

// startTLSHost runs a host on volume vol given join token tok for name,
// with no hosts socket, so it dials cp over TLS; extra are more docker run
// flags.
func startTLSHost(t *testing.T, cp *tlsControlPlane, name, vol, tok string, extra ...string) *host {
	t.Helper()
	needImage(t, baked("host"))
	h := &host{t: t, srv: cp.srv, name: name, ctr: "manadetest-hostit-" + randHex(t)}
	t.Cleanup(h.stop)
	args := []string{
		"run", "-d", "--name", h.ctr, "--privileged", cgroupns(t),
		"--memory=8g", "--add-host=ghcr.io:127.0.0.1", "-e", "LOG_LEVEL=debug",
		"-e", "MANADE_JOIN_TOKEN=" + tok, "-v", vol + ":/var/lib/docker",
	}
	docker(t, append(append(args, extra...), baked("host"))...)
	return h
}

// hostIdentity is the identity file's members this test reads.
type hostIdentity struct {
	Name string `json:"name"`
	Cert []byte `json:"cert"`
	CA   []byte `json:"ca"`
}

const identityFile = "/var/lib/docker/manade/identity/identity.json"

// identity reads the host's identity file, checking its mode.
func (h *host) identity() (id hostIdentity, keyHash []byte) {
	h.t.Helper()
	if mode := docker(h.t, "exec", h.ctr, "stat", "-c", "%a", identityFile); mode != "600" {
		h.t.Errorf("the identity file's mode is %s, want 600", mode)
	}
	if err := json.Unmarshal([]byte(docker(h.t, "exec", h.ctr, "cat", identityFile)), &id); err != nil {
		h.t.Fatalf("the identity file: %v", err)
	}
	c, err := x509.ParseCertificate(id.Cert)
	if err != nil {
		h.t.Fatalf("the identity's certificate: %v", err)
	}
	sum := sha256.Sum256(c.RawSubjectPublicKeyInfo)
	return id, sum[:]
}

// setHolds reports whether the host's exception set named set holds ip, read
// through backend, a status's Rules.Backend; a set not loaded holds nothing.
func (h *host) setHolds(backend, set string, ip netip.Addr) bool {
	h.t.Helper()
	args := []string{"exec", h.ctr, "nft", "list", "set", "inet", "manade", set}
	if backend == "iptables" {
		args = []string{"exec", h.ctr, "ipset", "list", set}
	}
	out, err := exec.CommandContext(h.t.Context(), "docker", args...).Output()
	if err != nil {
		return false
	}
	return slices.Contains(strings.FieldsFunc(string(out), func(r rune) bool {
		return r == ' ' || r == '\n' || r == '\t' || r == ',' || r == '{' || r == '}'
	}), ip.String())
}

// dropped checks that a dial to addr from the host's own namespace, which
// carries no socket mark, gets no connection, while the same dial from a
// container outside the host's rules, run with the docker run flags extra,
// connects.
func (h *host) dropped(addr string, extra ...string) {
	h.t.Helper()
	ip, port, _ := net.SplitHostPort(addr)
	if out, err := exec.Command("docker", "exec", h.ctr, "nc", "-z", "-w", "5", ip, port).CombinedOutput(); err == nil {
		h.t.Errorf("an unmarked dial from the host to %s connected: %s", addr, out)
	}
	args := append(append([]string{"run", "--rm", "--entrypoint", "nc"}, extra...), baked("host"), "-z", "-w", "5", ip, port)
	if out, err := exec.Command("docker", args...).CombinedOutput(); err != nil {
		h.t.Errorf("a dial to %s from outside the host's rules failed, so the drop proves nothing: %v: %s", addr, err, out)
	}
}

// awaitLog waits for the host's log to hold text.
func (h *host) awaitLog(text string) { h.t.Helper(); awaitLog(h.t, h.ctr, text) }

// closed waits for l to close.
func closed(t *testing.T, l *hostlink.Link, why string) {
	t.Helper()
	select {
	case <-l.Done():
	case <-time.After(time.Minute):
		t.Fatalf("the host's connection stayed open after %s", why)
	}
}

// A host given a join token enrols with it and connects over TLS under the
// token's name, with both its addresses the token's, its pin
// the key it keeps in a 0600 identity file, and the newest set holding the
// address. Its rules accept only the supervisor's marked dials to the
// control plane: a dial from its own shell is dropped.
func TestAHostEnrolsOverTLS(t *testing.T) {
	cp := newTLSControlPlane(t)
	gw := bridgeGateway(t)
	addr := cp.at(gw)
	h := startTLSHost(t, cp, "nas", hostVolume(t), cp.token(t, "nas", addr))
	l := h.link("")
	sec := sectionOf("nas", `{}`)
	if _, err := h.deliver(1, sec); err != nil {
		t.Fatal(err)
	}
	st := h.up(hashOf(t, sec))
	if st.Link.Over != addr || st.Link.Newest != addr || st.Link.LastGood != addr || st.Link.CertificateNotAfter.IsZero() || st.Link.Problem != "" {
		t.Errorf("link = %+v, want connected over %s, both addresses that, with a certificate and no problem", st.Link, addr)
	}
	id, keyHash := h.identity()
	if id.Name != "nas" || !bytes.Equal(cp.pin(t, "nas"), keyHash) {
		t.Errorf("identity %s with key %x, pin %x; want nas pinned to its key", id.Name, keyHash, cp.pin(t, "nas"))
	}
	if b := st.Rules.Backend; !h.setHolds(b, "manade-cp4", gw) || h.setHolds(b, "manade-cpjoin4", gw) {
		t.Errorf("the newest set holds %s: %v, the join set: %v; want only the newest once the token is spent",
			gw, h.setHolds(b, "manade-cp4", gw), h.setHolds(b, "manade-cpjoin4", gw))
	}
	h.dropped(addr)
	select {
	case <-l.Done():
		t.Error("the channel closed during the unmarked dial")
	default:
	}
}

// A removed host's next handshake is refused, and a new token in its
// environment re-joins it on the same volume with a new key, which the
// control plane pins.
func TestARemovedHostRejoinsWithANewKey(t *testing.T) {
	cp := newTLSControlPlane(t)
	addr := cp.at(bridgeGateway(t))
	vol := hostVolume(t)
	h := startTLSHost(t, cp, "nas", vol, cp.token(t, "nas", addr))
	first := h.link("")
	_, before := h.identity()
	if err := cp.e.RemoveHost(t.Context(), testActor, "nas"); err != nil {
		t.Fatal(err)
	}
	closed(t, first, "Remove host")
	h.awaitLog("remote error: tls: bad certificate")
	h.stop()
	again := startTLSHost(t, cp, "nas", vol, cp.token(t, "nas", addr))
	again.link(first.Instance)
	_, after := again.identity()
	if bytes.Equal(before, after) {
		t.Error("the re-joined host kept its old key")
	}
	if !bytes.Equal(cp.pin(t, "nas"), after) {
		t.Errorf("pin %x, want the new key's %x", cp.pin(t, "nas"), after)
	}
}

// After Reset the CA the host's own check of the control plane's new
// certificate fails first. A token whose address is another private one,
// which the host's loaded rules drop outside the join sets, then re-joins
// it under the new CA, and it connects over that address. That address
// answers only once the restarted host's rules hold it in the join sets,
// so the enrolment that succeeds is one those rules filtered.
func TestResetTheCARejoinsThroughTheJoinSets(t *testing.T) {
	cp := newTLSControlPlane(t)
	gw := bridgeGateway(t)
	vol := hostVolume(t)
	h := startTLSHost(t, cp, "nas", vol, cp.token(t, "nas", cp.at(gw)))
	l := h.link("")
	sec := sectionOf("nas", `{}`)
	if _, err := h.deliver(1, sec); err != nil {
		t.Fatal(err)
	}
	backend := h.up(hashOf(t, sec)).Rules.Backend
	other := otherAddress(t, h, gw)
	next := freeAddr(t, other)
	oldID, _ := h.identity()
	stop := answering(t, next)
	h.dropped(next)
	stop()
	reset, err := cp.e.ResetCA(t.Context(), testActor)
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(reset.Hosts, []string{"nas"}) {
		t.Errorf("Reset the CA put %v waiting, want [nas]", reset.Hosts)
	}
	closed(t, l, "Reset the CA")
	h.awaitLog("certificate signed by unknown authority")
	h.stop()
	again := startTLSHost(t, cp, "nas", vol, cp.token(t, "nas", next))
	for deadline := time.Now().Add(3 * time.Minute); !again.setHolds(backend, "manade-cpjoin4", other); time.Sleep(time.Second) {
		if time.Now().After(deadline) {
			t.Fatalf("the restarted host's join set never held %s", other)
		}
	}
	cp.relay(t, next)
	again.link(l.Instance)
	st := again.up(hashOf(t, sec))
	if st.Link.Over != next || st.Link.Newest != next {
		t.Errorf("link = %+v, want connected over the new token's %s", st.Link, next)
	}
	if !again.setHolds(backend, "manade-cp4", other) || again.setHolds(backend, "manade-cpjoin4", other) {
		t.Errorf("the newest set holds %s: %v, the join set: %v; want only the newest",
			other, again.setHolds(backend, "manade-cp4", other), again.setHolds(backend, "manade-cpjoin4", other))
	}
	id, keyHash := again.identity()
	if bytes.Equal(id.CA, oldID.CA) || !bytes.Equal(cp.pin(t, "nas"), keyHash) {
		t.Errorf("after the re-join the host holds the old CA: %v, pin %x for key %x", bytes.Equal(id.CA, oldID.CA), cp.pin(t, "nas"), keyHash)
	}
}

// sleeper is a profile member whose runner sleeps an hour in the base
// image, a job that is still running when its host goes.
const sleeper = `"sleeper": {"runner_image": "base", "scopes": ["acme/app"], "cpus": 1, "memory": "1GiB", "command": ["/bin/sleep", "3600"]}`

// A host joined again while its runner runs is refused at its next
// handshake; its machine's restart with a new token re-joins it, and the
// new supervisor lists that runner ended with the crash code 255 or not at
// all, either of which the pool closes as lost on the host's new instance.
func TestARejoinOverARunningRunnerEndsIt(t *testing.T) {
	cp := newTLSControlPlane(t)
	addr := cp.at(bridgeGateway(t))
	vol := hostVolume(t)
	h := startTLSHost(t, cp, "nas", vol, cp.token(t, "nas", addr))
	first := h.link("")
	bare := sectionOf("nas", `{}`)
	if _, err := h.deliver(1, bare); err != nil {
		t.Fatal(err)
	}
	h.up(hashOf(t, bare))
	h.load("base")
	sec := sectionOf("nas", `{}`, sleeper)
	if _, err := h.deliver(2, sec); err != nil {
		t.Fatal(err)
	}
	h.up(hashOf(t, sec))
	h.await("the sleeper profile ready", 10*time.Minute, func(st *hostapi.Status) bool {
		return len(st.Profiles) == 1 && st.Profiles[0].Ready
	})
	name := "manadetest-sleeper-" + randHex(t)
	req := &hostapi.RunnerRequest{Profile: "sleeper", RunnerName: name, Scope: "acme/app", RunnerID: 1, Agent: github.JIT{Config: "unused"}.Agent()}
	if _, err := h.api().CreateRunner(t.Context(), req); err != nil {
		t.Fatal(err)
	}
	h.awaitRunner(name, func(r *hostapi.Runner, listed bool) bool { return listed && r.State == hostapi.StateRunning })
	if err := cp.e.JoinAgain(t.Context(), testActor, "nas"); err != nil {
		t.Fatal(err)
	}
	closed(t, first, "Join again")
	h.awaitLog("remote error: tls: bad certificate")
	h.stop()
	again := startTLSHost(t, cp, "nas", vol, cp.token(t, "nas", addr))
	again.link(first.Instance)
	again.up(hashOf(t, sec))
	r := again.awaitRunner(name, func(r *hostapi.Runner, listed bool) bool { return !listed || r.State != hostapi.StateRunning })
	switch {
	case r == nil:
		t.Log("the re-joined host does not list the runner")
	case r.State != hostapi.StateExited || r.ExitCode == nil || *r.ExitCode != 255:
		t.Errorf("the runner on the re-joined host = %+v, want exited with 255 or not listed", r)
	default:
		t.Logf("the re-joined host lists the runner exited with %d", *r.ExitCode)
	}
}

// awaitRunner polls the host's runner list until ok holds for the runner
// named name, answering it, nil when it is not listed.
func (h *host) awaitRunner(name string, ok func(r *hostapi.Runner, listed bool) bool) *hostapi.Runner {
	h.t.Helper()
	for deadline := time.Now().Add(3 * time.Minute); time.Now().Before(deadline); time.Sleep(2 * time.Second) {
		l, err := h.api().Runners(h.t.Context())
		if err != nil {
			continue
		}
		i := slices.IndexFunc(l.Runners, func(r hostapi.Runner) bool { return r.Name == name })
		if i < 0 && ok(nil, false) {
			return nil
		}
		if i >= 0 && ok(&l.Runners[i], true) {
			return &l.Runners[i]
		}
	}
	h.t.Fatalf("host %s: runner %s never reached the awaited state", h.ctr, name)
	return nil
}
