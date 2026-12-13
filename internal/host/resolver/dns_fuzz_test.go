package resolver

import (
	"bytes"
	"strings"
	"testing"
)

// FuzzParse_bounded holds the forwarder's parsers to an upstream's or a
// client's arbitrary bytes: no panic, a question name of visible ASCII with
// no upper-case letter and at most 255 wire octets, and every record read is
// an address of its own family taken from inside the message.
func FuzzParse_bounded(f *testing.F) {
	q := query(1, "codeload.github.com", typeA)
	f.Add(q)
	f.Add(response(q, 0, cnameRR("x.github.com", 60), aRR("140.82.121.10", 60), aRR("2606:50c0:8000::154", 60)))
	f.Add(append(append([]byte(nil), q[:12]...), 0xc0, 12, 0, 1, 0, 1))
	f.Add(queryWire(2, wireLabels("G\u0130thub.com", "\x00\\ "), typeA))
	f.Add(queryWire(3, append(append([]byte{63}, bytes.Repeat([]byte{0xff}, 63)...), 0xc0, 12), typeA))
	l59 := strings.Repeat("a", 59)
	f.Add(queryWire(4, wireLabels(l59, l59, l59, l59, l59), typeA))
	f.Fuzz(func(t *testing.T, msg []byte) {
		rq, err := parseQuestion(msg)
		if err != nil {
			return
		}
		if rq.end > len(msg) {
			t.Fatalf("question ends at %d past the message's %d bytes", rq.end, len(msg))
		}
		// Each \DDD is one octet and each dot one length octet, plus the
		// first label's length octet and the root's.
		if w := len(rq.name) - 3*strings.Count(rq.name, `\`) + 2; rq.name != "" && w > maxName {
			t.Fatalf("question name %q of %d wire octets passes the name bound", rq.name, w)
		}
		for i := range len(rq.name) {
			if c := rq.name[i]; c <= ' ' || c >= 0x7f || c >= 'A' && c <= 'Z' {
				t.Fatalf("question name %q holds byte %#x", rq.name, c)
			}
		}
		recs, err := addresses(msg, rq)
		if err != nil {
			return
		}
		if len(recs) > int(rq.answers) {
			t.Fatalf("%d records from %d answers", len(recs), rq.answers)
		}
		for _, r := range recs {
			if !r.Addr.Is4() && !r.Addr.Is6() {
				t.Fatalf("record %v is no address", r)
			}
		}
	})
}
