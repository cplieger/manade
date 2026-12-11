// Package enrol is the pool's certificate authority and the enrolment of
// hosts on other machines: join tokens, key pins and /enrol.
package enrol

import (
	"bytes"
	"cmp"
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/sha256"
	"crypto/x509"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/netip"
	"sync"
	"sync/atomic"
	"time"

	"github.com/cplieger/go/errcode"
	"github.com/cplieger/go/httpserver/v3"
	"github.com/cplieger/go/httpwire"
	"github.com/cplieger/go/keylock"
	"github.com/cplieger/manade/internal/codes"
	"github.com/cplieger/manade/internal/config"
	"github.com/cplieger/manade/internal/hostlink"
	"github.com/cplieger/manade/internal/settings"
	"github.com/cplieger/manade/internal/store"
)

// tokenLife is how long a join token may be spent.
const tokenLife = 24 * time.Hour

// maxBody caps an /enrol request; a P-256 request is under 1 KiB.
const maxBody = 16 << 10

// Reason is why /enrol refused a request, the label it is counted under.
type Reason string

// The refusals' reasons, each the code it answers but BadRequest, which
// also counts a request of another method.
const (
	tokenUnknown     = Reason(codes.TokenUnknown)
	tokenExpired     = Reason(codes.TokenExpired)
	tokenUsed        = Reason(codes.TokenUsed)
	nameMismatch     = Reason(codes.NameMismatch)
	nameHeld         = Reason(codes.NameHeld)
	requestSignature = Reason(codes.RequestSignature)
	BadRequest       = Reason("bad_request")
	rateLimited      = Reason("rate_limited")
)

// Reasons answers every Reason, the closed set a counter is seeded with.
func Reasons() []Reason {
	return []Reason{tokenUnknown, tokenExpired, tokenUsed, nameMismatch, nameHeld, requestSignature, BadRequest, rateLimited}
}

// Recorder counts /enrol's refusals.
type Recorder interface {
	EnrolmentRefused(Reason)
}

// Options configures New; every field but Now and Log is required.
type Options struct {
	Store   *store.Store
	Secrets *settings.Secrets
	// Locks is the one lock per host name every pin change and every close
	// of a host's connections takes.
	Locks  *keylock.Set[string]
	Record Recorder
	// CloseHost closes every connection registered under the host named
	// name and returns once they are closed; it is called with the name's
	// lock held.
	CloseHost func(name string)
	// TLSServing reports that the TLS host listener's accept loop runs;
	// nil when HOSTS_LISTEN_ADDR is empty.
	TLSServing func() bool
	// Now is time.Now when nil.
	Now func() time.Time
	// Log is slog.Default() when nil.
	Log *slog.Logger
}

// Enrol makes join tokens, answers /enrol and /renew, and admits the TLS
// host listener's connections by their key pins.
type Enrol struct {
	failures *httpserver.FailureLimiter
	ca       atomic.Pointer[authority]
	server   atomic.Pointer[serverCert]
	ready    chan struct{}
	o        Options
	serverMu sync.Mutex
	once     sync.Once
}

// New answers an Enrol over o; Start loads its CA.
func New(o *Options) (*Enrol, error) {
	switch {
	case o.Store == nil, o.Secrets == nil, o.Locks == nil, o.Record == nil, o.CloseHost == nil:
		return nil, errors.New("enrol: Store, Secrets, Locks, Record and CloseHost are required")
	}
	e := &Enrol{o: *o, ready: make(chan struct{})}
	if e.o.Now == nil {
		e.o.Now = time.Now
	}
	e.o.Log = cmp.Or(o.Log, slog.Default())
	var err error
	e.failures, err = httpserver.NewFailureLimiter(httpserver.FailureLimits{
		Now: e.o.Now, PerKey: 10, PerKeyWindow: time.Minute, MaxKeys: 10_000,
		// Trust exempts a key from a global window, which /enrol keeps none
		// of; the limiter requires the fields.
		TrustPerGroup: 1, TrustWindow: time.Minute,
	})
	if err != nil {
		return nil, err
	}
	return e, nil
}

func (e *Enrol) now() time.Time { return e.o.Now() }

// fieldName is the host name's field, fieldAddress the dial address's.
const (
	fieldName    = "name"
	fieldAddress = "pool.host_address"
)

// FieldError refuses a join token's request: Field names the input, Code
// is its field code and Text says why.
type FieldError struct{ Field, Code, Text string }

// The field codes a FieldError carries.
const (
	CodeRequired = "required"
	CodeInvalid  = "invalid"
)

func (e *FieldError) Error() string { return e.Field + ": " + e.Text }

// TokenRequest asks for a join token.
type TokenRequest struct {
	// By is who asks, for the journal.
	By store.Actor
	// Name is the host's name.
	Name string
	// Address is pool.host_address, which the host dials first.
	Address string
}

// JoinToken is a join token as it is shown, once.
type JoinToken struct {
	ExpiresAt time.Time
	Token     string
}

// CreateToken makes a join token for q.Name and answers it, the one time
// it exists outside the host. Any refusal of q is a *FieldError.
func (e *Enrol) CreateToken(ctx context.Context, q *TokenRequest) (JoinToken, error) {
	if err := config.CheckHostName(q.Name); err != nil {
		return JoinToken{}, &FieldError{Field: fieldName, Code: CodeInvalid, Text: err.Error()}
	}
	if q.Name == hostlink.ControlPlaneName {
		return JoinToken{}, &FieldError{Field: fieldName, Code: CodeInvalid, Text: hostlink.ControlPlaneName + " is the control plane's own name"}
	}
	if q.Address == "" {
		return JoinToken{}, &FieldError{Field: fieldAddress, Code: CodeRequired, Text: "set pool.host_address to the control plane's IP and host listener port, which a host on another machine dials"}
	}
	if err := config.CheckDialAddress(q.Address); err != nil {
		return JoinToken{}, &FieldError{Field: fieldAddress, Code: CodeInvalid, Text: err.Error()}
	}
	unlock, err := e.o.Locks.Lock(ctx, q.Name)
	if err != nil {
		return JoinToken{}, err
	}
	defer unlock()
	a := e.authority()
	if refusal := e.checkListener(a); refusal != nil {
		return JoinToken{}, refusal
	}
	now := e.now()
	if refusal := e.checkTokenName(ctx, q, now); refusal != nil {
		return JoinToken{}, refusal
	}
	tok := hostlink.Token{Name: q.Name, Address: q.Address, CAKey: a.keyHash}
	_, _ = rand.Read(tok.Secret[:]) // never fails (Go 1.24+)
	hash := tok.Spent()
	j := store.Join{CreatedAt: now, ExpiresAt: now.Add(tokenLife), Name: q.Name}
	err = e.o.Store.UpdateEnrol(ctx, func(tx *store.EnrolTx) error {
		return errors.Join(tx.PutJoin(hash[:], &j), tx.JournalJoinTokenCreated(q.By, &j))
	})
	if err != nil {
		return JoinToken{}, err
	}
	return JoinToken{ExpiresAt: j.ExpiresAt, Token: tok.String()}, nil
}

// checkListener refuses a token while the TLS host listener is not
// serving, since its host could never enrol.
func (e *Enrol) checkListener(a *authority) error {
	const field = "HOSTS_LISTEN_ADDR"
	switch {
	case e.o.TLSServing == nil:
		return &FieldError{Field: field, Code: CodeRequired, Text: "it is empty, so the control plane serves no host on another machine"}
	case a == nil:
		return &FieldError{Field: field, Code: CodeInvalid, Text: "the host listener is held back because the pool CA's key does not open with the key file's key; restore the key file at KEY_PATH, or Reset the certificate authority to make a new CA"}
	case !e.o.TLSServing():
		return &FieldError{Field: field, Code: CodeInvalid, Text: "the host listener is not serving"}
	}
	return nil
}

// checkTokenName refuses a name a pending join or an enrolled host holding
// its name holds.
func (e *Enrol) checkTokenName(ctx context.Context, q *TokenRequest, now time.Time) error {
	var refusal error
	err := e.o.Store.ViewEnrol(ctx, func(v *store.EnrolView) error {
		p, found, err := v.Pin(q.Name)
		switch {
		case err != nil:
			return err
		case found && holdsName(&p, now):
			refusal = &FieldError{Field: fieldName, Code: CodeInvalid, Text: "an enrolled host holds this name"}
			return nil
		}
		held, err := pendingJoin(v, q.Name, now)
		if held {
			refusal = &FieldError{Field: fieldName, Code: CodeInvalid, Text: "a pending join holds this name until it is used, cancelled or expires"}
		}
		return err
	})
	if err != nil {
		return err
	}
	return refusal
}

// holdsName reports an enrolled host whose certificate last presented is
// set and unexpired.
func holdsName(p *store.Pin, now time.Time) bool {
	return len(p.Key) > 0 && now.Before(p.LastPresented)
}

// pending reports a join token neither used nor expired.
func pending(j *store.Join, now time.Time) bool { return j.UsedAt.IsZero() && now.Before(j.ExpiresAt) }

// verdict is the outcome of a request's checks.
type verdict struct {
	answer     *hostlink.Issued
	reason     Reason
	code       errcode.Code
	text       string
	retryAfter time.Duration
}

func refuse(reason Reason, text string) verdict {
	return verdict{reason: reason, code: errcode.Code(reason), text: text}
}

// wrongMethod is the refusal of a request to path by another method than
// POST, counted as BadRequest.
func wrongMethod(path string) verdict {
	return verdict{reason: BadRequest, code: "method_not_allowed", text: path + " takes POST"}
}

// unknownToken is the refusal of a token the store does not hold: never
// made, or deleted by Cancel join.
func unknownToken() verdict {
	return refuse(tokenUnknown, "this join token is unknown or was cancelled")
}

// errUnavailable is a request the control plane cannot decide now.
var errUnavailable = errors.New("enrol: unavailable")

// ServeEnrol answers POST /enrol. Ten refusals in a sliding minute from
// one address, an IPv6 address keyed by its /64, make it wait until the
// oldest is a minute old; an answer or a 503 charges nothing.
func (e *Enrol) ServeEnrol(w http.ResponseWriter, r *http.Request) {
	g := &gate{failures: e.failures, client: clientAddr(r)}
	v, err := e.decide(r, g)
	if !g.admit(err == nil && v.answer == nil) {
		v, err = g.refusal(), nil
	}
	if err != nil {
		e.o.Log.Error("An enrolment could not be answered", "error", err)
		codes.Catalog.WriteError(w, r, &httpwire.Error{Code: codes.Unavailable, Message: "the control plane cannot answer enrolments now"})
		return
	}
	e.write(w, r, v)
}

// gate asks the failure limiter about one request once: before the
// certificate a success issues, or at the answer, so a request the limiter
// throttles has written nothing (httpserver's FailureLimiter.Decide).
type gate struct {
	failures  *httpserver.FailureLimiter
	client    netip.Addr
	wait      time.Duration
	asked     bool
	throttled bool
}

// admit answers whether the request goes on, charging a failure when the
// first ask names one; a later ask answers the first's verdict.
func (g *gate) admit(failure bool) bool {
	if !g.asked {
		g.asked = true
		g.throttled, g.wait = g.failures.Decide(g.client, failure)
	}
	return !g.throttled
}

func (g *gate) refusal() verdict {
	v := refuse(rateLimited, "too many failed enrolments from this address")
	v.retryAfter = g.wait
	return v
}

func (e *Enrol) write(w http.ResponseWriter, r *http.Request, v verdict) {
	if v.answer != nil {
		writeIssued(w, v.answer)
		return
	}
	e.o.Record.EnrolmentRefused(v.reason)
	writeRefusal(w, r, &v)
}

func writeRefusal(w http.ResponseWriter, r *http.Request, v *verdict) {
	if v.code == "method_not_allowed" {
		w.Header().Set("Allow", http.MethodPost)
	}
	codes.Catalog.WriteError(w, r, &httpwire.Error{Code: v.code, Message: v.text, RetryAfter: v.retryAfter})
}

func writeIssued(w http.ResponseWriter, is *hostlink.Issued) {
	b, err := json.Marshal(is)
	if err != nil {
		panic(err) // two byte slices always encode
	}
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write(b)
}

// clientAddr answers the request's peer address, zero when it does not
// parse, which the limiter keys as one shared address.
func clientAddr(r *http.Request) netip.Addr {
	ap, err := netip.ParseAddrPort(r.RemoteAddr)
	if err != nil {
		return netip.Addr{}
	}
	return ap.Addr()
}

// parsed is a request that parsed and whose signature passed.
type parsed struct {
	req    *x509.CertificateRequest
	name   string
	secret [32]byte
}

// parse reads r's body; a refusal is answered in its verdict.
func parse(r *http.Request) (parsed, *verdict) {
	bad := func(text string) (parsed, *verdict) {
		v := refuse(BadRequest, text)
		return parsed{}, &v
	}
	if r.Method != http.MethodPost {
		v := wrongMethod(hostlink.EnrolPath)
		return parsed{}, &v
	}
	var q hostlink.EnrolRequest
	raw, err := io.ReadAll(io.LimitReader(r.Body, maxBody+1))
	if err != nil || len(raw) > maxBody {
		return bad("the body is not one JSON object of token, name and csr under 16 KiB")
	}
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.DisallowUnknownFields()
	if dec.Decode(&q) != nil || dec.Decode(&struct{}{}) != io.EOF {
		return bad("the body is not one JSON object of token, name and csr under 16 KiB")
	}
	secret, err := base64.RawURLEncoding.DecodeString(q.Token)
	if err != nil || len(secret) != 32 {
		return bad("the token's secret is not 32 bytes of unpadded base64url")
	}
	if q.Name == "" || len(q.CSR) == 0 {
		return bad("the body needs a name and a csr")
	}
	req, err := x509.ParseCertificateRequest(q.CSR)
	if err != nil {
		return bad("the certificate request does not decode")
	}
	if pub, ok := req.PublicKey.(*ecdsa.PublicKey); !ok || pub.Curve != elliptic.P256() {
		return bad("the certificate request's key is not ECDSA P-256")
	}
	// ParseCertificateRequest does not verify the signature, the only
	// proof that the caller holds the key.
	if req.CheckSignature() != nil {
		v := refuse(requestSignature, "the certificate request's signature does not verify")
		return parsed{}, &v
	}
	return parsed{req: req, name: q.Name, secret: [32]byte(secret)}, nil
}

// decide runs a request's checks and, when they pass, its enrolment.
func (e *Enrol) decide(r *http.Request, g *gate) (verdict, error) {
	p, v := parse(r)
	if v != nil {
		return *v, nil
	}
	hash := sha256.Sum256(p.secret[:])
	var j store.Join
	var found bool
	err := e.o.Store.ViewEnrol(r.Context(), func(v *store.EnrolView) (err error) {
		j, found, err = v.Join(hash[:])
		return err
	})
	if err != nil {
		return verdict{}, err
	}
	if !found {
		return unknownToken(), nil
	}
	unlock, err := e.o.Locks.Lock(r.Context(), j.Name)
	if err != nil {
		return verdict{}, err
	}
	defer unlock()
	a := e.authority()
	if a == nil {
		return verdict{}, fmt.Errorf("%w: the pool CA is held", errUnavailable)
	}
	return e.enrolLocked(r.Context(), a, hash[:], &p, g)
}

// enrolLocked decides and writes an enrolment under its name's lock.
func (e *Enrol) enrolLocked(ctx context.Context, a *authority, hash []byte, p *parsed, g *gate) (verdict, error) {
	now := e.now()
	st, err := e.readState(ctx, hash)
	if err != nil {
		return verdict{}, err
	}
	key := sha256.Sum256(p.req.RawSubjectPublicKeyInfo)
	if v, refused := st.check(p.name, key[:], now); refused {
		return v, nil
	}
	if !g.admit(false) {
		return g.refusal(), nil
	}
	if st.lostAnswer(key[:]) {
		e.o.Log.Info("An enrolment whose answer was lost was answered again", "host", st.join.Name)
	} else {
		refused, serr := e.spend(ctx, hash, &st, key[:])
		if serr != nil {
			return verdict{}, serr
		}
		if refused != nil {
			return *refused, nil
		}
		e.o.CloseHost(st.join.Name)
	}
	cert, err := a.issueHost(st.join.Name, p.req.PublicKey, now)
	if err != nil {
		return verdict{}, err
	}
	return verdict{answer: &hostlink.Issued{Certificate: cert.Raw, CA: a.cert.Raw}}, nil
}

// spend marks the token used and pins key in one transaction that compares
// the token's state, answering its refusal when another enrolment spent it
// first or it expired while the enrolment waited for the writer. The name
// lock serializes one process only; this comparison is what keeps a token to
// one certificate, so the CA signs only after it commits.
func (e *Enrol) spend(ctx context.Context, hash []byte, st *enrolState, key []byte) (refused *verdict, err error) {
	err = e.o.Store.UpdateEnrol(ctx, func(tx *store.EnrolTx) error {
		j, found, rerr := tx.Join(hash)
		if rerr != nil {
			return rerr
		}
		now := e.now()
		switch {
		case !found || !j.UsedAt.IsZero():
			v := refuse(tokenUsed, "this join token was already spent")
			refused = &v
			return nil
		case !now.Before(j.ExpiresAt):
			v := refuse(tokenExpired, "this join token expired")
			refused = &v
			return nil
		}
		st.join.UsedAt = now
		return errors.Join(tx.PutJoin(hash, &st.join), tx.PutPin(&store.Pin{EnrolledAt: now, Name: st.join.Name, Key: key}),
			tx.JournalEnrolled(&st.join, st.pinned))
	})
	return refused, err
}

// enrolState is what a token's enrolment reads.
type enrolState struct {
	join          store.Join
	pin           store.Pin
	found, pinned bool
}

func (e *Enrol) readState(ctx context.Context, hash []byte) (st enrolState, err error) {
	err = e.o.Store.ViewEnrol(ctx, func(v *store.EnrolView) (err error) {
		if st.join, st.found, err = v.Join(hash); err != nil || !st.found {
			return err
		}
		st.pin, st.pinned, err = v.Pin(st.join.Name)
		return err
	})
	return st, err
}

// lostAnswer reports a used token whose host's pin is key and has
// presented no certificate: its answer was lost, and is given again.
func (st *enrolState) lostAnswer(key []byte) bool {
	return !st.join.UsedAt.IsZero() && st.pinned && bytes.Equal(st.pin.Key, key) && st.pin.LastPresented.IsZero()
}

// check answers the refusal of a request for name by key, if any. The
// lost-answer test runs before the expiry: possession of the pinned key is
// the proof, and the pin already exists.
func (st *enrolState) check(name string, key []byte, now time.Time) (verdict, bool) {
	switch {
	case !st.found:
		return unknownToken(), true
	case st.lostAnswer(key):
		return verdict{}, false
	case !now.Before(st.join.ExpiresAt):
		return refuse(tokenExpired, "this join token expired"), true
	case !st.join.UsedAt.IsZero():
		return refuse(tokenUsed, "this join token was already spent"), true
	case name != st.join.Name:
		return refuse(nameMismatch, "this join token is for another host's name"), true
	case st.pinned && holdsName(&st.pin, now):
		return refuse(nameHeld, "an enrolled host holds this name"), true
	}
	return verdict{}, false
}
