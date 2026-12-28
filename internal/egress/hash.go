package egress

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"

	"github.com/cplieger/manade/internal/config"
)

// Dials are an enrolled host's dial targets as given, each host:port or
// empty for a target the host does not hold: the zero Dials on a socket
// host. Newest is MANADE_CONTROL_PLANE when that is set.
type Dials struct {
	Newest, LastGood, Join string
}

// Narrows reports whether d only removes targets from prev: it differs,
// and every target it holds is one prev holds, under any role. A proof
// that passed for prev's targets then holds for d's.
func (d Dials) Narrows(prev Dials) bool {
	if d == prev {
		return false
	}
	held := map[string]bool{prev.Newest: true, prev.LastGood: true, prev.Join: true}
	for _, a := range []string{d.Newest, d.LastGood, d.Join} {
		if a != "" && !held[a] {
			return false
		}
	}
	return true
}

// PolicyHash answers the hash of what host section h's rules are built
// from: dns, egress and network.subnet, and the dial targets d that fill
// the exception sets. A host reports it, and a proof counts only while it
// is the running section's, so a change to a profile, the refresh interval or
// capacity keeps the proof.
func PolicyHash(h *config.Host, d Dials) string {
	return digest("manade policy\n", struct {
		DNS    any
		Subnet any
		Dials  Dials
		Egress config.Egress
	}{h.DNS, h.Subnet, d, h.Egress})
}

// digest hashes v's JSON, which encoding/json writes in field order, so a
// validated config hashes the same in every process.
func digest(kind string, v any) string {
	b, err := json.Marshal(v)
	if err != nil {
		panic("egress: hashing a validated config: " + err.Error())
	}
	sum := sha256.Sum256(append([]byte(kind), b...))
	return hex.EncodeToString(sum[:])
}
