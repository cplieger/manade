package enrol

import (
	"bytes"
	"context"
	"crypto"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/sha256"
	"crypto/x509"
	"crypto/x509/pkix"
	"errors"
	"fmt"
	"math/big"
	"time"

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
)

// ErrCAKeyLocked reports a stored pool CA whose key the sealing key does
// not open; the CA is kept and nothing is issued until a key opens it.
var ErrCAKeyLocked = errors.New("enrol: the pool CA's key does not open with the sealing key")

// authority is the opened pool CA.
type authority struct {
	cert *x509.Certificate
	key  crypto.Signer
	// keyHash is the SHA-256 of the CA's SubjectPublicKeyInfo, which a
	// token carries.
	keyHash [32]byte
}

func newAuthority(cert *x509.Certificate, key crypto.Signer) *authority {
	return &authority{cert: cert, key: key, keyHash: sha256.Sum256(cert.RawSubjectPublicKeyInfo)}
}

// Start loads the pool CA, creating it on an empty store, and re-seals its
// key when only a previous sealing key opened it. A CA key that does not
// open is ErrCAKeyLocked.
func (e *Enrol) Start(ctx context.Context) error {
	c, found, err := e.storedCA(ctx)
	if err != nil {
		return err
	}
	if !found {
		a, cerr := e.createCA(ctx)
		if cerr != nil {
			return cerr
		}
		e.ca.Store(a)
		return nil
	}
	cert, err := x509.ParseCertificate(c.Cert)
	if err != nil {
		return fmt.Errorf("enrol: the stored pool CA does not parse: %w", err)
	}
	key, current, err := e.o.Secrets.OpenKey(settings.PurposePoolCAKey, c.SealedKey)
	if err != nil {
		return fmt.Errorf("%w: %w", ErrCAKeyLocked, err)
	}
	if !current {
		if err := e.reseal(ctx, &c, key); err != nil {
			return err
		}
	}
	e.ca.Store(newAuthority(cert, key))
	return nil
}

func (e *Enrol) storedCA(ctx context.Context) (c store.CA, found bool, err error) {
	err = e.o.Store.ViewEnrol(ctx, func(v *store.EnrolView) error {
		c, found, err = v.CA()
		return err
	})
	return c, found, err
}

func (e *Enrol) createCA(ctx context.Context) (*authority, error) {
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
	err = e.o.Store.UpdateEnrol(ctx, func(tx *store.EnrolTx) error {
		return tx.PutCA(&store.CA{CreatedAt: now, SealedKey: sealed, Cert: cert.Raw})
	})
	if err != nil {
		return nil, err
	}
	return newAuthority(cert, key), nil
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
