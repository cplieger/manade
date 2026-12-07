package hostlink

import (
	"bytes"
	"crypto/sha256"
	"encoding/base64"
	"strings"
	"testing"
)

func sampleToken() Token {
	return Token{
		Name: "nas", Address: "192.0.2.1:7464",
		CAKey: [32]byte(bytes.Repeat([]byte{1}, 32)), Secret: [32]byte(bytes.Repeat([]byte{2}, 32)),
	}
}

func TestATokenRoundTrips(t *testing.T) {
	tok := sampleToken()
	s := tok.String()
	if !strings.HasPrefix(s, "manade-join-1.") {
		t.Fatalf("token %q lacks the manade-join-1. prefix", s)
	}
	got, err := ParseToken(s)
	if err != nil {
		t.Fatalf("ParseToken(%q): %v", s, err)
	}
	if got != tok {
		t.Errorf("ParseToken = %+v, want %+v", got, tok)
	}
}

func TestASpentTokenIsItsSecretsHash(t *testing.T) {
	tok := sampleToken()
	if got := tok.Spent(); got != sha256.Sum256(tok.Secret[:]) {
		t.Errorf("Spent = %x, want the secret's SHA-256", got)
	}
}

func TestParseTokenTrimsSpace(t *testing.T) {
	tok := sampleToken()
	if got, err := ParseToken(" " + tok.String() + "\n"); err != nil || got != tok {
		t.Errorf("ParseToken with spaces = %+v, %v", got, err)
	}
}

func payload(s string) string {
	return "manade-join-1." + base64.RawURLEncoding.EncodeToString([]byte(s))
}

func TestParseTokenRefusals(t *testing.T) {
	b32 := base64.StdEncoding.EncodeToString(bytes.Repeat([]byte{3}, 32))
	b31 := base64.StdEncoding.EncodeToString(bytes.Repeat([]byte{3}, 31))
	tok := sampleToken()
	for name, s := range map[string]string{
		"empty":           "",
		"other prefix":    "manade-join-2." + strings.TrimPrefix(tok.String(), "manade-join-1."),
		"no payload":      "manade-join-1.",
		"not base64url":   "manade-join-1.!!!",
		"not JSON":        payload("nope"),
		"unknown member":  payload(`{"name":"nas","address":"192.0.2.1:1","ca":"` + b32 + `","secret":"` + b32 + `","x":1}`),
		"bad name":        payload(`{"name":"NAS","address":"192.0.2.1:1","ca":"` + b32 + `","secret":"` + b32 + `"}`),
		"no address":      payload(`{"name":"nas","address":"","ca":"` + b32 + `","secret":"` + b32 + `"}`),
		"address no port": payload(`{"name":"nas","address":"192.0.2.1","ca":"` + b32 + `","secret":"` + b32 + `"}`),
		"address a name":  payload(`{"name":"nas","address":"cp.example:7464","ca":"` + b32 + `","secret":"` + b32 + `"}`),
		"short ca":        payload(`{"name":"nas","address":"192.0.2.1:1","ca":"` + b31 + `","secret":"` + b32 + `"}`),
		"short secret":    payload(`{"name":"nas","address":"192.0.2.1:1","ca":"` + b32 + `","secret":"` + b31 + `"}`),
		"no secret":       payload(`{"name":"nas","address":"192.0.2.1:1","ca":"` + b32 + `"}`),
	} {
		t.Run(name, func(t *testing.T) {
			if got, err := ParseToken(s); err == nil {
				t.Errorf("ParseToken(%q) = %+v, want an error", s, got)
			} else if strings.Contains(err.Error(), b32) {
				t.Errorf("ParseToken's error quotes the token: %v", err)
			}
		})
	}
}
