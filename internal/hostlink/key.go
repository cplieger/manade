package hostlink

import (
	"crypto"
	"crypto/mldsa"
)

// NewKey makes a key of the host channel: the pool CA's, the control plane's or a host's. All
// are ML-DSA-65, since both ends are manade and the CA lives ten years: whoever computed its
// key could start containers on every host.
func NewKey() (*mldsa.PrivateKey, error) { return mldsa.GenerateKey(mldsa.MLDSA65()) }

// IsKey reports that pub is of the kind that NewKey makes.
func IsKey(pub crypto.PublicKey) bool {
	k, ok := pub.(*mldsa.PublicKey)
	return ok && k.Parameters() == mldsa.MLDSA65()
}
