package signintest

import (
	"testing"
	"time"
)

// The vectors of RFC 6238, appendix B, cut to six digits.
func TestCode(t *testing.T) {
	const uri = "otpauth://totp/manade:alice?secret=GEZDGNBVGY3TQOJQGEZDGNBVGY3TQOJQ&issuer=manade"
	for at, want := range map[int64]string{59: "287082", 1111111109: "081804", 1234567890: "005924", 20000000000: "353130"} {
		if got := Code(t, uri, time.Unix(at, 0)); got != want {
			t.Errorf("Code at %d = %s, want %s", at, got, want)
		}
	}
}
