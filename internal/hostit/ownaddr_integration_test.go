//go:build integration

package hostit

import (
	"bytes"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"encoding/pem"
	"fmt"
	"math/big"
	"net"
	"net/http"
	"net/netip"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/cplieger/manade/internal/hostapi"
)

// echoEndpoint is an address echo on a public address of this machine, the
// gateway of a Docker network inside TEST-NET-2, and the file with its
// certificate. It answers with that same address, as an echo outside does
// for a machine behind a router, until stop.
func echoEndpoint(t *testing.T) (at netip.AddrPort, cert string, stop func()) {
	t.Helper()
	dockerNetwork(t, "--subnet", "198.51.100.0/24")
	addr := netip.MustParseAddr("198.51.100.1")
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	tmpl := &x509.Certificate{SerialNumber: big.NewInt(1), NotAfter: time.Now().Add(time.Hour), IPAddresses: []net.IP{addr.AsSlice()}, IsCA: true, BasicConstraintsValid: true}
	der, err := x509.CreateCertificate(rand.Reader, tmpl, tmpl, &key.PublicKey, key)
	if err != nil {
		t.Fatal(err)
	}
	ln, err := tls.Listen("tcp4", netip.AddrPortFrom(addr, 0).String(), &tls.Config{Certificates: []tls.Certificate{{Certificate: [][]byte{der}, PrivateKey: key}}})
	if err != nil {
		t.Fatal(err)
	}
	srv := &http.Server{Handler: http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { fmt.Fprintf(w, "ip=%s\n", addr) }), ReadHeaderTimeout: time.Minute}
	go func() { _ = srv.Serve(ln) }()
	t.Cleanup(func() { _ = srv.Close() })
	cert = filepath.Join(t.TempDir(), "echo.pem")
	var b bytes.Buffer
	if err := pem.Encode(&b, &pem.Block{Type: "CERTIFICATE", Bytes: der}); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(cert, b.Bytes(), 0o600); err != nil {
		t.Fatal(err)
	}
	return ln.Addr().(*net.TCPAddr).AddrPort(), cert, func() { _ = srv.Close() }
}

// A job reaches this machine at its public address from a host told to ask
// nobody, so the way there is open; from a host that has learned the
// address it is refused at once, and the host's own proof counts it. After a
// restart without the echo the host still keeps jobs from it.
func TestAJobDoesNotComeHomeOverThePublicAddress(t *testing.T) {
	at, cert, stopEcho := echoEndpoint(t)
	probe := "if out=$(timeout 5 bash -c '</dev/tcp/" + at.Addr().String() + "/" + strconv.Itoa(int(at.Port())) + "' 2>&1); then echo connected; else echo \"failed: $out\"; fi"
	profile := `"home": {"image": "base", "milli_cpus": 1000, "memory_bytes": 536870912, "pids": 1024, "max_lifetime_ms": 7200000, "idle_timeout_ms": 600000, "command": ["/bin/bash", "-c", ` + strconv.Quote(probe) + `]}`
	for _, tc := range []struct{ name, echo, want string }{
		{"told to ask nobody", "none", "connected"},
		{"knowing its address", "https://" + at.String() + "/", "No route to host"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			h := startHost(t, newControlPlane(t), []string{"MANADE_ADDRESS_ECHO=" + tc.echo, "SSL_CERT_FILE=/etc/echo.pem"},
				"-v", cert+":/etc/echo.pem:ro")
			if _, err := h.deliver(1, settings(`{"egress": {"internet": true}}`)); err != nil {
				t.Fatal(err)
			}
			h.up(hashOf(t, settings(`{"egress": {"internet": true}}`)))
			h.load("base")
			if _, err := h.deliver(2, settings(`{"egress": {"internet": true}}`, profile)); err != nil {
				t.Fatal(err)
			}
			st := h.await("profile home ready", 5*time.Minute, func(st *hostapi.Status) bool {
				return slices.ContainsFunc(st.Profiles, func(p hostapi.ProfileStatus) bool { return p.Name == "home" && p.Ready })
			})
			if asks := tc.echo != "none"; (st.OwnAddress != nil) != asks || asks && !slices.Equal(st.OwnAddress.Blocked, []netip.Addr{at.Addr()}) {
				t.Errorf("own address = %+v", st.OwnAddress)
			}
			if _, logs := h.run(t, "home", 2*time.Minute); !strings.Contains(logs, tc.want) {
				t.Errorf("the job's log = %q, want %s", logs, tc.want)
			}
			if tc.echo == "none" {
				return
			}
			rep, err := h.api().Probe(t.Context(), 10*time.Minute)
			if err != nil || !rep.Proven || !slices.ContainsFunc(rep.Checks, func(c hostapi.ProbeCheck) bool {
				return c.Pass && c.Target == netip.AddrPortFrom(at.Addr(), 443).String()
			}) {
				t.Errorf("the host's own proof: %v, %+v", err, rep)
			}
			before := h.link("").Instance
			stopEcho()
			docker(t, "restart", h.ctr)
			h.link(before)
			h.await("the restarted host to serve with the address kept", 5*time.Minute, func(st *hostapi.Status) bool {
				return st.OwnAddress != nil && st.OwnAddress.Reason != "" && slices.Equal(st.OwnAddress.Blocked, []netip.Addr{at.Addr()}) &&
					slices.ContainsFunc(st.Profiles, func(p hostapi.ProfileStatus) bool { return p.Name == "home" && p.Ready })
			})
			if _, logs := h.run(t, "home", 2*time.Minute); !strings.Contains(logs, tc.want) {
				t.Errorf("after the restart the job's log = %q, want %s", logs, tc.want)
			}
		})
	}
}
