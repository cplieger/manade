package hostlink

import (
	"crypto/tls"
	"crypto/x509"
	"net"
	"testing"
	"time"
)

// alertServer answers each connection's first read with a fatal TLS alert
// record carrying desc (RFC 8446 §6).
func alertServer(t *testing.T, desc byte) string {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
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
			_, _ = c.Read(make([]byte, 4096))
			_, _ = c.Write([]byte{21, 3, 3, 0, 2, 2, desc})
			_, _ = c.Read(make([]byte, 1))
			_ = c.Close()
		}
	}()
	return ln.Addr().String()
}

func dialTLS(t *testing.T, addr string, cfg *tls.Config) error {
	t.Helper()
	c, err := tls.DialWithDialer(&net.Dialer{Timeout: 5 * time.Second}, "tcp", addr, cfg)
	if err == nil {
		_ = c.Close()
	}
	return err
}

func TestTheAlertTextsOfGo(t *testing.T) {
	for name, tc := range map[string]struct {
		want DialClass
		desc byte
	}{
		"bad certificate":            {CertificateRefused, 42},
		"expired certificate":        {CertificateExpired, 45},
		"unknown CA":                 {CertificateRefused, 48},
		"bad certificate hash value": {DialFailed, 114},
		"protocol version":           {DialFailed, 70},
	} {
		t.Run(name, func(t *testing.T) {
			err := dialTLS(t, alertServer(t, tc.desc), &tls.Config{ServerName: ControlPlaneName})
			if got := ClassifyDial(err); got != tc.want {
				t.Errorf("ClassifyDial(%v) = %d, want %d", err, got, tc.want)
			}
		})
	}
}

func TestTheHostsOwnCheckOfTheControlPlane(t *testing.T) {
	a := newAdmission(t)
	other := newAdmission(t)
	expired := a.issue(t, ControlPlaneName, hostKey(t), tlsT0.Add(-time.Minute), x509.ExtKeyUsageServerAuth)
	for name, tc := range map[string]struct {
		server     tls.Certificate
		serverName string
		at         time.Time
		want       DialClass
	}{
		"another authority": {other.server, ControlPlaneName, tlsT0, OtherAuthority},
		"another name":      {a.server, "nas", tlsT0, OtherAuthority},
		"outside validity":  {tls.Certificate{Certificate: [][]byte{expired.Raw}, PrivateKey: hostKey(t), Leaf: expired}, ControlPlaneName, tlsT0, ClockOutside},
		"in order":          {a.server, ControlPlaneName, tlsT0, -1},
	} {
		t.Run(name, func(t *testing.T) {
			ln, err := tls.Listen("tcp", "127.0.0.1:0", &tls.Config{Certificates: []tls.Certificate{tc.server}})
			if err != nil {
				t.Fatal(err)
			}
			defer func() { _ = ln.Close() }()
			go func() {
				c, err := ln.Accept()
				if err == nil {
					_ = c.(*tls.Conn).Handshake()
					_ = c.Close()
				}
			}()
			pool := x509.NewCertPool()
			pool.AddCert(a.ca)
			err = dialTLS(t, ln.Addr().String(), &tls.Config{RootCAs: pool, ServerName: tc.serverName, Time: func() time.Time { return tc.at }})
			if tc.want < 0 {
				if err != nil {
					t.Errorf("dial: %v", err)
				}
				return
			}
			if got := ClassifyDial(err); got != tc.want {
				t.Errorf("ClassifyDial(%v) = %d, want %d", err, got, tc.want)
			}
		})
	}
}

func TestARefusedDialIsAFailedDial(t *testing.T) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	addr := ln.Addr().String()
	_ = ln.Close()
	if got := ClassifyDial(dialTLS(t, addr, &tls.Config{ServerName: ControlPlaneName})); got != DialFailed {
		t.Errorf("a refused dial is class %d", got)
	}
}
