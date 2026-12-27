package host

import (
	"errors"
	"go/ast"
	"go/parser"
	"go/token"
	"io"
	"io/fs"
	"net"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/cplieger/manade/internal/connerr"
	"github.com/cplieger/manade/internal/egress"
	"github.com/cplieger/manade/internal/hostlink"
)

func socketMark(t *testing.T, c net.Conn) int {
	t.Helper()
	sc, ok := c.(syscall.Conn)
	if !ok {
		t.Fatalf("%T has no raw connection", c)
	}
	raw, err := sc.SyscallConn()
	if err != nil {
		t.Fatal(err)
	}
	var mark int
	var gerr error
	if err := raw.Control(func(fd uintptr) { mark, gerr = syscall.GetsockoptInt(int(fd), syscall.SOL_SOCKET, syscall.SO_MARK) }); err != nil {
		t.Fatal(err)
	}
	if gerr != nil {
		t.Fatal(gerr)
	}
	return mark
}

// The control plane's dialer marks a TCP socket with the mark the
// exception accepts match. Setting it needs CAP_NET_ADMIN, which the
// privileged host holds; an unprivileged run skips it.
func TestControlPlaneDialerMarksTCP(t *testing.T) {
	t.Parallel()
	ln, err := net.Listen("tcp4", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = ln.Close() })
	c, err := controlPlaneDialer().DialContext(t.Context(), "tcp", ln.Addr().String())
	if errors.Is(err, syscall.EPERM) {
		t.Skip("setting SO_MARK needs CAP_NET_ADMIN")
	}
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = c.Close() })
	if got := socketMark(t, c); got != egress.Mark {
		t.Errorf("SO_MARK = %#x, want %#x", got, egress.Mark)
	}
}

// A host on the control plane's machine talks only to a process of the
// control plane's user: any other one that serves the socket gets an empty
// connection, and the log says why.
func TestTheHostsSocketIsDialledForOneUserAlone(t *testing.T) {
	t.Parallel()
	sock := filepath.Join(t.TempDir(), "hosts.sock")
	ln, err := net.ListenUnix("unix", &net.UnixAddr{Name: sock, Net: "unix"})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = ln.Close() })
	if err := ln.SetDeadline(time.Now().Add(30 * time.Second)); err != nil {
		t.Fatal(err)
	}
	t.Run("itsUser", func(t *testing.T) {
		c, err := dialSocket(sock, os.Geteuid())(t.Context())
		if err != nil {
			t.Fatal(err)
		}
		if _, err := c.Write([]byte("hello")); err != nil {
			t.Fatal(err)
		}
		_ = c.Close()
		if got := received(t, ln); got != "hello" {
			t.Errorf("the socket's server read %q, want hello", got)
		}
	})
	t.Run("anotherUser", func(t *testing.T) {
		c, err := dialSocket(sock, os.Geteuid()+1)(t.Context())
		if !errors.Is(err, errSocketServer) || c != nil {
			t.Fatalf("dial = %v, %v; want no connection and errSocketServer", c, err)
		}
		if got := received(t, ln); got != "" {
			t.Errorf("the socket's server read %q, want nothing", got)
		}
		if got := connerr.Wrap("dialing the control plane", err).Error(); !strings.Contains(got, "not opened by user 65532") || !strings.Contains(got, "join token") {
			t.Errorf("the log's error = %q, want the user it asks for and the other way in", got)
		}
	})
	t.Run("noServer", func(t *testing.T) {
		if _, err := dialSocket(sock+"-none", os.Geteuid())(t.Context()); !errors.Is(err, syscall.ENOENT) {
			t.Errorf("dial = %v, want ENOENT", err)
		}
	})
}

// A socket host asks for SocketUID, which this test does not run as. That
// it is the control plane image's user, only hostit's
// TestControlPlaneImageSocket shows.
func TestASocketHostDialsTheImagesUser(t *testing.T) {
	if os.Geteuid() == hostlink.SocketUID {
		t.Skip("this test runs as the control plane's user")
	}
	self := selfWith(t, "", "", "")
	self.ControlPlane.Socket = filepath.Join(t.TempDir(), "hosts.sock")
	ln, err := net.Listen("unix", self.ControlPlane.Socket)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = ln.Close() })
	targets := linkOf(t, self, nil).targets()
	if len(targets) != 1 {
		t.Fatalf("targets = %q, want the socket", addrs(targets))
	}
	if _, err := targets[0].Dial(t.Context()); !errors.Is(err, errSocketServer) {
		t.Errorf("dial = %v, want errSocketServer", err)
	}
}

// received answers what the next connection to ln sends until it closes.
func received(t *testing.T, ln net.Listener) string {
	t.Helper()
	c, err := ln.Accept()
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = c.Close() }()
	if err := c.SetReadDeadline(time.Now().Add(10 * time.Second)); err != nil {
		t.Fatal(err)
	}
	got, err := io.ReadAll(c)
	if err != nil {
		t.Fatal(err)
	}
	return string(got)
}

// No production code but the control plane's dialer sets a socket mark or
// names egress.Mark outside the rules that match it, so the exception stays
// the supervisor's alone.
func TestOnlyTheControlPlaneDialerMarksASocket(t *testing.T) {
	t.Parallel()
	var found []string
	for _, root := range []string{"../../internal", "../../cmd"} {
		err := filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
			if err != nil || d.IsDir() || !strings.HasSuffix(path, ".go") || strings.HasSuffix(path, "_test.go") {
				return err
			}
			f, err := parser.ParseFile(token.NewFileSet(), path, nil, 0)
			if err != nil {
				return err
			}
			ast.Inspect(f, func(n ast.Node) bool {
				sel, ok := n.(*ast.SelectorExpr)
				if !ok {
					return true
				}
				if pkg, ok := sel.X.(*ast.Ident); ok && (sel.Sel.Name == "SO_MARK" || pkg.Name == "egress" && sel.Sel.Name == "Mark") {
					found = append(found, filepath.ToSlash(path)+": "+pkg.Name+"."+sel.Sel.Name)
				}
				return true
			})
			return nil
		})
		if err != nil {
			t.Fatal(err)
		}
	}
	want := []string{"../../internal/host/dial.go: syscall.SO_MARK", "../../internal/host/dial.go: egress.Mark"}
	if strings.Join(found, "\n") != strings.Join(want, "\n") {
		t.Errorf("marks set at:\n%s\nwant only:\n%s", strings.Join(found, "\n"), strings.Join(want, "\n"))
	}
}
