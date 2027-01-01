package hostlink

import (
	"bytes"
	"crypto"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/mldsa"
	"crypto/rand"
	"errors"
	"io"
	"net"
	"net/http"
	"strings"
	"syscall"
	"testing"
	"time"
)

func TestTheKindOfKeyOfTheChannel(t *testing.T) {
	ours, err1 := NewKey()
	weaker, err2 := mldsa.GenerateKey(mldsa.MLDSA44())
	curve, err3 := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err := errors.Join(err1, err2, err3); err != nil {
		t.Fatal(err)
	}
	for name, tc := range map[string]struct {
		key  crypto.Signer
		want bool
	}{"its own": {ours, true}, "ML-DSA-44": {weaker, false}, "P-256": {curve, false}} {
		if got := IsKey(tc.key.Public()); got != tc.want {
			t.Errorf("%s: %v, want %v", name, got, tc.want)
		}
	}
}

// closed is a connection whose other end has closed it after it wrote what in holds, and then
// answers last.
type closed struct {
	net.Conn
	in   io.Reader
	last error
}

func (*closed) Write([]byte) (int, error)   { return 0, syscall.ECONNRESET }
func (*closed) SetDeadline(time.Time) error { return nil }
func (c *closed) Read(p []byte) (int, error) {
	n, err := c.in.Read(p)
	if err != nil {
		err = c.last
	}
	return n, err
}

// The control plane that refuses a certificate closes before it has read all that the host
// sent, so the host's request can fail while the reason is here already.
func TestTheReasonCountsAlsoWhenTheRequestFails(t *testing.T) {
	alert := &net.OpError{Op: "remote error", Err: errors.New(alertBadCertificate)}
	for name, tc := range map[string]struct {
		in    string
		last  error
		class DialClass
		want  error
	}{
		"an alert": {"", alert, CertificateRefused, alert},
		"nothing":  {"", io.EOF, DialFailed, syscall.ECONNRESET},
	} {
		t.Run(name, func(t *testing.T) {
			_, err := Renew(t.Context(), &closed{in: strings.NewReader(tc.in), last: tc.last})
			if ClassifyDial(err) != tc.class || !errors.Is(err, tc.want) {
				t.Errorf("renewing ends with %v, want %v", err, tc.want)
			}
			u := &Uplink{handshake: time.Second}
			if _, err = u.upgrade(t.Context(), &closed{in: strings.NewReader(tc.in), last: tc.last}, &Hello{Name: "nas"}); ClassifyDial(err) != tc.class || !errors.Is(err, tc.want) {
				t.Errorf("the upgrade ends with %v, want %v", err, tc.want)
			}
		})
	}
	var refused *RefusedError
	said := "HTTP/1.1 403 Forbidden\r\nContent-Length: 2\r\n\r\n{}"
	if _, err := Renew(t.Context(), &closed{in: bytes.NewBufferString(said), last: io.EOF}); !errors.As(err, &refused) || refused.Status != http.StatusForbidden {
		t.Errorf("an answer that is here already: %v, want it", err)
	}
}
