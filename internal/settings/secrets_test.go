package settings

import (
	"bytes"
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/x509"
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"github.com/cplieger/go/core/sealed"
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
// until the rotation's re-seal hook seals it again; once the previous key is
// retired it opens no more.
func TestAKeyUnderThePreviousKeyOpensNotCurrent(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		kf := keyFile(t)
		x := NewSecrets(kf.Sealer())
		k := caKey(t)
		old, err := x.SealKey(PurposePoolCAKey, k)
		if err != nil {
			t.Fatal(err)
		}
		stored := old
		pending := func(_ context.Context, in sealed.ResealInput) (sealed.ResealPending, error) {
			_, current, err := NewSecrets(in.Sealer).OpenKey(PurposePoolCAKey, stored)
			switch {
			case err != nil:
				return sealed.ResealPending{Unopenable: []string{"pool CA key"}}, nil
			case !current:
				return sealed.ResealPending{Stale: 1}, nil
			}
			return sealed.ResealPending{}, nil
		}
		reseal := func(_ context.Context, in sealed.ResealInput) (int, error) {
			s := NewSecrets(in.Sealer)
			opened, current, err := s.OpenKey(PurposePoolCAKey, stored)
			if err != nil || current {
				return 0, err
			}
			if stored, err = s.SealKey(PurposePoolCAKey, opened); err != nil {
				return 0, err
			}
			return 1, nil
		}
		hooks := map[string]sealed.ResealHook{"settings/ca": {Pending: pending, Reseal: reseal}}
		if code := sealed.RunRotateKey(t.Context(), sealed.RotateInput{KeyFile: kf, Hooks: hooks}, nil, io.Discard, io.Discard); code != 0 {
			t.Fatalf("RunRotateKey = %d, want 0", code)
		}
		opened, current, err := x.OpenKey(PurposePoolCAKey, old)
		if err != nil || current || !k.Equal(opened) {
			t.Errorf("OpenKey after the rotation = %v, %v; want the key, not current", current, err)
		}
		time.Sleep(time.Second)
		count := func(ctx context.Context, in sealed.ResealInput) (int, error) {
			p, err := pending(ctx, in)
			return p.Stale, err
		}
		if _, err := sealed.RetireKey(t.Context(), sealed.RetireInput{KeyFile: kf, Pending: map[string]sealed.PendingCount{"settings/ca": count}}); err != nil {
			t.Fatalf("RetireKey: %v", err)
		}
		if _, current, err := x.OpenKey(PurposePoolCAKey, stored); err != nil || !current {
			t.Errorf("the re-sealed key after the retirement = %v, %v; want current", current, err)
		}
		if _, _, err := x.OpenKey(PurposePoolCAKey, old); !errors.Is(err, sealed.ErrInvalid) {
			t.Errorf("a key under the retired key = %v, want ErrInvalid", err)
		}
	})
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

// TestAKeyFileAndCAKeyThatSealedV1WroteStillOpen opens testdata/sealedv1,
// written by the sealed v1 release manade ran before (its README.txt says
// how), so a store a v1 build left behind keeps its pool CA key.
func TestAKeyFileAndCAKeyThatSealedV1WroteStillOpen(t *testing.T) {
	read := func(name string) []byte {
		b, err := os.ReadFile(filepath.Join("testdata", "sealedv1", name))
		if err != nil {
			t.Fatal(err)
		}
		return b
	}
	path := filepath.Join(t.TempDir(), "keys", "key")
	if err := os.Mkdir(filepath.Dir(path), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, read("key"), 0o600); err != nil {
		t.Fatal(err)
	}
	kf, err := sealed.OpenKeyFile(t.Context(), path)
	if err != nil {
		t.Fatalf("OpenKeyFile on the v1 key file = %v", err)
	}
	t.Cleanup(func() { _ = kf.Close() })
	v := strings.TrimSpace(string(read("pool-ca-key.sealed")))
	key, current, err := NewSecrets(kf.Sealer()).OpenKey(PurposePoolCAKey, v)
	if err != nil || !current {
		t.Fatalf("OpenKey on the v1 value = %v, %v; want the CA key, current", current, err)
	}
	pub, err := x509.MarshalPKIXPublicKey(key.Public())
	if err != nil || !bytes.Equal(pub, read("pool-ca-key.pub.der")) {
		t.Errorf("the opened CA key's public key = %x, %v; want the one v1 sealed", pub, err)
	}
}
