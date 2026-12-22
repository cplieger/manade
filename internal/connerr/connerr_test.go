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
	"path/filepath"
	"strings"
	"testing"
)

// A connection's failure renders as its class, never the addresses, paths,
// URLs or certificate names the error carries, and still unwraps to them.
func TestWrapNamesNoAddress(t *testing.T) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	addr := ln.Addr().String()
	_ = ln.Close()
	var d net.Dialer
	_, refused := d.DialContext(t.Context(), "tcp", addr)
	_, missing := d.DialContext(t.Context(), "unix", filepath.Join(t.TempDir(), "canary.sock"))
	resp, overURL := (&http.Client{}).Get("http://" + addr + "/canary?canary=1")
	if resp != nil {
		_ = resp.Body.Close()
	}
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
