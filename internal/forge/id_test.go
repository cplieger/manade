package forge

import (
	"encoding/json"
	"errors"
	"strings"
	"testing"
)

func TestParseIDReadsAGitHubIdentity(t *testing.T) {
	for _, s := range []string{"github:1", "github:583231", "github:9223372036854775807"} {
		id, err := ParseID(s)
		if err != nil {
			t.Fatalf("ParseID(%q): %v", s, err)
		}
		if id.Forge != GitHub || id.String() != s {
			t.Errorf("ParseID(%q) = %+v, String %q", s, id, id.String())
		}
	}
}

func TestParseIDRefusesAnotherForgeAsUnknown(t *testing.T) {
	for _, s := range []string{"gitlab:12", "forgejo:1", "GitHub:1"} {
		if _, err := ParseID(s); !errors.Is(err, ErrUnknown) {
			t.Errorf("ParseID(%q) = %v, want ErrUnknown", s, err)
		}
	}
}

// A refusal names the rule, never the text read: neither a forge's name nor
// a native ID.
func TestParseIDNamesNoInput(t *testing.T) {
	for _, s := range []string{"Canary7x", ":Canary7x", "Forge7q:Canary7x", "github:Canary7x", "github:-7"} {
		_, err := ParseID(s)
		if err == nil {
			t.Fatalf("ParseID(%q) accepted it", s)
		}
		text := strings.ToLower(err.Error())
		for _, v := range []string{"canary7x", "forge7q", "-7"} {
			if strings.Contains(text, v) {
				t.Errorf("ParseID(%q) = %q, which repeats %q", s, err, v)
			}
		}
	}
}

func TestParseIDRefusesAMalformedIdentity(t *testing.T) {
	for _, s := range []string{
		"", "583231", ":1", "github:", "github:0", "github:-1", "github:+1", "github:012",
		"github:abc", "github:1 ", "github:1:2", "github:9223372036854775808",
	} {
		_, err := ParseID(s)
		if err == nil || errors.Is(err, ErrUnknown) {
			t.Errorf("ParseID(%q) = %v, want a malformed identity", s, err)
		}
	}
}

func TestAnIDIsAJSONString(t *testing.T) {
	type row struct {
		Account ID `json:"account"`
	}
	b, err := json.Marshal(row{Account: ID{Forge: GitHub, Native: "583231"}})
	if err != nil || string(b) != `{"account":"github:583231"}` {
		t.Fatalf("Marshal = %s, %v", b, err)
	}
	var got row
	if err := json.Unmarshal(b, &got); err != nil || got.Account != (ID{Forge: GitHub, Native: "583231"}) {
		t.Errorf("Unmarshal = %+v, %v", got, err)
	}
	if err := json.Unmarshal([]byte(`{"account":"gitlab:3"}`), &got); !errors.Is(err, ErrUnknown) {
		t.Errorf("Unmarshal of another forge = %v, want ErrUnknown", err)
	}
	if _, err := json.Marshal(row{}); err == nil {
		t.Error("Marshal of the zero ID succeeded")
	}
}
