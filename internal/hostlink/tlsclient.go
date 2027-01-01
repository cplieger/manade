package hostlink

import (
	"crypto"
	"crypto/sha256"
	"crypto/tls"
	"crypto/x509"
	"errors"
	"fmt"
	"slices"
	"time"
)

// JoinTLS is a joining host's TLS client: it presents no certificate and
// accepts the control plane's only when its chain holds the CA whose public
// key's SHA-256 is caKey and the leaf chains to that CA, names
// ControlPlaneName and is valid at now. A chain without that CA fails as
// an x509.UnknownAuthorityError, which ClassifyDial reads as another
// authority.
func JoinTLS(caKey [32]byte, now func() time.Time) *tls.Config {
	return &tls.Config{
		MinVersion: tls.VersionTLS13,
		ServerName: ControlPlaneName,
		// The token carries the CA's key hash, not the CA: VerifyConnection
		// finds the CA in the chain by that hash and verifies against it.
		InsecureSkipVerify: true, //nolint:gosec // G402: VerifyConnection verifies the chain
		VerifyConnection: func(cs tls.ConnectionState) error {
			if len(cs.PeerCertificates) == 0 {
				return errors.New("the control plane sent no certificate")
			}
			leaf := cs.PeerCertificates[0]
			i := slices.IndexFunc(cs.PeerCertificates[1:], func(c *x509.Certificate) bool {
				return c.IsCA && sha256.Sum256(c.RawSubjectPublicKeyInfo) == caKey
			})
			if i < 0 {
				return x509.UnknownAuthorityError{Cert: leaf}
			}
			roots := x509.NewCertPool()
			roots.AddCert(cs.PeerCertificates[1+i])
			_, err := leaf.Verify(x509.VerifyOptions{
				Roots: roots, DNSName: ControlPlaneName, CurrentTime: now(),
				KeyUsages: []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth},
			})
			return err
		},
	}
}

// IdentityTLS is an enrolled host's TLS client: it presents cert, its one
// certificate, and accepts the control plane's when it chains to ca and
// names ControlPlaneName, whatever address the host dialed.
func IdentityTLS(cert *tls.Certificate, ca *x509.Certificate, now func() time.Time) *tls.Config {
	roots := x509.NewCertPool()
	roots.AddCert(ca)
	return &tls.Config{
		MinVersion: tls.VersionTLS13, ServerName: ControlPlaneName, RootCAs: roots,
		Certificates: []tls.Certificate{*cert}, Time: now,
	}
}

// IssuedCA answers the CA certificate an /enrol answered once its public
// key's SHA-256 is the token's caKey.
func IssuedCA(der []byte, caKey [32]byte) (*x509.Certificate, error) {
	ca, err := x509.ParseCertificate(der)
	if err != nil {
		return nil, &AnswerError{Reason: "its CA certificate does not parse"}
	}
	if !ca.IsCA || sha256.Sum256(ca.RawSubjectPublicKeyInfo) != caKey {
		return nil, &AnswerError{Reason: "its CA certificate is not this code's certificate authority"}
	}
	return ca, nil
}

// AnswerError is a certificate the host's answer check refused; Reason
// says why in the host's health.
type AnswerError struct{ Reason string }

func (e *AnswerError) Error() string { return "the answer failed the host's check: " + e.Reason }

// CheckIssued is the host's answer check of a certificate /enrol or /renew
// answered: for key, chained to ca at the certificate's own NotBefore,
// never the host's clock, which may lag, naming name alone, for client
// authentication, and not expired at now. Any failure is an *AnswerError.
func CheckIssued(der []byte, ca *x509.Certificate, key interface{ Equal(crypto.PublicKey) bool }, name string, now time.Time) (*x509.Certificate, error) {
	c, err := x509.ParseCertificate(der)
	if err != nil {
		return nil, &AnswerError{Reason: "the certificate does not parse"}
	}
	if !key.Equal(c.PublicKey) {
		return nil, &AnswerError{Reason: "the certificate is for another key"}
	}
	roots := x509.NewCertPool()
	roots.AddCert(ca)
	if _, err := c.Verify(x509.VerifyOptions{Roots: roots, CurrentTime: c.NotBefore, KeyUsages: []x509.ExtKeyUsage{x509.ExtKeyUsageClientAuth}}); err != nil {
		if ie, ok := errors.AsType[x509.CertificateInvalidError](err); ok && ie.Reason == x509.IncompatibleUsage {
			return nil, &AnswerError{Reason: "the certificate is not for client authentication"}
		}
		return nil, &AnswerError{Reason: "the certificate is not from the pool's certificate authority"}
	}
	if !slices.Equal(c.DNSNames, []string{name}) {
		return nil, &AnswerError{Reason: fmt.Sprintf("the certificate names %q, not this host %q", c.DNSNames, name)}
	}
	if !now.Before(c.NotAfter) {
		return nil, &AnswerError{Reason: "the certificate expired on " + c.NotAfter.UTC().Format(time.RFC3339) + " by this machine's clock"}
	}
	return c, nil
}
