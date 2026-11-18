package settings

import (
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/rsa"
	"crypto/x509"
	"encoding/pem"
	"errors"
	"strings"
	"testing"

	"github.com/cplieger/access"
	"github.com/cplieger/forgeapi/v3/creds"
)

var purposes = []Purpose{PurposeGitHubAppKey, PurposeGitHubToken, PurposePoolCAKey}

func sealerKey(t *testing.T) []byte {
	t.Helper()
	k := make([]byte, access.SealerKeySize)
	if _, err := rand.Read(k); err != nil {
		t.Fatal(err)
	}
	return k
}

func newSecrets(t *testing.T, keys ...[]byte) *Secrets {
	t.Helper()
	s, err := access.NewSealer(keys...)
	if err != nil {
		t.Fatal(err)
	}
	x, err := NewSecrets(s)
	if err != nil {
		t.Fatal(err)
	}
	return x
}

func TestNewSecretsRefusesNoSealer(t *testing.T) {
	for _, s := range []*access.Sealer{nil, {}} {
		if _, err := NewSecrets(s); !errors.Is(err, ErrNoSealer) {
			t.Errorf("NewSecrets(%v) = %v, want ErrNoSealer", s, err)
		}
	}
}

func TestEachPurposeSealsAndOpensOnlyAsItself(t *testing.T) {
	x := newSecrets(t, sealerKey(t))
	for _, p := range purposes {
		sealed, err := x.Seal(p, []byte("value of "+p.String()))
		if err != nil {
			t.Fatalf("Seal(%s): %v", p, err)
		}
		got, current, err := x.Open(p, sealed)
		if err != nil || !current || string(got) != "value of "+p.String() {
			t.Errorf("Open(%s) = %q, %v, %v; want the value, current, no error", p, got, current, err)
		}
		for _, q := range purposes {
			if q == p {
				continue
			}
			if _, _, err := x.Open(q, sealed); !errors.Is(err, access.ErrSealInvalid) {
				t.Errorf("a value sealed as %s opened as %s: %v, want ErrSealInvalid", p, q, err)
			}
		}
	}
}

func TestValueUnderThePreviousKeyOpensNotCurrent(t *testing.T) {
	old, cur := sealerKey(t), sealerKey(t)
	sealed, err := newSecrets(t, old).Seal(PurposeGitHubToken, []byte("ghp_x"))
	if err != nil {
		t.Fatal(err)
	}
	got, current, err := newSecrets(t, cur, old).Open(PurposeGitHubToken, sealed)
	if err != nil || current || string(got) != "ghp_x" {
		t.Errorf("Open under [current, previous] = %q, %v, %v; want the value, not current", got, current, err)
	}
	if _, _, err := newSecrets(t, cur).Open(PurposeGitHubToken, sealed); !errors.Is(err, access.ErrSealInvalid) {
		t.Errorf("Open under a ring without the sealing key = %v, want ErrSealInvalid", err)
	}
}

func TestErrorsNamePurposeNeverValue(t *testing.T) {
	x := newSecrets(t, sealerKey(t))
	_, _, err := x.Open(PurposePoolCAKey, "not-a-sealed-value")
	if err == nil || !strings.Contains(err.Error(), "pool-ca-key") || strings.Contains(err.Error(), "not-a-sealed-value") {
		t.Errorf("Open error = %v, want one naming the purpose and not the value", err)
	}
	if _, err := x.Seal(PurposeGitHubToken, make([]byte, access.MaxSealPayload+1)); !errors.Is(err, access.ErrSealTooLarge) {
		t.Errorf("Seal over the cap = %v, want ErrSealTooLarge", err)
	}
}

func rsaKey(t *testing.T, bits int) *rsa.PrivateKey {
	t.Helper()
	k, err := rsa.GenerateKey(rand.Reader, bits)
	if err != nil {
		t.Fatal(err)
	}
	return k
}

func pkcs1PEM(k *rsa.PrivateKey) []byte {
	return pem.EncodeToMemory(&pem.Block{Type: "RSA PRIVATE KEY", Bytes: x509.MarshalPKCS1PrivateKey(k)})
}

func pkcs8PEM(t *testing.T, k any) []byte {
	t.Helper()
	der, err := x509.MarshalPKCS8PrivateKey(k)
	if err != nil {
		t.Fatal(err)
	}
	return pem.EncodeToMemory(&pem.Block{Type: "PRIVATE KEY", Bytes: der})
}

// TestAppKeysStoreAsDERUnderTheCap covers the GitHub App key's sizes:
// GitHub issues 2048-bit keys as PKCS #1 PEM, and 4096 bits is the largest
// whose PKCS #8 DER seals under access.MaxSealPayload.
func TestAppKeysStoreAsDERUnderTheCap(t *testing.T) {
	x := newSecrets(t, sealerKey(t))
	for _, bits := range []int{2048, 4096} {
		k := rsaKey(t, bits)
		for name, in := range map[string][]byte{"PKCS #1": pkcs1PEM(k), "PKCS #8": pkcs8PEM(t, k)} {
			parsed, err := ParseAppKey(in)
			if err != nil {
				t.Fatalf("%d-bit %s: ParseAppKey: %v", bits, name, err)
			}
			sealed, err := x.SealKey(PurposeGitHubAppKey, parsed)
			if err != nil {
				t.Fatalf("%d-bit %s: SealKey: %v", bits, name, err)
			}
			opened, current, err := x.OpenKey(PurposeGitHubAppKey, sealed)
			if err != nil || !current {
				t.Fatalf("%d-bit %s: OpenKey = %v, %v", bits, name, current, err)
			}
			if !k.Equal(opened) {
				t.Errorf("%d-bit %s: the opened key is not the uploaded one", bits, name)
			}
			if _, err := creds.NewAppKey("Iv1.test", opened); err != nil {
				t.Errorf("%d-bit %s: the opened key is no App key: %v", bits, name, err)
			}
		}
	}
}

func TestPoolCAKeySealsAsDER(t *testing.T) {
	x := newSecrets(t, sealerKey(t))
	k, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	sealed, err := x.SealKey(PurposePoolCAKey, k)
	if err != nil {
		t.Fatal(err)
	}
	opened, _, err := x.OpenKey(PurposePoolCAKey, sealed)
	if err != nil || !k.Equal(opened) {
		t.Errorf("OpenKey = %v; want the CA key back", err)
	}
	if _, _, err := x.OpenKey(PurposeGitHubAppKey, sealed); !errors.Is(err, access.ErrSealInvalid) {
		t.Errorf("the CA key opened as the App key: %v", err)
	}
}

func TestOpenKeyRefusesAPayloadThatIsNoKey(t *testing.T) {
	x := newSecrets(t, sealerKey(t))
	sealed, err := x.Seal(PurposePoolCAKey, []byte("no DER here"))
	if err != nil {
		t.Fatal(err)
	}
	if _, _, err := x.OpenKey(PurposePoolCAKey, sealed); err == nil || strings.Contains(err.Error(), "no DER here") {
		t.Errorf("OpenKey on a non-key payload = %v, want an error not quoting it", err)
	}
}

func TestParseAppKeyRefusals(t *testing.T) {
	small := rsaKey(t, 1024)
	ec, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	garbage := pem.EncodeToMemory(&pem.Block{Type: "RSA PRIVATE KEY", Bytes: []byte("secret-garbage")})
	cases := []struct {
		name, want string
		in         []byte
	}{
		{"not PEM", "the key is not PEM", []byte("secret-not-pem")},
		{"two blocks", "the key's PEM holds more than one block", append(pkcs1PEM(small), pkcs1PEM(small)...)},
		{"block does not parse", "the key does not parse", garbage},
		{"other block type", "the key is not an RSA private key", pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: []byte("x")})},
		{"EC key", "the key is not an RSA private key", pkcs8PEM(t, ec)},
		{"1024 bits", "GitHub App keys are 2048-bit RSA; this key is 1024-bit", pkcs1PEM(small)},
	}
	for _, c := range cases {
		_, err := ParseAppKey(c.in)
		var ke *KeyError
		if !errors.As(err, &ke) || err.Error() != c.want {
			t.Errorf("%s: ParseAppKey = %v, want KeyError %q", c.name, err, c.want)
		}
		if err != nil && strings.Contains(err.Error(), "secret-") {
			t.Errorf("%s: the refusal quotes its input: %v", c.name, err)
		}
	}
}

func TestParseAppKeyRefusesOver4096Bits(t *testing.T) {
	t.Parallel() // generating an 8192-bit key takes seconds
	_, err := ParseAppKey(pkcs1PEM(rsaKey(t, 8192)))
	var ke *KeyError
	if !errors.As(err, &ke) || err.Error() != "GitHub App keys are 2048-bit RSA; this key is 8192-bit" {
		t.Errorf("ParseAppKey(8192-bit) = %v, want its field error", err)
	}
}
