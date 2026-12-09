package enrol

import (
	"bytes"
	"crypto"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/sha256"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/base64"
	"encoding/json"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/cplieger/go/httpwire"
	"github.com/cplieger/go/keylock"
	"github.com/cplieger/go/sealed/v2"
	"github.com/cplieger/manade/internal/hostlink"
	"github.com/cplieger/manade/internal/settings"
	"github.com/cplieger/manade/internal/store"
)

var t0 = time.Date(2026, 11, 18, 10, 0, 0, 0, time.UTC)

// clock is a settable clock; with step set, each read moves it on by step,
// so a later read is a later instant.
type clock struct {
	mu   sync.Mutex
	t    time.Time
	step time.Duration
}

func (c *clock) Now() time.Time {
	c.mu.Lock()
	defer c.mu.Unlock()
	now := c.t
	c.t = c.t.Add(c.step)
	return now
}

func (c *clock) Set(t time.Time) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.t = t
}

type recorder struct {
	mu  sync.Mutex
	got []Reason
}

func (r *recorder) EnrolmentRefused(reason Reason) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.got = append(r.got, reason)
}

func (r *recorder) reasons() []Reason {
	r.mu.Lock()
	defer r.mu.Unlock()
	return slices.Clone(r.got)
}

// closer records each host whose connections were closed.
type closer struct {
	mu  sync.Mutex
	got []string
}

func (c *closer) close(name string) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.got = append(c.got, name)
}

func (c *closer) closed() []string {
	c.mu.Lock()
	defer c.mu.Unlock()
	return slices.Clone(c.got)
}

type fixture struct {
	e      *Enrol
	store  *store.Store
	clock  *clock
	rec    *recorder
	closer *closer
	// keys is the key file every Start of the fixture seals under.
	keys *sealed.KeyFile
}

// newKeyFile answers a key file holding one key, in a directory of t's.
func newKeyFile(t *testing.T) *sealed.KeyFile {
	t.Helper()
	kf, err := sealed.OpenKeyFile(t.Context(), filepath.Join(t.TempDir(), "keys", "key"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = kf.Close() })
	if err := kf.Create(t.Context()); err != nil {
		t.Fatal(err)
	}
	return kf
}

func openStore(t *testing.T, path string) *store.Store {
	t.Helper()
	st, err := store.New(path, store.Options{Build: "test", Log: slog.New(slog.DiscardHandler)})
	if err != nil {
		t.Fatal(err)
	}
	if err := st.Open(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = st.Close() })
	return st
}

// newEnrol answers a started Enrol on a new store, its clock at t0.
func newEnrol(t *testing.T) *fixture {
	t.Helper()
	f := &fixture{
		store: openStore(t, filepath.Join(t.TempDir(), store.File)),
		clock: &clock{t: t0}, rec: &recorder{}, closer: &closer{}, keys: newKeyFile(t),
	}
	f.e = f.start(t, f.keys.Sealer())
	return f
}

// start answers a started Enrol over f's store under s.
func (f *fixture) start(t *testing.T, s *sealed.Sealer) *Enrol {
	t.Helper()
	e, err := f.build(t, s)
	if err != nil {
		t.Fatal(err)
	}
	if err := e.Start(t.Context()); err != nil {
		t.Fatalf("Start: %v", err)
	}
	return e
}

func (f *fixture) build(t *testing.T, s *sealed.Sealer) (*Enrol, error) {
	t.Helper()
	return New(&Options{
		Store: f.store, Secrets: settings.NewSecrets(s), Locks: keylock.New(strings.Compare),
		Record: f.rec, CloseHost: f.closer.close, TLSServing: func() bool { return true }, Now: f.clock.Now,
		Log: slog.New(slog.DiscardHandler),
	})
}

func (f *fixture) token(t *testing.T, name string) hostlink.Token {
	t.Helper()
	s, err := f.e.CreateToken(t.Context(), &TokenRequest{Name: name, Address: "192.0.2.1:7464", By: store.Actor{Kind: "key", ID: "k1"}})
	if err != nil {
		t.Fatalf("CreateToken(%s): %v", name, err)
	}
	tok, err := hostlink.ParseToken(s.Token)
	if err != nil {
		t.Fatalf("ParseToken: %v", err)
	}
	return tok
}

func hostKey(t *testing.T) *ecdsa.PrivateKey {
	t.Helper()
	k, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	return k
}

// csr answers a certificate request by key asking for names.
func csr(t *testing.T, key crypto.Signer, names ...string) []byte {
	t.Helper()
	der, err := x509.CreateCertificateRequest(rand.Reader, &x509.CertificateRequest{Subject: pkix.Name{CommonName: "x"}, DNSNames: names}, key)
	if err != nil {
		t.Fatal(err)
	}
	return der
}

func body(t *testing.T, tok *hostlink.Token, name string, req []byte) []byte {
	t.Helper()
	b, err := json.Marshal(map[string]any{
		"token": base64.RawURLEncoding.EncodeToString(tok.Secret[:]), "name": name, "csr": req,
	})
	if err != nil {
		t.Fatal(err)
	}
	return b
}

// post sends b to /enrol from remote.
func (f *fixture) post(t *testing.T, b []byte, remote string) *httptest.ResponseRecorder {
	t.Helper()
	return f.send(t, http.MethodPost, b, remote)
}

func (f *fixture) send(t *testing.T, method string, b []byte, remote string) *httptest.ResponseRecorder {
	t.Helper()
	r := httptest.NewRequestWithContext(t.Context(), method, "/enrol", bytes.NewReader(b))
	r.RemoteAddr = remote
	w := httptest.NewRecorder()
	f.e.ServeEnrol(w, r)
	return w
}

func (f *fixture) enrol(t *testing.T, tok *hostlink.Token, key crypto.Signer) *httptest.ResponseRecorder {
	t.Helper()
	return f.post(t, body(t, tok, tok.Name, csr(t, key, tok.Name)), "192.0.2.1:5000")
}

func answerOf(t *testing.T, w *httptest.ResponseRecorder) (cert, ca *x509.Certificate) {
	t.Helper()
	if w.Code != http.StatusOK {
		t.Fatalf("/enrol = %d %s, want 200", w.Code, w.Body)
	}
	var a hostlink.Issued
	if err := json.Unmarshal(w.Body.Bytes(), &a); err != nil {
		t.Fatalf("answer %s: %v", w.Body, err)
	}
	cert, err := x509.ParseCertificate(a.Certificate)
	if err != nil {
		t.Fatal(err)
	}
	ca, err = x509.ParseCertificate(a.CA)
	if err != nil {
		t.Fatal(err)
	}
	return cert, ca
}

// envelopeOf decodes a refusal as httpwire's error envelope, failing on one
// with no message, remediation or request ID.
func envelopeOf(t *testing.T, w *httptest.ResponseRecorder) httpwire.Envelope {
	t.Helper()
	env, err := httpwire.DecodeEnvelope(w.Body.Bytes())
	if err != nil {
		t.Fatalf("refusal %q is not the envelope: %v", w.Body, err)
	}
	if env.Message == "" || env.Remediation == "" || env.RequestID == "" || w.Header().Get("Content-Type") != "application/json" {
		t.Errorf("refusal %s (Content-Type %q) lacks a message, a remediation or a request ID", w.Body, w.Header().Get("Content-Type"))
	}
	return env
}

func codeOf(t *testing.T, w *httptest.ResponseRecorder) string {
	t.Helper()
	return string(envelopeOf(t, w).Code)
}

func keyHash(key crypto.Signer) []byte {
	spki, err := x509.MarshalPKIXPublicKey(key.Public())
	if err != nil {
		panic(err)
	}
	h := sha256.Sum256(spki)
	return h[:]
}

func (f *fixture) pin(t *testing.T, name string) (store.Pin, bool) {
	t.Helper()
	var p store.Pin
	var found bool
	err := f.store.UpdateEnrol(t.Context(), func(tx *store.EnrolTx) error {
		var err error
		p, found, err = tx.Pin(name)
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	return p, found
}

func (f *fixture) putPin(t *testing.T, p *store.Pin) {
	t.Helper()
	if err := f.store.UpdateEnrol(t.Context(), func(tx *store.EnrolTx) error { return tx.PutPin(p) }); err != nil {
		t.Fatal(err)
	}
}
