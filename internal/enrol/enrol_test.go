package enrol

import (
	"bytes"
	"context"
	"crypto"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/mldsa"
	"crypto/rand"
	"crypto/sha256"
	"crypto/x509"
	"encoding/base64"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/cplieger/go/core/errcode"
	"github.com/cplieger/go/httpwire"
	"github.com/cplieger/manade/internal/hostlink"
	"github.com/cplieger/manade/internal/store"
)

func TestATokenNamesTheHostTheAddressAndTheCA(t *testing.T) {
	f := newEnrol(t)
	jt, err := f.e.CreateToken(t.Context(), &TokenRequest{Name: "nas", Address: "192.0.2.1:7464"})
	if err != nil {
		t.Fatal(err)
	}
	if !jt.ExpiresAt.Equal(t0.Add(10 * time.Minute)) {
		t.Errorf("the token expires at %v, want ten minutes after it is made", jt.ExpiresAt)
	}
	tok, err := hostlink.ParseToken(jt.Token)
	if err != nil {
		t.Fatal(err)
	}
	ca := f.e.authority().cert
	if tok.Name != "nas" || tok.Address != "192.0.2.1:7464" || tok.CAKey != sha256.Sum256(ca.RawSubjectPublicKeyInfo) {
		t.Errorf("token %+v, want nas, 192.0.2.1:7464 and the CA key's SHA-256", tok)
	}
	if tok.Secret == ([32]byte{}) {
		t.Error("the token's secret is zero")
	}
	h := sha256.Sum256(tok.Secret[:])
	err = f.store.ViewEnrol(t.Context(), func(v *store.EnrolView) error {
		j, found, err := v.Join(h[:])
		if err == nil && (!found || j.Name != "nas" || !j.ExpiresAt.Equal(t0.Add(10*time.Minute)) || !j.UsedAt.IsZero()) {
			t.Errorf("the store keeps %+v, %v under the secret's hash; want nas, expiring in ten minutes", j, found)
		}
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
}

func TestCreateTokenRefusals(t *testing.T) {
	f := newEnrol(t)
	for name, tc := range map[string]struct {
		req  TokenRequest
		want string
	}{
		"bad name":         {TokenRequest{Name: "Bad_Name", Address: "192.0.2.1:7464"}, "name pattern"},
		"control plane":    {TokenRequest{Name: hostlink.ControlPlaneName, Address: "192.0.2.1:7464"}, "name pattern"},
		"no address":       {TokenRequest{Name: "new", Address: ""}, "host_address_unusable"},
		"address no port":  {TokenRequest{Name: "new", Address: "192.0.2.1"}, "host_address_unusable"},
		"address bad port": {TokenRequest{Name: "new", Address: "192.0.2.1:0"}, "host_address_unusable"},
		"address half":     {TokenRequest{Name: "new", Address: "cp.example"}, "host_address_unusable"},
		"address wildcard": {TokenRequest{Name: "new", Address: "0.0.0.0:7464"}, "host_address_unusable"},
	} {
		t.Run(name, func(t *testing.T) {
			_, err := f.e.CreateToken(t.Context(), &tc.req)
			if got := refusalOf(err); got != tc.want {
				t.Errorf("CreateToken(%+v) = %v (%q), want %q", tc.req, err, got, tc.want)
			}
		})
	}
}

// refusalOf answers a CreateToken refusal as "<path> <field code>" for its
// one field, or as the code of a *httpwire.Error with a message.
func refusalOf(err error) string {
	if fe, ok := errors.AsType[errcode.FieldErrors](err); ok && len(fe) == 1 {
		return fe[0].Path + " " + string(fe[0].Code)
	}
	if he, ok := errors.AsType[*httpwire.Error](err); ok && he.Message != "" {
		return string(he.Code)
	}
	return ""
}

// A token that expires while its enrolment waits for the store's writer is
// refused: the spend reads the clock inside its own transaction.
func TestATokenExpiringBeforeItsSpendIsRefused(t *testing.T) {
	f := newEnrol(t)
	tok := f.token(t, "fresh")
	f.clock.mu.Lock()
	f.clock.t, f.clock.step = t0.Add(tokenLife).Add(-time.Nanosecond), time.Nanosecond
	f.clock.mu.Unlock()
	w := f.send(t, http.MethodPost, body(t, &tok, "fresh", csr(t, hostKey(t))), "198.51.100.200:1")
	if w.Code != http.StatusForbidden || codeOf(t, w) != string(tokenExpired) {
		t.Errorf("an enrolment whose token expired before its spend = %d %s, want 403 %s", w.Code, w.Body, tokenExpired)
	}
	if _, pinned := f.pin(t, "fresh"); pinned {
		t.Error("the expired token pinned a key")
	}
}

func TestAnUnusableHostAddressNamesTheSettingNotItsValue(t *testing.T) {
	f := newEnrol(t)
	for addr, want := range map[string]string{
		"":             "installation.host_address is empty: set it to the control plane's address or name",
		"0.0.0.0:7464": "installation.host_address is not an address a host dials: want the control plane's own address, not a wildcard address",
	} {
		_, err := f.e.CreateToken(t.Context(), &TokenRequest{Name: "new", Address: addr})
		he, ok := errors.AsType[*httpwire.Error](err)
		if !ok || !strings.HasPrefix(he.Message, want) || (addr != "" && strings.Contains(he.Message, addr)) {
			t.Errorf("CreateToken with installation.host_address %q = %v, want a message starting %q that does not quote the value", addr, err, want)
		}
	}
}

func TestCreateTokenRefusalHidesTheName(t *testing.T) {
	f := newEnrol(t)
	_, err := f.e.CreateToken(t.Context(), &TokenRequest{Name: "Canary_Name", Address: "192.0.2.1:7464"})
	if got := refusalOf(err); got != "name pattern" || strings.Contains(strings.ToLower(err.Error()), "canary") {
		t.Errorf("CreateToken = %v (%q), want a name pattern refusal that does not name the host", err, got)
	}
}

// A host that has the name keeps it until the one with the new token comes. A token that
// nobody has used ends with the next one.
func TestANewTokenTakesANameOver(t *testing.T) {
	f := newEnrol(t)
	first := f.token(t, "nas")
	old := hostKey(t)
	answerOf(t, f.enrol(t, &first, old))
	lost, next := f.token(t, "nas"), f.token(t, "nas")
	if p, _ := f.pin(t, "nas"); !bytes.Equal(p.Key, keyHash(old)) {
		t.Error("the host lost its name before the new one came")
	}
	if w := f.enrol(t, &lost, hostKey(t)); codeOf(t, w) != string(tokenUnknown) {
		t.Errorf("a token that a newer one ended = %d %s, want it unknown", w.Code, w.Body)
	}
	fresh := hostKey(t)
	answerOf(t, f.enrol(t, &next, fresh))
	if p, _ := f.pin(t, "nas"); !bytes.Equal(p.Key, keyHash(fresh)) {
		t.Error("the name is not the new host's")
	}
}

// Who read a host before another one took its name saves nothing over that.
func TestAnotherHostHasAnotherTag(t *testing.T) {
	f := newEnrol(t)
	if err := f.store.Serve(t.Context()); err != nil {
		t.Fatal(err)
	}
	tag := func() string {
		t.Helper()
		o, err := f.store.Overview(t.Context())
		if err != nil {
			t.Fatal(err)
		}
		return o.Tags["hosts[default]"]
	}
	tok := f.token(t, "default")
	before := tag()
	answerOf(t, f.enrol(t, &tok, hostKey(t)))
	if after := tag(); before == "" || after == before {
		t.Errorf("the tag is %q before and after another host joined, want a new one", after)
	}
}

// A token and what is saved with it are there together or not at all.
func TestATokenIsSavedWithItsHost(t *testing.T) {
	f := newEnrol(t)
	refused := errors.New("refused")
	_, err := f.e.CreateToken(t.Context(), &TokenRequest{
		Name: "nas", Address: "192.0.2.1:7464",
		Save: func(ctx context.Context, with func(*store.EnrolTx) error) error {
			return f.store.UpdateEnrol(ctx, func(tx *store.EnrolTx) error { return errors.Join(with(tx), refused) })
		},
	})
	var waits bool
	if verr := f.store.ViewEnrol(t.Context(), func(v *store.EnrolView) (err error) {
		waits, err = v.PendingJoin("nas", t0)
		return err
	}); !errors.Is(err, refused) || verr != nil || waits {
		t.Errorf("CreateToken = %v, and a token waits: %v, %v; want none", err, waits, verr)
	}
}

// A host that was taken away is let go, and one that has joined under its name since
// stays.
func TestAHostThatWasTakenAwayIsLetGo(t *testing.T) {
	f := newEnrol(t)
	if f.e.LetGo(t.Context(), "nas"); !slices.Equal(f.closer.closed(), []string{"nas"}) {
		t.Errorf("closed %q, want nas closed", f.closer.closed())
	}
	tok := f.token(t, "nas")
	answerOf(t, f.enrol(t, &tok, hostKey(t)))
	before := len(f.closer.closed())
	if f.e.LetGo(t.Context(), "nas"); len(f.closer.closed()) != before {
		t.Errorf("closed %q, want one that joined since left", f.closer.closed())
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if f.e.LetGo(ctx, "nas"); len(f.closer.closed()) != before+1 {
		t.Errorf("closed %q where nobody can say who has the name, want it closed", f.closer.closed())
	}
}

func TestEnrolAnswersACertificateForTheTokensNameOnly(t *testing.T) {
	f := newEnrol(t)
	tok := f.token(t, "nas")
	key := hostKey(t)
	f.clock.Set(t0.Add(time.Minute))
	w := f.post(t, body(t, &tok, "nas", csr(t, key, "nas", "other.example")), "192.0.2.1:5000")
	cert, ca := answerOf(t, w)
	if !bytes.Equal(ca.Raw, f.e.authority().cert.Raw) {
		t.Error("the answered CA is not the pool CA")
	}
	if !slices.Equal(cert.DNSNames, []string{"nas"}) || len(cert.IPAddresses)+len(cert.URIs)+len(cert.EmailAddresses) != 0 {
		t.Errorf("certificate names %v %v %v %v, want nas alone", cert.DNSNames, cert.IPAddresses, cert.URIs, cert.EmailAddresses)
	}
	if !slices.Equal(cert.ExtKeyUsage, []x509.ExtKeyUsage{x509.ExtKeyUsageClientAuth}) || cert.IsCA {
		t.Errorf("certificate usage %v, CA %v; want client authentication only", cert.ExtKeyUsage, cert.IsCA)
	}
	at := t0.Add(time.Minute)
	if !cert.NotBefore.Equal(at.Add(-time.Hour)) || !cert.NotAfter.Equal(at.AddDate(1, 0, 0)) {
		t.Errorf("certificate validity %v to %v, want an hour before %v to a year after it", cert.NotBefore, cert.NotAfter, at)
	}
	if !bytes.Equal(keyHash(key), func() []byte { h := sha256.Sum256(cert.RawSubjectPublicKeyInfo); return h[:] }()) {
		t.Error("the certificate is not for the request's key")
	}
	pool := x509.NewCertPool()
	pool.AddCert(ca)
	if _, err := cert.Verify(x509.VerifyOptions{Roots: pool, CurrentTime: at, KeyUsages: []x509.ExtKeyUsage{x509.ExtKeyUsageClientAuth}}); err != nil {
		t.Errorf("the certificate does not chain to the CA: %v", err)
	}
	p, found := f.pin(t, "nas")
	if !found || !bytes.Equal(p.Key, keyHash(key)) || !p.LastPresented.IsZero() || !p.EnrolledAt.Equal(at) {
		t.Errorf("pin %+v, %v; want the request's key, no certificate last presented", p, found)
	}
	if got := f.closer.closed(); !slices.Equal(got, []string{"nas"}) {
		t.Errorf("connections closed for %v, want nas", got)
	}
	if got := f.rec.reasons(); len(got) != 0 {
		t.Errorf("an answered /enrol counted refusals %v", got)
	}
}

func TestARejoinReplacesThePin(t *testing.T) {
	f := newEnrol(t)
	f.putPin(t, &store.Pin{Name: "nas", Key: []byte{1}, LastPresented: t0.Add(-time.Hour)})
	tok := f.token(t, "nas")
	key := hostKey(t)
	answerOf(t, f.enrol(t, &tok, key))
	if p, _ := f.pin(t, "nas"); !bytes.Equal(p.Key, keyHash(key)) || !p.LastPresented.IsZero() {
		t.Errorf("pin after a re-join %+v, want the new key and no certificate last presented", p)
	}
}

func TestALostAnswerIsAnsweredAgainAfterTheTokenExpires(t *testing.T) {
	f := newEnrol(t)
	tok := f.token(t, "nas")
	key := hostKey(t)
	f.clock.Set(t0.Add(5 * time.Minute))
	answerOf(t, f.enrol(t, &tok, key))
	before, _ := f.pin(t, "nas")

	f.clock.Set(t0.Add(25 * time.Hour))
	cert, _ := answerOf(t, f.enrol(t, &tok, key))
	if !cert.NotBefore.Equal(t0.Add(24 * time.Hour)) {
		t.Errorf("the re-answer's NotBefore %v, want a fresh certificate issued at the retry", cert.NotBefore)
	}
	if after, _ := f.pin(t, "nas"); !after.EnrolledAt.Equal(before.EnrolledAt) || !bytes.Equal(after.Key, before.Key) {
		t.Errorf("the re-answer changed the pin: %+v, was %+v", after, before)
	}
	if got := f.closer.closed(); len(got) != 1 {
		t.Errorf("connections closed %v, want only the first answer's", got)
	}
	if got := f.rec.reasons(); len(got) != 0 {
		t.Errorf("the re-answer counted refusals %v", got)
	}

	if w := f.enrol(t, &tok, hostKey(t)); w.Code != http.StatusForbidden || codeOf(t, w) != string(tokenExpired) {
		t.Errorf("another key after expiry = %d %s, want 403 token_expired", w.Code, w.Body)
	}
}

func TestAUsedTokenWithAnotherKeyIsSpent(t *testing.T) {
	f := newEnrol(t)
	tok := f.token(t, "nas")
	answerOf(t, f.enrol(t, &tok, hostKey(t)))
	if w := f.enrol(t, &tok, hostKey(t)); w.Code != http.StatusForbidden || codeOf(t, w) != string(tokenUsed) {
		t.Errorf("another key = %d %s, want 403 token_used", w.Code, w.Body)
	}
}

func TestAPresentedPinIsNotAnsweredAgain(t *testing.T) {
	f := newEnrol(t)
	tok := f.token(t, "nas")
	key := hostKey(t)
	answerOf(t, f.enrol(t, &tok, key))
	p, _ := f.pin(t, "nas")
	p.LastPresented = t0.AddDate(1, 0, 0)
	f.putPin(t, &p)
	if w := f.enrol(t, &tok, key); w.Code != http.StatusForbidden || codeOf(t, w) != string(tokenUsed) {
		t.Errorf("the pinned key once presented = %d %s, want 403 token_used", w.Code, w.Body)
	}
}

func TestConcurrentEnrolsOnOneTokenAnswerOne(t *testing.T) {
	f := newEnrol(t)
	tok := f.token(t, "nas")
	bodies := [][]byte{body(t, &tok, "nas", csr(t, hostKey(t))), body(t, &tok, "nas", csr(t, hostKey(t)))}
	codes := make([]int, 2)
	var wg sync.WaitGroup
	for i := range bodies {
		wg.Go(func() { codes[i] = f.post(t, bodies[i], fmt.Sprintf("192.0.2.%d:1", i+1)).Code })
	}
	wg.Wait()
	slices.Sort(codes)
	if !slices.Equal(codes, []int{http.StatusOK, http.StatusForbidden}) {
		t.Errorf("two /enrol on one token answered %v, want one 200 and one 403", codes)
	}
}

// The store's spend decides which of two enrolments on one token gets a
// certificate, so a second Enrol over the store, holding locks of its own,
// cannot have a second one signed.
func TestOneTokenSignsOneCertificateWhateverAnswersIt(t *testing.T) {
	f := newEnrol(t)
	servers := []*Enrol{f.e, f.start(t, f.keys.Sealer())}
	for i := range 20 {
		name := fmt.Sprintf("nas-%d", i)
		tok := f.token(t, name)
		keys := []*mldsa.PrivateKey{hostKey(t), hostKey(t)}
		answers := make([]*httptest.ResponseRecorder, 2)
		start := make(chan struct{})
		var wg sync.WaitGroup
		for j := range servers {
			r := httptest.NewRequestWithContext(t.Context(), http.MethodPost, "/enrol", bytes.NewReader(body(t, &tok, name, csr(t, keys[j]))))
			r.RemoteAddr = fmt.Sprintf("192.0.2.%d:1", 2*i+j+1)
			wg.Go(func() {
				<-start
				answers[j] = httptest.NewRecorder()
				servers[j].ServeEnrol(answers[j], r)
			})
		}
		close(start)
		wg.Wait()
		won := slices.IndexFunc(answers, func(w *httptest.ResponseRecorder) bool { return w.Code == http.StatusOK })
		if won < 0 || answers[1-won].Code == http.StatusOK {
			t.Fatalf("%s: two /enrol on one token answered %d and %d, want one 200", name, answers[0].Code, answers[1].Code)
		}
		lost := answers[1-won]
		if lost.Code != http.StatusForbidden || codeOf(t, lost) != string(tokenUsed) {
			t.Errorf("%s: the other enrolment = %d %s, want 403 token_used", name, lost.Code, lost.Body)
		}
		cert, _ := answerOf(t, answers[won])
		if !keys[won].PublicKey().Equal(cert.PublicKey) {
			t.Errorf("%s: the certificate is not for the winning request's key", name)
		}
		if p, _ := f.pin(t, name); !bytes.Equal(p.Key, keyHash(keys[won])) {
			t.Errorf("%s: the pin is %x, want the certificate's key %x", name, p.Key, keyHash(keys[won]))
		}
	}
}

// csrOf answers a request by the key that make answers.
func csrOf[K crypto.Signer](t *testing.T, make func() (K, error)) []byte {
	t.Helper()
	k, err := make()
	if err != nil {
		t.Fatal(err)
	}
	return csr(t, k)
}

func TestEveryRefusalIsCountedUnderADeclaredReason(t *testing.T) {
	f := newEnrol(t)
	expired := f.token(t, "expired")
	f.clock.Set(t0.Add(24 * time.Hour))
	used := f.token(t, "used")
	answerOf(t, f.enrol(t, &used, hostKey(t)))
	fresh := f.token(t, "fresh")

	good := csr(t, hostKey(t))
	badSig := slices.Clone(good)
	badSig[len(badSig)-1] ^= 1
	secret := base64.RawURLEncoding.EncodeToString(fresh.Secret[:])
	unknown := hostlink.Token{Name: "fresh", Address: "192.0.2.1:7464", Secret: [32]byte{9}}
	cases := map[string]struct {
		method string
		body   []byte
		status int
		reason Reason
	}{
		"unknown token":     {http.MethodPost, body(t, &unknown, "fresh", good), 403, tokenUnknown},
		"expired":           {http.MethodPost, body(t, &expired, "expired", good), 403, tokenExpired},
		"used":              {http.MethodPost, body(t, &used, "used", good), 403, tokenUsed},
		"name mismatch":     {http.MethodPost, body(t, &fresh, "other", good), 403, nameMismatch},
		"signature":         {http.MethodPost, body(t, &fresh, "fresh", badSig), 400, requestSignature},
		"truncated request": {http.MethodPost, body(t, &fresh, "fresh", good[:len(good)-12]), 400, BadRequest},
		"oversized body": {http.MethodPost, []byte(`{"token":"` + secret + `","name":"fresh","csr":"` +
			strings.Repeat("A", maxBody) + `"}`), 400, BadRequest},
		"padded past the limit": {http.MethodPost, append(body(t, &fresh, "fresh", good), bytes.Repeat([]byte(" "), maxBody)...), 400, BadRequest},
		"malformed JSON":        {http.MethodPost, []byte(`{"token":`), 400, BadRequest},
		"unknown member":        {http.MethodPost, []byte(`{"token":"` + secret + `","name":"fresh","csr":"AAAA","x":1}`), 400, BadRequest},
		"missing request":       {http.MethodPost, []byte(`{"token":"` + secret + `","name":"fresh"}`), 400, BadRequest},
		"short secret":          {http.MethodPost, []byte(`{"token":"AAAA","name":"fresh","csr":"AAAA"}`), 400, BadRequest},
		"P-384 key": {http.MethodPost, body(t, &fresh, "fresh", csrOf(t, func() (*ecdsa.PrivateKey, error) {
			return ecdsa.GenerateKey(elliptic.P384(), rand.Reader)
		})), 400, BadRequest},
		"a weaker key": {http.MethodPost, body(t, &fresh, "fresh", csrOf(t, func() (*mldsa.PrivateKey, error) { return mldsa.GenerateKey(mldsa.MLDSA44()) })), 400, BadRequest},
	}
	covered := map[Reason]bool{rateLimited: true} // TestTenFailuresAMinuteWaitTheAddress
	n := 0
	for name, c := range cases {
		covered[c.reason] = true
		n++
		remote := fmt.Sprintf("198.51.100.%d:1", n)
		t.Run(name, func(t *testing.T) {
			before := len(f.rec.reasons())
			w := f.send(t, c.method, c.body, remote)
			if w.Code != c.status || codeOf(t, w) != string(c.reason) {
				t.Errorf("= %d %s, want %d %s", w.Code, w.Body, c.status, c.reason)
			}
			if got := f.rec.reasons(); len(got) != before+1 || got[len(got)-1] != c.reason {
				t.Errorf("counted %v after %d, want one %s", got, before, c.reason)
			}
		})
	}
	t.Run("GET", func(t *testing.T) {
		before := len(f.rec.reasons())
		w := f.send(t, http.MethodGet, nil, "198.51.100.200:1")
		if w.Code != http.StatusMethodNotAllowed || codeOf(t, w) != "method_not_allowed" || w.Header().Get("Allow") != http.MethodPost {
			t.Errorf("= %d %s (Allow %q), want 405 method_not_allowed allowing POST", w.Code, w.Body, w.Header().Get("Allow"))
		}
		if got := f.rec.reasons(); len(got) != before+1 || got[len(got)-1] != BadRequest {
			t.Errorf("counted %v after %d, want one bad_request", got, before)
		}
	})
	for _, r := range Reasons() {
		if !covered[r] {
			t.Errorf("reason %s has no 4xx path in this table", r)
		}
	}
}

// Ten refusals in a sliding minute make an address wait until the oldest is
// a minute old, whatever it presents meanwhile, and a request it waits out
// writes nothing.
func TestTenFailuresAMinuteWaitTheAddress(t *testing.T) {
	f := newEnrol(t)
	tok, elsewhere := f.token(t, "nas"), f.token(t, "nas2")
	other := hostlink.Token{Name: "nas", Address: "192.0.2.1:7464", Secret: [32]byte{9}}
	for range 10 {
		if w := f.post(t, body(t, &other, "nas", csr(t, hostKey(t))), "203.0.113.9:1"); w.Code != http.StatusForbidden {
			t.Fatalf("an unknown token = %d, want 403", w.Code)
		}
	}
	f.clock.Set(t0.Add(20 * time.Second))
	w := f.post(t, body(t, &tok, "nas", csr(t, hostKey(t))), "203.0.113.9:2")
	if w.Code != http.StatusTooManyRequests || codeOf(t, w) != string(rateLimited) || w.Header().Get("Retry-After") != "40" || envelopeOf(t, w).RetryAfterMS != 40_000 {
		t.Errorf("the 11th = %d %s (Retry-After %q), want 429 rate_limited with Retry-After 40", w.Code, w.Body, w.Header().Get("Retry-After"))
	}
	f.clock.Set(t0.Add(59*time.Second + 500*time.Millisecond))
	w = f.send(t, http.MethodPost, []byte(`{"token":`), "203.0.113.9:3")
	if w.Code != http.StatusTooManyRequests || codeOf(t, w) != string(rateLimited) || w.Header().Get("Retry-After") != "1" {
		t.Errorf("a malformed body while waiting = %d %s (Retry-After %q), want 429 rate_limited with Retry-After 1", w.Code, w.Body, w.Header().Get("Retry-After"))
	}
	if got := f.rec.reasons(); len(got) != 12 || got[10] != rateLimited || got[11] != rateLimited {
		t.Errorf("counted %v, want ten token_unknown and two rate_limited", got)
	}
	answerOf(t, f.post(t, body(t, &elsewhere, "nas2", csr(t, hostKey(t))), "203.0.113.10:1"))
	f.clock.Set(t0.Add(time.Minute))
	answerOf(t, f.post(t, body(t, &tok, "nas", csr(t, hostKey(t))), "203.0.113.9:4"))
}

// An enrolment answered and a request the control plane could not decide
// charge the address nothing.
func TestOnlyRefusalsMakeAnAddressWait(t *testing.T) {
	f := newEnrol(t)
	for i := range 11 {
		tok := f.token(t, fmt.Sprintf("h%d", i))
		answerOf(t, f.enrol(t, &tok, hostKey(t)))
	}
	tok := f.token(t, "last")
	gone, cancel := context.WithCancel(t.Context())
	cancel()
	for range 11 {
		r := httptest.NewRequestWithContext(gone, http.MethodPost, "/enrol", bytes.NewReader(body(t, &tok, "last", csr(t, hostKey(t)))))
		r.RemoteAddr = "192.0.2.1:5000"
		w := httptest.NewRecorder()
		f.e.ServeEnrol(w, r)
		if w.Code != http.StatusServiceUnavailable || codeOf(t, w) != "unavailable" {
			t.Fatalf("an enrolment whose request ended = %d %s, want 503 unavailable", w.Code, w.Body)
		}
	}
	answerOf(t, f.enrol(t, &tok, hostKey(t)))
}
