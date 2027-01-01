package enrol

import (
	"context"
	"crypto/mldsa"
	"crypto/tls"
	"crypto/x509"
	"encoding/base64"
	"errors"
	"log/slog"
	"net"
	"net/http"
	"path/filepath"
	"slices"
	"testing"
	"time"

	"github.com/cplieger/manade/internal/hostlink"
)

// hostListeners serves f's Enrol behind both host listeners, as the control
// plane wires them, and answers their server, the TLS address and the
// socket's path.
func (f *fixture) hostListeners(t *testing.T) (srv *hostlink.Server, addr, sock string) {
	t.Helper()
	srv = hostlink.NewServer(&hostlink.ServerOptions{Log: slog.New(slog.DiscardHandler), AdmitSocket: f.e.AdmitSocket})
	tcp, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	sock = filepath.Join(t.TempDir(), "hosts.sock")
	sln, err := hostlink.ListenSocket(sock)
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 2)
	go func() { done <- srv.ServeTLS(ctx, tcp, f.e) }()
	go func() { done <- srv.Serve(ctx, sln) }()
	t.Cleanup(func() {
		cancel()
		if err := errors.Join(<-done, <-done); err != nil {
			t.Errorf("the host listeners: %v", err)
		}
	})
	return srv, tcp.Addr().String(), sock
}

// tlsDial answers a TLS dial to addr under cfg.
func tlsDial(addr string, cfg *tls.Config) func(context.Context) (net.Conn, error) {
	return func(ctx context.Context) (net.Conn, error) {
		d := tls.Dialer{Config: cfg}
		return d.DialContext(ctx, "tcp", addr)
	}
}

// connect runs a host naming name through its upgrade on dial, and answers
// nil once srv holds its link, or the control plane's refusal.
func connect(t *testing.T, srv *hostlink.Server, name string, dial func(context.Context) (net.Conn, error)) error {
	t.Helper()
	u := hostlink.NewUplink(&hostlink.UplinkOptions{
		Targets: hostlink.One("cp", dial),
		Hello:   func() hostlink.Hello { return hostlink.Hello{Name: name, Build: "test", Instance: "i1"} },
		Handler: http.NotFoundHandler(),
		Log:     slog.New(slog.DiscardHandler),
	})
	ctx, cancel := context.WithCancel(t.Context())
	done := make(chan struct{})
	go func() {
		u.Run(ctx)
		close(done)
	}()
	defer func() {
		cancel()
		<-done
	}()
	for deadline := time.Now().Add(5 * time.Second); time.Now().Before(deadline); time.Sleep(5 * time.Millisecond) {
		if ref, ok := errors.AsType[*hostlink.RefusedError](u.State().Err); ok {
			return ref
		}
		if _, ok := srv.Link(name); ok && u.State().Connected() {
			return nil
		}
	}
	t.Fatalf("neither connected nor refused: %+v", u.State())
	return nil
}

func tokenSecret(tok *hostlink.Token) string {
	return base64.RawURLEncoding.EncodeToString(tok.Secret[:])
}

func identity(key *mldsa.PrivateKey, cert *x509.Certificate) *tls.Certificate {
	return &tls.Certificate{Certificate: [][]byte{cert.Raw}, PrivateKey: key, Leaf: cert}
}

// issuedFor answers err unless is certifies key for name alone.
func issuedFor(is *hostlink.Issued, err error, key *mldsa.PrivateKey, name string) error {
	if err != nil {
		return err
	}
	cert, perr := x509.ParseCertificate(is.Certificate)
	if perr != nil {
		return perr
	}
	if !slices.Equal(cert.DNSNames, []string{name}) || !key.PublicKey().Equal(cert.PublicKey) {
		return errors.New("the answer certifies " + cert.Subject.CommonName + " for another name or key")
	}
	return nil
}

func TestEachListenerAdmitsEachOperation(t *testing.T) {
	f := newEnrol(t)
	srv, addr, sock := f.hostListeners(t)
	nasKey, nasCert := f.enrolled(t, "nas")
	boxKey, boxCert := f.enrolled(t, "box")
	ca := f.e.authority().cert
	noCert := func() *tls.Config {
		roots := x509.NewCertPool()
		roots.AddCert(ca)
		return &tls.Config{RootCAs: roots, ServerName: hostlink.ControlPlaneName, MinVersion: tls.VersionTLS12, Time: f.clock.Now}
	}
	pinned := hostlink.IdentityTLS(identity(nasKey, nasCert), ca, f.clock.Now)
	onSocket := func(ctx context.Context) (net.Conn, error) {
		var d net.Dialer
		return d.DialContext(ctx, "unix", sock)
	}
	call := func(cfg *tls.Config, op func(context.Context, net.Conn) error) error {
		conn, err := tlsDial(addr, cfg)(t.Context())
		if err != nil {
			return err
		}
		defer func() { _ = conn.Close() }()
		return op(t.Context(), conn)
	}
	enrolAs := func(tok hostlink.Token, key *mldsa.PrivateKey) func(context.Context, net.Conn) error {
		return func(ctx context.Context, conn net.Conn) error {
			is, err := hostlink.Enrol(ctx, conn, &hostlink.EnrolRequest{Token: tokenSecret(&tok), Name: tok.Name, CSR: csr(t, key, tok.Name)})
			return issuedFor(is, err, key, tok.Name)
		}
	}
	renewAs := func(key *mldsa.PrivateKey, name string) func(context.Context, net.Conn) error {
		return func(ctx context.Context, conn net.Conn) error {
			is, err := hostlink.Renew(ctx, conn)
			return issuedFor(is, err, key, name)
		}
	}
	freshKey, fresh := hostKey(t), f.token(t, "fresh")
	unknown := f.token(t, "stray")
	unknown.Secret[0] ^= 0xff
	for name, tc := range map[string]struct {
		run    func() error
		code   string
		status int
	}{
		"TLS connect with no certificate": {
			run:  func() error { return connect(t, srv, "nas", tlsDial(addr, noCert())) },
			code: "certificate_required", status: http.StatusForbidden,
		},
		"TLS connect with another host's certificate": {
			run: func() error {
				return connect(t, srv, "nas", tlsDial(addr, hostlink.IdentityTLS(identity(boxKey, boxCert), ca, f.clock.Now)))
			},
			code: "name_mismatch", status: http.StatusForbidden,
		},
		"TLS connect with the pinned certificate": {run: func() error { return connect(t, srv, "nas", tlsDial(addr, pinned)) }},
		"TLS enrol with a valid token and no client certificate": {
			run: func() error { return call(hostlink.JoinTLS(fresh.CAKey, f.clock.Now), enrolAs(fresh, freshKey)) },
		},
		"TLS enrol with an unknown token": {
			run:  func() error { return call(hostlink.JoinTLS(unknown.CAKey, f.clock.Now), enrolAs(unknown, hostKey(t))) },
			code: "token_unknown", status: http.StatusForbidden,
		},
		"TLS renew with no certificate": {
			run:  func() error { return call(noCert(), renewAs(nasKey, "nas")) },
			code: "certificate_required", status: http.StatusForbidden,
		},
		"TLS renew with the pinned certificate": {run: func() error { return call(pinned, renewAs(nasKey, "nas")) }},
		"socket connect naming a host enrolled elsewhere": {
			run:  func() error { return connect(t, srv, "nas", onSocket) },
			code: "host_name_in_use", status: http.StatusConflict,
		},
		"socket connect naming no other host": {run: func() error { return connect(t, srv, "default", onSocket) }},
	} {
		t.Run(name, func(t *testing.T) {
			err := tc.run()
			if tc.code == "" {
				if err != nil {
					t.Errorf("refused: %v", err)
				}
				return
			}
			ref, ok := errors.AsType[*hostlink.RefusedError](err)
			if !ok || ref.Status != tc.status || ref.Code != tc.code || ref.Message == "" || ref.Remediation == "" {
				t.Errorf("answer %v, want %d %s with a message and a remediation", err, tc.status, tc.code)
			}
		})
	}
}
