package hostapitest

import (
	"context"
	"errors"
	"net"
	"net/http"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/cplieger/manade/internal/hostapi"
)

// served serves h over HTTP/2 with prior knowledge on one in-memory
// connection, the shape of the host channel, until the test ends. A
// net.Pipe is durably blocking, so the case's synctest bubble can settle.
func served(t *testing.T, h http.Handler) http.RoundTripper {
	t.Helper()
	srvConn, cliConn := net.Pipe()
	var h2c http.Protocols
	h2c.SetUnencryptedHTTP2(true)
	srv := &http.Server{Handler: h, Protocols: &h2c, ReadHeaderTimeout: time.Minute, ConnContext: hostapi.OverLink}
	ln := &oneListener{conn: srvConn, closed: make(chan struct{})}
	done := make(chan struct{})
	go func() {
		_ = srv.Serve(ln)
		close(done)
	}()
	var dialed atomic.Bool
	tr := &http.Transport{Protocols: &h2c, DialContext: func(context.Context, string, string) (net.Conn, error) {
		if dialed.Swap(true) {
			return nil, errors.New("the case's one connection was dialed already")
		}
		return cliConn, nil
	}}
	t.Cleanup(func() {
		tr.CloseIdleConnections()
		_ = srv.Close()
		<-done
	})
	return tr
}

// oneListener accepts conn once, then waits for Close.
type oneListener struct {
	conn   net.Conn
	closed chan struct{}
	mu     sync.Mutex
	once   sync.Once
}

func (l *oneListener) Accept() (net.Conn, error) {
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

func (l *oneListener) Close() error {
	l.once.Do(func() { close(l.closed) })
	return nil
}

func (*oneListener) Addr() net.Addr { return &net.UnixAddr{Name: "memory", Net: "unix"} }
