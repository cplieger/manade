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
	"math"
	"net/http"
	"net/netip"
	"strconv"
	"sync"
	"sync/atomic"
	"time"

	"github.com/cplieger/access"
	"github.com/cplieger/access/ratelimit"
	"github.com/cplieger/go/keylock"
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

// The refusals' reasons.
const (
	TokenUnknown     Reason = "token_unknown"
	TokenExpired     Reason = "token_expired"
	TokenUsed        Reason = "token_used"
	NameMismatch     Reason = "name_mismatch"
	NameHeld         Reason = "name_held"
	RequestSignature Reason = "request_signature"
	BadRequest       Reason = "bad_request"
	RateLimited      Reason = "rate_limited"
)

// Reasons answers every Reason, the closed set a counter is seeded with.
func Reasons() []Reason {
	return []Reason{TokenUnknown, TokenExpired, TokenUsed, NameMismatch, NameHeld, RequestSignature, BadRequest, RateLimited}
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
	Locks *keylock.Set[string]
	// Limiter is NewLimiter's.
	Limiter *ratelimit.Limiter
	Record  Recorder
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
	ca     atomic.Pointer[authority]
	server atomic.Pointer[serverCert]
	ready  chan struct{}
	o      Options
	// caMu orders Reset the CA's swap against every read of the CA that
	// issues or signs under it: a token made or an /enrol answered holds
	// it shared, so none straddles the swap.
	caMu     sync.RWMutex
	serverMu sync.Mutex
	once     sync.Once
}

// New answers an Enrol over o; Start loads its CA.
func New(o *Options) (*Enrol, error) {
	switch {
	case o.Store == nil, o.Secrets == nil, o.Locks == nil, o.Limiter == nil, o.Record == nil, o.CloseHost == nil:
		return nil, errors.New("enrol: Store, Secrets, Locks, Limiter, Record and CloseHost are required")
	}
	e := &Enrol{o: *o, ready: make(chan struct{})}
	if e.o.Now == nil {
		e.o.Now = time.Now
	}
	e.o.Log = cmp.Or(o.Log, slog.Default())
	return e, nil
}

// NewLimiter answers /enrol's limiter: ten failures in a sliding minute
// from one address, an IPv6 address keyed by its /64, make it wait until
// the oldest is a minute old. It prunes until ctx ends or Shutdown.
func NewLimiter(ctx context.Context) (*ratelimit.Limiter, error) {
	cfg := ratelimit.DefaultConfig()
	cfg.IP = ratelimit.Rate{Limit: 10, Window: time.Minute}
	// /enrol carries no device cookie; the limiter requires a sealer anyway.
	cfg.Devices = access.NewEphemeralSealer()
	return ratelimit.New(ctx, cfg)
}

func (e *Enrol) now() time.Time { return e.o.Now() }

// fieldName is the host name's field.
const fieldName = "name"

// FieldError refuses a join token's request: Field names the input, Text
// says why.
type FieldError struct{ Field, Text string }

func (e *FieldError) Error() string { return e.Field + ": " + e.Text }

// TokenRequest asks for a join token.
type TokenRequest struct {
	// By is who asks, for the journal.
	By store.Actor
	// Name is the host's name.
	Name string
	// Address is pool.host_address, which the host dials first.
	Address string
	// CopyFrom names the host whose settings the new host takes.
	CopyFrom string
}

// CreateToken makes a join token for q.Name and answers its string, the
// one time it exists outside the host. Any refusal of q is a *FieldError.
func (e *Enrol) CreateToken(ctx context.Context, q *TokenRequest) (string, error) {
	if err := config.CheckHostName(q.Name); err != nil {
		return "", &FieldError{Field: fieldName, Text: err.Error()}
	}
	if q.Name == hostlink.ControlPlaneName {
		return "", &FieldError{Field: fieldName, Text: hostlink.ControlPlaneName + " is the control plane's own name"}
	}
	if err := checkAddress(q.Address); err != nil {
		return "", &FieldError{Field: "pool.host_address", Text: err.Error()}
	}
	unlock, err := e.o.Locks.Lock(ctx, q.Name)
	if err != nil {
		return "", err
	}
	defer unlock()
	e.caMu.RLock()
	defer e.caMu.RUnlock()
	a := e.authority()
	if refusal := e.checkListener(a); refusal != nil {
		return "", refusal
	}
	now := e.now()
	if refusal := e.checkTokenName(ctx, q, now); refusal != nil {
		return "", refusal
	}
	tok := Token{Name: q.Name, Address: q.Address, CAKey: a.keyHash}
	_, _ = rand.Read(tok.Secret[:]) // never fails (Go 1.24+)
	hash := sha256.Sum256(tok.Secret[:])
	j := store.Join{CreatedAt: now, ExpiresAt: now.Add(tokenLife), Name: q.Name, CopyFrom: q.CopyFrom}
	err = e.o.Store.UpdateEnrol(ctx, func(tx *store.EnrolTx) error {
		return errors.Join(tx.PutJoin(hash[:], &j), tx.JournalJoinTokenCreated(q.By, &j))
	})
	if err != nil {
		return "", err
	}
	return tok.String(), nil
}

// checkListener refuses a token while the TLS host listener is not
// serving, since its host could never enrol.
func (e *Enrol) checkListener(a *authority) error {
	const field = "HOSTS_LISTEN_ADDR"
	switch {
	case e.o.TLSServing == nil:
		return &FieldError{Field: field, Text: "it is empty, so the control plane serves no host on another machine"}
	case a == nil:
		return &FieldError{Field: field, Text: "the host listener is held back because the pool CA's key does not open with the sealing key; Reset the certificate authority makes a new one"}
	case !e.o.TLSServing():
		return &FieldError{Field: field, Text: "the host listener is not serving"}
	}
	return nil
}

// checkTokenName refuses a name a pending join or an enrolled host holding
// its name holds, and Copy settings from onto an enrolled host.
func (e *Enrol) checkTokenName(ctx context.Context, q *TokenRequest, now time.Time) error {
	var refusal error
	err := e.o.Store.ViewEnrol(ctx, func(v *store.EnrolView) error {
		p, found, err := v.Pin(q.Name)
		switch {
		case err != nil:
			return err
		case found && holdsName(&p, now):
			refusal = &FieldError{Field: fieldName, Text: "an enrolled host holds this name"}
			return nil
		case found && q.CopyFrom != "":
			refusal = &FieldError{Field: "copy_settings_from", Text: "this host is enrolled and keeps its own settings"}
			return nil
		}
		return v.Joins(func(_ []byte, j *store.Join) (bool, error) {
			if j.Name == q.Name && pending(j, now) {
				refusal = &FieldError{Field: fieldName, Text: "a pending join holds this name until it is used, cancelled or expires"}
				return false, nil
			}
			return true, nil
		})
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

// enrolRequest is /enrol's body.
type enrolRequest struct {
	// Token is the token's secret, unpadded base64url.
	Token string `json:"token"`
	Name  string `json:"name"`
	// CSR is the certificate request's DER.
	CSR []byte `json:"csr"`
}

// Answer is /enrol's answer: the host's certificate and the pool CA's, DER.
type Answer struct {
	Certificate []byte `json:"certificate"`
	CA          []byte `json:"ca"`
}

// refusal is every /enrol answer but a certificate.
type refusal struct {
	Code    string `json:"code"`
	Message string `json:"message"`
}

// verdict is the outcome of a request's checks.
type verdict struct {
	answer *Answer
	reason Reason
	text   string
	status int
}

func refuse(status int, reason Reason, text string) verdict {
	return verdict{status: status, reason: reason, text: text}
}

// unknownToken is the refusal of a token the store does not hold: never
// made, or deleted by Cancel join.
func unknownToken() verdict {
	return refuse(http.StatusForbidden, TokenUnknown, "this join token is unknown or was cancelled; give the host a new join token")
}

// codeUnavailable is a 503's code: a request the control plane cannot
// decide now, which the host retries.
const codeUnavailable = "unavailable"

// errUnavailable is a request the control plane cannot decide now.
var errUnavailable = errors.New("enrol: unavailable")

// ServeEnrol answers POST /enrol.
func (e *Enrol) ServeEnrol(w http.ResponseWriter, r *http.Request) {
	res, err := e.o.Limiter.Attempt(ratelimit.Attempt{IP: ratelimit.IPKey(clientAddr(r))})
	if err != nil {
		if re, ok := errors.AsType[*ratelimit.RefusedError](err); ok {
			w.Header().Set("Retry-After", strconv.Itoa(int(math.Ceil(max(re.RetryAfter, time.Second).Seconds()))))
		}
		e.write(w, refuse(http.StatusTooManyRequests, RateLimited, "too many failed enrolments from this address; wait a minute"))
		return
	}
	v, err := e.decide(r)
	switch {
	case err != nil:
		res.Cancel()
		e.o.Log.Error("An enrolment could not be answered", "error", err)
		writeJSON(w, http.StatusServiceUnavailable, refusal{Code: codeUnavailable, Message: "the control plane cannot answer enrolments now; retry"})
		return
	case v.answer != nil:
		res.Succeed()
	default:
		res.Fail()
	}
	e.write(w, v)
}

func (e *Enrol) write(w http.ResponseWriter, v verdict) {
	if v.answer != nil {
		writeJSON(w, http.StatusOK, v.answer)
		return
	}
	e.o.Record.EnrolmentRefused(v.reason)
	if v.status == http.StatusMethodNotAllowed {
		w.Header().Set("Allow", http.MethodPost)
	}
	writeJSON(w, v.status, refusal{Code: string(v.reason), Message: v.text})
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	b, err := json.Marshal(v)
	if err != nil {
		panic(err) // the answers are structs of strings and bytes
	}
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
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
		v := refuse(http.StatusBadRequest, BadRequest, text)
		return parsed{}, &v
	}
	if r.Method != http.MethodPost {
		v := refuse(http.StatusMethodNotAllowed, BadRequest, "/enrol takes POST")
		return parsed{}, &v
	}
	var q enrolRequest
	dec := json.NewDecoder(io.LimitReader(r.Body, maxBody+1))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&q); err != nil || dec.InputOffset() > maxBody || dec.Decode(&struct{}{}) != io.EOF {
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
		v := refuse(http.StatusBadRequest, RequestSignature, "the certificate request's signature does not verify")
		return parsed{}, &v
	}
	return parsed{req: req, name: q.Name, secret: [32]byte(secret)}, nil
}

// decide runs a request's checks and, when they pass, its enrolment.
func (e *Enrol) decide(r *http.Request) (verdict, error) {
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
	e.caMu.RLock()
	defer e.caMu.RUnlock()
	a := e.authority()
	if a == nil {
		return verdict{}, fmt.Errorf("%w: the pool CA is held", errUnavailable)
	}
	return e.enrolLocked(r.Context(), a, hash[:], &p)
}

// enrolLocked decides and writes an enrolment under its name's lock.
func (e *Enrol) enrolLocked(ctx context.Context, a *authority, hash []byte, p *parsed) (verdict, error) {
	now := e.now()
	st, err := e.readState(ctx, hash)
	if err != nil {
		return verdict{}, err
	}
	key := sha256.Sum256(p.req.RawSubjectPublicKeyInfo)
	if v, refused := st.check(p.name, key[:], now); refused {
		return v, nil
	}
	cert, err := a.issueHost(st.join.Name, p.req.PublicKey, now)
	if err != nil {
		return verdict{}, err
	}
	answer := verdict{answer: &Answer{Certificate: cert.Raw, CA: a.cert.Raw}}
	if st.lostAnswer(key[:]) {
		e.o.Log.Info("An enrolment whose answer was lost was answered again", "host", st.join.Name)
		return answer, nil
	}
	st.join.UsedAt = now
	werr := e.o.Store.UpdateEnrol(ctx, func(tx *store.EnrolTx) error {
		return errors.Join(tx.PutJoin(hash, &st.join), tx.PutPin(&store.Pin{EnrolledAt: now, Name: st.join.Name, Key: key[:]}),
			tx.JournalEnrolled(&st.join, st.pinned))
	})
	if werr != nil {
		return verdict{}, werr
	}
	e.o.CloseHost(st.join.Name)
	return answer, nil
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
		return refuse(http.StatusForbidden, TokenExpired, "this join token expired; give the host a new join token"), true
	case !st.join.UsedAt.IsZero():
		return refuse(http.StatusForbidden, TokenUsed, "this join token was already spent; give the host a new join token"), true
	case name != st.join.Name:
		return refuse(http.StatusForbidden, NameMismatch, "this join token is for another host's name"), true
	case st.pinned && holdsName(&st.pin, now):
		return refuse(http.StatusForbidden, NameHeld, "an enrolled host holds this name; press Join again on it first"), true
	}
	return verdict{}, false
}
