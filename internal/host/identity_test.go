package host

import (
	"bytes"
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"crypto/x509"
	"crypto/x509/pkix"
	"math/big"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/cplieger/go/core/filesafe"
	"github.com/cplieger/manade/internal/connerr"
	"github.com/cplieger/manade/internal/hostlink"
)

// testIdentity answers an identity for name whose certificate expires at
// notAfter, with the CA's key to issue more for the same host key.
func testIdentity(t *testing.T, name string, notAfter time.Time) (*identity, func(time.Time) []byte) {
	t.Helper()
	caKey, err := hostlink.NewKey()
	if err != nil {
		t.Fatal(err)
	}
	tmpl := &x509.Certificate{SerialNumber: big.NewInt(1), Subject: pkix.Name{CommonName: "ca"}, NotAfter: time.Now().AddDate(10, 0, 0), IsCA: true, BasicConstraintsValid: true, KeyUsage: x509.KeyUsageCertSign}
	ca, err := x509.CreateCertificate(rand.Reader, tmpl, tmpl, caKey.Public(), caKey)
	if err != nil {
		t.Fatal(err)
	}
	caCert, _ := x509.ParseCertificate(ca)
	key, err := hostlink.NewKey()
	if err != nil {
		t.Fatal(err)
	}
	issue := func(at time.Time) []byte {
		der, err := x509.CreateCertificate(rand.Reader, &x509.Certificate{
			SerialNumber: big.NewInt(at.Unix()), DNSNames: []string{name}, NotAfter: at,
			ExtKeyUsage: []x509.ExtKeyUsage{x509.ExtKeyUsageClientAuth},
		}, caCert, key.Public(), caKey)
		if err != nil {
			t.Fatal(err)
		}
		return der
	}
	k, err := x509.MarshalPKCS8PrivateKey(key)
	if err != nil {
		t.Fatal(err)
	}
	return &identity{Name: name, Key: k, Cert: issue(notAfter), CA: ca, Token: bytes.Repeat([]byte{1}, 32), Newest: "192.0.2.1:7464", LastGood: "192.0.2.1:7464"}, issue
}

// The longest name and addresses fit into the file and into the answer that brings the
// certificates, with room for a CA that follows this one.
func TestTheLongestIdentityFits(t *testing.T) {
	long := strings.Repeat("a", 63)
	id, _ := testIdentity(t, long, time.Now().AddDate(1, 0, 0))
	id.Newest = strings.Repeat(long+".", 3) + long + ":29262"
	id.LastGood = id.Newest
	path := filepath.Join(t.TempDir(), "identity", "identity.json")
	if err := writeIdentity(t.Context(), path, id); err != nil {
		t.Fatal(err)
	}
	b, err := os.ReadFile(path)
	if err != nil || len(b) > identityLimit*3/5 {
		t.Errorf("the file has %d bytes, %v; want two fifths of %d free", len(b), err, identityLimit)
	}
	if got, found, err := readIdentity(t.Context(), path); err != nil || !found || got.check() != nil {
		t.Errorf("read as %v, %v, %v", found, err, got.check())
	}
}

func TestTheIdentityFileRoundTripsOwnerOnly(t *testing.T) {
	path := filepath.Join(t.TempDir(), "identity", "identity.json")
	if _, found, err := readIdentity(t.Context(), path); found || err != nil {
		t.Fatalf("no file read as %v, %v", found, err)
	}
	id, _ := testIdentity(t, "nas", time.Now().AddDate(1, 0, 0))
	if err := writeIdentity(t.Context(), path, id); err != nil {
		t.Fatal(err)
	}
	fi, err := os.Stat(path)
	if err != nil || fi.Mode().Perm() != 0o600 {
		t.Errorf("mode %v, %v; want 0600", fi.Mode().Perm(), err)
	}
	got, found, err := readIdentity(t.Context(), path)
	if err != nil || !found || got.Name != "nas" || !bytes.Equal(got.Cert, id.Cert) || got.LastGood != "192.0.2.1:7464" {
		t.Errorf("read %+v, %v, %v", got.Name, found, err)
	}
}

// A written renewal replaces the one certificate, and a host stopped
// before its redial reads the renewed certificate at its next start.
func TestARenewalReplacesTheOneCertificate(t *testing.T) {
	path := filepath.Join(t.TempDir(), "identity.json")
	id, issue := testIdentity(t, "nas", time.Now().Add(100*24*time.Hour))
	if err := writeIdentity(t.Context(), path, id); err != nil {
		t.Fatal(err)
	}
	renewed := *id
	renewed.Cert = issue(time.Now().AddDate(1, 0, 0))
	if err := writeIdentity(t.Context(), path, &renewed); err != nil {
		t.Fatal(err)
	}
	got, _, err := readIdentity(t.Context(), path)
	if err != nil || !bytes.Equal(got.Cert, renewed.Cert) || !bytes.Equal(got.Key, id.Key) {
		t.Errorf("after the renewal: %v; want the renewed certificate for the same key", err)
	}
}

func TestAFailedIdentityWriteLeavesThePreviousWhole(t *testing.T) {
	for _, phase := range []filesafe.WritePhase{filesafe.PhaseTempCreate, filesafe.PhaseTempWrite, filesafe.PhaseTempSync, filesafe.PhaseRename} {
		t.Run(phase.String(), func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "identity.json")
			id, issue := testIdentity(t, "nas", time.Now().AddDate(1, 0, 0))
			if err := writeIdentity(t.Context(), path, id); err != nil {
				t.Fatal(err)
			}
			before, _ := os.ReadFile(path)
			failSaves(t, phase)
			next := *id
			next.Cert = issue(time.Now().AddDate(2, 0, 0))
			if err := writeIdentity(t.Context(), path, &next); err == nil {
				t.Fatal("the failed write answered nil")
			}
			if after, _ := os.ReadFile(path); !bytes.Equal(after, before) {
				t.Error("a failed write changed the file")
			}
		})
	}
}

func TestAnIdentityThatDoesNotHoldTogetherIsRefused(t *testing.T) {
	id, _ := testIdentity(t, "nas", time.Now().AddDate(1, 0, 0))
	other, _ := testIdentity(t, "nas", time.Now().AddDate(1, 0, 0))
	for name, mutate := range map[string]func(*identity){
		"a certificate for another key": func(i *identity) { i.Cert = other.Cert },
		"another name":                  func(i *identity) { i.Name = "lan" },
		"no CA":                         func(i *identity) { i.CA = nil },
		"a key that does not parse":     func(i *identity) { i.Key = []byte{1} },
	} {
		t.Run(name, func(t *testing.T) {
			bad := *id
			mutate(&bad)
			path := filepath.Join(t.TempDir(), "identity.json")
			if err := writeIdentity(t.Context(), path, &bad); err == nil {
				t.Error("written")
			}
			if err := os.WriteFile(path, []byte(`{"name":"nas","extra":1}`), 0o600); err != nil {
				t.Fatal(err)
			}
			if _, found, err := readIdentity(context.Background(), path); found || err == nil {
				t.Error("a foreign file read as an identity")
			}
		})
	}
}

func TestTLSPartsWordsEachFailure(t *testing.T) {
	id, _ := testIdentity(t, "nas", time.Now().AddDate(1, 0, 0))
	edKey, err := x509.MarshalPKCS8PrivateKey(ed25519.NewKeyFromSeed(make([]byte, ed25519.SeedSize)))
	if err != nil {
		t.Fatal(err)
	}
	for name, tc := range map[string]struct {
		mutate func(*identity)
		want   string
	}{
		"a key that does not parse":         {func(i *identity) { i.Key = []byte{1} }, "the identity's key does not parse"},
		"a key of another kind":             {func(i *identity) { i.Key = edKey }, "the identity's key is not ML-DSA-65"},
		"a certificate that does not parse": {func(i *identity) { i.Cert = []byte{1} }, "the identity's certificate does not parse"},
		"a CA that does not parse":          {func(i *identity) { i.CA = []byte{1} }, "the identity's CA certificate does not parse"},
	} {
		t.Run(name, func(t *testing.T) {
			bad := *id
			tc.mutate(&bad)
			_, _, _, err := bad.tlsParts()
			if got := connerr.Wrap("dialing", err); got == nil || got.Error() != "dialing: "+tc.want {
				t.Errorf("tlsParts through connerr.Wrap = %v, want %q", got, "dialing: "+tc.want)
			}
		})
	}
}
