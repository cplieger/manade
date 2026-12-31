package enrol

import (
	"bytes"
	"context"
	"crypto"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/sha256"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"errors"
	"fmt"
	"math/big"
	"time"

	"github.com/cplieger/manade/internal/hostlink"
	"github.com/cplieger/manade/internal/settings"
	"github.com/cplieger/manade/internal/store"
)

// The certificates' validity.
const (
	caLife   = 10 // years
	hostLife = 1  // years
	// skew backdates every NotBefore, so a host clock up to an hour behind
	// accepts a certificate issued that moment.
	skew = time.Hour
	// serverLife is the control plane's own certificate's, re-issued
	// reissueBefore its expiry; it lives in memory only.
	serverLife    = 30 * 24 * time.Hour
	reissueBefore = 7 * 24 * time.Hour
)

// errCAKeyLocked reports a stored pool CA whose key the key file's key does
// not open; the CA is kept and nothing is issued until a key opens it.
var errCAKeyLocked = errors.New("enrol: the pool CA's key does not open with the key file's key")

// authority is the opened pool CA.
type authority struct {
	cert *x509.Certificate
	key  crypto.Signer
	// pool holds cert alone, the roots a host certificate chains to.
	pool *x509.CertPool
	// keyHash is the SHA-256 of the CA's SubjectPublicKeyInfo, which a
	// token carries.
	keyHash [32]byte
}

func newAuthority(cert *x509.Certificate, key crypto.Signer) *authority {
	pool := x509.NewCertPool()
	pool.AddCert(cert)
	return &authority{cert: cert, key: key, pool: pool, keyHash: sha256.Sum256(cert.RawSubjectPublicKeyInfo)}
}

// Start loads the pool CA, creating it on an empty store, and re-seals its
// key when only the key file's previous key opened it. A CA key that does not
// open is errCAKeyLocked.
func (e *Enrol) Start(ctx context.Context) error {
	c, found, err := e.storedCA(ctx)
	if err != nil {
		return err
	}
	if !found {
		return e.makeCA(ctx)
	}
	cert, err := x509.ParseCertificate(c.Cert)
	if err != nil {
		return fmt.Errorf("enrol: the stored pool CA does not parse: %w", err)
	}
	key, current, err := e.o.Secrets.OpenKey(settings.PurposePoolCAKey, c.SealedKey)
	if e.o.Secrets.GivenUp(err) {
		e.o.Log.Warn("enrol.authority.replaced", "detail", "the key file that the certificate authority of the machines was sealed with is given up, so there is a new one: each machine on another computer needs a new join code")
		return e.makeCA(ctx)
	}
	if err != nil {
		return fmt.Errorf("%w: %w", errCAKeyLocked, err)
	}
	if !current {
		if err := e.reseal(ctx, &c, key); err != nil {
			return err
		}
	}
	e.setAuthority(newAuthority(cert, key))
	return nil
}

// makeCA makes a pool CA and saves it in the place of any other.
func (e *Enrol) makeCA(ctx context.Context) error {
	a, err := e.newCA()
	if err == nil {
		err = e.o.Store.UpdateEnrol(ctx, func(tx *store.EnrolTx) error { return tx.PutCA(&a.row) })
	}
	if err != nil {
		return err
	}
	e.setAuthority(a.authority)
	return nil
}

// setAuthority makes a the CA every handshake, token and certificate uses,
// and readies the TLS host listener.
func (e *Enrol) setAuthority(a *authority) {
	e.ca.Store(a)
	e.once.Do(func() { close(e.ready) })
}

// Ready is closed once a pool CA is open.
func (e *Enrol) Ready() <-chan struct{} { return e.ready }

func (e *Enrol) storedCA(ctx context.Context) (c store.CA, found bool, err error) {
	err = e.o.Store.ViewEnrol(ctx, func(v *store.EnrolView) error {
		c, found, err = v.CA()
		return err
	})
	return c, found, err
}

// sealedCA is a new pool CA and its store row.
type sealedCA struct {
	*authority
	row store.CA
}

// newCA makes a pool CA and seals its key, writing nothing.
func (e *Enrol) newCA() (*sealedCA, error) {
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		return nil, err
	}
	now := e.now()
	tmpl := &x509.Certificate{
		Subject:   pkix.Name{CommonName: "manade pool CA"},
		NotBefore: now.Add(-skew), NotAfter: now.AddDate(caLife, 0, 0),
		KeyUsage:              x509.KeyUsageCertSign | x509.KeyUsageCRLSign,
		BasicConstraintsValid: true, IsCA: true, MaxPathLenZero: true,
	}
	cert, err := issue(tmpl, tmpl, key.Public(), key)
	if err != nil {
		return nil, err
	}
	sealed, err := e.o.Secrets.SealKey(settings.PurposePoolCAKey, key)
	if err != nil {
		return nil, err
	}
	return &sealedCA{authority: newAuthority(cert, key), row: store.CA{CreatedAt: now, SealedKey: sealed, Cert: cert.Raw}}, nil
}

// reseal writes c's key sealed under the current key, unless another
// writer replaced the CA since it was read.
func (e *Enrol) reseal(ctx context.Context, c *store.CA, key crypto.Signer) error {
	sealed, err := e.o.Secrets.SealKey(settings.PurposePoolCAKey, key)
	if err != nil {
		return err
	}
	return e.o.Store.UpdateEnrol(ctx, func(tx *store.EnrolTx) error {
		cur, found, err := tx.CA()
		if err != nil || !found || !bytes.Equal(cur.Cert, c.Cert) {
			return err
		}
		cur.SealedKey = sealed
		return tx.PutCA(&cur)
	})
}

// authority answers the opened pool CA, nil while it is held.
func (e *Enrol) authority() *authority { return e.ca.Load() }

// issueServer answers the control plane's own host-channel certificate,
// for a new key.
func (a *authority) issueServer(now time.Time) (cert *tls.Certificate, leaf *x509.Certificate, err error) {
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		return nil, nil, err
	}
	leaf, err = issue(&x509.Certificate{
		Subject:   pkix.Name{CommonName: hostlink.ControlPlaneName},
		DNSNames:  []string{hostlink.ControlPlaneName},
		NotBefore: now.Add(-skew), NotAfter: now.Add(serverLife),
		KeyUsage:    x509.KeyUsageDigitalSignature,
		ExtKeyUsage: []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth},
	}, a.cert, key.Public(), a.key)
	if err != nil {
		return nil, nil, err
	}
	// The CA follows the leaf so a joining host, which holds only the CA's key
	// hash, can find the CA to verify against (hostlink.JoinTLS).
	return &tls.Certificate{Certificate: [][]byte{leaf.Raw, a.cert.Raw}, PrivateKey: key, Leaf: leaf}, leaf, nil
}

// issueHost answers a client certificate for pub naming name alone.
func (a *authority) issueHost(name string, pub crypto.PublicKey, now time.Time) (*x509.Certificate, error) {
	return issue(&x509.Certificate{
		Subject:   pkix.Name{CommonName: name},
		DNSNames:  []string{name},
		NotBefore: now.Add(-skew), NotAfter: now.AddDate(hostLife, 0, 0),
		KeyUsage:    x509.KeyUsageDigitalSignature,
		ExtKeyUsage: []x509.ExtKeyUsage{x509.ExtKeyUsageClientAuth},
	}, a.cert, pub, a.key)
}

// issue signs tmpl under parent with a random serial.
func issue(tmpl, parent *x509.Certificate, pub crypto.PublicKey, signer crypto.Signer) (*x509.Certificate, error) {
	serial, err := rand.Int(rand.Reader, new(big.Int).Lsh(big.NewInt(1), 128))
	if err != nil {
		return nil, err
	}
	tmpl.SerialNumber = serial
	der, err := x509.CreateCertificate(rand.Reader, tmpl, parent, pub, signer)
	if err != nil {
		return nil, fmt.Errorf("enrol: sign a certificate: %w", err)
	}
	return x509.ParseCertificate(der)
}
