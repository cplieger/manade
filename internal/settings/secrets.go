// Package settings holds manade's settings, the secrets it seals at rest
// included.
package settings

import (
	"crypto"
	"crypto/rsa"
	"crypto/x509"
	"encoding/pem"
	"errors"
	"fmt"
	"strings"

	"github.com/cplieger/access"
)

// Purpose names what a sealed value is. It is bound into the seal, so a
// value sealed for one purpose never opens as another. Use the three values
// below; the zero Purpose names none.
type Purpose struct{ name string }

// The purposes of manade's sealed values.
var (
	PurposeGitHubAppKey = Purpose{"github-app-key"}
	PurposeGitHubToken  = Purpose{"github-token"}
	PurposePoolCAKey    = Purpose{"pool-ca-key"}
)

func (p Purpose) String() string { return p.name }

// ErrNoSealer refuses a Secrets with no sealing key.
var ErrNoSealer = errors.New("settings: no sealing key")

// Secrets seals and opens manade's secrets through access's at-rest pair.
type Secrets struct{ sealer *access.Sealer }

// NewSecrets answers Secrets over sealer, whose first key seals and whose
// every key opens. A nil or zero sealer is ErrNoSealer.
func NewSecrets(sealer *access.Sealer) (*Secrets, error) {
	if sealer.IsZero() {
		return nil, ErrNoSealer
	}
	return &Secrets{sealer: sealer}, nil
}

// Seal seals payload for p. A payload over access.MaxSealPayload is
// access.ErrSealTooLarge.
func (x *Secrets) Seal(p Purpose, payload []byte) (string, error) {
	sealed, err := x.sealer.SealAtRest(p.name, payload)
	if err != nil {
		return "", fmt.Errorf("settings: seal %s: %w", p, err)
	}
	return sealed, nil
}

// Open opens a value Seal made for p. current is false when only a later
// key of the ring opened it, so the caller re-seals it at its next write.
// Anything it cannot authenticate, a value sealed for another purpose
// included, is access.ErrSealInvalid.
func (x *Secrets) Open(p Purpose, sealed string) (payload []byte, current bool, err error) {
	payload, current, err = x.sealer.OpenAtRest(p.name, sealed)
	if err != nil {
		return nil, false, fmt.Errorf("settings: open %s: %w", p, err)
	}
	return payload, current, nil
}

// SealKey seals a private key for p as PKCS #8 DER, the form that keeps a
// 4096-bit RSA key under access.MaxSealPayload.
func (x *Secrets) SealKey(p Purpose, key crypto.Signer) (string, error) {
	der, err := x509.MarshalPKCS8PrivateKey(key)
	if err != nil {
		return "", fmt.Errorf("settings: seal %s: %w", p, err)
	}
	return x.Seal(p, der)
}

// OpenKey opens a key SealKey sealed for p, with Open's current and errors.
func (x *Secrets) OpenKey(p Purpose, sealed string) (key crypto.Signer, current bool, err error) {
	der, current, err := x.Open(p, sealed)
	if err != nil {
		return nil, false, err
	}
	parsed, err := x509.ParsePKCS8PrivateKey(der)
	if err != nil {
		return nil, false, fmt.Errorf("settings: open %s: the sealed value is no PKCS #8 key", p)
	}
	signer, ok := parsed.(crypto.Signer)
	if !ok {
		return nil, false, fmt.Errorf("settings: open %s: the sealed key cannot sign", p)
	}
	return signer, current, nil
}

// GitHub generates every App key at 2048 bits; 4096 is the largest RSA key
// whose PKCS #8 DER (2,347 bytes) seals under access.MaxSealPayload.
const (
	minAppKeyBits = 2048
	maxAppKeyBits = 4096
)

// KeyError refuses an uploaded key. Its text is the field error the entry
// shows, and never quotes the input.
type KeyError struct{ text string }

func (e *KeyError) Error() string { return e.text }

// ParseAppKey parses an uploaded GitHub App key: one PEM block holding a
// PKCS #1 or PKCS #8 RSA key of 2048 to 4096 bits. Any refusal is a *KeyError.
func ParseAppKey(pemBytes []byte) (*rsa.PrivateKey, error) {
	block, rest := pem.Decode(pemBytes)
	if block == nil {
		return nil, &KeyError{"the key is not PEM"}
	}
	if strings.TrimSpace(string(rest)) != "" {
		return nil, &KeyError{"the key's PEM holds more than one block"}
	}
	var parsed any
	var err error
	switch block.Type {
	case "RSA PRIVATE KEY":
		parsed, err = x509.ParsePKCS1PrivateKey(block.Bytes)
	case "PRIVATE KEY":
		parsed, err = x509.ParsePKCS8PrivateKey(block.Bytes)
	default:
		return nil, &KeyError{"the key is not an RSA private key"}
	}
	if err != nil {
		return nil, &KeyError{"the key does not parse"}
	}
	key, ok := parsed.(*rsa.PrivateKey)
	if !ok {
		return nil, &KeyError{"the key is not an RSA private key"}
	}
	if bits := key.N.BitLen(); bits < minAppKeyBits || bits > maxAppKeyBits {
		return nil, &KeyError{fmt.Sprintf("GitHub App keys are 2048-bit RSA; this key is %d-bit", bits)}
	}
	return key, nil
}
