package wall

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net"
	"net/http"
	"net/netip"
	"strings"
	"testing"
	"time"
)

func TestNames(t *testing.T) {
	n := NewNames([]string{"github.com", "API.github.com."}, []string{"*.actions.githubusercontent.com", "*.com", "*"})
	for host, want := range map[string]bool{
		"github.com": true, "GitHub.COM": true, "github.com.": true, "api.github.com": true,
		"a.actions.githubusercontent.com": true, "a.b.actions.githubusercontent.com": true,
		"actions.githubusercontent.com": false, "evil-actions.githubusercontent.com": false,
		"github.com.evil.example": false, "evilgithub.com": false, "example.com": false, "": false,
		"g\u0131thub.com": false, "github.com\x00": false, "*.actions.githubusercontent.com": true,
	} {
		if got := n.Has(host); got != want {
			t.Errorf("Has(%q) = %t, want %t", host, got, want)
		}
	}
	if n.Len() != 3 {
		t.Errorf("%d names, want 3: a wildcard over a whole ending is none", n.Len())
	}
}

// gate is a running gate whose names all lead to addrs, and what it dialled.
func gate(t *testing.T, addrs []string, far func(net.Conn)) (addr string, dialled chan netip.AddrPort) {
	t.Helper()
	g := NewGate(NewNames([]string{"github.com"}, nil), slog.New(slog.DiscardHandler))
	dialled = make(chan netip.AddrPort, 8)
	g.lookup = func(context.Context, string) ([]netip.Addr, error) {
		var out []netip.Addr
		for _, a := range addrs {
			out = append(out, netip.MustParseAddr(a))
		}
		return out, nil
	}
	server, err := net.Listen("tcp4", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = server.Close() })
	go func() {
		for {
			c, err := server.Accept()
			if err != nil {
				return
			}
			go far(c)
		}
	}()
	g.dial = func(ctx context.Context, to netip.AddrPort) (net.Conn, error) {
		dialled <- to
		if to.Addr().String() == "9.9.9.9" {
			return nil, errors.New("refused")
		}
		return (&net.Dialer{}).DialContext(ctx, "tcp4", server.Addr().String())
	}
	l, err := net.Listen("tcp4", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	ended := make(chan error, 1)
	go func() { ended <- g.Serve(ctx, l) }()
	t.Cleanup(func() {
		cancel()
		if err := <-ended; err != nil {
			t.Errorf("Serve: %v", err)
		}
	})
	return l.Addr().String(), dialled
}

func ask(t *testing.T, addr, request string) (net.Conn, *http.Response, *bufio.Reader) {
	t.Helper()
	c, err := net.Dial("tcp4", addr)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = c.Close() })
	_ = c.SetDeadline(time.Now().Add(10 * time.Second))
	if _, err := io.WriteString(c, request); err != nil {
		t.Fatal(err)
	}
	br := bufio.NewReader(c)
	res, err := http.ReadResponse(br, &http.Request{Method: strings.Fields(request)[0]})
	if err != nil {
		t.Fatal(err)
	}
	return c, res, br
}

func connect(to string) string { return fmt.Sprintf("CONNECT %s HTTP/1.1\r\nHost: %s\r\n\r\n", to, to) }

func TestGate_refusesEverythingButGitHubOver443(t *testing.T) {
	addr, dialled := gate(t, []string{"140.82.121.4"}, func(c net.Conn) { _ = c.Close() })
	for _, request := range []string{
		connect("example.com:443"), connect("github.com:22"), connect("github.com:80"), connect("192.168.1.77:443"), connect("[::1]:443"),
		connect("github.com.evil.example:443"),
		"GET http://github.com/ HTTP/1.1\r\nHost: github.com\r\n\r\n",
	} {
		if _, res, _ := ask(t, addr, request); res.StatusCode != http.StatusForbidden {
			t.Errorf("%q: %s, want 403", request, res.Status)
		}
	}
	if len(dialled) != 0 {
		t.Errorf("a refused request was dialled: %v", <-dialled)
	}
}

func TestGate_doesNotFollowANameIntoTheHome(t *testing.T) {
	addr, dialled := gate(t, []string{"192.168.1.77", "127.0.0.1", "::ffff:10.0.0.1"}, func(c net.Conn) { _ = c.Close() })
	if _, res, _ := ask(t, addr, connect("github.com:443")); res.StatusCode != http.StatusBadGateway {
		t.Errorf("%s, want 502", res.Status)
	}
	if len(dialled) != 0 {
		t.Errorf("dialled %v", <-dialled)
	}
}

func TestGate_letsThrough(t *testing.T) {
	addr, dialled := gate(t, []string{"192.168.1.77", "9.9.9.9", "140.82.121.4"}, func(c net.Conn) {
		all, _ := io.ReadAll(c) // the end of the job's side arrives
		_, _ = c.Write([]byte("got " + string(all)))
		_ = c.Close()
	})
	c, res, br := ask(t, addr, connect("github.com:443")+"early ") // sent before the answer
	if res.StatusCode != http.StatusOK {
		t.Fatal(res.Status)
	}
	if _, err := io.WriteString(c, "late"); err != nil {
		t.Fatal(err)
	}
	_ = c.(*net.TCPConn).CloseWrite()
	if got, err := io.ReadAll(br); err != nil || string(got) != "got early late" {
		t.Errorf("%q, %v", got, err)
	}
	if first, second := <-dialled, <-dialled; first.String() != "9.9.9.9:443" || second.String() != "140.82.121.4:443" {
		t.Errorf("dialled %s and %s", first, second)
	}
}
