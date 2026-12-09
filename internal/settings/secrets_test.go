package settings

import (
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"errors"
	"path/filepath"
	"strings"
	"testing"

	"github.com/cplieger/go/sealed/v2"
)

// keyFile answers a key file holding one key, in a directory of the test's.
func keyFile(t *testing.T) *sealed.KeyFile {
	t.Helper()
	kf, err := sealed.OpenKeyFile(t.Context(), filepath.Join(t.TempDir(), "keys", "key"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = kf.Close() })
	if err := kf.Create(t.Context()); err != nil {
		t.Fatal(err)
	}
	return kf
}

func caKey(t *testing.T) *ecdsa.PrivateKey {
	t.Helper()
	k, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	return k
}

func TestThePoolCAKeySealsAsDERAndOpensOnlyAsItself(t *testing.T) {
	kf := keyFile(t)
	x := NewSecrets(kf.Sealer())
	k := caKey(t)
	v, err := x.SealKey(PurposePoolCAKey, k)
	if err != nil {
		t.Fatal(err)
	}
	opened, current, err := x.OpenKey(PurposePoolCAKey, v)
	if err != nil || !current || !k.Equal(opened) {
		t.Errorf("OpenKey = %v, %v; want the CA key back, current", current, err)
	}
	der, _, err := kf.Sealer().OpenAtRest(PurposePoolCAKey, v)
	if err != nil || len(der) == 0 || der[0] != 0x30 {
		t.Errorf("the sealed payload = %x, %v; want PKCS #8 DER", der, err)
	}
	if _, _, err := x.OpenKey("github-app-key", v); !errors.Is(err, sealed.ErrInvalid) {
		t.Errorf("the CA key opened as another purpose: %v, want ErrInvalid", err)
	}
}

// After a rotation a key sealed under the previous key opens, not current,
// until it is sealed again; once the previous key is retired it opens no
// more.
func TestAKeyUnderThePreviousKeyOpensNotCurrent(t *testing.T) {
	kf := keyFile(t)
	x := NewSecrets(kf.Sealer())
	k := caKey(t)
	old, err := x.SealKey(PurposePoolCAKey, k)
	if err != nil {
		t.Fatal(err)
	}
	if err := kf.Rotate(t.Context()); err != nil {
		t.Fatal(err)
	}
	opened, current, err := x.OpenKey(PurposePoolCAKey, old)
	if err != nil || current || !k.Equal(opened) {
		t.Errorf("OpenKey after the rotation = %v, %v; want the key, not current", current, err)
	}
	again, err := x.SealKey(PurposePoolCAKey, k)
	if err != nil {
		t.Fatal(err)
	}
	if err := kf.Retire(t.Context()); err != nil {
		t.Fatal(err)
	}
	if _, current, err := x.OpenKey(PurposePoolCAKey, again); err != nil || !current {
		t.Errorf("the re-sealed key after the retirement = %v, %v; want current", current, err)
	}
	if _, _, err := x.OpenKey(PurposePoolCAKey, old); !errors.Is(err, sealed.ErrInvalid) {
		t.Errorf("a key under the retired key = %v, want ErrInvalid", err)
	}
}

// With no key, the key file missing or unreadable, nothing seals or opens.
func TestNoKeyIsErrNoKey(t *testing.T) {
	missing, err := sealed.OpenKeyFile(t.Context(), filepath.Join(t.TempDir(), "keys", "key"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = missing.Close() })
	v, err := NewSecrets(keyFile(t).Sealer()).SealKey(PurposePoolCAKey, caKey(t))
	if err != nil {
		t.Fatal(err)
	}
	for name, s := range map[string]*sealed.Sealer{"aMissingKeyFile": missing.Sealer(), "noKeyFile": nil} {
		t.Run(name, func(t *testing.T) {
			x := NewSecrets(s)
			if _, err := x.SealKey(PurposePoolCAKey, caKey(t)); !errors.Is(err, sealed.ErrNoKey) {
				t.Errorf("SealKey = %v, want ErrNoKey", err)
			}
			if _, _, err := x.OpenKey(PurposePoolCAKey, v); !errors.Is(err, sealed.ErrNoKey) {
				t.Errorf("OpenKey = %v, want ErrNoKey", err)
			}
		})
	}
}

func TestErrorsNamePurposeNeverValue(t *testing.T) {
	x := NewSecrets(keyFile(t).Sealer())
	_, _, err := x.OpenKey(PurposePoolCAKey, "not-a-sealed-value")
	if err == nil || !strings.Contains(err.Error(), "pool-ca-key") || strings.Contains(err.Error(), "not-a-sealed-value") {
		t.Errorf("OpenKey error = %v, want one naming the purpose and not the value", err)
	}
}

func TestOpenKeyRefusesAPayloadThatIsNoKey(t *testing.T) {
	kf := keyFile(t)
	v, err := kf.Sealer().SealAtRest(PurposePoolCAKey, []byte("no DER here"))
	if err != nil {
		t.Fatal(err)
	}
	if _, _, err := NewSecrets(kf.Sealer()).OpenKey(PurposePoolCAKey, v); err == nil || strings.Contains(err.Error(), "no DER here") {
		t.Errorf("OpenKey on a non-key payload = %v, want an error not quoting it", err)
	}
}
