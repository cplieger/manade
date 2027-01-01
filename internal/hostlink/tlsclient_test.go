package hostlink

import (
	"context"
	"crypto/sha256"
	"crypto/tls"
	"crypto/x509"
	"errors"
	"strings"
	"testing"
	"time"
)

func TestTheAnswerCheck(t *testing.T) {
	a := newAdmission(t)
	other := newAdmission(t)
	key := hostKey(t)
	year := tlsT0.AddDate(1, 0, 0)
	for name, tc := range map[string]struct {
		cert *x509.Certificate
		now  time.Time
		want string
	}{
		"in order":                    {a.issue(t, "nas", key, year, x509.ExtKeyUsageClientAuth), tlsT0, ""},
		"a host two hours behind":     {a.issue(t, "nas", key, year, x509.ExtKeyUsageClientAuth), tlsT0.Add(-2 * time.Hour), ""},
		"another key":                 {a.issue(t, "nas", hostKey(t), year, x509.ExtKeyUsageClientAuth), tlsT0, "another key"},
		"another name":                {a.issue(t, "lan", key, year, x509.ExtKeyUsageClientAuth), tlsT0, "names"},
		"another CA":                  {other.issue(t, "nas", key, year, x509.ExtKeyUsageClientAuth), tlsT0, "certificate authority"},
		"server usage only":           {a.issue(t, "nas", key, year, x509.ExtKeyUsageServerAuth), tlsT0, "client authentication"},
		"expired at the host's clock": {a.issue(t, "nas", key, tlsT0.Add(time.Minute), x509.ExtKeyUsageClientAuth), tlsT0.Add(time.Hour), "expired"},
	} {
		t.Run(strings.ReplaceAll(name, "'", ""), func(t *testing.T) {
			_, err := CheckIssued(tc.cert.Raw, a.ca, key.PublicKey(), "nas", tc.now)
			if tc.want == "" {
				if err != nil {
					t.Errorf("CheckIssued: %v", err)
				}
				return
			}
			ae, ok := errors.AsType[*AnswerError](err)
			if !ok || !strings.Contains(ae.Reason, tc.want) {
				t.Errorf("CheckIssued = %v, want an *AnswerError naming %q", err, tc.want)
			}
		})
	}
}

func TestTheEnrolmentsCAIsTheTokens(t *testing.T) {
	a := newAdmission(t)
	if _, err := IssuedCA(a.ca.Raw, sha256.Sum256(a.ca.RawSubjectPublicKeyInfo)); err != nil {
		t.Errorf("the token's CA: %v", err)
	}
	other := newAdmission(t)
	if _, err := IssuedCA(other.ca.Raw, sha256.Sum256(a.ca.RawSubjectPublicKeyInfo)); err == nil {
		t.Error("a CA whose key hash is not the token's was accepted")
	}
}

// joinDial serves one TLS handshake under chain and answers how the
// host's JoinTLS dial at the time at ended.
func joinDial(t *testing.T, chain *tls.Certificate, caKey [32]byte, at time.Time) error {
	t.Helper()
	ln, err := tls.Listen("tcp", "127.0.0.1:0", &tls.Config{Certificates: []tls.Certificate{*chain}})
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
	d := tls.Dialer{Config: JoinTLS(caKey, func() time.Time { return at })}
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	c, err := d.DialContext(ctx, "tcp", ln.Addr().String())
	if err == nil {
		_ = c.Close()
	}
	return err
}

func TestAJoiningHostChecksTheControlPlaneByTheTokensCA(t *testing.T) {
	a := newAdmission(t)
	other := newAdmission(t)
	caKey := sha256.Sum256(a.ca.RawSubjectPublicKeyInfo)
	withCA := func(c tls.Certificate, ca *x509.Certificate) *tls.Certificate {
		c.Certificate = [][]byte{c.Certificate[0], ca.Raw}
		return &c
	}
	sk := hostKey(t)
	misnamed := a.issue(t, "elsewhere", sk, tlsT0.AddDate(1, 0, 0), x509.ExtKeyUsageServerAuth)
	for name, tc := range map[string]struct {
		chain *tls.Certificate
		at    time.Time
		want  DialClass
	}{
		"in order":             {withCA(a.server, a.ca), tlsT0, -1},
		"no CA in the chain":   {&a.server, tlsT0, OtherAuthority},
		"another CA":           {withCA(other.server, other.ca), tlsT0, OtherAuthority},
		"another name":         {withCA(tls.Certificate{Certificate: [][]byte{misnamed.Raw}, PrivateKey: sk}, a.ca), tlsT0, OtherAuthority},
		"outside its validity": {withCA(a.server, a.ca), tlsT0.AddDate(2, 0, 0), ClockOutside},
	} {
		t.Run(name, func(t *testing.T) {
			err := joinDial(t, tc.chain, caKey, tc.at)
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
