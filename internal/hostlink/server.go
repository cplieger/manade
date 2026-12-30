package hostlink

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"net/http"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/cplieger/go/core/slogx"
	"github.com/cplieger/go/core/textsafe"
	"github.com/cplieger/go/core/urlform"
	"github.com/cplieger/go/httpwire"
	"github.com/cplieger/manade/internal/codes"
	"github.com/cplieger/manade/internal/config"
	"github.com/cplieger/manade/internal/connerr"
	"github.com/cplieger/manade/internal/hostapi"
)

// Link is one host's open connection, over which the control plane calls
// the host's API.
type Link struct {
	Since time.Time
	// API calls the host over this connection only, and fails once it
	// closes.
	API  *hostapi.Client
	cc   *http.ClientConn
	conn *watchedConn
	Hello
	// Version is the host's version of the host API, whose Major is this
	// control plane's.
	Version httpwire.APIVersion
}

// behind reports that the host lacks what this control plane's version added.
func (l *Link) behind() bool { return !l.Version.Serves(hostapi.Version) }

// Done is closed once the connection has closed.
func (l *Link) Done() <-chan struct{} { return l.conn.done }

// Close closes the connection; the host redials.
func (l *Link) Close() error {
	return errors.Join(l.cc.Close(), l.conn.Close())
}

// warnKeys caps the host names the warnings' limit tracks: no host count
// bounds them, and far fewer hosts ever enrol, so past it names share one
// overflow window instead of growing the map.
const warnKeys = 1024

// ServerOptions configure NewServer; the zero value admits every socket
// name and reads time.Now.
type ServerOptions struct {
	// Log is slog.Default() when nil.
	Log *slog.Logger
	// Now is the wall clock an admitted connection's deadline and the
	// replaced-connection warning's window are read on.
	Now func() time.Time
	// AdmitSocket refuses a socket host's name before its upgrade, nil to
	// admit it.
	AdmitSocket func(ctx context.Context, name string) *httpwire.Error
}

// Server is the control plane's side of the host channel: it answers the
// hosts' upgrades and holds one Link per connected host.
type Server struct {
	log   *slog.Logger
	now   func() time.Time
	admit func(ctx context.Context, name string) *httpwire.Error
	links map[string]*Link
	// warned limits, by host name, the warnings of a host that dials again
	// and again: its version is refused, or another host holds its identity.
	warned *slogx.Limited
	// conns holds, by host name, every connection a TLS handshake admitted
	// with a certificate, until it closes.
	conns map[string]map[*trackedConn]struct{}
	wg    sync.WaitGroup
	// ping and handshake are pingTimeout and handshakeTimeout, sweep is
	// sweepEvery: test seams.
	ping      time.Duration
	handshake time.Duration
	sweep     time.Duration
	mu        sync.Mutex
	// closed, under mu, is set once Serve closes every link: an upgrade
	// hijacked before then and registered after is closed at once, since
	// Serve no longer waits for it.
	closed bool
	// accepting and acceptingTLS are set while Serve's and ServeTLS's
	// accept loops run.
	accepting    atomic.Bool
	acceptingTLS atomic.Bool
}

// NewServer answers hosts' upgrades; o may be nil.
func NewServer(o *ServerOptions) *Server {
	if o == nil {
		o = &ServerOptions{}
	}
	s := &Server{
		log: cmp.Or(o.Log, slog.Default()), now: o.Now, admit: o.AdmitSocket,
		links: map[string]*Link{}, warned: slogx.NewLimited(time.Minute, warnKeys), conns: map[string]map[*trackedConn]struct{}{},
		ping: pingTimeout, handshake: handshakeTimeout, sweep: sweepEvery,
	}
	if s.now == nil {
		s.now = time.Now
	}
	s.warned.Now = s.now
	return s
}

// Link answers the open connection of the host named name.
func (s *Server) Link(name string) (*Link, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	l, ok := s.links[name]
	return l, ok
}

// Accepting reports that Serve's accept loop runs: a listener that
// failed, or one not served yet, reads false.
func (s *Server) Accepting() bool { return s.accepting.Load() }

// Serve answers the upgrades of hosts on the control plane's machine on
// ln, the hosts socket, until ctx ends, then closes ln and every host's
// connection and waits for them.
func (s *Server) Serve(ctx context.Context, ln net.Listener) error {
	return s.serve(ctx, ln, s.mux(nil), &s.accepting)
}

func (s *Server) serve(ctx context.Context, ln net.Listener, mux http.Handler, accepting *atomic.Bool) error {
	var http1 http.Protocols
	http1.SetHTTP1(true)
	srv := &http.Server{
		Handler:           mux,
		Protocols:         &http1,
		ReadHeaderTimeout: s.handshake,
		ReadTimeout:       s.handshake,
		WriteTimeout:      s.handshake,
		MaxHeaderBytes:    16 << 10,
		BaseContext:       func(net.Listener) context.Context { return ctx },
		ErrorLog:          slog.NewLogLogger(s.log.Handler(), slog.LevelWarn),
	}
	done := make(chan error, 1)
	accepting.Store(true)
	go func() {
		err := srv.Serve(ln)
		accepting.Store(false)
		done <- err
	}()
	var err error
	select {
	case serr := <-done:
		err = fmt.Errorf("hosts listener: %w", serr)
	case <-ctx.Done():
		sctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), s.handshake)
		err = srv.Shutdown(sctx)
		cancel()
		if serr := <-done; !errors.Is(serr, http.ErrServerClosed) {
			err = errors.Join(err, serr)
		}
	}
	s.closeAll()
	s.wg.Wait()
	return err
}

func (s *Server) closeAll() {
	s.mu.Lock()
	s.closed = true
	links := make([]*Link, 0, len(s.links))
	for _, l := range s.links {
		links = append(links, l)
	}
	var conns []*trackedConn
	for _, byName := range s.conns {
		for c := range byName {
			conns = append(conns, c)
		}
	}
	s.mu.Unlock()
	for _, l := range links {
		_ = l.Close()
	}
	for _, c := range conns {
		_ = c.Close()
	}
}

// CloseHost closes the host named name's Link and every connection a
// handshake admitted for it, and returns once they are closed: the close a
// pin change, a removal and a connection's deadline use.
func (s *Server) CloseHost(name string) {
	s.mu.Lock()
	l := s.links[name]
	conns := make([]*trackedConn, 0, len(s.conns[name]))
	for c := range s.conns[name] {
		conns = append(conns, c)
	}
	s.mu.Unlock()
	if l != nil {
		_ = l.Close()
	}
	for _, c := range conns {
		_ = c.Close()
	}
}

// mux routes a listener's requests: /connect, the routes more adds, and
// not_found for any other path.
func (s *Server) mux(more map[string]http.HandlerFunc) *http.ServeMux {
	m := http.NewServeMux()
	m.HandleFunc(connectPath, s.connect)
	for path, h := range more {
		m.HandleFunc(path, h)
	}
	m.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) {
		codes.Catalog.WriteError(w, r, &httpwire.Error{Code: httpwire.CodeNotFound, Message: "nothing is served at this path"})
	})
	return m
}

// connect answers a host's upgrade with 101 and opens its Link, or refuses
// it.
func (s *Server) connect(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		w.Header().Set("Allow", http.MethodPost)
		codes.Catalog.WriteError(w, r, &httpwire.Error{Code: httpwire.CodeMethodNotAllowed, Message: connectPath + " takes POST"})
		return
	}
	got := r.Header.Get("Upgrade")
	if got != protocol || !hasToken(r.Header.Values("Connection"), "upgrade") {
		if name, ok := knownName(r); ok {
			s.warned.Log(r.Context(), s.log, slog.LevelWarn, name, "link.host.version_refused",
				"host", textsafe.NewUntrusted(name), "host_speaks", clean(got, 64), "speaks", protocol, "update", behind(got))
		}
		writeVersionRefusal(w, got)
		return
	}
	version, ok := httpwire.ParseAPIVersion(r.Header.Get(headerAPI))
	if !ok || version.Major != hostapi.Version.Major {
		codes.Catalog.WriteError(w, r, &httpwire.Error{Code: httpwire.CodeBadRequest, Message: headerAPI + " names no version of " + protocol})
		return
	}
	hello, err := helloFrom(r.Header)
	if err != nil {
		codes.Catalog.WriteError(w, r, &httpwire.Error{Code: httpwire.CodeBadRequest, Message: err.Error()})
		return
	}
	if ref := s.admitName(r, hello.Name); ref != nil {
		codes.Catalog.WriteError(w, r, ref)
		return
	}
	conn, brw, err := http.NewResponseController(w).Hijack()
	if err != nil {
		s.log.Warn("link.upgrade.refused", "detail", "the connection could not be taken over", "host", textsafe.NewUntrusted(hello.Name), "error", err)
		return
	}
	link, err := s.open(r.Context(), conn, brw.Reader.Buffered(), &hello)
	if err != nil {
		_ = conn.Close()
		s.log.Warn("link.upgrade.failed", "host", textsafe.NewUntrusted(hello.Name), "error", err)
		return
	}
	link.Version = version
	s.register(link)
}

// knownName answers the name of the host behind r before its upgrade is
// judged: over TLS its certificate's, over the socket the one it gives.
func knownName(r *http.Request) (string, bool) {
	if r.TLS != nil {
		return PeerName(r.TLS)
	}
	name := r.Header.Get(headerName)
	return name, config.IsHostName(name)
}

// admitName refuses an upgrade's name: over TLS, any but the name of the
// certificate the handshake admitted, since only a socket's peer is trusted
// to name itself; over the socket, what AdmitSocket refuses.
func (s *Server) admitName(r *http.Request, name string) *httpwire.Error {
	if r.TLS == nil {
		if s.admit == nil {
			return nil
		}
		return s.admit(r.Context(), name)
	}
	certName, ok := PeerName(r.TLS)
	switch {
	case !ok:
		return CertificateRequired()
	case certName != name:
		return &httpwire.Error{Code: codes.NameMismatch, Message: "the upgrade names another host than the host's certificate"}
	}
	return nil
}

// open writes the 101 on conn and makes the client the control plane calls
// the host with. buffered counts bytes the host sent past its request.
func (s *Server) open(ctx context.Context, conn net.Conn, buffered int, hello *Hello) (*Link, error) {
	if buffered > 0 {
		return nil, errors.New("the host sent data before the upgrade's answer")
	}
	if err := conn.SetDeadline(time.Now().Add(s.handshake)); err != nil {
		return nil, connerr.Wrap("the upgrade's answer", err)
	}
	if _, err := conn.Write([]byte("HTTP/1.1 101 Switching Protocols\r\nConnection: Upgrade\r\nUpgrade: " + protocol + "\r\n\r\n")); err != nil {
		return nil, connerr.Wrap("the upgrade's answer", err)
	}
	// A hijacked connection keeps its deadlines, which would end the link in
	// the middle of a call.
	if err := conn.SetDeadline(time.Time{}); err != nil {
		return nil, connerr.Wrap("the upgrade's answer", err)
	}
	wc := &watchedConn{Conn: conn, done: make(chan struct{})}
	var h2c http.Protocols
	h2c.SetUnencryptedHTTP2(true)
	var dialed atomic.Bool
	tr := &http.Transport{
		Protocols: &h2c,
		HTTP2:     &http.HTTP2Config{SendPingTimeout: s.ping, PingTimeout: s.ping},
		// The Transport hands out the one connection once; the ClientConn
		// never dials again.
		DialContext: func(context.Context, string, string) (net.Conn, error) {
			if dialed.Swap(true) {
				return nil, errors.New("a host's link has one connection")
			}
			return wc, nil
		},
	}
	cc, err := tr.NewClientConn(context.WithoutCancel(ctx), "http", net.JoinHostPort(hello.Name, "80"))
	if err != nil {
		return nil, err
	}
	return &Link{Hello: *hello, Since: time.Now(), API: hostapi.NewClient(cc), cc: cc, conn: wc}, nil
}

// register makes l its host's Link, closing the one it replaces.
func (s *Server) register(l *Link) {
	s.mu.Lock()
	if s.closed {
		s.mu.Unlock()
		_ = l.Close()
		return
	}
	old := s.links[l.Name]
	s.links[l.Name] = l
	s.wg.Add(1)
	s.mu.Unlock()
	go s.watch(l)
	if old == nil {
		s.log.Info("link.host.connected", "host", textsafe.NewUntrusted(l.Name), "build", textsafe.NewUntrusted(l.Build), "api", l.Version.String(), "behind", l.behind(), "instance", textsafe.NewUntrusted(l.Instance), "section", textsafe.NewUntrusted(l.Section))
		return
	}
	_ = old.Close()
	s.warnReplaced(l, old)
}

// warnReplaced logs that l replaced old, once a window per host name.
func (s *Server) warnReplaced(l, old *Link) {
	s.warned.Log(context.Background(), s.log, slog.LevelWarn, l.Name,
		"link.host.replaced", "detail", "a host connected under a name that was connected already, and the newer connection stays; two hosts with one identity take turns like this",
		"host", textsafe.NewUntrusted(l.Name), "api", l.Version.String(), "behind", l.behind(), "instance", textsafe.NewUntrusted(l.Instance), "replaced_instance", textsafe.NewUntrusted(old.Instance))
}

// watch drops l once its connection closes, unless a newer one replaced it.
func (s *Server) watch(l *Link) {
	defer s.wg.Done()
	<-l.Done()
	_ = l.cc.Close()
	s.mu.Lock()
	current := s.links[l.Name] == l
	if current {
		delete(s.links, l.Name)
	}
	s.mu.Unlock()
	if current {
		s.log.Info("link.host.disconnected", "host", textsafe.NewUntrusted(l.Name), "instance", textsafe.NewUntrusted(l.Instance), "connected_for", time.Since(l.Since).Round(time.Second))
	}
}

// watchedConn closes done on its first Close, which the HTTP/2 client calls
// when the connection fails or a ping goes unanswered.
type watchedConn struct {
	net.Conn
	err  error
	done chan struct{}
	once sync.Once
}

func (c *watchedConn) Close() error {
	c.once.Do(func() {
		c.err = c.Conn.Close()
		close(c.done)
	})
	return c.err
}

// hasToken reports whether a comma-separated header holds token, in any
// ASCII case, each element trimmed of RFC 9110 §5.6.3 optional whitespace.
func hasToken(values []string, token string) bool {
	for _, v := range values {
		for f := range strings.SplitSeq(v, ",") {
			if urlform.EqualASCIIFold(strings.Trim(f, " \t"), token) {
				return true
			}
		}
	}
	return false
}
