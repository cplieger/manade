package enrol

import (
	"bytes"
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"errors"
	"io"
	"testing"
	"testing/synctest"
	"time"

	"github.com/cplieger/go/core/sealed"
	"github.com/cplieger/manade/internal/settings"
	"github.com/cplieger/manade/internal/store"
)

func storedCA(t *testing.T, st *store.Store) store.CA {
	t.Helper()
	var c store.CA
	err := st.UpdateEnrol(t.Context(), func(tx *store.EnrolTx) error {
		var found bool
		var err error
		c, found, err = tx.CA()
		if err == nil && !found {
			t.Fatal("no CA stored")
		}
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	return c
}

func TestStartCreatesThePoolCA(t *testing.T) {
	f := newEnrol(t)
	ca := f.e.authority().cert
	if !ca.IsCA || !ca.BasicConstraintsValid || ca.KeyUsage&0x20 == 0 {
		t.Errorf("CA: IsCA %v, constraints %v, usage %b; want a CA that signs certificates", ca.IsCA, ca.BasicConstraintsValid, ca.KeyUsage)
	}
	if pub, ok := ca.PublicKey.(*ecdsa.PublicKey); !ok || pub.Curve != elliptic.P256() {
		t.Errorf("CA key %T, want ECDSA P-256", ca.PublicKey)
	}
	if !ca.NotBefore.Equal(t0.Add(-time.Hour)) || !ca.NotAfter.Equal(t0.AddDate(10, 0, 0)) {
		t.Errorf("CA validity %v to %v, want an hour before %v to 10 years after it", ca.NotBefore, ca.NotAfter, t0)
	}
	if err := ca.CheckSignatureFrom(ca); err != nil {
		t.Errorf("the CA is not self-signed: %v", err)
	}
	c := storedCA(t, f.store)
	if !bytes.Equal(c.Cert, ca.Raw) || c.SealedKey == "" || bytes.Contains([]byte(c.SealedKey), c.Cert) {
		t.Errorf("stored CA %+v does not hold the certificate and a sealed key", c)
	}
}

func TestARestartKeepsThePoolCA(t *testing.T) {
	f := newEnrol(t)
	before := f.e.authority().cert.Raw
	f.clock.Set(t0.Add(time.Hour))
	again := f.start(t, f.keys.Sealer())
	if !bytes.Equal(again.authority().cert.Raw, before) {
		t.Error("a second Start made another CA")
	}
}

// The owner has given up the key file that the CA's key was sealed with, so the CA is made
// anew.
func TestAGivenUpKeyFileMakesANewCA(t *testing.T) {
	f := newEnrol(t)
	before := f.e.authority().cert.Raw
	e := f.start(t, sealed.NewEphemeral())
	if now := storedCA(t, f.store).Cert; bytes.Equal(now, before) || !bytes.Equal(now, e.authority().cert.Raw) {
		t.Error("the CA is the one from before, or not the stored one")
	}
}

// Without a key file, or with one of which nobody could tell whether it is the right one,
// the CA is held and kept as it is.
func TestACAKeyThatDoesNotOpenHoldsTheCA(t *testing.T) {
	for name, s := range map[string]*settings.Secrets{"unsure": settings.NewSecrets(sealed.NewEphemeral()).Unsure(), "noKey": settings.NewSecrets(nil)} {
		t.Run(name, func(t *testing.T) {
			f := newEnrol(t)
			e, err := f.build(t, s)
			if err != nil {
				t.Fatal(err)
			}
			if err := e.Start(t.Context()); !errors.Is(err, errCAKeyLocked) {
				t.Errorf("Start = %v, want errCAKeyLocked", err)
			}
			if e.authority() != nil {
				t.Error("a CA whose key did not open is loaded")
			}
			if !bytes.Equal(storedCA(t, f.store).Cert, f.e.authority().cert.Raw) {
				t.Error("a CA whose key did not open was replaced")
			}
		})
	}
}

// During the key file's rotation, a Start re-seals the CA key under the new
// key, so it still opens once the previous key is retired.
func TestACAKeyOpenedByAPreviousKeyIsResealed(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		f := newEnrol(t)
		before := storedCA(t, f.store)
		stale := func(in sealed.ResealInput) (bool, error) {
			_, current, err := settings.NewSecrets(in.Sealer).OpenKey(settings.PurposePoolCAKey, storedCA(t, f.store).SealedKey)
			return err == nil && !current, err
		}
		pending := func(_ context.Context, in sealed.ResealInput) (sealed.ResealPending, error) {
			switch s, err := stale(in); {
			case err != nil:
				return sealed.ResealPending{Unopenable: []string{"pool CA key"}}, nil
			case s:
				return sealed.ResealPending{Stale: 1}, nil
			}
			return sealed.ResealPending{}, nil
		}
		reseal := func(_ context.Context, in sealed.ResealInput) (int, error) {
			if s, err := stale(in); err != nil || !s {
				return 0, err
			}
			f.start(t, in.Sealer)
			return 1, nil
		}
		hooks := map[string]sealed.ResealHook{"enrol/ca": {Pending: pending, Reseal: reseal}}
		if code := sealed.RunRotateKey(t.Context(), sealed.RotateInput{KeyFile: f.keys, Hooks: hooks}, nil, io.Discard, io.Discard); code != 0 {
			t.Fatalf("RunRotateKey = %d, want 0", code)
		}
		after := storedCA(t, f.store)
		if after.SealedKey == before.SealedKey || !bytes.Equal(after.Cert, before.Cert) {
			t.Fatal("Start during the rotation did not re-seal the CA's key in place")
		}
		time.Sleep(time.Second)
		count := func(ctx context.Context, in sealed.ResealInput) (int, error) {
			p, err := pending(ctx, in)
			return p.Stale, err
		}
		if _, err := sealed.RetireKey(t.Context(), sealed.RetireInput{KeyFile: f.keys, Pending: map[string]sealed.PendingCount{"enrol/ca": count}}); err != nil {
			t.Fatalf("RetireKey: %v", err)
		}
		e := f.start(t, f.keys.Sealer())
		if !bytes.Equal(e.authority().cert.Raw, before.Cert) {
			t.Error("the CA after the retirement is not the one stored")
		}
	})
}
