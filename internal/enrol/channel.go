package enrol

import (
	"bytes"
	"context"
	"crypto/sha256"
	"crypto/tls"
	"crypto/x509"
	"errors"
	"net/http"
	"slices"
	"time"

	"github.com/cplieger/manade/internal/hostlink"
	"github.com/cplieger/manade/internal/store"
)

var _ hostlink.Admission = (*Enrol)(nil)

// The refusals of the actions on an enrolled host and a pending join.
var (
	ErrNotEnrolled   = errors.New("enrol: no host on another machine is enrolled under this name")
	ErrNoPendingJoin = errors.New("enrol: no join is pending for this name")
)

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
		return nil, ErrCAKeyLocked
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
	e.caMu.RLock()
	defer e.caMu.RUnlock()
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
		js, err := pendingJoins(v, name, now)
		if len(js) > 0 {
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

// keyedJoin is a join token's record with its key.
type keyedJoin struct {
	j    store.Join
	hash []byte
}

// pendingJoins answers the pending joins for name, every one when name is
// empty.
func pendingJoins(v *store.EnrolView, name string, now time.Time) ([]keyedJoin, error) {
	var out []keyedJoin
	err := v.Joins(func(hash []byte, j *store.Join) (bool, error) {
		if (name == "" || j.Name == name) && pending(j, now) {
			out = append(out, keyedJoin{hash: slices.Clone(hash), j: *j})
		}
		return true, nil
	})
	return out, err
}

// JoinAgain clears the pin of the enrolled host named name and closes its
// connections: it waits to join again, keeping its row, until a join
// token's /enrol pins a new key. A name with no enrolled host is
// ErrNotEnrolled.
func (e *Enrol) JoinAgain(ctx context.Context, by store.Actor, name string) error {
	return e.changeHost(ctx, name, func(tx *store.EnrolTx, p *store.Pin, now time.Time) error {
		p.Key, p.LastPresented = nil, time.Time{}
		return errors.Join(tx.PutPin(p), tx.JournalJoinAgain(by, name, now))
	})
}

// RemoveHost deletes the pin of the enrolled host named name, cancels its
// pending joins and closes its connections, so its next handshake is
// refused. A name with no enrolled host is ErrNotEnrolled.
func (e *Enrol) RemoveHost(ctx context.Context, by store.Actor, name string) error {
	return e.changeHost(ctx, name, func(tx *store.EnrolTx, _ *store.Pin, now time.Time) error {
		js, err := pendingJoins(&tx.EnrolView, name, now)
		if err != nil {
			return err
		}
		for i := range js {
			if err := tx.CancelJoin(by, js[i].hash, &js[i].j, now, store.ByHostRemoved); err != nil {
				return err
			}
		}
		return errors.Join(tx.DeletePin(name), tx.JournalHostRemoved(by, name, now))
	})
}

// changeHost runs change on name's pin under its lock and closes the
// host's connections once it commits.
func (e *Enrol) changeHost(ctx context.Context, name string, change func(*store.EnrolTx, *store.Pin, time.Time) error) error {
	unlock, err := e.o.Locks.Lock(ctx, name)
	if err != nil {
		return err
	}
	defer unlock()
	now := e.now()
	found := false
	err = e.o.Store.UpdateEnrol(ctx, func(tx *store.EnrolTx) error {
		p, ok, perr := tx.Pin(name)
		if found = ok; perr != nil || !ok {
			return perr
		}
		return change(tx, &p, now)
	})
	switch {
	case err != nil:
		return err
	case !found:
		return ErrNotEnrolled
	}
	e.o.CloseHost(name)
	return nil
}

// CancelJoin deletes the pending join for name, whose token is then
// unknown. None pending is ErrNoPendingJoin.
func (e *Enrol) CancelJoin(ctx context.Context, by store.Actor, name string) error {
	unlock, err := e.o.Locks.Lock(ctx, name)
	if err != nil {
		return err
	}
	defer unlock()
	now := e.now()
	cancelled := 0
	err = e.o.Store.UpdateEnrol(ctx, func(tx *store.EnrolTx) error {
		js, jerr := pendingJoins(&tx.EnrolView, name, now)
		cancelled = len(js)
		for i := range js {
			jerr = errors.Join(jerr, tx.CancelJoin(by, js[i].hash, &js[i].j, now, store.ByCancelJoin))
		}
		return jerr
	})
	if err == nil && cancelled == 0 {
		return ErrNoPendingJoin
	}
	return err
}

// Reset is what Reset the certificate authority changed: the enrolled
// hosts it put waiting to join again and the names of the pending joins it
// cancelled, each sorted.
type Reset struct {
	Hosts []string
	Joins []string
}

// ResetCA replaces the pool CA with a new one, clears every enrolled
// host's pin, cancels every pending join, re-issues the control plane's own
// certificate under the new CA and closes every enrolled host's
// connections, all before it returns. It holds the lock of every name it
// changes, so a first /enrol or a token made meanwhile is ordered before
// or after it, never across it. It also makes a CA when none opens.
func (e *Enrol) ResetCA(ctx context.Context, by store.Actor) (Reset, error) {
	var names []string
	err := e.o.Store.ViewEnrol(ctx, func(v *store.EnrolView) (err error) {
		names, err = enrolNames(v, e.now())
		return err
	})
	for err == nil {
		var unlock func()
		if unlock, err = e.o.Locks.LockAll(ctx, names); err != nil {
			break
		}
		var out Reset
		var outside []string
		out, outside, err = e.resetLocked(ctx, by, names)
		unlock()
		if err == nil && len(outside) == 0 {
			return out, nil
		}
		names = append(names, outside...)
		slices.Sort(names)
	}
	return Reset{}, err
}

// enrolNames answers every enrolled host's name and every pending join's.
func enrolNames(v *store.EnrolView, now time.Time) ([]string, error) {
	var names []string
	err := v.Pins(func(p *store.Pin) (bool, error) {
		names = append(names, p.Name)
		return true, nil
	})
	if err != nil {
		return nil, err
	}
	js, err := pendingJoins(v, "", now)
	for i := range js {
		names = append(names, js[i].j.Name)
	}
	slices.Sort(names)
	return slices.Compact(names), err
}

// resetLocked is ResetCA holding the locks of names. It answers the names
// its transaction found outside them, having changed nothing, so ResetCA
// retries holding those too.
func (e *Enrol) resetLocked(ctx context.Context, by store.Actor, names []string) (out Reset, outside []string, err error) {
	ca, err := e.newCA()
	if err != nil {
		return Reset{}, nil, err
	}
	e.caMu.Lock()
	defer e.caMu.Unlock()
	now := e.now()
	err = e.o.Store.UpdateEnrol(ctx, func(tx *store.EnrolTx) error {
		out, outside = Reset{}, nil
		found, ferr := enrolNames(&tx.EnrolView, now)
		if ferr != nil {
			return ferr
		}
		for _, n := range found {
			if _, held := slices.BinarySearch(names, n); !held {
				outside = append(outside, n)
			}
		}
		if len(outside) > 0 {
			return nil
		}
		return resetTx(tx, by, &ca.row, now, &out)
	})
	if err != nil || len(outside) > 0 {
		return Reset{}, outside, err
	}
	e.setAuthority(ca.authority)
	if _, err := e.serverCertificate(ca.authority); err != nil {
		e.o.Log.Error("The control plane's certificate was not re-issued under the new CA; the next handshake issues it", "error", err)
	}
	for _, h := range out.Hosts {
		e.o.CloseHost(h)
	}
	return out, nil, nil
}

// resetTx writes Reset the CA in tx, filling out.
func resetTx(tx *store.EnrolTx, by store.Actor, ca *store.CA, now time.Time, out *Reset) error {
	var ps []store.Pin
	err := tx.Pins(func(p *store.Pin) (bool, error) {
		ps = append(ps, *p)
		return true, nil
	})
	if err != nil {
		return err
	}
	js, err := pendingJoins(&tx.EnrolView, "", now)
	if err != nil {
		return err
	}
	if err := tx.PutCA(ca); err != nil {
		return err
	}
	for i := range ps {
		ps[i].Key, ps[i].LastPresented = nil, time.Time{}
		if err := tx.PutPin(&ps[i]); err != nil {
			return err
		}
		out.Hosts = append(out.Hosts, ps[i].Name)
	}
	for i := range js {
		if err := tx.CancelJoin(by, js[i].hash, &js[i].j, now, store.ByCAReset); err != nil {
			return err
		}
		out.Joins = append(out.Joins, js[i].j.Name)
	}
	slices.Sort(out.Joins)
	return tx.JournalCAReset(by, len(out.Hosts), now)
}
