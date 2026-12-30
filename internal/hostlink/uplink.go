package hostlink

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"maps"
	"net"
	"net/http"
	"sync"
	"sync/atomic"
	"time"

	"github.com/cplieger/go/core/urlform"
	"github.com/cplieger/go/httpclient/v2"
	"github.com/cplieger/manade/internal/connerr"
	"github.com/cplieger/manade/internal/hostapi"
)

// The host's redial backoff: minBackoff doubling to maxBackoff, back to
// minBackoff after a connection that lasted resetAfter.
const (
	minBackoff = time.Second
	maxBackoff = 30 * time.Second
	resetAfter = time.Minute
)

// backoff is the wait before each redial.
type backoff struct {
	min, max, reset time.Duration
	next            time.Duration
}

// after answers the wait before the next dial, given how long the last
// connection lasted (zero for none).
func (b *backoff) after(lasted time.Duration) time.Duration {
	if b.next == 0 || lasted >= b.reset {
		b.next = b.min
	}
	d := b.next
	b.next = min(b.next*2, b.max)
	return d
}

// Target is one address a host dials.
type Target struct {
	// Dial opens a connection to the control plane at Addr, bounding its
	// own steps: a TLS target's renewal runs inside it, before the upgrade.
	Dial func(ctx context.Context) (net.Conn, error)
	// Addr names the target in the uplink's state: the socket's path or
	// host:port.
	Addr string
}

// One answers the one target dial at addr, every redial's.
func One(addr string, dial func(ctx context.Context) (net.Conn, error)) func() []Target {
	return func() []Target { return []Target{{Addr: addr, Dial: dial}} }
}

// UplinkOptions are what a host's side of the channel runs with.
type UplinkOptions struct {
	// Targets answers what each redial tries, in order, until one
	// upgrades; it is read again at every redial.
	Targets func() []Target
	// Upgraded, when set, is told the target an upgrade went over, before
	// the host API is served on it.
	Upgraded func(Target)
	// Hello is called before each upgrade, so each names the section the
	// host holds at that moment.
	Hello func() Hello
	// Handler is the host API, served on each connection.
	Handler http.Handler
	Log     *slog.Logger
}

// UplinkState is the host's channel as its status reports it.
type UplinkState struct {
	// Err is the last dial failure, refusal or close; a *RefusedError for a
	// refusal.
	Err error
	// Failures holds each target's last failure since an upgrade over it,
	// by its Addr.
	Failures map[string]Failure
	// Over is the Addr of the target the host is connected over, empty
	// while it is not.
	Over string
}

// Connected reports an open connection.
func (s UplinkState) Connected() bool { return s.Over != "" }

// Failure is one target's last failure.
type Failure struct {
	At  time.Time
	Err error
}

// Uplink is a host's side of the channel: it dials the control plane, keeps
// one connection open and redials after any close.
type Uplink struct {
	opts *UplinkOptions
	// cur is the open connection, which Reconnect closes; kick cuts a
	// redial's wait.
	cur   atomic.Pointer[net.Conn]
	kick  chan struct{}
	state atomic.Pointer[UplinkState]
	// ping, handshake and wait are pingTimeout, handshakeTimeout and the
	// redial backoff, test seams.
	ping      time.Duration
	handshake time.Duration
	wait      backoff
	// mu serialises the state's writers, which copy Failures.
	mu sync.Mutex
}

// NewUplink makes a host's side of the channel; Run runs it.
func NewUplink(o *UplinkOptions) *Uplink {
	if o.Log == nil {
		o.Log = slog.Default()
	}
	u := &Uplink{opts: o, kick: make(chan struct{}, 1), ping: pingTimeout, handshake: handshakeTimeout, wait: backoff{min: minBackoff, max: maxBackoff, reset: resetAfter}}
	u.state.Store(&UplinkState{})
	return u
}

// State answers the channel's state now.
func (u *Uplink) State() UplinkState { return *u.state.Load() }

// Reconnect closes the open connection, if any, or cuts the wait before
// the next redial, so the uplink dials again at once.
func (u *Uplink) Reconnect() {
	select {
	case u.kick <- struct{}{}:
	default:
	}
	if c := u.cur.Load(); c != nil {
		_ = (*c).Close()
	}
}

// Run keeps the channel open until ctx ends, then closes it and returns once
// its server has stopped.
func (u *Uplink) Run(ctx context.Context) {
	for {
		lasted, err := u.connect(ctx)
		if ctx.Err() != nil {
			return
		}
		u.update(func(st *UplinkState) { st.Err, st.Over = err, "" })
		wait := u.wait.after(lasted)
		if refused, ok := errors.AsType[*RefusedError](err); ok {
			u.opts.Log.Warn("The control plane refused the host's connection; the host dials again", "code", refused.Code, "error", err, "wait", wait)
		} else if lasted > 0 {
			u.opts.Log.Info("The host's connection to the control plane closed; the host dials again", "error", err, "connected_for", lasted.Round(time.Second), "wait", wait)
		} else {
			u.opts.Log.Warn("The host could not reach the control plane; it dials again", "error", err, "cause", httpclient.CauseOf(err), "wait", wait)
		}
		t := time.NewTimer(wait)
		select {
		case <-ctx.Done():
			t.Stop()
			return
		case <-t.C:
		case <-u.kick:
			t.Stop()
		}
	}
}

// update changes a copy of the state, so a reader never sees Failures
// change under it.
func (u *Uplink) update(change func(st *UplinkState)) {
	u.mu.Lock()
	defer u.mu.Unlock()
	st := *u.state.Load()
	st.Failures = maps.Clone(st.Failures)
	change(&st)
	u.state.Store(&st)
}

// errClosed is a connection that ended: the control plane closed it, or a
// ping went unanswered.
var errClosed = errors.New("the connection to the control plane closed")

// errNoTarget is a redial with nothing to dial.
var errNoTarget = errors.New("the host holds no address to dial")

// connect tries each target in order until one upgrades, then serves that
// connection until it closes, answering how long it was connected; a
// redial with every target failing answers the last one's error.
func (u *Uplink) connect(ctx context.Context) (time.Duration, error) {
	select {
	case <-u.kick: // the dial it asks for starts now
	default:
	}
	err := errNoTarget
	for _, t := range u.opts.Targets() {
		var conn net.Conn
		var br *bufio.Reader
		var hello Hello
		if conn, br, hello, err = u.open(ctx, t); err != nil {
			u.update(func(st *UplinkState) {
				if st.Failures == nil {
					st.Failures = map[string]Failure{}
				}
				st.Failures[t.Addr] = Failure{At: time.Now(), Err: err}
			})
			if ctx.Err() != nil {
				return 0, err
			}
			continue
		}
		if u.opts.Upgraded != nil {
			u.opts.Upgraded(t)
		}
		since := time.Now()
		u.cur.Store(&conn)
		// A Reconnect since the drain found no connection to close; its kick
		// stays for Run's wait.
		if len(u.kick) > 0 {
			_ = conn.Close()
		}
		u.update(func(st *UplinkState) { st.Err, st.Over = nil, t.Addr; delete(st.Failures, t.Addr) })
		u.opts.Log.Info("The host is connected to the control plane", "section", hello.Section)
		u.serve(ctx, &bufferedConn{Conn: conn, r: br})
		u.cur.Store(nil)
		return time.Since(since), errClosed
	}
	return 0, err
}

// open dials t and upgrades the connection, answering it, the reader past
// its 101, and the Hello the upgrade sent.
func (u *Uplink) open(ctx context.Context, t Target) (net.Conn, *bufio.Reader, Hello, error) {
	conn, err := t.Dial(ctx)
	if err != nil {
		return nil, nil, Hello{}, connerr.Wrap("dialing the control plane", err)
	}
	hello := u.opts.Hello()
	br, err := u.upgrade(ctx, conn, &hello)
	if err != nil {
		_ = conn.Close()
		return nil, nil, Hello{}, err
	}
	return conn, br, hello, nil
}

// upgrade sends the upgrade request and reads its answer, answering the
// reader past the 101, which may already hold the control plane's first
// HTTP/2 frames.
func (u *Uplink) upgrade(ctx context.Context, conn net.Conn, hello *Hello) (*bufio.Reader, error) {
	if err := conn.SetDeadline(time.Now().Add(u.handshake)); err != nil {
		return nil, err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, "http://manade"+connectPath, http.NoBody)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Connection", "Upgrade")
	req.Header.Set("Upgrade", protocol)
	req.Header.Set(headerAPI, hostapi.Version.String())
	hello.header(req.Header)
	if werr := req.Write(conn); werr != nil {
		return nil, connerr.Wrap("the upgrade request", werr)
	}
	br := bufio.NewReader(conn)
	resp, err := http.ReadResponse(br, req)
	if err != nil {
		return nil, connerr.Wrap("the upgrade's answer", err)
	}
	if resp.StatusCode != http.StatusSwitchingProtocols {
		body, _ := io.ReadAll(io.LimitReader(resp.Body, refusalLimit))
		_ = resp.Body.Close()
		return nil, refusedFrom(resp.StatusCode, body)
	}
	if !urlform.EqualASCIIFold(resp.Header.Get("Upgrade"), protocol) {
		return nil, fmt.Errorf("the control plane switched to another protocol than %s", protocol)
	}
	if err := conn.SetDeadline(time.Time{}); err != nil {
		return nil, err
	}
	return br, nil
}

// serve answers the host API on conn until it closes or ctx ends.
func (u *Uplink) serve(ctx context.Context, conn *bufferedConn) {
	ln := newOneConn(conn)
	var h2c http.Protocols
	h2c.SetUnencryptedHTTP2(true)
	// No ReadTimeout or IdleTimeout: an HTTP/2 server's idle timeout falls
	// back to ReadTimeout and would close the channel between calls. The
	// host API bounds each request itself. ReadHeaderTimeout bounds the wait
	// for the control plane's preface, the one read net/http times before
	// HTTP/2 takes the connection.
	srv := &http.Server{
		Handler:           u.opts.Handler,
		Protocols:         &h2c,
		HTTP2:             &http.HTTP2Config{SendPingTimeout: u.ping, PingTimeout: u.ping},
		ReadHeaderTimeout: u.handshake,
		MaxHeaderBytes:    16 << 10,
		BaseContext:       func(net.Listener) context.Context { return ctx },
		ConnContext:       hostapi.OverLink,
		ErrorLog:          slog.NewLogLogger(u.opts.Log.Handler(), slog.LevelWarn),
	}
	done := make(chan struct{})
	go func() {
		_ = srv.Serve(ln)
		close(done)
	}()
	select {
	case <-ln.closed:
	case <-ctx.Done():
	}
	_ = srv.Close()
	_ = conn.Close()
	<-done
}

// bufferedConn reads first what the upgrade's reader holds.
type bufferedConn struct {
	net.Conn
	r *bufio.Reader
}

func (c *bufferedConn) Read(p []byte) (int, error) { return c.r.Read(p) }

// oneConn is a listener that accepts one connection and closes once that
// connection closes, which ends the server's Serve.
type oneConn struct {
	conn   net.Conn
	closed chan struct{}
	mu     sync.Mutex
	once   sync.Once
}

func newOneConn(c net.Conn) *oneConn {
	l := &oneConn{closed: make(chan struct{})}
	l.conn = &closingConn{Conn: c, l: l}
	return l
}

func (l *oneConn) Accept() (net.Conn, error) {
	l.mu.Lock()
	c := l.conn
	l.conn = nil
	l.mu.Unlock()
	if c != nil {
		return c, nil
	}
	<-l.closed
	return nil, net.ErrClosed
}

func (l *oneConn) Close() error {
	l.once.Do(func() { close(l.closed) })
	return nil
}

func (*oneConn) Addr() net.Addr { return linkAddr{} }

// closingConn closes its listener when the server closes it.
type closingConn struct {
	net.Conn
	l *oneConn
}

func (c *closingConn) Close() error {
	err := c.Conn.Close()
	_ = c.l.Close()
	return err
}

type linkAddr struct{}

func (linkAddr) Network() string { return "hostlink" }
func (linkAddr) String() string  { return "control plane" }
