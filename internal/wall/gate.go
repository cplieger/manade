package wall

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"net"
	"net/http"
	"net/netip"
	"strings"
	"sync"
	"sync/atomic"
	"time"
)

// Names are the hosts a job without internet reaches.
type Names struct {
	full map[string]bool
	tail []string
}

// NewNames takes GitHub's own list: whole names, and names that begin with
// "*.", which stand for everything below them but not for the name itself.
func NewNames(full, wildcard []string) *Names {
	n := &Names{full: make(map[string]bool, len(full))}
	for _, name := range full {
		if name = tidy(name); name != "" && !strings.Contains(name, "*") {
			n.full[name] = true
		}
	}
	for _, name := range wildcard {
		if tail, ok := strings.CutPrefix(tidy(name), "*."); ok && strings.Contains(tail, ".") && !strings.Contains(tail, "*") {
			n.tail = append(n.tail, "."+tail)
		}
	}
	return n
}

// Len is how many names there are. A gate without any lets nobody through.
func (n *Names) Len() int { return len(n.full) + len(n.tail) }

// Has reports whether host is one of the names.
func (n *Names) Has(host string) bool {
	host = tidy(host)
	if n.full[host] {
		return true
	}
	for _, tail := range n.tail {
		if len(host) > len(tail) && strings.HasSuffix(host, tail) {
			return true
		}
	}
	return false
}

// tidy is a host name in the one form in which two are compared. A name with
// anything but plain letters, digits, dots and dashes is none.
func tidy(host string) string {
	host = strings.TrimSuffix(host, ".")
	b := []byte(host)
	for i, c := range b {
		switch {
		case c >= 'A' && c <= 'Z':
			b[i] = c + 'a' - 'A'
		case c >= 'a' && c <= 'z', c >= '0' && c <= '9', c == '.', c == '-', c == '_', c == '*':
		default:
			return ""
		}
	}
	return string(b)
}

const (
	gateWait  = 15 * time.Second // for the request, and for the connection onwards
	gateConns = 512              // open at once, over all jobs
)

// Gate is the one way out for a job without internet: an HTTPS proxy that
// connects to port 443 of the names it knows, and to nothing else. GitHub's
// runner and git use it through the ordinary proxy setting.
type Gate struct {
	names atomic.Pointer[Names]
	log   *slog.Logger
	// lookup and dial are the network, replaced in tests.
	lookup func(ctx context.Context, host string) ([]netip.Addr, error)
	dial   func(ctx context.Context, to netip.AddrPort) (net.Conn, error)
	slots  chan struct{}
}

// NewGate is a gate that lets through to names.
func NewGate(names *Names, log *slog.Logger) *Gate {
	d := &net.Dialer{}
	g := &Gate{
		log:   log,
		slots: make(chan struct{}, gateConns),
		lookup: func(ctx context.Context, host string) ([]netip.Addr, error) {
			return net.DefaultResolver.LookupNetIP(ctx, "ip4", host)
		},
		dial: func(ctx context.Context, to netip.AddrPort) (net.Conn, error) {
			return d.DialContext(ctx, "tcp4", to.String())
		},
	}
	g.names.Store(names)
	return g
}

// Use replaces the names. Connections that stand stay.
func (g *Gate) Use(names *Names) { g.names.Store(names) }

// Serve answers on l until ctx ends, then closes every connection.
func (g *Gate) Serve(ctx context.Context, l net.Listener) error {
	srv := &http.Server{
		Handler:           http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { g.serve(ctx, w, r) }),
		ReadHeaderTimeout: gateWait, IdleTimeout: gateWait, MaxHeaderBytes: 16 << 10,
		ErrorLog: slog.NewLogLogger(g.log.Handler(), slog.LevelDebug),
	}
	stop := context.AfterFunc(ctx, func() { _ = srv.Close() })
	defer stop()
	if err := srv.Serve(l); !errors.Is(err, http.ErrServerClosed) {
		return err
	}
	return nil
}

func (g *Gate) serve(ctx context.Context, w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodConnect {
		http.Error(w, "This job has no internet. Only GitHub is reached, over https.", http.StatusForbidden)
		return
	}
	host, port, err := net.SplitHostPort(r.Host)
	if err != nil || port != "443" || !g.names.Load().Has(host) {
		g.log.Info("A job without internet was refused a connection", "host", tidy(host), "port_443", port == "443")
		http.Error(w, "This job has no internet, and the address is not one of GitHub's.", http.StatusForbidden)
		return
	}
	select {
	case g.slots <- struct{}{}:
		defer func() { <-g.slots }()
	default:
		http.Error(w, "Too many connections are open.", http.StatusServiceUnavailable)
		return
	}
	out, err := g.connect(ctx, tidy(host))
	if err != nil {
		g.log.Warn("GitHub was not reached for a job without internet", "host", tidy(host), "error", err)
		http.Error(w, "GitHub was not reached.", http.StatusBadGateway)
		return
	}
	defer out.Close()
	in, early, err := http.NewResponseController(w).Hijack()
	if err != nil {
		http.Error(w, "The connection cannot be handed over.", http.StatusInternalServerError)
		return
	}
	defer in.Close()
	_ = in.SetDeadline(time.Time{})
	if _, err := io.WriteString(in, "HTTP/1.1 200 Connection established\r\n\r\n"); err != nil {
		return
	}
	join(ctx, in, early, out)
}

// connect dials the public addresses of host in turn. A name that leads into
// the home network is not followed, whoever answered it.
func (g *Gate) connect(ctx context.Context, host string) (net.Conn, error) {
	ctx, cancel := context.WithTimeout(ctx, gateWait)
	defer cancel()
	addrs, err := g.lookup(ctx, host)
	if err != nil {
		return nil, err
	}
	err = errors.New("the name has no public address")
	for _, a := range addrs {
		if !Public(a) {
			continue
		}
		var c net.Conn
		if c, err = g.dial(ctx, netip.AddrPortFrom(a.Unmap(), 443)); err == nil {
			return c, nil
		}
	}
	return nil, err
}

// join copies both ways until both have ended or ctx ends. The end of one way
// is passed on, so a side that has said everything still gets its answer.
func join(ctx context.Context, in net.Conn, early io.Reader, out net.Conn) {
	stop := context.AfterFunc(ctx, func() { _, _ = in.Close(), out.Close() })
	defer stop()
	var both sync.WaitGroup
	both.Go(func() { _, _ = io.Copy(out, early); done(out, in) })
	both.Go(func() { _, _ = io.Copy(in, out); done(in, out) })
	both.Wait()
}

// done tells to that nothing more comes. A side that cannot be told is closed
// with the other, or a copy would wait for ever.
func done(to, from net.Conn) {
	if half, ok := to.(interface{ CloseWrite() error }); ok && half.CloseWrite() == nil {
		return
	}
	_, _ = to.Close(), from.Close()
}
