package enrol

import (
	"bytes"
	"context"
	"crypto/sha256"
	"crypto/tls"
	"crypto/x509"
	"errors"
	"net/http"
	"time"

	"github.com/cplieger/manade/internal/hostlink"
	"github.com/cplieger/manade/internal/store"
)

var _ hostlink.Admission = (*Enrol)(nil)

// errNotPinned refuses a certificate whose key is not its host's pin.
var errNotPinned = errors.New("enrol: the certificate's key is not its host's pinned key")

// serverCert is the control plane's own host-channel certificate and the
// CA that issued it.
type serverCert struct {
	ca   *authority
	cert *tls.Certificate
	leaf *x509.Certificate
}

// serverCertificate answers a's certificate for the control plane,
// issuing one at the first handshake, under a new CA, and a week before the
// one held expires.
func (e *Enrol) serverCertificate(a *authority) (*tls.Certificate, error) {
	now := e.now()
	fresh := func(c *serverCert) bool {
		return c != nil && c.ca == a && now.Before(c.leaf.NotAfter.Add(-reissueBefore).Add(time.Nanosecond))
	}
	if c := e.server.Load(); fresh(c) {
		return c.cert, nil
	}
	e.serverMu.Lock()
	defer e.serverMu.Unlock()
	if c := e.server.Load(); fresh(c) {
		return c.cert, nil
	}
	cert, leaf, err := a.issueServer(now)
	if err != nil {
		return nil, err
	}
	e.server.Store(&serverCert{ca: a, cert: cert, leaf: leaf})
	return cert, nil
}

// TLSConfig is the TLS host listener's: each handshake reads the CA open at
// that moment, asks for a client certificate and verifies one if given,
// and VerifyConnection then checks its key against its host's pin.
func (e *Enrol) TLSConfig() *tls.Config {
	return &tls.Config{MinVersion: tls.VersionTLS12, GetConfigForClient: e.configForClient}
}

func (e *Enrol) configForClient(hello *tls.ClientHelloInfo) (*tls.Config, error) {
	a := e.authority()
	if a == nil {
		return nil, errCAKeyLocked
	}
	cert, err := e.serverCertificate(a)
	if err != nil {
		return nil, err
	}
	ctx := hello.Context()
	return &tls.Config{
		MinVersion:   tls.VersionTLS12,
		Certificates: []tls.Certificate{*cert},
		ClientAuth:   tls.VerifyClientCertIfGiven,
		ClientCAs:    a.pool,
		Time:         e.o.Now,
		VerifyConnection: func(cs tls.ConnectionState) error {
			if len(cs.PeerCertificates) == 0 {
				return nil
			}
			return e.checkPin(ctx, cs.PeerCertificates[0])
		},
	}, nil
}

// checkPin refuses cert unless it names an enrolled host whose pinned key
// is cert's.
func (e *Enrol) checkPin(ctx context.Context, cert *x509.Certificate) error {
	name, ok := hostlink.CertName(cert)
	if !ok {
		return errNotPinned
	}
	p, found, err := e.pinOf(ctx, name)
	switch {
	case err != nil:
		return err
	case !found || !pins(&p, cert):
		return errNotPinned
	}
	return nil
}

// pins reports p pinning cert's key.
func pins(p *store.Pin, cert *x509.Certificate) bool {
	key := sha256.Sum256(cert.RawSubjectPublicKeyInfo)
	return len(p.Key) > 0 && bytes.Equal(p.Key, key[:])
}

func (e *Enrol) pinOf(ctx context.Context, name string) (p store.Pin, found bool, err error) {
	err = e.o.Store.ViewEnrol(ctx, func(v *store.EnrolView) error {
		p, found, err = v.Pin(name)
		return err
	})
	return p, found, err
}

// Admit is the handshake's pin-checked write: under the host's lock, a
// pin that still holds cert's key records cert's NotAfter as the
// certificate last presented and registers the connection. Any other pin
// writes nothing and refuses it.
func (e *Enrol) Admit(ctx context.Context, cert *x509.Certificate, register func()) error {
	name, ok := hostlink.CertName(cert)
	if !ok {
		return errNotPinned
	}
	unlock, err := e.o.Locks.Lock(ctx, name)
	if err != nil {
		return err
	}
	defer unlock()
	admitted := false
	err = e.o.Store.UpdateEnrol(ctx, func(tx *store.EnrolTx) error {
		p, found, perr := tx.Pin(name)
		admitted = perr == nil && found && pins(&p, cert)
		if !admitted {
			return perr
		}
		p.LastPresented = cert.NotAfter
		return tx.PutPin(&p)
	})
	switch {
	case err != nil:
		return err
	case !admitted:
		return errNotPinned
	}
	register()
	return nil
}

// ServeRenew answers POST /renew with a certificate for the key the
// connection's handshake proved, naming its pinned host; it changes
// nothing in the store. A connection whose pin changed since its handshake
// gets no answer.
func (e *Enrol) ServeRenew(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		e.writeRenew(w, refuse(http.StatusMethodNotAllowed, BadRequest, "/renew takes POST"))
		return
	}
	name, ok := hostlink.PeerName(r.TLS)
	if !ok {
		hostlink.WriteRefusal(w, hostlink.CertificateRequired())
		return
	}
	cert := r.TLS.PeerCertificates[0]
	unlock, err := e.o.Locks.Lock(r.Context(), name)
	if err != nil {
		panic(http.ErrAbortHandler)
	}
	defer unlock()
	a := e.authority()
	p, found, err := e.pinOf(r.Context(), name)
	if err == nil && a != nil && found && pins(&p, cert) {
		var issued *x509.Certificate
		if issued, err = a.issueHost(name, cert.PublicKey, e.now()); err == nil {
			writeJSON(w, http.StatusOK, &hostlink.Issued{Certificate: issued.Raw, CA: a.cert.Raw})
			return
		}
	}
	if err != nil || a == nil {
		e.o.Log.Error("A renewal could not be answered", "host", name, "error", err)
		writeJSON(w, http.StatusServiceUnavailable, refusal{Code: codeUnavailable, Message: "the control plane cannot answer renewals now; retry"})
		return
	}
	panic(http.ErrAbortHandler)
}

func (*Enrol) writeRenew(w http.ResponseWriter, v verdict) {
	w.Header().Set("Allow", http.MethodPost)
	writeJSON(w, v.status, refusal{Code: string(v.reason), Message: v.text})
}

// AdmitSocket refuses a socket host naming a host enrolled on another
// machine or a pending join, so a local container cannot take its place.
func (e *Enrol) AdmitSocket(ctx context.Context, name string) *hostlink.Refusal {
	var ref *hostlink.Refusal
	now := e.now()
	err := e.o.Store.ViewEnrol(ctx, func(v *store.EnrolView) error {
		if _, found, err := v.Pin(name); err != nil || found {
			if found {
				ref = hostlink.NameInUse("a host on another machine is enrolled under this name")
			}
			return err
		}
		held, err := pendingJoin(v, name, now)
		if held {
			ref = hostlink.NameInUse("a join is pending for this name")
		}
		return err
	})
	if err != nil {
		e.o.Log.Error("A socket host's name could not be checked", "host", name, "error", err)
		return &hostlink.Refusal{Status: http.StatusServiceUnavailable, Code: codeUnavailable, Message: "the control plane cannot check this host's name now; retry"}
	}
	return ref
}

// pendingJoin reports a pending join for name.
func pendingJoin(v *store.EnrolView, name string, now time.Time) (bool, error) {
	held := false
	err := v.Joins(func(_ []byte, j *store.Join) (bool, error) {
		held = j.Name == name && pending(j, now)
		return !held, nil
	})
	return held, err
}
