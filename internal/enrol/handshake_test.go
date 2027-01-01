package enrol

import (
	"crypto"
	"crypto/tls"
	"crypto/x509"
	"errors"
	"net"
	"testing"
	"time"

	"github.com/cplieger/manade/internal/hostlink"
)

// handshake runs the TLS host listener's handshake against a host
// presenting cert by key (none when cert is nil), at version, and answers
// the host's error from its handshake and first read, and the server's.
func (f *fixture) handshake(t *testing.T, version uint16, key crypto.Signer, cert *x509.Certificate) (hostErr, serverErr error) {
	t.Helper()
	// TCP, not net.Pipe: an unbuffered pipe blocks the alert's write while
	// the host is still writing its flight.
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = ln.Close() }()
	done := make(chan error, 1)
	go func() {
		sn, err := ln.Accept()
		if err != nil {
			done <- err
			return
		}
		srv := tls.Server(sn, f.e.TLSConfig())
		err = srv.HandshakeContext(t.Context())
		if err == nil {
			_, err = srv.Write([]byte("ok"))
			// Wait for the host's close, so this close sends no reset over
			// what the host has not read.
			_, _ = srv.Read(make([]byte, 1))
		}
		_ = srv.Close()
		done <- err
	}()
	roots := x509.NewCertPool()
	roots.AddCert(f.e.authority().cert)
	cfg := &tls.Config{
		RootCAs: roots, ServerName: hostlink.ControlPlaneName, MinVersion: version, MaxVersion: version,
		Time: f.clock.Now,
	}
	if cert != nil {
		cfg.Certificates = []tls.Certificate{{Certificate: [][]byte{cert.Raw}, PrivateKey: key, Leaf: cert}}
	}
	cn, err := net.Dial("tcp", ln.Addr().String())
	if err != nil {
		t.Fatal(err)
	}
	c := tls.Client(cn, cfg)
	_ = c.SetDeadline(time.Now().Add(10 * time.Second))
	hostErr = c.HandshakeContext(t.Context())
	if hostErr == nil {
		_, hostErr = c.Read(make([]byte, 2))
	}
	_ = c.Close()
	return hostErr, <-done
}

// alertText answers the text of the TLS alert err carries, empty for none.
func alertText(err error) string {
	if oe, ok := errors.AsType[*net.OpError](err); ok && oe.Op == "remote error" {
		return oe.Err.Error()
	}
	return ""
}

func TestTheListenersHandshakes(t *testing.T) {
	f := newEnrol(t)
	key, cert := f.enrolled(t, "nas")
	if hostErr, srvErr := f.handshake(t, tls.VersionTLS13, nil, nil); hostErr != nil || srvErr != nil {
		t.Errorf("no certificate, which may reach /enrol: host %v, server %v", hostErr, srvErr)
	}
	if hostErr, srvErr := f.handshake(t, tls.VersionTLS13, key, cert); hostErr != nil || srvErr != nil {
		t.Errorf("the pinned key: host %v, server %v", hostErr, srvErr)
	}
	other := hostKey(t)
	otherCert, err := f.e.authority().issueHost("nas", other.Public(), t0)
	if err != nil {
		t.Fatal(err)
	}
	stale, err := f.e.authority().issueHost("nas", key.Public(), t0.AddDate(-2, 0, 0))
	if err != nil {
		t.Fatal(err)
	}
	foreign := newEnrol(t)
	foreignCert, err := foreign.e.authority().issueHost("nas", key.Public(), t0)
	if err != nil {
		t.Fatal(err)
	}
	for name, tc := range map[string]struct {
		key   crypto.Signer
		cert  *x509.Certificate
		alert string
	}{
		"another key":   {other, otherCert, "tls: bad certificate"},
		"expired":       {key, stale, "tls: expired certificate"},
		"another CA":    {key, foreignCert, "tls: unknown certificate authority"},
		"not yet valid": {key, mustIssue(t, f, key, t0.Add(48*time.Hour)), "tls: expired certificate"},
	} {
		hostErr, srvErr := f.handshake(t, tls.VersionTLS13, tc.key, tc.cert)
		if got := alertText(hostErr); got != tc.alert || srvErr == nil {
			t.Errorf("%s: the host read %v (alert %q), the server %v; want the alert %q", name, hostErr, got, srvErr, tc.alert)
		}
	}
	if hostErr, srvErr := f.handshake(t, tls.VersionTLS12, key, cert); alertText(hostErr) != "tls: protocol version not supported" || srvErr == nil {
		t.Errorf("TLS 1.2, which has no such keys: host %v, server %v; want it refused", hostErr, srvErr)
	}
}

func mustIssue(t *testing.T, f *fixture, key crypto.Signer, at time.Time) *x509.Certificate {
	t.Helper()
	c, err := f.e.authority().issueHost("nas", key.Public(), at)
	if err != nil {
		t.Fatal(err)
	}
	return c
}

func TestAHostCertificateIsRefusedAsTheControlPlanes(t *testing.T) {
	f := newEnrol(t)
	_, cert := f.enrolled(t, "nas")
	roots := x509.NewCertPool()
	roots.AddCert(f.e.authority().cert)
	_, err := cert.Verify(x509.VerifyOptions{Roots: roots, DNSName: "nas", CurrentTime: t0, KeyUsages: []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth}})
	if err == nil {
		t.Error("a host certificate verifies as a server's")
	}
}

func TestAClockSkewedHostAcceptsTheControlPlanesCertificate(t *testing.T) {
	f := newEnrol(t)
	roots := x509.NewCertPool()
	roots.AddCert(f.e.authority().cert)
	c := f.serverCert(t)
	for lag, ok := range map[time.Duration]bool{30 * time.Minute: true, 90 * time.Minute: false} {
		_, err := c.Verify(x509.VerifyOptions{Roots: roots, DNSName: hostlink.ControlPlaneName, CurrentTime: t0.Add(-lag), KeyUsages: []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth}})
		if (err == nil) != ok {
			t.Errorf("a host %v behind: %v, want accepted %v", lag, err, ok)
		}
	}
}
