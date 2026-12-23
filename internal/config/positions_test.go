package config

import (
	"errors"
	"slices"
	"strings"
	"testing"
)

// A refusal that words a list position words the document's own. A list
// holding a refused entry holds nothing for the rules that read it, so no
// rule counts positions on a shorter list than the operator wrote.
func TestARefusalWordsTheDocumentsPosition(t *testing.T) {
	t.Parallel()
	const small = `"nas": {"capacity": {"cpus": 1, "memory": "64GiB"}}`
	const big = `"big": {"capacity": {"cpus": 16, "memory": "64GiB"}}`
	for _, tc := range []struct {
		name, doc string
		want      []string
	}{
		{
			"a refused host before another",
			object(jsonScopes, `"hosts": {`+small+`}`, jsonProfile(`"hosts": ["Bad Name", "nas"], "cpus": 2`)),
			[]string{"profiles[p].hosts[0]"},
		},
		{
			"a repeated host before another",
			object(jsonScopes, `"hosts": {`+big+`, `+small+`}`, jsonProfile(`"hosts": ["big", "big", "nas"], "cpus": 2`)),
			[]string{"profiles[p].hosts[1]"},
		},
		{
			"a host no entry defines",
			object(jsonScopes, `"hosts": {`+big+`}`, jsonProfile(`"hosts": ["big", "ghost"]`)),
			[]string{"profiles[p].hosts[1]"},
		},
		{
			"a refused resolver before another",
			object(jsonScopes, `"hosts": {"nas": {"dns": ["nope", "2606:4700:4700::1111"]}}`, jsonProfile(`"hosts": ["nas"]`)),
			[]string{"hosts[nas].dns[0]"},
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			_, err := parseFixture([]byte(tc.doc), nil, Facts{})
			if got := paths(t, err); !slices.Equal(got, tc.want) {
				t.Errorf("refusals at %q, want %q:\n%s", got, tc.want, refusalText(err))
			}
		})
	}
	t.Run("a refused retiring entry before another", func(t *testing.T) {
		t.Parallel()
		const scopes = `"scopes": [{"repo": "acme/app", "default_profile": "q"}]`
		prev := mustBuildJSON(t, &Config{}, object(scopes, jsonHost, `"profiles": {"q": {}, "p": {"deleting": true, "retiring": ["acme/app"]}}`))
		_, err := parseFixture([]byte(object(scopes, jsonHost, `"profiles": {"q": {}, "p": {"deleting": true, "retiring": ["", "acme/web"]}}`)), prev, Facts{})
		if got, want := paths(t, err), []string{"profiles[p].retiring[0]"}; !slices.Equal(got, want) {
			t.Errorf("refusals at %q, want %q:\n%s", got, want, refusalText(err))
		}
	})
}

// A host's section lists one host, itself, so its refusals word it as this
// host, never by a position in a list the section does not hold.
func TestASectionWordsItsHostAsThisHost(t *testing.T) {
	t.Parallel()
	for name, section := range map[string]string{
		"privileged": `{"hosts": {"nas": {}}, "profiles": {"p": {"privileged": true}}}`,
		"nested": `{"hosts": {"nas": {}}, "profiles": {"p": {"mounts": [{"bind": "/srv", "target": "/s"}]},` +
			` "q": {"mounts": [{"bind": "/srv/data", "target": "/d"}]}}}`,
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			_, err := sectionFixture(nasSelf(), []byte(section))
			fe, ok := errors.AsType[FieldErrors](err)
			if !ok || len(fe) == 0 {
				t.Fatalf("err = %v, want refusals", err)
			}
			for _, e := range fe {
				if !strings.Contains(e.Message, "this host") || strings.Contains(e.Message, "hosts[") {
					t.Errorf("%s: %s, want the host worded as this host", e.Path, e.Message)
				}
			}
		})
	}
}
