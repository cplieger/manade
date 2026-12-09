package enrol

import (
	"bytes"
	"crypto/ecdsa"
	"crypto/elliptic"
	"errors"
	"testing"
	"time"

	"github.com/cplieger/go/sealed/v2"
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

// A CA key that opens under neither the key file's key (another key file)
// nor any key (no key file) holds the CA, kept as it is.
func TestACAKeyThatDoesNotOpenHoldsTheCA(t *testing.T) {
	for name, s := range map[string]*sealed.Sealer{"anotherKey": sealed.NewEphemeral(), "noKey": nil} {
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

// After the key file's rotation, a Start re-seals the CA key under the new
// key, so it still opens once the previous key is retired.
func TestACAKeyOpenedByAPreviousKeyIsResealed(t *testing.T) {
	f := newEnrol(t)
	before := storedCA(t, f.store)
	if err := f.keys.Rotate(t.Context()); err != nil {
		t.Fatal(err)
	}
	f.start(t, f.keys.Sealer())
	after := storedCA(t, f.store)
	if after.SealedKey == before.SealedKey || !bytes.Equal(after.Cert, before.Cert) {
		t.Fatal("Start after the rotation did not re-seal the CA's key in place")
	}
	if err := f.keys.Retire(t.Context()); err != nil {
		t.Fatal(err)
	}
	e := f.start(t, f.keys.Sealer())
	if !bytes.Equal(e.authority().cert.Raw, before.Cert) {
		t.Error("the CA after the retirement is not the one stored")
	}
}
