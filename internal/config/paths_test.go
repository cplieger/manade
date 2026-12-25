package config

import (
	"errors"
	"strings"
	"testing"

	"github.com/cplieger/go/errcode"
)

// Every path a refusal names is in errcode.Field's grammar, even where a
// host's or a profile's name holds "-": the settings API answers each refusal
// as an errcode.Field, and so does a host's section check, so a path outside
// that grammar leaves the refusal unanswerable.
func TestRefusalPathsAreFieldPaths(t *testing.T) {
	t.Parallel()
	const scopesP = `"scopes": [{"repo": "acme/app", "default_profile": "p-v1"}]`
	for _, tc := range []struct {
		name string
		err  func() error
	}{
		{"document", func() error {
			return parseInto(&Config{}, []byte(object(scopesP,
				`"hosts": {"nas-1": {"capacity": {"cpus": 0}, "dns": ["127.0.0.1"], "egress": {"allow": [{"to": "nope"}]}}}`,
				`"profiles": {"p-v1": {"memory": "1MiB", "user": "root", "tmpfs": [{"path": "rel"}]}}`)), nil, Facts{})
		}},
		{"decodeInHost", func() error {
			return parseInto(&Config{}, []byte(`{"hosts": {"nas-1": {"x": 1}}}`), nil, Facts{})
		}},
		{"decodeInProfile", func() error {
			return parseInto(&Config{}, []byte(`{"profiles": {"p-v1": {"tmpfs": [{"path": "/t", "y": 1}]}}}`), nil, Facts{})
		}},
		{"section", func() error {
			_, err := ParseSection(&Self{Name: "nas-1"}, []byte(`{"hosts": {"nas-1": {"capacity": {"cpus": 1}, "accepting": "no", "dns": ["127.0.0.1"]}, "lan-2": {}},
				"profiles": {"p-v1": {"hosts": ["nas-1"], "deleting": "x", "retiring": [], "memory": "1MiB"}}}`))
			return err
		}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var fe FieldErrors
			if err := tc.err(); !errors.As(err, &fe) || len(fe) == 0 {
				t.Fatalf("err = %v, want field errors", err)
			}
			named := false
			for _, e := range fe {
				if !(errcode.Field{Path: e.Path, Code: errcode.FieldMalformed}).Valid() {
					t.Errorf("path %q is outside errcode.Field's grammar", e.Path)
				}
				named = named || strings.HasPrefix(e.Path, "hosts[nas-1]") || strings.HasPrefix(e.Path, "profiles[p-v1]")
			}
			if !named {
				t.Errorf("paths = %q, want one under hosts[nas-1] or profiles[p-v1]", paths(t, fe))
			}
		})
	}
}
