package config

import (
	"errors"
	"testing"

	"github.com/cplieger/go/errcode"
)

// A decoder refusal's path holds the document's own member names and list
// positions only. Under a value of another shape, a key the operator chose
// never reaches it: the path ends at the nearest member the document models.
func TestADecodeRefusalPathHoldsNoChosenKey(t *testing.T) {
	t.Parallel()
	const dup, repeats = errcode.FieldDuplicate, "repeats a key"
	for _, tc := range []struct {
		name, doc, path string
		code            errcode.Code
		msg             string
	}{
		{"a duplicate under a union", `{"profiles": {"p": {"capabilities": {"` + canary + `": {"a": 1, "a": 2}}}}}`, "profiles[p].capabilities", dup, repeats},
		{"a duplicate under raw JSON", `{"hosts": {"nas": {"address": {"` + canary + `": {"a": 1, "a": 2}}}}}`, "hosts[nas].address", dup, repeats},
		{"a duplicate in raw JSON's list", `{"hosts": {"nas": {"address": [{"a": 1, "a": 2}]}}}`, "hosts[nas].address", dup, repeats},
		{"a duplicate under an unknown member", `{"` + canary + `": {"a": 1, "a": 2}}`, documentPath, errcode.FieldUnknown, "the document holds an unknown key"},
		{"a duplicate in a list entry", `{"scopes": [{"repo": "acme/app"}, {"repo": "a", "repo": "b"}]}`, "scopes[1]", dup, repeats},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			err := parseInto(&Config{}, []byte(tc.doc), nil, Facts{})
			fe, ok := errors.AsType[FieldErrors](err)
			if !ok || len(fe) != 1 {
				t.Fatalf("err = %v, want one refusal", err)
			}
			noCanary(t, "the path", fe[0].Path)
			if fe[0].Path != tc.path || fe[0].Code != tc.code || fe[0].Message != tc.msg {
				t.Errorf("refusal = %q %s: %q, want %q %s: %q", fe[0].Path, fe[0].Code, fe[0].Message, tc.path, tc.code, tc.msg)
			}
		})
	}
}

// A decoder refusal's path is where the decode stopped, as the decoder read
// the document, in the document and in a host's section alike. Where the
// path passes a key its table refuses, or a value of another kind than its
// setting's, the refusal is that one (TestARefusedTableKeyIsRefusedAtItsTable
// holds the host keys, which a section reads by its own rule).
func TestADecodeRefusalPathFollowsTheDecode(t *testing.T) {
	t.Parallel()
	parsers := map[string]func([]byte) error{
		"document": func(d []byte) error { return parseInto(&Config{}, d, nil, Facts{}) },
		"section": func(d []byte) error {
			_, err := ParseSection(nasSelf(), d)
			return err
		},
	}
	const malformed = "want one JSON object: the document is not valid JSON"
	const bad, unknown = errcode.FieldMalformed, errcode.FieldUnknown
	for _, tc := range []struct {
		name, doc, path string
		code            errcode.Code
		msg             string
	}{
		{"a member in another case above a value of another kind", `{"hosts": {"nas": {"DNS": 5}}}`, "hosts[nas].dns", bad, "want a list"},
		{"a table in another case above an unknown key", `{"Hosts": {"nas": {"` + canary + `": 1}}}`, "hosts[nas]", unknown, "holds an unknown key"},
		{"members in another case in a list entry", `{"profiles": {"p": {"Mounts": [{"Bind": 5}]}}}`, "profiles[p].mounts[0].bind", bad, "want a string"},
		{"whitespace before the document", "\n \t\r" + `{"hosts": {"nas": {"dns": ["1.1.1.1", 5]}}}`, "hosts[nas].dns[1]", bad, "want a string"},
		{"a list given as an object", `{"profiles": {"p": {"mounts": {"123456": {"` + canary + `": 1}}}}}`, "profiles[p].mounts", bad, "want a list"},
		{"a table given as a list", `{"hosts": [{"` + canary + `": 1}]}`, "hosts", bad, "want an object"},
		{"a syntax error after a list's first entry", `{"hosts": {"nas": {"dns": ["1.1.1.1", truX]}}}`, "hosts[nas].dns", bad, malformed},
		{"a list cut short after its first entry", `{"hosts": {"nas": {"dns": ["1.1.1.1"`, "hosts[nas].dns", bad, malformed},
		{"a syntax error after a member's value", `{"hosts": {"nas": {"dns": [], ` + canary + `}}}`, "hosts[nas]", bad, malformed},
		{"a member with no value", `{"hosts": {"nas": {"dns": truX}}}`, "hosts[nas].dns", bad, malformed},
		{"invalid text first in a list", `{"hosts": {"nas": {"dns": ["\ud800"]}}}`, "hosts[nas].dns[0]", bad, "want valid Unicode text"},
		{"invalid text in a list of any kind", `{"profiles": {"p": {"capabilities": ["NET_ADMIN", "\ud800"]}}}`, "profiles[p].capabilities[1]", bad, "want valid Unicode text"},
		{"a refused profile key above an unknown key", `{"profiles": {"` + canary + `_p": {"` + canary + `": 1}}}`, "profiles", errcode.FieldPattern, "want a lowercase DNS label: letters, digits and dashes, at most 32, not starting or ending with a dash"},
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
				if fe[0].Path != tc.path || fe[0].Code != tc.code || fe[0].Message != tc.msg {
					t.Errorf("refusal = %q %s: %q, want %q %s: %q", fe[0].Path, fe[0].Code, fe[0].Message, tc.path, tc.code, tc.msg)
				}
			})
		}
	}
}
