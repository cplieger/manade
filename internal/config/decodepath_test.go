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
