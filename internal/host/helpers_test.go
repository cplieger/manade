package host

import (
	"context"
	"net"
	"net/netip"
	"os"
	"path/filepath"
	"sync"
	"testing"
	"time"

	"github.com/cplieger/manade/internal/config"
	"github.com/cplieger/manade/internal/host/platform"
)

// tree writes files, each path absolute under the answered Root.
func tree(t *testing.T, files map[string]string) platform.Root {
	t.Helper()
	dir := t.TempDir()
	for p, body := range files {
		writeAt(t, platform.Root(dir), p, body)
	}
	return platform.Root(dir)
}

func writeAt(t *testing.T, r platform.Root, p, body string) {
	t.Helper()
	full := r.Path(p)
	if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(full, []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
}

func readAt(t *testing.T, r platform.Root, p string) string {
	t.Helper()
	b, err := os.ReadFile(r.Path(p))
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

func pfx(s string) netip.Prefix { return netip.MustParsePrefix(s) }

// section answers the section n's posture holds, which during a rebuild is
// the one being built.
func (n *hostNet) section() *config.Host { return n.posture.Load().host.Load() }

// section is an internet host named "lan" with the default resolvers and
// the given allow entries.
func section(allow ...string) *config.Host {
	h := &config.Host{Name: "lan", DNS: config.DefaultDNS, Egress: config.Egress{Internet: true}}
	for _, a := range allow {
		h.Egress.Allow = append(h.Egress.Allow, config.Allow{
			To:       config.Destination{Prefix: pfx(a)},
			Protocol: config.ProtocolTCP,
			Ports:    []config.PortRange{{First: 5432, Last: 5432}},
		})
	}
	return h
}

// idleConn is a DNS listener that never receives: its reads block on a
// channel, which a synctest bubble counts as durably blocked, until Close
// or fail ends them.
type idleConn struct {
	err    error
	closed chan struct{}
	once   sync.Once
}

func newIdleConn() *idleConn { return &idleConn{closed: make(chan struct{})} }

func (c *idleConn) end(err error) {
	c.once.Do(func() {
		c.err = err
		close(c.closed)
	})
}

func (c *idleConn) wait() error {
	<-c.closed
	return c.err
}

// isClosed reports whether something closed or failed the listener.
func (c *idleConn) isClosed() bool {
	select {
	case <-c.closed:
		return true
	default:
		return false
	}
}

func (c *idleConn) ReadFrom([]byte) (int, net.Addr, error)  { return 0, nil, c.wait() }
func (*idleConn) WriteTo(b []byte, _ net.Addr) (int, error) { return len(b), nil }
func (c *idleConn) Accept() (net.Conn, error)               { return nil, c.wait() }
func (c *idleConn) Close() error                            { c.end(net.ErrClosed); return nil }
func (c *idleConn) LocalAddr() net.Addr                     { return c.Addr() }
func (*idleConn) Addr() net.Addr                            { return &net.UDPAddr{IP: net.IPv4(127, 0, 0, 1), Port: 53} }
func (*idleConn) SetDeadline(time.Time) error               { return nil }
func (*idleConn) SetReadDeadline(time.Time) error           { return nil }
func (*idleConn) SetWriteDeadline(time.Time) error          { return nil }

// fakeUpstream serves DNS over UDP on loopback, answering each A query with
// a and every other query with no records, and answers its address.
func fakeUpstream(t *testing.T, a netip.Addr) netip.AddrPort {
	t.Helper()
	pc, err := net.ListenPacket("udp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = pc.Close() })
	go func() {
		buf := make([]byte, 512)
		for {
			n, from, err := pc.ReadFrom(buf)
			if err != nil {
				return
			}
			if resp := answerA(buf[:n], a); resp != nil {
				_, _ = pc.WriteTo(resp, from)
			}
		}
	}()
	return pc.LocalAddr().(*net.UDPAddr).AddrPort()
}

// answerA answers query q (RFC 1035 §4.1) with a for type A, nil for a
// message too short to hold one question.
func answerA(q []byte, a netip.Addr) []byte {
	end := 12
	for end < len(q) && q[end] != 0 {
		end += int(q[end]) + 1
	}
	end += 5
	if end > len(q) {
		return nil
	}
	isA := q[end-4] == 0 && q[end-3] == 1
	resp := append([]byte{q[0], q[1], 0x81, 0x80, 0, 1, 0, 0, 0, 0, 0, 0}, q[12:end]...)
	if isA {
		resp[7] = 1
		ip := a.As4()
		resp = append(resp, 0xc0, 12, 0, 1, 0, 1, 0, 0, 0, 60, 0, 4)
		resp = append(resp, ip[:]...)
	}
	return resp
}

// jobResolver resolves through the DNS server at addr, as a job's embedded
// resolver forwards to the one its container started with.
func jobResolver(addr string) *net.Resolver {
	return &net.Resolver{PreferGo: true, Dial: func(ctx context.Context, _, _ string) (net.Conn, error) {
		var d net.Dialer
		return d.DialContext(ctx, "udp", addr)
	}}
}
