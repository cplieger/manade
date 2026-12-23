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
// the document, in the document and in a host's section alike. Where the
// path passes a key its table refuses, or a value of another kind than its
// setting's, the refusal is that one.
func TestADecodeRefusalPathFollowsTheDecode(t *testing.T) {
	t.Parallel()
	parsers := map[string]func([]byte) error{
		"document": func(d []byte) error { return build(&Config{}, d, nil, Facts{}) },
		"section": func(d []byte) error {
			_, err := ParseSection(nasSelf(), d)
			return err
		},
	}
	const malformed = "want one JSON object: the document is not valid JSON"
	for _, tc := range []struct{ name, doc, path, msg string }{
		{"a member in another case above a value of another kind", `{"hosts": {"nas": {"DNS": 5}}}`, "hosts[nas].dns", "want a list"},
		{"a table in another case above an unknown key", `{"Hosts": {"nas": {"` + canary + `": 1}}}`, "hosts[nas]", "holds an unknown key"},
		{"members in another case in a list entry", `{"profiles": {"p": {"Mounts": [{"Bind": 5}]}}}`, "profiles[p].mounts[0].bind", "want a string"},
		{"whitespace before the document", "\n \t\r" + `{"hosts": {"nas": {"dns": ["1.1.1.1", 5]}}}`, "hosts[nas].dns[1]", "want a string"},
		{"a list given as an object", `{"profiles": {"p": {"mounts": {"123456": {"` + canary + `": 1}}}}}`, "profiles[p].mounts", "want a list"},
		{"a table given as a list", `{"hosts": [{"` + canary + `": 1}]}`, "hosts", "want an object"},
		{"a syntax error after a list's first entry", `{"hosts": {"nas": {"dns": ["1.1.1.1", truX]}}}`, "hosts[nas].dns", malformed},
		{"a list cut short after its first entry", `{"hosts": {"nas": {"dns": ["1.1.1.1"`, "hosts[nas].dns", malformed},
		{"a syntax error after a member's value", `{"hosts": {"nas": {"dns": [], ` + canary + `}}}`, "hosts[nas]", malformed},
		{"a member with no value", `{"hosts": {"nas": {"dns": truX}}}`, "hosts[nas].dns", malformed},
		{"invalid text first in a list", `{"hosts": {"nas": {"dns": ["\ud800"]}}}`, "hosts[nas].dns[0]", "want valid Unicode text"},
		{"invalid text in a list of any kind", `{"profiles": {"p": {"capabilities": ["NET_ADMIN", "\ud800"]}}}`, "profiles[p].capabilities[1]", "want valid Unicode text"},
		{"a refused host key above a value of another kind", `{"hosts": {"` + canary + `_h": {"dns": [5]}}}`, "hosts", hostNameRule},
		{"a refused profile key above an unknown key", `{"profiles": {"` + canary + `_p": {"` + canary + `": 1}}}`, "profiles", profileNameRule},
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
