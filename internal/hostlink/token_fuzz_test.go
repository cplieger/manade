package hostlink

import "testing"

// A string ParseToken accepts prints back to a string it parses the same.
func FuzzParseToken_roundtrip(f *testing.F) {
	tok := sampleToken()
	f.Add(tok.String())
	f.Add("manade-join-1.")
	f.Add(payload(`{"name":"nas","address":"[::1]:7464","ca":"AQ==","secret":"AQ=="}`))
	f.Fuzz(func(t *testing.T, s string) {
		tok, err := ParseToken(s)
		if err != nil {
			return
		}
		again, err := ParseToken(tok.String())
		if err != nil || again != tok {
			t.Fatalf("ParseToken(%q) = %+v; its String parses to %+v, %v", s, tok, again, err)
		}
	})
}
