package hostlink

import (
	"crypto/x509"
	"errors"
	"net"
)

// DialClass is how a host's dial to the control plane ended, which its
// health words.
type DialClass int

// The classes of a failed dial.
const (
	// DialFailed is everything not below: a refused dial, a timeout, a
	// reset, any other alert.
	DialFailed DialClass = iota
	// CertificateRefused is the control plane refusing the host's
	// certificate with bad certificate or unknown certificate authority.
	CertificateRefused
	// CertificateExpired is the control plane refusing it with expired
	// certificate, sent for a certificate expired or not yet valid by the
	// control plane's clock.
	CertificateExpired
	// OtherAuthority is the host's own check finding the control plane's
	// certificate from another authority or for another name.
	OtherAuthority
	// ClockOutside is the host's own check finding the control plane's
	// certificate outside its validity on the host's clock.
	ClockOutside
)

// The texts of the alerts Go's TLS server sends when it refuses a client
// certificate (crypto/tls handshake_server.go). Go's alert type is
// unexported, so they are matched by equality: alert 114 reads "tls: bad
// certificate hash value", which contains the first.
const (
	alertBadCertificate = "tls: bad certificate"
	alertExpired        = "tls: expired certificate"
	alertUnknownCA      = "tls: unknown certificate authority"
)

// ClassifyDial answers the class of err, a dial's, an enrolment's or a
// renewal's failure.
func ClassifyDial(err error) DialClass {
	if oe, ok := errors.AsType[*net.OpError](err); ok && oe.Op == "remote error" && oe.Err != nil {
		switch oe.Err.Error() {
		case alertBadCertificate, alertUnknownCA:
			return CertificateRefused
		case alertExpired:
			return CertificateExpired
		}
		return DialFailed
	}
	if _, ok := errors.AsType[x509.UnknownAuthorityError](err); ok {
		return OtherAuthority
	}
	if _, ok := errors.AsType[x509.HostnameError](err); ok {
		return OtherAuthority
	}
	if ce, ok := errors.AsType[x509.CertificateInvalidError](err); ok && ce.Reason == x509.Expired {
		return ClockOutside
	}
	return DialFailed
}
