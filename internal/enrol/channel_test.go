package enrol

import (
	"bytes"
	"context"
	"crypto/mldsa"
	"crypto/tls"
	"crypto/x509"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/cplieger/go/httpwire"
	"github.com/cplieger/manade/internal/codes"
	"github.com/cplieger/manade/internal/hostlink"
	"github.com/cplieger/manade/internal/settings"
)

// enrolled enrols name with a new key and answers the key and its
// certificate.
func (f *fixture) enrolled(t *testing.T, name string) (*mldsa.PrivateKey, *x509.Certificate) {
	t.Helper()
	tok := f.token(t, name)
	key := hostKey(t)
	cert, _ := answerOf(t, f.enrol(t, &tok, key))
	return key, cert
}

// unpin clears the pinned key of name's host and the certificate it last
// presented.
func (f *fixture) unpin(t *testing.T, name string) {
	t.Helper()
	p, _ := f.pin(t, name)
	p.Key, p.LastPresented = nil, time.Time{}
	f.putPin(t, &p)
}

// serverConfig answers the configuration of a handshake now.
func (f *fixture) serverConfig(t *testing.T) *tls.Config {
	t.Helper()
	cfg, err := f.e.TLSConfig().GetConfigForClient(&tls.ClientHelloInfo{})
	if err != nil {
		t.Fatalf("GetConfigForClient: %v", err)
	}
	return cfg
}

func (f *fixture) serverCert(t *testing.T) *x509.Certificate {
	t.Helper()
	c := f.serverConfig(t).Certificates[0]
	leaf, err := x509.ParseCertificate(c.Certificate[0])
	if err != nil {
		t.Fatal(err)
	}
	return leaf
}

func TestTheControlPlanesCertificate(t *testing.T) {
	f := newEnrol(t)
	c := f.serverCert(t)
	if !slices.Equal(c.DNSNames, []string{hostlink.ControlPlaneName}) || !slices.Equal(c.ExtKeyUsage, []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth}) {
		t.Errorf("names %v, usages %v; want %s and server authentication only", c.DNSNames, c.ExtKeyUsage, hostlink.ControlPlaneName)
	}
	if !c.NotBefore.Equal(t0.Add(-time.Hour)) || !c.NotAfter.Equal(t0.Add(30*24*time.Hour)) {
		t.Errorf("validity %v to %v, want an hour before issue to 30 days after", c.NotBefore, c.NotAfter)
	}
	if err := c.CheckSignatureFrom(f.e.authority().cert); err != nil {
		t.Errorf("not signed by the pool CA: %v", err)
	}
	f.clock.Set(t0.Add(23 * 24 * time.Hour))
	if again := f.serverCert(t); !again.Equal(c) {
		t.Error("the certificate was re-issued more than a week before its expiry")
	}
	f.clock.Set(t0.Add(23*24*time.Hour + time.Second))
	if again := f.serverCert(t); again.Equal(c) {
		t.Error("the certificate was not re-issued a week before its expiry")
	}
	cfg := f.serverConfig(t)
	if chain := cfg.Certificates[0].Certificate; len(chain) != 2 || !bytes.Equal(chain[1], f.e.authority().cert.Raw) {
		t.Errorf("the chain holds %d certificates, want the leaf then the pool CA a joining host finds by its key hash", len(chain))
	}
	if cfg.ClientAuth != tls.VerifyClientCertIfGiven || cfg.VerifyConnection == nil || cfg.Time == nil {
		t.Errorf("client auth %v, VerifyConnection set %v, Time set %v", cfg.ClientAuth, cfg.VerifyConnection != nil, cfg.Time != nil)
	}
}

func TestEveryIssuedCertificateStartsAnHourBeforeIssue(t *testing.T) {
	f := newEnrol(t)
	_, host := f.enrolled(t, "nas")
	ca := f.e.authority().cert
	for name, c := range map[string]*x509.Certificate{"ca": ca, "host": host, "control plane": f.serverCert(t)} {
		if !c.NotBefore.Equal(t0.Add(-time.Hour)) {
			t.Errorf("%s NotBefore %v, want %v", name, c.NotBefore, t0.Add(-time.Hour))
		}
	}
}

// verify is VerifyConnection's check of cert; handshake_test.go drives it
// through real handshakes.
func verify(f *fixture, cert *x509.Certificate) error {
	return f.e.checkPin(context.Background(), cert)
}

func TestVerifyConnectionReadsThePin(t *testing.T) {
	f := newEnrol(t)
	key, cert := f.enrolled(t, "nas")
	if err := verify(f, cert); err != nil {
		t.Errorf("the pinned key's certificate: %v", err)
	}
	renewed, err := f.e.authority().issueHost("nas", key.Public(), t0.Add(time.Hour))
	if err != nil {
		t.Fatal(err)
	}
	if err := verify(f, renewed); err != nil {
		t.Errorf("a renewed certificate for the same key: %v", err)
	}
	other, err := f.e.authority().issueHost("nas", hostKey(t).Public(), t0)
	if err != nil {
		t.Fatal(err)
	}
	stranger, err := f.e.authority().issueHost("ghost", key.Public(), t0)
	if err != nil {
		t.Fatal(err)
	}
	for name, c := range map[string]*x509.Certificate{"another key": other, "an unknown host": stranger} {
		if verify(f, c) == nil {
			t.Errorf("%s admitted", name)
		}
	}
	p, _ := f.pin(t, "nas")
	p.Key = nil
	f.putPin(t, &p)
	if verify(f, cert) == nil {
		t.Error("a host waiting to join again admitted")
	}
}

func TestAdmitIsThePinCheckedWrite(t *testing.T) {
	f := newEnrol(t)
	key, cert := f.enrolled(t, "nas")
	registered := 0
	if err := f.e.Admit(t.Context(), cert, func() { registered++ }); err != nil {
		t.Fatalf("Admit: %v", err)
	}
	if p, _ := f.pin(t, "nas"); !p.LastPresented.Equal(cert.NotAfter) || registered != 1 {
		t.Errorf("last presented %v, registered %d; want %v and 1", p.LastPresented, registered, cert.NotAfter)
	}
	older, err := f.e.authority().issueHost("nas", key.Public(), t0.Add(-24*time.Hour))
	if err != nil {
		t.Fatal(err)
	}
	if err := f.e.Admit(t.Context(), older, func() { registered++ }); err != nil {
		t.Fatalf("Admit an older certificate: %v", err)
	}
	if p, _ := f.pin(t, "nas"); !p.LastPresented.Equal(older.NotAfter) {
		t.Errorf("last presented %v, want the older certificate's %v", p.LastPresented, older.NotAfter)
	}
	// A pin change between the handshake and its write closes the connection.
	f.unpin(t, "nas")
	if err := f.e.Admit(t.Context(), cert, func() { registered++ }); err == nil || registered != 2 {
		t.Errorf("Admit after the pin changed = %v, registered %d; want a refusal and no registration", err, registered)
	}
	if p, _ := f.pin(t, "nas"); !p.LastPresented.IsZero() {
		t.Errorf("a refused admission wrote last presented %v", p.LastPresented)
	}
}

// renew sends /renew on a connection whose handshake presented cert.
func (f *fixture) renew(t *testing.T, method string, cert *x509.Certificate) (w *httptest.ResponseRecorder, aborted bool) {
	t.Helper()
	r := httptest.NewRequestWithContext(t.Context(), method, hostlink.RenewPath, http.NoBody)
	if cert != nil {
		r.TLS = &tls.ConnectionState{PeerCertificates: []*x509.Certificate{cert}}
	} else {
		r.TLS = &tls.ConnectionState{}
	}
	w = httptest.NewRecorder()
	defer func() {
		if p := recover(); p != nil {
			if p != http.ErrAbortHandler {
				panic(p)
			}
			aborted = true
		}
	}()
	f.e.ServeRenew(w, r)
	return w, false
}

func TestRenewCertifiesThePresentedKeyForThePinnedHost(t *testing.T) {
	f := newEnrol(t)
	key, cert := f.enrolled(t, "nas")
	before, _ := f.pin(t, "nas")
	f.clock.Set(t0.Add(250 * 24 * time.Hour))
	w, _ := f.renew(t, http.MethodPost, cert)
	got, ca := answerOf(t, w)
	if !key.PublicKey().Equal(got.PublicKey) || !slices.Equal(got.DNSNames, []string{"nas"}) ||
		!slices.Equal(got.ExtKeyUsage, []x509.ExtKeyUsage{x509.ExtKeyUsageClientAuth}) || got.CheckSignatureFrom(ca) != nil {
		t.Errorf("renewed %v for %v, usages %v", got.DNSNames, got.PublicKey, got.ExtKeyUsage)
	}
	if want := t0.Add(250*24*time.Hour).AddDate(1, 0, 0); !got.NotAfter.Equal(want) {
		t.Errorf("NotAfter %v, want %v", got.NotAfter, want)
	}
	if after, _ := f.pin(t, "nas"); !after.LastPresented.Equal(before.LastPresented) || !bytes.Equal(after.Key, before.Key) {
		t.Errorf("a renewal changed the pin: %+v to %+v", before, after)
	}
	if w, _ := f.renew(t, http.MethodPost, nil); w.Code != http.StatusForbidden || codeOf(t, w) != "certificate_required" {
		t.Errorf("/renew with no certificate = %d %s", w.Code, w.Body)
	}
	if w, _ := f.renew(t, http.MethodGet, cert); w.Code != http.StatusMethodNotAllowed || codeOf(t, w) != "method_not_allowed" || w.Header().Get("Allow") != http.MethodPost {
		t.Errorf("GET /renew = %d %s (Allow %q), want 405 method_not_allowed allowing POST", w.Code, w.Body, w.Header().Get("Allow"))
	}
	f.unpin(t, "nas")
	if w, aborted := f.renew(t, http.MethodPost, cert); !aborted {
		t.Errorf("/renew after a pin change = %d %s, want no answer", w.Code, w.Body)
	}
}

// A connection open past its certificate's expiry gets no renewal: the
// handshake's proof no longer holds.
func TestRenewRefusesAnExpiredPresentedCertificate(t *testing.T) {
	f := newEnrol(t)
	_, cert := f.enrolled(t, "nas")
	f.clock.Set(cert.NotAfter)
	if w, aborted := f.renew(t, http.MethodPost, cert); !aborted {
		t.Errorf("/renew at the presented certificate's expiry = %d %s, want no answer", w.Code, w.Body)
	}
}

func TestALockedCAMakesNoToken(t *testing.T) {
	f := newEnrol(t)
	e, err := f.build(t, settings.NewSecrets(nil))
	if err != nil {
		t.Fatal(err)
	}
	if err := e.Start(t.Context()); !errors.Is(err, errCAKeyLocked) {
		t.Fatalf("Start = %v, want errCAKeyLocked", err)
	}
	select {
	case <-e.Ready():
		t.Error("Ready while the CA key is held")
	default:
	}
	_, err = e.CreateToken(t.Context(), &TokenRequest{Name: "nas", Address: "192.0.2.1:7464"})
	if he, ok := errors.AsType[*httpwire.Error](err); !ok || he.Code != codes.HostListenerDown || !strings.Contains(he.Message, "KEY_PATH") {
		t.Errorf("CreateToken while the CA key is held = %v, want host_listener_down naming KEY_PATH", err)
	}
}

func TestASocketHostMayNotTakeAnEnrolledOrPendingName(t *testing.T) {
	f := newEnrol(t)
	f.enrolled(t, "nas")
	f.token(t, "pending")
	for _, name := range []string{"nas", "pending"} {
		if ref := f.e.AdmitSocket(t.Context(), name); ref == nil || ref.Code != "host_name_in_use" || ref.Message == "" {
			t.Errorf("a socket host named %s: %+v, want host_name_in_use", name, ref)
		}
	}
	if ref := f.e.AdmitSocket(t.Context(), "default"); ref != nil {
		t.Errorf("a socket host named default refused: %+v", ref)
	}
}

func TestATokenNeedsTheTLSListener(t *testing.T) {
	for name, serving := range map[string]func() bool{"empty HOSTS_LISTEN_ADDR": nil, "not serving": func() bool { return false }} {
		t.Run(name, func(t *testing.T) {
			f := newEnrol(t)
			f.e.o.TLSServing = serving
			_, err := f.e.CreateToken(t.Context(), &TokenRequest{Name: "nas", Address: "192.0.2.1:7464"})
			if he, ok := errors.AsType[*httpwire.Error](err); !ok || he.Code != codes.HostListenerDown || he.Message == "" {
				t.Errorf("CreateToken = %v, want host_listener_down", err)
			}
		})
	}
}

func TestARestoredStoreAdmitsTheKeyItPins(t *testing.T) {
	f := newEnrol(t)
	key, cert := f.enrolled(t, "nas")
	backup, _ := f.pin(t, "nas")
	// A renewal after the backup certifies the same key.
	renewed, err := f.e.authority().issueHost("nas", key.Public(), t0.Add(24*time.Hour))
	if err != nil {
		t.Fatal(err)
	}
	f.putPin(t, &backup)
	if verify(f, renewed) != nil || verify(f, cert) != nil {
		t.Error("a store restored from before a renewal refuses the host")
	}
	// A re-join after the backup pinned another key, which the restore drops.
	f.unpin(t, "nas")
	_, rejoined := f.enrolled(t, "nas")
	f.putPin(t, &backup)
	if verify(f, rejoined) == nil {
		t.Error("a host re-joined after the backup is admitted")
	}
}

func TestRenewAnswerShape(t *testing.T) {
	f := newEnrol(t)
	_, cert := f.enrolled(t, "nas")
	w, _ := f.renew(t, http.MethodPost, cert)
	var a map[string]json.RawMessage
	if err := json.Unmarshal(w.Body.Bytes(), &a); err != nil || len(a) != 2 || a["certificate"] == nil || a["ca"] == nil {
		t.Errorf("/renew answered %s, want {certificate, ca}", w.Body)
	}
}
