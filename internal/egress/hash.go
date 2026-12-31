package egress

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"net/netip"
	"strings"

	"github.com/cplieger/manade/internal/config"
)

// Dials are an enrolled host's dial targets as given, each host:port or
// empty for a target the host does not hold: the zero Dials on a socket
// host. Newest is CONTROL_PLANE when that is set. After a name stand the addresses that
// it has, each after a space, so that others are another policy (ParseDial).
type Dials struct {
	Newest, LastGood, Join string
}

// Dial is the text of the target name, which is host:port, with the addresses found.
func Dial(name string, found []netip.Addr) string {
	text := make([]string, 1, 1+len(found))
	text[0] = name
	for _, a := range found {
		text = append(text, a.String())
	}
	return strings.Join(text, " ")
}

// ParseDial reads a target of Dials: an address, or a name with its addresses, none before
// the first lookup. ok is false for what is neither.
func ParseDial(text string) (t Target, name, ok bool) {
	first, rest, _ := strings.Cut(text, " ")
	if ap, err := netip.ParseAddrPort(first); err == nil {
		return Target{Port: ap.Port(), Addrs: []netip.Addr{ap.Addr().Unmap()}}, false, ap.Port() != 0
	}
	_, port, ok := config.DialName(first)
	if !ok {
		return Target{}, false, false
	}
	t.Port = port
	for a := range strings.FieldsSeq(rest) {
		if at, err := netip.ParseAddr(a); err == nil {
			t.Addrs = append(t.Addrs, at)
		}
	}
	return t, true, true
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
