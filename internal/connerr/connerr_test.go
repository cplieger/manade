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
		"a refused dial":               {err: refused, want: "dialing: Nothing answers at the server's address and port."},
		"a missing socket":             {err: missing, want: "dialing: The request failed: no such file or directory."},
		"no way to the machine":        {err: &net.OpError{Op: "dial", Net: "tcp", Err: os.NewSyscallError("connect", syscall.EHOSTUNREACH)}, want: "dialing: The server's machine cannot be reached over the network."},
		"a socket of somebody else":    {err: &net.OpError{Op: "dial", Net: "unix", Err: os.NewSyscallError("connect", syscall.EACCES)}, want: "dialing: This machine does not allow the connection. A security rule for the app can be the reason."},
		"no file handle left":          {err: &net.OpError{Op: "dial", Net: "tcp", Err: os.NewSyscallError("socket", syscall.EMFILE)}, want: "dialing: This machine has no room for one more connection."},
		"a call's URL":                 {err: overURL, want: "dialing: Nothing answers at the server's address and port."},
		"a certificate name":           {err: named, want: "dialing: The server's certificate is for another name."},
		"a cut answer":                 {err: io.ErrUnexpectedEOF, want: "dialing: The connection ended before the answer was complete."},
		"a closed connection":          {err: net.ErrClosed, want: "dialing: The connection ended before the answer was complete."},
		"an error of its own":          {err: fmt.Errorf("renewing: %w", own), want: "dialing: the host holds no identity"},
		"a foreign error":              {err: foreign, want: "dialing: The request failed, and the cause is not known."},
		"a malformed answer":           {err: malformed, want: "dialing: The server's answer is not valid HTTP."},
		"a step already classed":       {err: Wrap("the renewal", io.ErrUnexpectedEOF), want: "dialing: the renewal: The connection ended before the answer was complete."},
		"a cause beside its own words": {err: errors.Join(own, io.ErrUnexpectedEOF), want: "dialing: The connection ended before the answer was complete."},
		"a peer's TLS alert": {
			err:  fmt.Errorf("tls: %w", &net.OpError{Op: "remote error", Err: tls.AlertError(42)}),
			want: "dialing: The server ended the secure connection: bad certificate.",
		},
		"an alert crypto/tls has no name for": {
			err:  &net.OpError{Op: "remote error", Err: tls.AlertError(200)},
			want: "dialing: The server ended the secure connection: alert(200).",
		},
		"a remote error that is no alert": {
			err:  &net.OpError{Op: "remote error", Err: errors.New("canary 10.0.0.9")},
			want: "dialing: The secure connection to the server failed.",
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
