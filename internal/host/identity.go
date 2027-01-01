package host

import (
	"context"
	"crypto/mldsa"
	"crypto/x509"
	"encoding/json/jsontext"
	"encoding/json/v2"
	"errors"
	"fmt"
	"io/fs"
	"net/netip"
	"path/filepath"

	"github.com/cplieger/go/core/filesafe"
	"github.com/cplieger/manade/internal/config"
	"github.com/cplieger/manade/internal/hostlink"
)

// identityPath is an enrolled host's whole identity, one file so a change
// across its fields needs no ordering between files.
const identityPath = stateDir + "/identity/identity.json"

// identityLimit bounds the identity file: a key, two certificates of under 8 KiB each, and
// two addresses.
const identityLimit = 32 << 10

// identity is what an enrolled host holds of itself.
type identity struct {
	// Newest and LastGood are the addresses an enrolled host dials.
	Newest   string `json:"newest"`
	LastGood string `json:"last_good"`
	Name     string `json:"name"`
	// Addresses are where the control plane was last, by each of the two that is a name.
	Addresses map[string][]netip.Addr `json:"addresses,omitempty"`
	// Key is the host's ML-DSA-65 key, PKCS #8 DER.
	Key []byte `json:"key"`
	// Cert is the one certificate for Key the host presents, DER.
	Cert []byte `json:"cert"`
	// CA is the pool CA's certificate, DER.
	CA []byte `json:"ca"`
	// Token is the SHA-256 of the join code the host spent.
	Token []byte `json:"token"`
}

// check refuses an identity whose parts do not parse or do not belong
// together: an ML-DSA-65 key, a certificate for that key naming the host, and a
// CA certificate.
func (id *identity) check() error {
	if !config.IsHostName(id.Name) {
		return errors.New("name: want a lowercase DNS label")
	}
	k, err := x509.ParsePKCS8PrivateKey(id.Key)
	if err != nil {
		return fmt.Errorf("key: %w", err)
	}
	key, ok := k.(*mldsa.PrivateKey)
	if !ok || !hostlink.IsKey(key.Public()) {
		return errors.New("key: not ML-DSA-65")
	}
	cert, err := x509.ParseCertificate(id.Cert)
	if err != nil {
		return fmt.Errorf("cert: %w", err)
	}
	if !key.PublicKey().Equal(cert.PublicKey) {
		return errors.New("cert: not for the key")
	}
	if len(cert.DNSNames) != 1 || cert.DNSNames[0] != id.Name {
		return errors.New("cert: does not name the host")
	}
	if _, err := x509.ParseCertificate(id.CA); err != nil {
		return fmt.Errorf("ca: %w", err)
	}
	return nil
}

// readIdentity answers the identity at path, false when there is none. A
// file that is not one whole identity is an error, never read as none.
func readIdentity(ctx context.Context, path string) (identity, bool, error) {
	var id identity
	b, err := filesafe.ReadBounded(ctx, path, identityLimit)
	if errors.Is(err, fs.ErrNotExist) {
		return id, false, nil
	}
	if err != nil {
		return id, false, err
	}
	if jsontext.Value(b).Kind() != '{' {
		return identity{}, false, fmt.Errorf("%s: the identity is not a JSON object", path)
	}
	if err := json.Unmarshal(b, &id, json.RejectUnknownMembers(true)); err != nil {
		return identity{}, false, fmt.Errorf("%s: %w", path, err)
	}
	if err := id.check(); err != nil {
		return identity{}, false, fmt.Errorf("%s: %w", path, err)
	}
	return id, true, nil
}

// writeIdentity replaces the identity at path whole, mode 0600, through one
// filesafe rewrite, so a crash or a failed write leaves the old identity or
// the new one; errNotDurable when only the directory's fsync failed.
func writeIdentity(ctx context.Context, path string, id *identity) error {
	if err := id.check(); err != nil {
		return err
	}
	b, err := json.Marshal(id)
	if err != nil {
		return err
	}
	res, err := writeFile(ctx, path, b, filesafe.WithMode(0o600), filesafe.WithMkdirMode(0o700), filesafe.WithMkdirAll(true), filesafe.WithMaxBytes(identityLimit))
	if err != nil {
		return fmt.Errorf("writing %s: %w", filepath.Base(path), err)
	}
	if !res.Durable {
		return errNotDurable
	}
	return nil
}
