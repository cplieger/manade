package config

import (
	"errors"
	"testing"
)

// A decoder refusal's path holds the document's own member names and list
// positions only. Under a value of another shape, a key the operator chose
// never reaches it: the path ends at the nearest member the document models.
func TestADecodeRefusalPathHoldsNoChosenKey(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct{ name, doc, path string }{
		{"a duplicate under a union", `{"profiles": {"p": {"capabilities": {"` + canary + `": {"a": 1, "a": 2}}}}}`, "profiles[p].capabilities"},
		{"a duplicate under raw JSON", `{"hosts": {"nas": {"address": {"` + canary + `": {"a": 1, "a": 2}}}}}`, "hosts[nas].address"},
		{"a duplicate in raw JSON's list", `{"hosts": {"nas": {"address": [{"a": 1, "a": 2}]}}}`, "hosts[nas].address"},
		{"a duplicate under an unknown member", `{"` + canary + `": {"a": 1, "a": 2}}`, documentPath},
		{"a duplicate in a list entry", `{"scopes": [{"repo": "acme/app"}, {"repo": "a", "repo": "b"}]}`, "scopes[1]"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			err := build(&Config{}, []byte(tc.doc), nil, Facts{})
			fe, ok := errors.AsType[FieldErrors](err)
			if !ok || len(fe) != 1 {
				t.Fatalf("err = %v, want one refusal", err)
			}
			noCanary(t, "the path", fe[0].Path)
			if fe[0].Path != tc.path {
				t.Errorf("path = %q, want %q", fe[0].Path, tc.path)
			}
		})
	}
}

// A decoder refusal's path is where the decode stopped, as the decoder read
// the document: a member written in another case, which the decoder takes,
// by its declared name; a position counted in the whole document, whitespace
// before the value included; and no list position under an object or key
// under a list, which would name a position the document does not hold.
// The document and a host's section decode alike.
func TestADecodeRefusalPathFollowsTheDecode(t *testing.T) {
	t.Parallel()
	parsers := map[string]func([]byte) error{
		"document": func(d []byte) error { return build(&Config{}, d, nil, Facts{}) },
		"section": func(d []byte) error {
			_, err := ParseSection(nasSelf(), d)
			return err
		},
	}
	for _, tc := range []struct{ name, doc, path, msg string }{
		{"a member in another case above a value of another kind", `{"hosts": {"nas": {"DNS": 5}}}`, "hosts[nas].dns", "want a list"},
		{"a table in another case above an unknown key", `{"Hosts": {"nas": {"` + canary + `": 1}}}`, "hosts[nas]", "holds an unknown key"},
		{"members in another case in a list entry", `{"profiles": {"p": {"Mounts": [{"Bind": 5}]}}}`, "profiles[p].mounts[0].bind", "want a string"},
		{"whitespace before the document", "\n \t\r" + `{"hosts": {"nas": {"dns": ["1.1.1.1", 5]}}}`, "hosts[nas].dns[1]", "want a string"},
		{"a list given as an object", `{"profiles": {"p": {"mounts": {"123456": {"` + canary + `": 1}}}}}`, "profiles[p].mounts", "holds an unknown key"},
		{"a table given as a list", `{"hosts": [{"` + canary + `": 1}]}`, "hosts", "holds an unknown key"},
	} {
		for input, parse := range parsers {
			t.Run(input+"/"+tc.name, func(t *testing.T) {
				t.Parallel()
				err := parse([]byte(tc.doc))
				fe, ok := errors.AsType[FieldErrors](err)
				if !ok || len(fe) != 1 {
					t.Fatalf("err = %v, want one refusal", err)
				}
				noCanary(t, "the path", fe[0].Path)
				if fe[0].Path != tc.path || fe[0].Message != tc.msg {
					t.Errorf("refusal = %q: %q, want %q: %q", fe[0].Path, fe[0].Message, tc.path, tc.msg)
				}
			})
		}
	}
}
