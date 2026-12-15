package hostlink

import (
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"errors"
	"io"
	"math/big"
	"net"
	"net/http"
	"os"
	"strings"
	"sync"
	"syscall"
	"testing"
	"time"

	"github.com/cplieger/go/httpwire"
)

var tlsT0 = time.Date(2026, 11, 18, 10, 0, 0, 0, time.UTC)

// wallClock is a settable wall clock.
type wallClock struct {
	t  time.Time
	mu sync.Mutex
}

func (c *wallClock) Now() time.Time {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.t
}

func (c *wallClock) Set(t time.Time) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.t = t
}

// admission is a test CA admitting every host but those refused names.
type admission struct {
	caKey  *ecdsa.PrivateKey
	ca     *x509.Certificate
	server tls.Certificate
	ready  chan struct{}
	// refused names the hosts Admit refuses.
	refused map[string]bool
	mu      sync.Mutex
}

var _ Admission = (*admission)(nil)

func newAdmission(t *testing.T) *admission {
	t.Helper()
	key := ecKey(t)
	tmpl := &x509.Certificate{
		SerialNumber: big.NewInt(1), Subject: pkix.Name{CommonName: "test CA"},
		NotBefore: tlsT0.AddDate(-1, 0, 0), NotAfter: tlsT0.AddDate(5, 0, 0),
		KeyUsage: x509.KeyUsageCertSign, BasicConstraintsValid: true, IsCA: true,
	}
	der, err := x509.CreateCertificate(rand.Reader, tmpl, tmpl, key.Public(), key)
	if err != nil {
		t.Fatal(err)
	}
	ca, err := x509.ParseCertificate(der)
	if err != nil {
		t.Fatal(err)
	}
	a := &admission{caKey: key, ca: ca, ready: make(chan struct{}), refused: map[string]bool{}}
	sk := ecKey(t)
	leaf := a.issue(t, ControlPlaneName, sk, tlsT0.AddDate(1, 0, 0), x509.ExtKeyUsageServerAuth)
	a.server = tls.Certificate{Certificate: [][]byte{leaf.Raw}, PrivateKey: sk, Leaf: leaf}
	return a
}

func ecKey(t *testing.T) *ecdsa.PrivateKey {
	t.Helper()
	k, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	return k
}

func (a *admission) issue(t *testing.T, name string, key *ecdsa.PrivateKey, notAfter time.Time, usage x509.ExtKeyUsage) *x509.Certificate {
	t.Helper()
	serial, _ := rand.Int(rand.Reader, big.NewInt(1<<62))
	der, err := x509.CreateCertificate(rand.Reader, &x509.Certificate{
		SerialNumber: serial, Subject: pkix.Name{CommonName: name}, DNSNames: []string{name},
		NotBefore: tlsT0.Add(-time.Hour), NotAfter: notAfter,
		KeyUsage: x509.KeyUsageDigitalSignature, ExtKeyUsage: []x509.ExtKeyUsage{usage},
	}, a.ca, key.Public(), a.caKey)
	if err != nil {
		t.Fatal(err)
	}
	c, err := x509.ParseCertificate(der)
	if err != nil {
		t.Fatal(err)
	}
	return c
}

func (a *admission) TLSConfig() *tls.Config {
	pool := x509.NewCertPool()
	pool.AddCert(a.ca)
	return &tls.Config{
		Certificates: []tls.Certificate{a.server}, ClientAuth: tls.VerifyClientCertIfGiven, ClientCAs: pool,
		Time: func() time.Time { return tlsT0 },
	}
}

func (a *admission) Admit(_ context.Context, cert *x509.Certificate, register func()) error {
	a.mu.Lock()
	refused := a.refused[cert.DNSNames[0]]
	a.mu.Unlock()
	if refused {
		return errors.New("not pinned")
	}
	register()
	return nil
}

func (*admission) ServeEnrol(w http.ResponseWriter, _ *http.Request) {
	_, _ = io.WriteString(w, "enrol")
}

func (*admission) ServeRenew(w http.ResponseWriter, _ *http.Request) {
	_, _ = io.WriteString(w, "renew")
}
func (a *admission) Ready() <-chan struct{} { return a.ready }

// tlsRig is a TLS host listener on loopback.
type tlsRig struct {
	srv   *Server
	a     *admission
	clock *wallClock
	addr  string
}

func newTLSRig(t *testing.T) *tlsRig { return newTLSRigOn(t, nil) }

// newTLSRigOn is newTLSRig serving on wrap of its loopback listener.
func newTLSRigOn(t *testing.T, wrap func(net.Listener) net.Listener) *tlsRig {
	t.Helper()
	clock := &wallClock{t: tlsT0}
	r := &tlsRig{srv: NewServer(&ServerOptions{Now: clock.Now}), a: newAdmission(t), clock: clock}
	r.srv.sweep = 10 * time.Millisecond
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	r.addr = ln.Addr().String()
	if wrap != nil {
		ln = wrap(ln)
	}
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() { done <- r.srv.ServeTLS(ctx, ln, r.a) }()
	t.Cleanup(func() {
		cancel()
		if err := <-done; err != nil {
			t.Errorf("ServeTLS: %v", err)
		}
	})
	return r
}

// dialer answers a TLS dial to the rig presenting a certificate for name
// valid until notAfter, none when name is empty.
func (r *tlsRig) dialer(t *testing.T, name string, notAfter time.Time) func(context.Context) (net.Conn, error) {
	t.Helper()
	pool := x509.NewCertPool()
	pool.AddCert(r.a.ca)
	cfg := &tls.Config{RootCAs: pool, ServerName: ControlPlaneName, Time: func() time.Time { return tlsT0 }}
	if name != "" {
		k := ecKey(t)
		c := r.a.issue(t, name, k, notAfter, x509.ExtKeyUsageClientAuth)
		cfg.Certificates = []tls.Certificate{{Certificate: [][]byte{c.Raw}, PrivateKey: k, Leaf: c}}
	}
	return func(ctx context.Context) (net.Conn, error) {
		d := tls.Dialer{Config: cfg}
		return d.DialContext(ctx, "tcp", r.addr)
	}
}

func (r *tlsRig) link(t *testing.T, name string) *Link {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		if l, ok := r.srv.Link(name); ok {
			return l
		}
		time.Sleep(5 * time.Millisecond)
	}
	t.Fatalf("no link for %s", name)
	return nil
}

func waitClosed(t *testing.T, l *Link, within time.Duration) {
	t.Helper()
	select {
	case <-l.Done():
	case <-time.After(within):
		t.Fatalf("the link was not closed within %v", within)
	}
}

func TestTheTLSListenerWaitsForTheCA(t *testing.T) {
	r := newTLSRig(t)
	ctx, cancel := context.WithTimeout(t.Context(), 200*time.Millisecond)
	defer cancel()
	conn, err := r.dialer(t, "", time.Time{})(ctx)
	if err == nil {
		_ = conn.Close()
		t.Fatal("a handshake completed before the CA opened")
	}
	if r.srv.AcceptingTLS() {
		t.Error("AcceptingTLS before the CA opened")
	}
	close(r.a.ready)
	conn, err = r.dialer(t, "", time.Time{})(t.Context())
	if err != nil {
		t.Fatalf("after Ready: %v", err)
	}
	_ = conn.Close()
	if !r.srv.AcceptingTLS() {
		t.Error("not AcceptingTLS once Ready")
	}
}

func TestATLSHostConnectsUnderItsCertificatesName(t *testing.T) {
	r := newTLSRig(t)
	close(r.a.ready)
	r.hostOver(t, "nas", r.dialer(t, "nas", tlsT0.AddDate(1, 0, 0)))
	l := r.link(t, "nas")
	if _, err := l.API.Status(t.Context()); err != nil {
		t.Errorf("Status over TLS: %v", err)
	}
	r.srv.CloseHost("nas")
	waitClosed(t, l, 5*time.Second)
}

// hostOver runs a host whose upgrade names hello, dialing with dial.
func (r *tlsRig) hostOver(t *testing.T, hello string, dial func(context.Context) (net.Conn, error)) *Uplink {
	t.Helper()
	u, _ := (&rig{srv: r.srv}).host(t, hello, "i1", newBackend(), dial)
	return u
}

// exhausted is a listener whose first accepts fail as a process out of
// file descriptors does.
type exhausted struct {
	net.Listener
	mu   sync.Mutex
	left int
}

func (l *exhausted) Accept() (net.Conn, error) {
	l.mu.Lock()
	fail := l.left > 0
	l.left--
	l.mu.Unlock()
	if fail {
		return nil, &net.OpError{Op: "accept", Net: "tcp", Err: os.NewSyscallError("accept4", syscall.EMFILE)}
	}
	return l.Listener.Accept()
}

func TestATemporaryAcceptFailureKeepsTheTLSListener(t *testing.T) {
	r := newTLSRigOn(t, func(ln net.Listener) net.Listener { return &exhausted{Listener: ln, left: 3} })
	close(r.a.ready)
	r.hostOver(t, "nas", r.dialer(t, "nas", tlsT0.AddDate(1, 0, 0)))
	l := r.link(t, "nas")
	if _, err := l.API.Status(t.Context()); err != nil {
		t.Errorf("Status over TLS after the accept failures: %v", err)
	}
}

func TestAcceptCauseKeepsTheListenerAddressOut(t *testing.T) {
	for _, tc := range []struct {
		name string
		err  error
		want string
	}{
		{"a system error is named by its errno", &net.OpError{Op: "accept", Net: "tcp", Addr: &net.TCPAddr{IP: net.IPv4(192, 0, 2, 1), Port: 8443}, Err: os.NewSyscallError("accept4", syscall.EMFILE)}, "too many open files"},
		{"any other error reads as the fallback", errors.New("accept 192.0.2.1:8443: boom"), "the accept failed"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got := acceptCause(tc.err)
			if got != tc.want {
				t.Errorf("acceptCause = %q, want %q", got, tc.want)
			}
			if strings.Contains(got, "192.0.2.1") {
				t.Errorf("acceptCause = %q carries the listener address", got)
			}
		})
	}
}

func TestAnUpgradeOverTLSIsRefused(t *testing.T) {
	r := newTLSRig(t)
	close(r.a.ready)
	for name, tc := range map[string]struct {
		dial func(context.Context) (net.Conn, error)
		code string
	}{
		"naming another host": {r.dialer(t, "nas", tlsT0.AddDate(1, 0, 0)), "name_mismatch"},
		"with no certificate": {r.dialer(t, "", time.Time{}), "certificate_required"},
	} {
		t.Run(name, func(t *testing.T) {
			u := r.hostOver(t, "other", tc.dial)
			deadline := time.Now().Add(5 * time.Second)
			for time.Now().Before(deadline) {
				if ref, ok := errors.AsType[*RefusedError](u.State().Err); ok {
					if ref.Code != tc.code || ref.Status != http.StatusForbidden || ref.Message == "" || ref.Remediation == "" {
						t.Errorf("refused %+v, want 403 %s with a message and a remediation", ref, tc.code)
					}
					if strings.Contains(ref.Message, "names nas") || strings.Contains(ref.Message, "names other") {
						t.Errorf("refused %+v, want a message naming neither host", ref)
					}
					return
				}
				time.Sleep(5 * time.Millisecond)
			}
			t.Fatalf("not refused: %v", u.State().Err)
		})
	}
}

func TestAnAdmissionRefusalClosesTheConnection(t *testing.T) {
	r := newTLSRig(t)
	close(r.a.ready)
	r.a.refused["nas"] = true
	conn, err := r.dialer(t, "nas", tlsT0.AddDate(1, 0, 0))(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = conn.Close() }()
	_ = conn.SetDeadline(time.Now().Add(5 * time.Second))
	if _, err := conn.Read(make([]byte, 1)); err == nil || errors.Is(err, context.DeadlineExceeded) {
		t.Errorf("read = %v, want the connection closed", err)
	}
}

func TestCloseHostClosesAConnectionNotYetUpgraded(t *testing.T) {
	r := newTLSRig(t)
	close(r.a.ready)
	conn, err := r.dialer(t, "nas", tlsT0.AddDate(1, 0, 0))(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = conn.Close() }()
	waitTracked(t, r.srv, "nas", 1)
	r.srv.CloseHost("nas")
	_ = conn.SetDeadline(time.Now().Add(5 * time.Second))
	if _, err := conn.Read(make([]byte, 1)); err == nil {
		t.Error("the connection is open after CloseHost")
	}
	waitTracked(t, r.srv, "nas", 0)
}

func waitTracked(t *testing.T, s *Server, name string, n int) {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		s.mu.Lock()
		got := len(s.conns[name])
		s.mu.Unlock()
		if got == n {
			return
		}
		time.Sleep(5 * time.Millisecond)
	}
	t.Fatalf("%s's tracked connections did not reach %d", name, n)
}

func TestAConnectionClosesAtItsCertificatesNotAfter(t *testing.T) {
	r := newTLSRig(t)
	close(r.a.ready)
	notAfter := tlsT0.Add(time.Hour)
	r.hostOver(t, "nas", r.dialer(t, "nas", notAfter))
	l := r.link(t, "nas")
	// Stepped back: the timer, armed for an hour, does not move, and an early
	// fire re-arms rather than closes.
	r.clock.Set(tlsT0.Add(-time.Hour))
	waitTracked(t, r.srv, "nas", 1)
	r.srv.mu.Lock()
	for c := range r.srv.conns["nas"] {
		c.timer.Reset(0)
	}
	r.srv.mu.Unlock()
	select {
	case <-l.Done():
		t.Fatal("closed by a timer firing before the wall clock read NotAfter")
	case <-time.After(100 * time.Millisecond):
	}
	// Stepped forward past NotAfter: the sweep closes it.
	r.clock.Set(notAfter.Add(time.Second))
	waitClosed(t, l, 2*time.Second)
}

func TestASocketHostsNameIsAdmitted(t *testing.T) {
	r := &rig{srv: NewServer(&ServerOptions{AdmitSocket: func(_ context.Context, name string) *httpwire.Error {
		if name == "nas" {
			return NameInUse("enrolled elsewhere")
		}
		return nil
	}}), path: t.TempDir() + "/h.sock"}
	ln, err := ListenSocket(r.path)
	if err != nil {
		t.Fatal(err)
	}
	r.serve(t, ln)
	u, _ := r.host(t, "nas", "i1", newBackend(), nil)
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		if ref, ok := errors.AsType[*RefusedError](u.State().Err); ok {
			if ref.Status != http.StatusConflict || ref.Code != "host_name_in_use" || ref.Message != "enrolled elsewhere" || ref.Remediation == "" {
				t.Errorf("refused %+v, want 409 host_name_in_use with its message and a remediation", ref)
			}
			r.host(t, "default", "i2", newBackend(), nil)
			r.link(t, "default", "i2")
			return
		}
		time.Sleep(5 * time.Millisecond)
	}
	t.Fatal("a socket host naming an enrolled host was not refused")
}

func TestEnrolAndRenewAreServedBeforeTheUpgrade(t *testing.T) {
	r := newTLSRig(t)
	close(r.a.ready)
	for path, want := range map[string]string{EnrolPath: "enrol", RenewPath: "renew"} {
		tr := &http.Transport{DialTLSContext: func(ctx context.Context, _, _ string) (net.Conn, error) {
			return r.dialer(t, "nas", tlsT0.AddDate(1, 0, 0))(ctx)
		}}
		req, _ := http.NewRequestWithContext(t.Context(), http.MethodPost, "https://manade"+path, http.NoBody)
		resp, err := tr.RoundTrip(req)
		if err != nil {
			t.Fatalf("%s: %v", path, err)
		}
		b, _ := io.ReadAll(resp.Body)
		_ = resp.Body.Close()
		tr.CloseIdleConnections()
		if string(b) != want {
			t.Errorf("%s answered %q", path, b)
		}
	}
}

func TestTheTLSListenerAnswersTheEnvelope(t *testing.T) {
	r := newTLSRig(t)
	close(r.a.ready)
	dial := r.dialer(t, "nas", tlsT0.AddDate(1, 0, 0))
	t.Run("405 for another method on /connect", func(t *testing.T) {
		a := requestAnswer(t, dial, http.MethodGet, "/connect")
		if env := a.envelope(t); a.status != http.StatusMethodNotAllowed || env.Code != "method_not_allowed" || a.header.Get("Allow") != http.MethodPost {
			t.Errorf("answer = %d %s, Allow %q", a.status, a.body, a.header.Get("Allow"))
		}
	})
	t.Run("404 for another path", func(t *testing.T) {
		for _, target := range []string{"/", "/status", "/enrol/x"} {
			a := requestAnswer(t, dial, http.MethodPost, target)
			if env := a.envelope(t); a.status != http.StatusNotFound || env.Code != "not_found" || env.Message != "nothing is served at this path" {
				t.Errorf("%s: answer = %d %s, want a 404 that echoes no path", target, a.status, a.body)
			}
		}
	})
}
