package hostlink

import (
	"context"
	"crypto/tls"
	"crypto/x509"
	"errors"
	"net"
	"net/http"
	"sync"
	"syscall"
	"time"

	"github.com/cplieger/go/httpwire"
	"github.com/cplieger/go/textsafe"
	"github.com/cplieger/manade/internal/codes"
	"github.com/cplieger/manade/internal/connerr"
)

// sweepEvery is how often the wall clock is compared with every admitted
// connection's deadline, the interval of the channel's pings: a Go timer
// counts on the monotonic clock, so a wall-clock step moves no timer.
const sweepEvery = 10 * time.Second

// Admission is the TLS host listener's check of each host, the
// enrolment's.
type Admission interface {
	// TLSConfig is every handshake's server configuration.
	TLSConfig() *tls.Config
	// Admit runs once a handshake that presented cert has passed: under the
	// host's lock it checks the pin again, records cert as the certificate
	// last presented and calls register. An error refuses the connection,
	// which is closed.
	Admit(ctx context.Context, cert *x509.Certificate, register func()) error
	// ServeEnrol answers EnrolPath, the one route a connection with no
	// certificate reaches; ServeRenew answers RenewPath.
	ServeEnrol(w http.ResponseWriter, r *http.Request)
	ServeRenew(w http.ResponseWriter, r *http.Request)
	// Ready is closed once the pool CA opens; the accept loop waits for it.
	Ready() <-chan struct{}
}

// CertName answers the host a certificate names, false unless it names
// exactly one.
func CertName(cert *x509.Certificate) (string, bool) {
	if len(cert.DNSNames) != 1 {
		return "", false
	}
	return cert.DNSNames[0], true
}

// PeerName answers the host the certificate a handshake admitted names,
// false when it presented none.
func PeerName(cs *tls.ConnectionState) (string, bool) {
	if cs == nil || len(cs.PeerCertificates) == 0 {
		return "", false
	}
	return CertName(cs.PeerCertificates[0])
}

// CertificateRequired is the refusal of a route a connection with no
// certificate may not reach.
func CertificateRequired() *httpwire.Error {
	return &httpwire.Error{Code: codes.CertificateRequired, Message: "this route needs the host's certificate; a host with none may only enrol"}
}

// AcceptingTLS reports that ServeTLS's accept loop runs.
func (s *Server) AcceptingTLS() bool { return s.acceptingTLS.Load() }

// ServeTLS answers hosts on other machines on ln, a TCP listener: their
// enrolments, renewals and upgrades, each connection admitted by a. It
// accepts nothing until a is Ready, and from then until ctx ends; then it
// closes ln and every host's connection and waits for them.
func (s *Server) ServeTLS(ctx context.Context, ln net.Listener, a Admission) error {
	select {
	case <-a.Ready():
	case <-ctx.Done():
		return ln.Close()
	}
	mux := s.mux(map[string]http.HandlerFunc{EnrolPath: a.ServeEnrol, RenewPath: a.ServeRenew})
	// The admit loop accepts as soon as it exists, so the flag is set
	// first: a handshake never completes while AcceptingTLS reads false.
	s.acceptingTLS.Store(true)
	al := newAdmitListener(ctx, ln, s, a)
	sctx, stop := context.WithCancel(ctx)
	defer stop()
	go s.sweepDeadlines(sctx)
	return s.serve(ctx, al, mux, &s.acceptingTLS)
}

// sweepDeadlines closes each admitted connection whose deadline the wall
// clock has passed, whichever way the clock stepped since its timer was
// armed.
func (s *Server) sweepDeadlines(ctx context.Context) {
	t := time.NewTicker(s.sweep)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		}
		now := s.now()
		var due []*trackedConn
		s.mu.Lock()
		for _, byName := range s.conns {
			for c := range byName {
				if !now.Before(c.deadline) {
					due = append(due, c)
				}
			}
		}
		s.mu.Unlock()
		for _, c := range due {
			c.expire()
		}
	}
}

// admitListener hands the HTTP server only connections whose handshake and
// admission passed; each runs on its own goroutine, so a slow handshake
// holds no other.
type admitListener struct {
	net.Listener
	s     *Server
	a     Admission
	cfg   *tls.Config
	ready chan net.Conn
	done  chan struct{}
	err   error
	once  sync.Once
}

func newAdmitListener(ctx context.Context, ln net.Listener, s *Server, a Admission) *admitListener {
	l := &admitListener{Listener: ln, s: s, a: a, cfg: a.TLSConfig(), ready: make(chan net.Conn), done: make(chan struct{})}
	go l.loop(ctx)
	return l
}

// loop accepts until the listener closes. Any other accept failure (out of
// file descriptors, an aborted connection) passes, so it is retried after a
// pause that doubles up to a second, as net/http's own accept loop does.
func (l *admitListener) loop(ctx context.Context) {
	var pause time.Duration
	for {
		raw, err := l.Listener.Accept()
		switch {
		case errors.Is(err, net.ErrClosed):
			l.stop(err)
			return
		case err != nil:
			pause = min(max(2*pause, 5*time.Millisecond), time.Second)
			l.s.log.Warn("The TLS host listener could not accept a connection; it tries again", "cause", acceptCause(err))
			t := time.NewTimer(pause)
			select {
			case <-t.C:
			case <-l.done:
				t.Stop()
				return
			case <-ctx.Done():
				t.Stop()
				l.stop(ctx.Err())
				return
			}
			continue
		}
		pause = 0
		go l.admit(ctx, raw)
	}
}

func (l *admitListener) stop(err error) {
	l.once.Do(func() {
		l.err = err
		close(l.done)
	})
}

func (l *admitListener) admit(ctx context.Context, raw net.Conn) {
	tc := &trackedConn{Conn: raw, s: l.s}
	c := tls.Server(tc, l.cfg)
	hctx, cancel := context.WithTimeout(ctx, l.s.handshake)
	err := c.HandshakeContext(hctx)
	cancel()
	if err != nil {
		_ = c.Close()
		l.s.log.Debug("A host's TLS handshake failed", "remote", raw.RemoteAddr().String(), "error", connerr.Wrap("the handshake", err))
		return
	}
	cs := c.ConnectionState()
	if len(cs.PeerCertificates) > 0 {
		cert := cs.PeerCertificates[0]
		name, ok := CertName(cert)
		if ok {
			err = l.a.Admit(ctx, cert, func() { l.s.track(tc, name, cert.NotAfter) })
		} else {
			err = errors.New("the certificate does not name one host")
		}
		if err != nil {
			_ = c.Close()
			l.s.log.Info("A host's connection was refused after its handshake", "host", textsafe.NewUntrusted(name), "error", err)
			return
		}
	}
	select {
	case l.ready <- c:
	case <-l.done:
		_ = c.Close()
	}
}

func (l *admitListener) Accept() (net.Conn, error) {
	select {
	case c := <-l.ready:
		return c, nil
	case <-l.done:
		return nil, l.err
	}
}

func (l *admitListener) Close() error {
	l.stop(net.ErrClosed)
	return l.Listener.Close()
}

// trackedConn is an admitted connection's transport, registered under its
// host until it closes, and closed at its deadline: the NotAfter of the
// certificate its own handshake presented.
type trackedConn struct {
	net.Conn
	deadline time.Time
	s        *Server
	// timer, under s.mu, is nil until the connection is registered.
	timer *time.Timer
	err   error
	name  string
	once  sync.Once
	// gone, under s.mu, is set by Close: a timer firing after it re-arms
	// nothing.
	gone bool
}

// track registers c under name with its deadline and arms its timer.
func (s *Server) track(c *trackedConn, name string, deadline time.Time) {
	s.mu.Lock()
	closed := s.closed
	if !closed {
		c.name, c.deadline = name, deadline
		if s.conns[name] == nil {
			s.conns[name] = map[*trackedConn]struct{}{}
		}
		s.conns[name][c] = struct{}{}
		c.armLocked()
	}
	s.mu.Unlock()
	if closed {
		_ = c.Close()
	}
}

func (c *trackedConn) armLocked() {
	if !c.gone {
		c.timer = time.AfterFunc(c.deadline.Sub(c.s.now()), c.expire)
	}
}

// expire closes c once the wall clock reads its deadline; a timer that
// fires early, the clock having stepped back, re-arms for the remainder.
func (c *trackedConn) expire() {
	c.s.mu.Lock()
	gone, early := c.gone, c.s.now().Before(c.deadline)
	if early {
		c.armLocked()
	}
	c.s.mu.Unlock()
	if gone || early {
		return
	}
	_ = c.Close()
	c.s.log.Info("A host's connection was closed at the expiry of the certificate it presented", "host", textsafe.NewUntrusted(c.name), "not_after", c.deadline)
}

func (c *trackedConn) Close() error {
	c.once.Do(func() {
		c.s.mu.Lock()
		c.gone = true
		if c.timer != nil {
			c.timer.Stop()
		}
		if byName := c.s.conns[c.name]; byName != nil {
			delete(byName, c)
			if len(byName) == 0 {
				delete(c.s.conns, c.name)
			}
		}
		c.s.mu.Unlock()
		c.err = c.Conn.Close()
	})
	return c.err
}

// acceptCause names an accept failure by its system error alone: the
// error's own text carries the listener's address.
func acceptCause(err error) string {
	if errno, ok := errors.AsType[syscall.Errno](err); ok {
		return errno.Error()
	}
	return "the accept failed"
}
