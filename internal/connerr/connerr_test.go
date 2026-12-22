package connerr

import (
	"bufio"
	"crypto/tls"
	"crypto/x509"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"strings"
	"syscall"
	"testing"
)

// Text answers the words Wrap and Fixed made, else the errno's, else
// nothing: never another error's own text.
func TestText(t *testing.T) {
	canary := errors.New("canary 10.0.0.9 /run/canary.sock")
	for name, tc := range map[string]struct {
		err  error
		want string
	}{
		"a classed failure": {fmt.Errorf("canary 10.0.0.9: %w", Wrap("the lookup", Fixed("no address"))), "the lookup: no address"},
		"words of its own":  {fmt.Errorf("canary 10.0.0.9: %w", Fixed("there is no saved copy")), "there is no saved copy"},
		"an errno":          {&os.PathError{Op: "open", Path: "/run/canary.sock", Err: syscall.ENOENT}, "no such file or directory"},
		"another error":     {canary, ""},
		"nil":               {nil, ""},
	} {
		t.Run(name, func(t *testing.T) {
			if got := Text(tc.err); got != tc.want {
				t.Errorf("Text = %q, want %q", got, tc.want)
			}
		})
	}
}

// A connection's failure renders as its class, never the addresses, paths,
// URLs or certificate names the error carries, and still unwraps to them.
func TestWrapNamesNoAddress(t *testing.T) {
	addr := "10.0.0.9:7464"
	refused := &net.OpError{Op: "dial", Net: "tcp", Addr: &net.TCPAddr{IP: net.IPv4(10, 0, 0, 9), Port: 7464}, Err: os.NewSyscallError("connect", syscall.ECONNREFUSED)}
	overURL := &url.Error{Op: "Get", URL: "http://" + addr + "/canary?canary=1", Err: refused}
	missing := &net.OpError{Op: "dial", Net: "unix", Addr: &net.UnixAddr{Name: "/run/canary.sock", Net: "unix"}, Err: os.NewSyscallError("connect", syscall.ENOENT)}
	named := x509.HostnameError{Certificate: &x509.Certificate{DNSNames: []string{"canary.lan"}}, Host: "canary.lan"}
	own := Fixed("the host holds no identity")
	foreign := errors.New("canary words of another package")
	answer, malformed := http.ReadResponse(bufio.NewReader(strings.NewReader("canary-line-10.0.0.9\r\n\r\n")), nil)
	if answer != nil {
		_ = answer.Body.Close()
	}
	for name, tc := range map[string]struct {
		err  error
		want string
	}{
		"a refused dial":               {err: refused, want: "dialing: the connection was refused"},
		"a missing socket":             {err: missing, want: "dialing: no such file or directory"},
		"a call's URL":                 {err: overURL, want: "dialing: the connection was refused"},
		"a certificate name":           {err: named, want: "dialing: the TLS handshake failed"},
		"a cut answer":                 {err: io.ErrUnexpectedEOF, want: "dialing: the connection was reset"},
		"a closed connection":          {err: net.ErrClosed, want: "dialing: the connection closed"},
		"an error of its own":          {err: fmt.Errorf("renewing: %w", own), want: "dialing: the host holds no identity"},
		"a foreign error":              {err: foreign, want: "dialing: transport failure"},
		"a malformed answer":           {err: malformed, want: "dialing: transport failure"},
		"a step already classed":       {err: Wrap("the renewal", io.ErrUnexpectedEOF), want: "dialing: the renewal: the connection was reset"},
		"a cause beside its own words": {err: errors.Join(own, io.ErrUnexpectedEOF), want: "dialing: the connection was reset"},
		"a peer's TLS alert": {
			err:  fmt.Errorf("tls: %w", &net.OpError{Op: "remote error", Err: tls.AlertError(42)}),
			want: "dialing: remote error: tls: bad certificate",
		},
		"an alert crypto/tls has no name for": {
			err:  &net.OpError{Op: "remote error", Err: tls.AlertError(200)},
			want: "dialing: remote error: tls: alert(200)",
		},
		"a remote error that is no alert": {
			err:  &net.OpError{Op: "remote error", Err: errors.New("canary 10.0.0.9")},
			want: "dialing: the TLS handshake failed",
		},
	} {
		t.Run(name, func(t *testing.T) {
			got := Wrap("dialing", tc.err)
			if got.Error() != tc.want {
				t.Errorf("Wrap = %q, want %q", got, tc.want)
			}
			if strings.Contains(got.Error(), "canary") || strings.Contains(got.Error(), addr) {
				t.Errorf("Wrap = %q names what the error carried", got)
			}
			if !errors.Is(got, tc.err) {
				t.Error("Wrap does not unwrap to the error")
			}
		})
	}
	if Wrap("dialing", nil) != nil {
		t.Error("Wrap of nil is not nil")
	}
}

// flipError answers an alert's text at its first Error and a canary after,
// as no real error does, so a second read of a remote error shows.
type flipError struct{ reads int }

func (f *flipError) Error() string {
	f.reads++
	if f.reads == 1 {
		return tls.AlertError(42).Error()
	}
	return "canary 10.0.0.9"
}

// A peer's TLS alert renders as the text Wrap checked against crypto/tls's
// alerts, read once.
func TestWrapReadsARemoteErrorOnce(t *testing.T) {
	err := &net.OpError{Op: "remote error", Err: &flipError{}}
	if got := Wrap("dialing", err).Error(); got != "dialing: remote error: tls: bad certificate" {
		t.Errorf("Wrap = %q, want the alert text it checked", got)
	}
}
