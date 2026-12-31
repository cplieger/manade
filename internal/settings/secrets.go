// Package settings holds manade's settings, the secrets it seals at rest
// included.
package settings

import (
	"crypto"
	"crypto/x509"
	"errors"
	"fmt"

	"github.com/cplieger/go/core/masked"
	"github.com/cplieger/go/core/sealed"
)

// PurposePoolCAKey is the purpose the pool CA's key is sealed for.
const PurposePoolCAKey sealed.Purpose = "pool-ca-key"

// PurposeGitHubKey is the purpose a key for GitHub is sealed for.
const PurposeGitHubKey sealed.Purpose = "github-key"

// PurposeSignInKey is the purpose the key of the sign-in is sealed for.
const PurposeSignInKey sealed.Purpose = "sign-in-key"

// Secrets seals and opens manade's secrets under the key file's sealer.
type Secrets struct {
	sealer *sealed.Sealer
	there  func() bool
	unsure bool
}

// NewSecrets answers Secrets over sealer, which may be nil: a sealer
// holding no key answers sealed.ErrNoKey to every seal and open.
func NewSecrets(sealer *sealed.Sealer) *Secrets { return &Secrets{sealer: sealer} }

// Unsure is x for a key file of which nobody could tell whether it is the right one.
func (x *Secrets) Unsure() *Secrets {
	return &Secrets{sealer: x.sealer, there: x.there, unsure: true}
}

// In is x for a key file of which there reports that it is still in its place.
func (x *Secrets) In(there func() bool) *Secrets {
	return &Secrets{sealer: x.sealer, there: there, unsure: x.unsure}
}

// Keeps reports that a secret which somebody hands over now still opens after a restart. A
// text that GitHub has renewed is sealed all the same, since the older one is worth nothing.
func (x *Secrets) Keeps() bool {
	return x.sealer.KeyIDs().Current != "" && (x.there == nil || x.there())
}

// GivenUp reports that a value did not open, by err, since its owner has given up the key
// file that it was sealed with: every start asks first whether the one that is there is the
// store's own. What manade makes itself may be made anew then.
func (x *Secrets) GivenUp(err error) bool { return errors.Is(err, sealed.ErrInvalid) && !x.unsure }

// Sealer answers the sealer itself, for a library that seals under a purpose of its own.
func (x *Secrets) Sealer() *sealed.Sealer { return x.sealer }

// SealKey seals a private key for p as PKCS #8 DER.
func (x *Secrets) SealKey(p sealed.Purpose, key crypto.Signer) (string, error) {
	der, err := x509.MarshalPKCS8PrivateKey(key)
	if err != nil {
		return "", fmt.Errorf("settings: seal %s: %w", p, err)
	}
	v, err := x.sealer.SealAtRest(p, der)
	if err != nil {
		return "", fmt.Errorf("settings: seal %s: %w", p, err)
	}
	return v, nil
}

// OpenKey opens a key SealKey sealed for p. current is false when only the
// key file's previous key opened it, so the caller seals it again. A value
// sealed for another purpose or under another key is sealed.ErrInvalid.
func (x *Secrets) OpenKey(p sealed.Purpose, v string) (key crypto.Signer, current bool, err error) {
	der, current, err := x.sealer.OpenAtRest(p, v)
	if err != nil {
		return nil, false, fmt.Errorf("settings: open %s: %w", p, err)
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

// SealText seals text for p.
func (x *Secrets) SealText(p sealed.Purpose, text masked.Secret) (string, error) {
	v, err := x.sealer.SealAtRest(p, []byte(text.Reveal()))
	if err != nil {
		return "", fmt.Errorf("settings: seal %s: %w", p, err)
	}
	return v, nil
}

// OpenText opens a text SealText sealed for p. One sealed for another purpose or
// under another key is sealed.ErrInvalid.
func (x *Secrets) OpenText(p sealed.Purpose, v string) (masked.Secret, error) {
	text, _, err := x.sealer.OpenAtRest(p, v)
	if err != nil {
		return masked.Secret{}, fmt.Errorf("settings: open %s: %w", p, err)
	}
	return masked.NewSecret(string(text)), nil
}
