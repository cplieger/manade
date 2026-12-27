package resolver

import (
	"bytes"
	"net/netip"
	"slices"
	"strings"
	"testing"
	"time"
)

// nameOf answers a wire name of three 63-octet labels and one last label
// of last octets: 255 octets in all when last is 61.
func nameOf(last int) []byte {
	l63 := strings.Repeat("a", 63)
	return wireLabels(l63, l63, l63, strings.Repeat("b", last))
}

// hopsOf answers a query whose name is three 63-octet labels of a, b and c
// and one of last d octets, each label but the last followed by a pointer to
// the next: 255 octets in all when last is 61, across three hops and no loop.
func hopsOf(last int) []byte {
	msg := append([]byte(nil), query(9, "github.com", typeA)[:12]...)
	for i := range 4 {
		if len(msg) > 12 {
			ptr := len(msg) + 2
			if i == 1 {
				ptr += 4
			}
			msg = append(msg, 0xc0|byte(ptr>>8), byte(ptr))
		}
		if i == 1 {
			msg = append(msg, 0, 1, 0, 1)
		}
		l := 63
		if i == 3 {
			l = last
		}
		msg = append(append(msg, byte(l)), bytes.Repeat([]byte{'a' + byte(i)}, l)...)
	}
	return append(msg, 0)
}

func TestAddresses(t *testing.T) {
	q := query(7, "codeload.github.com", typeA)
	resp := response(q, 0,
		cnameRR("lb-140-82-121-10-fra.github.com", 300),
		rr{owner: "lb-140-82-121-10-fra.github.com", typ: 1, ttl: 60, data: []byte{140, 82, 121, 10}},
		aRR("2606:50c0:8000::154", 120),
	)
	rq, err := parseQuestion(resp)
	if err != nil {
		t.Fatalf("parseQuestion: %v", err)
	}
	if rq.name != "codeload.github.com" || rq.qtype != typeA || rq.id != 7 {
		t.Errorf("question = %+v", rq)
	}
	got, err := addresses(resp, rq)
	if err != nil {
		t.Fatalf("addresses: %v", err)
	}
	want := []Record{
		{Addr: netip.MustParseAddr("140.82.121.10"), TTL: time.Minute},
		{Addr: netip.MustParseAddr("2606:50c0:8000::154"), TTL: 2 * time.Minute},
	}
	if !slices.Equal(got, want) {
		t.Errorf("addresses = %v, want %v (the CNAME skipped)", got, want)
	}
}

func TestParseQuestionCase(t *testing.T) {
	q, err := parseQuestion(query(1, "API.GitHub.COM", typeAAAA))
	if err != nil || q.name != "api.github.com" || q.qtype != typeAAAA || q.cls != classIN {
		t.Errorf("parseQuestion = %+v, %v", q, err)
	}
}

func TestReadNameEscapes(t *testing.T) {
	for _, tc := range []struct {
		name   string
		labels []string
		want   string
	}{
		{"ASCII letters folded", []string{"GitHub", "COM"}, "github.com"},
		{"a dot inside a label", []string{"github.com"}, `github\046com`},
		{"U+0130 kept apart from i", []string{"g\u0130thub", "com"}, `g\196\176thub.com`},
		{"U+212A kept apart from k", []string{"\u212A"}, `\226\132\170`},
		{"a backslash", []string{`a\b`}, `a\092b`},
		{"a space", []string{"a b"}, `a\032b`},
		{"control and high bytes", []string{"\x00\x7f\xff"}, `\000\127\255`},
		{"the root", nil, ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			wire := wireLabels(tc.labels...)
			got, next, err := readName(wire, 0)
			if err != nil || got != tc.want || next != len(wire) {
				t.Errorf("readName = %q, %d, %v, want %q, %d", got, next, err, tc.want, len(wire))
			}
		})
	}
}

func TestSameQuestionComparesFoldedNamesExactly(t *testing.T) {
	q := mustQuestion(t, query(3, "objects.githubusercontent.com", typeA))
	for _, tc := range []struct {
		name string
		resp []byte
		want bool
	}{
		{"the name in another ASCII case", response(query(3, "OBJECTS.GitHubUserContent.com", typeA), 0), true},
		{"U+017F for s", response(query(3, "object\u017f.githubusercontent.com", typeA), 0), false},
		{"U+212A for k", response(query(3, "objects.githubuserconten\u212A.com", typeA), 0), false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if got := answers(tc.resp, q); got != tc.want {
				t.Errorf("answers = %v, want %v", got, tc.want)
			}
		})
	}
}

func TestMalformed(t *testing.T) {
	q := query(9, "github.com", typeA)
	loop := append(append([]byte(nil), q[:12]...), 0xc0, 12, 0, 1, 0, 1)
	truncated := response(q, 0, aRR("140.82.121.4", 60))
	truncated = truncated[:len(truncated)-2]
	badLabel := append(append([]byte(nil), q[:12]...), 0x40)
	badLabel = append(append(badLabel, make([]byte, 0x40)...), 0, 0, 1, 0, 1)
	twoQuestions := append([]byte(nil), q...)
	twoQuestions[5] = 2
	longLoop := append(append([]byte(nil), q[:12]...), 63)
	longLoop = append(append(longLoop, bytes.Repeat([]byte{0xff}, 63)...), 0xc0, 12, 0, 1, 0, 1)
	for _, tc := range []struct {
		name string
		msg  []byte
	}{
		{"shorter than a header", q[:11]},
		{"a pointer loop", loop},
		{"a pointer loop over a long label", longLoop},
		{"a 256-octet name", queryWire(9, nameOf(62), typeA)},
		{"a pointer in the question", append(append([]byte(nil), q[:12]...), 1, 'a', 0xc0, 20, 0, 1, 0, 1, 3, 'c', 'o', 'm', 0)},
		{"a label type the format reserves", badLabel},
		{"two questions", twoQuestions},
		{"a question cut short", q[:len(q)-1]},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if _, err := parseQuestion(tc.msg); err == nil {
				t.Error("parseQuestion accepted it")
			}
		})
	}
	t.Run("a 255-octet name", func(t *testing.T) {
		if _, err := parseQuestion(queryWire(9, nameOf(61), typeA)); err != nil {
			t.Errorf("parseQuestion = %v", err)
		}
	})
	t.Run("a 255-octet name across pointers", func(t *testing.T) {
		want := strings.Join([]string{strings.Repeat("a", 63), strings.Repeat("b", 63), strings.Repeat("c", 63), strings.Repeat("d", 61)}, ".")
		if name, _, err := readName(hopsOf(61), headerLen); err != nil || name != want {
			t.Errorf("readName = %q, %v", name, err)
		}
	})
	t.Run("a 257-octet name across pointers", func(t *testing.T) {
		if name, _, err := readName(hopsOf(63), headerLen); err == nil {
			t.Errorf("readName accepted it as %q", name)
		}
	})
	t.Run("a pointer loop over a long label stops at the name bound", func(t *testing.T) {
		if n := testing.AllocsPerRun(20, func() { _, _, _ = readName(longLoop, headerLen) }); n > 80 {
			t.Errorf("readName made %v allocations", n)
		}
	})
	t.Run("an answer cut short", func(t *testing.T) {
		rq, err := parseQuestion(truncated)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := addresses(truncated, rq); err == nil {
			t.Error("addresses accepted it")
		}
	})
}

func TestNoRecords(t *testing.T) {
	q := query(0xbeef, "github.com", typeA)
	pq, err := parseQuestion(q)
	if err != nil {
		t.Fatal(err)
	}
	f := noRecords(q, pq, rcodeFail)
	fq, err := parseQuestion(f)
	if err != nil {
		t.Fatalf("parseQuestion(failure) = %v", err)
	}
	isResp, rc := isResponse(f), rcodeOf(f)
	if !isResp || rc != 2 || !sameQuestion(pq, fq) || fq.answers != 0 {
		t.Errorf("failure = %x: response %v, rcode %d, question %+v", f, isResp, rc, fq)
	}
	if f[2]&0x01 == 0 {
		t.Error("failure dropped the query's RD bit")
	}
}
