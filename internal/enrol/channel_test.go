package enrol

import (
	"bytes"
	"context"
	"crypto/ecdsa"
	"crypto/sha256"
	"crypto/tls"
	"crypto/x509"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"slices"
	"sync"
	"testing"
	"time"

	"github.com/cplieger/go/sealed"
	"github.com/cplieger/manade/internal/hostlink"
	"github.com/cplieger/manade/internal/store"
)

var operator = store.Actor{Kind: "session", ID: "s1"}

// enrolled enrols name with a new key and answers the key and its
// certificate.
func (f *fixture) enrolled(t *testing.T, name string) (*ecdsa.PrivateKey, *x509.Certificate) {
	t.Helper()
	tok := f.token(t, name)
	key := hostKey(t)
	cert, _ := answerOf(t, f.enrol(t, &tok, key))
	return key, cert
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
	if err := f.e.JoinAgain(t.Context(), operator, "nas"); err != nil {
		t.Fatal(err)
	}
	if err := f.e.Admit(t.Context(), cert, func() { registered++ }); err == nil || registered != 2 {
		t.Errorf("Admit after Join again = %v, registered %d; want a refusal and no registration", err, registered)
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
	if !key.PublicKey.Equal(got.PublicKey) || !slices.Equal(got.DNSNames, []string{"nas"}) ||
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
	if w, _ := f.renew(t, http.MethodGet, cert); w.Code != http.StatusMethodNotAllowed {
		t.Errorf("GET /renew = %d", w.Code)
	}
	if err := f.e.JoinAgain(t.Context(), operator, "nas"); err != nil {
		t.Fatal(err)
	}
	if w, aborted := f.renew(t, http.MethodPost, cert); !aborted {
		t.Errorf("/renew after a pin change = %d %s, want no answer", w.Code, w.Body)
	}
}

func TestJoinAgainPutsTheHostWaiting(t *testing.T) {
	f := newEnrol(t)
	_, cert := f.enrolled(t, "nas")
	if err := f.e.Admit(t.Context(), cert, func() {}); err != nil {
		t.Fatal(err)
	}
	if _, err := f.e.CreateToken(t.Context(), &TokenRequest{Name: "nas", Address: "cp:7464"}); err == nil {
		t.Fatal("a token was made for a host holding its name")
	}
	n := len(f.closer.closed())
	if err := f.e.JoinAgain(t.Context(), operator, "nas"); err != nil {
		t.Fatal(err)
	}
	if p, found := f.pin(t, "nas"); !found || len(p.Key) != 0 || !p.LastPresented.IsZero() {
		t.Errorf("pin after Join again = %+v, %v; want kept with no key", p, found)
	}
	if got := f.closer.closed(); len(got) != n+1 || got[n] != "nas" {
		t.Errorf("closed %v, want nas's connections closed", got)
	}
	_, again := f.enrolled(t, "nas")
	if verify(f, again) != nil || verify(f, cert) == nil {
		t.Error("the re-joined key is not the one admitted")
	}
	if err := f.e.JoinAgain(t.Context(), operator, "ghost"); !errors.Is(err, ErrNotEnrolled) {
		t.Errorf("Join again on an unknown host = %v, want ErrNotEnrolled", err)
	}
}

func TestCancelJoinDeletesThePendingJoin(t *testing.T) {
	f := newEnrol(t)
	tok := f.token(t, "nas")
	if err := f.e.CancelJoin(t.Context(), operator, "nas"); err != nil {
		t.Fatal(err)
	}
	if w := f.enrol(t, &tok, hostKey(t)); codeOf(t, w) != string(TokenUnknown) {
		t.Errorf("a cancelled token's /enrol = %s, want token_unknown", w.Body)
	}
	f.token(t, "nas")
	if err := f.e.CancelJoin(t.Context(), operator, "ghost"); !errors.Is(err, ErrNoPendingJoin) {
		t.Errorf("Cancel join with none pending = %v, want ErrNoPendingJoin", err)
	}
}

func TestRemoveHostRevokesItsPinAndItsPendingJoins(t *testing.T) {
	f := newEnrol(t)
	_, cert := f.enrolled(t, "nas")
	if err := f.e.JoinAgain(t.Context(), operator, "nas"); err != nil {
		t.Fatal(err)
	}
	tok := f.token(t, "nas")
	if err := f.e.RemoveHost(t.Context(), operator, "nas"); err != nil {
		t.Fatal(err)
	}
	if _, found := f.pin(t, "nas"); found {
		t.Error("the removed host's pin is kept")
	}
	if got := f.closer.closed(); len(got) == 0 || got[len(got)-1] != "nas" {
		t.Errorf("closed %v, want nas's connections closed", got)
	}
	if verify(f, cert) == nil {
		t.Error("the removed host's certificate is admitted")
	}
	if w := f.enrol(t, &tok, hostKey(t)); codeOf(t, w) != string(TokenUnknown) {
		t.Errorf("a token made before the removal = %s, want token_unknown", w.Body)
	}
	if err := f.e.RemoveHost(t.Context(), operator, "nas"); !errors.Is(err, ErrNotEnrolled) {
		t.Errorf("removing it again = %v, want ErrNotEnrolled", err)
	}
}

func TestResetTheCA(t *testing.T) {
	f := newEnrol(t)
	_, a := f.enrolled(t, "a")
	_, b := f.enrolled(t, "b")
	f.token(t, "pending")
	old := f.e.authority()
	out, err := f.e.ResetCA(t.Context(), operator)
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(out.Hosts, []string{"a", "b"}) || !slices.Equal(out.Joins, []string{"pending"}) {
		t.Errorf("reset %+v, want hosts a and b and the pending join", out)
	}
	if f.e.authority().keyHash == old.keyHash {
		t.Error("the CA's key is unchanged")
	}
	for _, name := range []string{"a", "b"} {
		if p, found := f.pin(t, name); !found || len(p.Key) != 0 || !p.LastPresented.IsZero() {
			t.Errorf("%s's pin %+v, %v; want kept with no key", name, p, found)
		}
	}
	if got := f.closer.closed(); !slices.Contains(got, "a") || !slices.Contains(got, "b") {
		t.Errorf("closed %v, want a and b", got)
	}
	if verify(f, a) == nil || verify(f, b) == nil {
		t.Error("a host certificate from before the reset is admitted")
	}
	if err := f.serverCert(t).CheckSignatureFrom(f.e.authority().cert); err != nil {
		t.Errorf("the control plane's certificate is not re-issued under the new CA: %v", err)
	}
	tok := f.token(t, "pending")
	if tok.CAKey != f.e.authority().keyHash {
		t.Error("a new token does not carry the new CA's key hash")
	}
	f.enrolled(t, "a")
}

func TestResetTheCAMakesAKeyWhenNoneOpens(t *testing.T) {
	f := newEnrol(t)
	e, err := f.build(t, sealed.NewEphemeral())
	if err != nil {
		t.Fatal(err)
	}
	if err := e.Start(t.Context()); !errors.Is(err, ErrCAKeyLocked) {
		t.Fatalf("Start = %v, want ErrCAKeyLocked", err)
	}
	select {
	case <-e.Ready():
		t.Fatal("Ready while the CA key is held")
	default:
	}
	if _, err := e.CreateToken(t.Context(), &TokenRequest{Name: "nas", Address: "cp:7464"}); err == nil {
		t.Fatal("a token was made while the CA key is held")
	}
	if _, err := e.ResetCA(t.Context(), operator); err != nil {
		t.Fatal(err)
	}
	select {
	case <-e.Ready():
	default:
		t.Fatal("not Ready after Reset the CA made a key")
	}
	if _, err := e.CreateToken(t.Context(), &TokenRequest{Name: "nas", Address: "cp:7464"}); err != nil {
		t.Errorf("CreateToken after the reset: %v", err)
	}
}

func TestResetTheCARacingAFirstEnrolAndANewToken(t *testing.T) {
	for i := range 20 {
		t.Run(fmt.Sprint(i), func(t *testing.T) {
			f := newEnrol(t)
			tok := f.token(t, "first")
			var wg sync.WaitGroup
			var made string
			var madeErr error
			wg.Go(func() { f.enrol(t, &tok, hostKey(t)) })
			wg.Go(func() {
				made, madeErr = f.e.CreateToken(t.Context(), &TokenRequest{Name: "late", Address: "cp:7464"})
			})
			wg.Go(func() {
				if _, err := f.e.ResetCA(t.Context(), operator); err != nil {
					t.Error(err)
				}
			})
			wg.Wait()
			if p, found := f.pin(t, "first"); found && len(p.Key) != 0 {
				t.Error("a key pinned under the old CA outlived the reset")
			}
			if madeErr != nil {
				t.Fatal(madeErr)
			}
			late, err := hostlink.ParseToken(made)
			if err != nil {
				t.Fatal(err)
			}
			if pendingFor(t, f, "late") && late.CAKey != f.e.authority().keyHash {
				t.Error("a pending join outlived the reset carrying the old CA's key hash")
			}
		})
	}
}

func pendingFor(t *testing.T, f *fixture, name string) bool {
	t.Helper()
	found := false
	err := f.store.ViewEnrol(t.Context(), func(v *store.EnrolView) error {
		return v.Joins(func(_ []byte, j *store.Join) (bool, error) {
			found = found || (j.Name == name && pending(j, f.clock.Now()))
			return true, nil
		})
	})
	if err != nil {
		t.Fatal(err)
	}
	return found
}

func TestASocketHostMayNotTakeAnEnrolledOrPendingName(t *testing.T) {
	f := newEnrol(t)
	f.enrolled(t, "nas")
	f.token(t, "pending")
	for _, name := range []string{"nas", "pending"} {
		if ref := f.e.AdmitSocket(t.Context(), name); ref == nil || ref.Status != http.StatusConflict || ref.Code != "host_name_in_use" {
			t.Errorf("a socket host named %s: %+v, want 409 host_name_in_use", name, ref)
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
			_, err := f.e.CreateToken(t.Context(), &TokenRequest{Name: "nas", Address: "cp:7464"})
			if fe, ok := errors.AsType[*FieldError](err); !ok || fe.Field != "HOSTS_LISTEN_ADDR" {
				t.Errorf("CreateToken = %v, want a field error naming HOSTS_LISTEN_ADDR", err)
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
	if err := f.e.JoinAgain(t.Context(), operator, "nas"); err != nil {
		t.Fatal(err)
	}
	_, rejoined := f.enrolled(t, "nas")
	f.putPin(t, &backup)
	if verify(f, rejoined) == nil {
		t.Error("a host re-joined after the backup is admitted")
	}
}

func TestARestoreFromBeforeAResetBringsTheOldCABack(t *testing.T) {
	f := newEnrol(t)
	_, cert := f.enrolled(t, "nas")
	var ca store.CA
	var pin store.Pin
	err := f.store.ViewEnrol(t.Context(), func(v *store.EnrolView) (err error) {
		if ca, _, err = v.CA(); err != nil {
			return err
		}
		pin, _, err = v.Pin("nas")
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := f.e.ResetCA(t.Context(), operator); err != nil {
		t.Fatal(err)
	}
	err = f.store.UpdateEnrol(t.Context(), func(tx *store.EnrolTx) error {
		return errors.Join(tx.PutCA(&ca), tx.PutPin(&pin))
	})
	if err != nil {
		t.Fatal(err)
	}
	f.e = f.start(t, f.keys.Sealer())
	if verify(f, cert) != nil {
		t.Error("a host not re-joined since the backup is refused on its old certificate")
	}
	if got := sha256.Sum256(f.e.authority().cert.RawSubjectPublicKeyInfo); !bytes.Equal(got[:], keyHashOf(ca.Cert)) {
		t.Error("the restored CA is not the one loaded")
	}
}

func keyHashOf(der []byte) []byte {
	c, err := x509.ParseCertificate(der)
	if err != nil {
		panic(err)
	}
	h := sha256.Sum256(c.RawSubjectPublicKeyInfo)
	return h[:]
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
