package config

import (
	"errors"
	"strings"
	"testing"

	"github.com/cplieger/go/errcode"
)

// canary marks an operator value: no refusal or warning may carry it.
const canary = "Canary7x"

func noCanary(t *testing.T, what, text string) {
	t.Helper()
	if strings.Contains(strings.ToLower(text), strings.ToLower(canary)) {
		t.Errorf("%s carries the operator's value: %s", what, text)
	}
}

func TestNoSettingRefusalEchoesItsValue(t *testing.T) {
	t.Parallel()
	for name, d := range map[string]string{
		"pool name":         object(jsonScopes, jsonHost, jsonProfile(""), `"pool": {"name": "`+canary+`"}`),
		"runner variable":   object(jsonScopes, jsonHost, jsonProfile(""), `"pool": {"runner_variable": "`+canary+`-x"}`),
		"host address":      object(jsonScopes, jsonHost, jsonProfile(""), `"pool": {"host_address": "`+canary+`:7464"}`),
		"history":           object(jsonScopes, jsonHost, jsonProfile(""), `"history": {"runs": "`+canary+`"}`),
		"refresh":           object(jsonScopes, jsonHost, jsonProfile(""), `"images": {"refresh": "`+canary+`"}`),
		"image":             object(jsonScopes, jsonHost, jsonProfile(`"image": "https://u:`+canary+`@reg.example/app"`)),
		"image port":        object(jsonScopes, jsonHost, jsonProfile(`"image": "reg.example:99999/`+canary+`"`)),
		"user":              object(jsonScopes, jsonHost, jsonProfile(`"user": "`+canary+`"`)),
		"max lifetime":      object(jsonScopes, jsonHost, jsonProfile(`"max_lifetime": "`+canary+`"`)),
		"memory":            object(jsonScopes, jsonHost, jsonProfile(`"memory": "`+canary+`"`)),
		"default profile":   object(`"scopes": [{"repo": "acme/app", "default_profile": "`+canary+`"}]`, jsonHost, jsonProfile("")),
		"missing profile":   object(`"scopes": [{"repo": "acme/app", "default_profile": "q`+strings.ToLower(canary)+`"}]`, jsonHost, jsonProfile("")),
		"repo":              object(`"scopes": [{"repo": "`+canary+`", "default_profile": "p"}]`, jsonHost, jsonProfile("")),
		"repeated scope":    object(`"scopes": [{"repo": "acme/`+canary+`", "default_profile": "p"}, {"repo": "acme/`+canary+`", "default_profile": "p"}]`, jsonHost, jsonProfile("")),
		"host key":          object(jsonScopes, `"hosts": {"`+canary+`_h": {}}`, jsonProfile("")),
		"profile key":       object(jsonScopes, jsonHost, `"profiles": {"`+canary+`_p": {}}`),
		"profile host":      object(jsonScopes, jsonHost, jsonProfile(`"hosts": ["`+strings.ToLower(canary)+`"]`)),
		"dns":               object(jsonScopes, `"hosts": {"default": {"dns": ["`+canary+`"]}}`, jsonProfile("")),
		"allow port":        object(jsonScopes, `"hosts": {"default": {"egress": {"allow": [{"to": "10.0.0.1", "ports": ["`+canary+`"]}]}}}`, jsonProfile("")),
		"allow to":          object(jsonScopes, `"hosts": {"default": {"egress": {"allow": [{"to": "`+canary+`", "ports": [80]}]}}}`, jsonProfile("")),
		"protected mount":   object(jsonScopes, jsonHost, jsonProfile(`"mounts": [{"source": "/run/manade/`+canary+`", "target": "/x"}]`)),
		"mount volume":      object(jsonScopes, jsonHost, jsonProfile(`"mounts": [{"volume": "`+canary+`/x", "target": "/x"}]`)),
		"subnet":            object(jsonScopes, `"hosts": {"default": {"network": {"subnet": "`+canary+`"}}}`, jsonProfile("")),
		"unknown member":    object(jsonScopes, jsonHost, jsonProfile(""), `"`+canary+`": 1`),
		"registry on a hub": object(jsonScopes, `"hosts": {"default": {"egress": {"internet": false}}}`, jsonProfile(`"image": "`+strings.ToLower(canary)+`/app"`)),
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			_, err := parseFixture([]byte(d), nil, Facts{})
			if err == nil {
				t.Fatalf("Parse accepted the fixture")
			}
			noCanary(t, "the refusal", err.Error())
		})
	}
}

// A refusal's wording names settings and positions only. A host's or a
// profile's name, and a value the operator chose, never appear in a Message,
// whichever rule words it, and the error's own text is a count, though a path
// keeps its key.
func TestNoRefusalWordingNamesAChosenName(t *testing.T) {
	t.Parallel()
	const name = "canary7x"
	host := func(body string) string {
		return `"hosts": {"` + name + `": {"capacity": {"cpus": 16, "memory": "64GiB"}` + body + `}}`
	}
	on := func(body string) string { return jsonProfile(`"hosts": ["` + name + `"]` + body) }
	twoScopes := `"scopes": [{"repo": "acme/app", "default_profile": "p"}, {"repo": "acme/web", "default_profile": "` + name + `"}]`
	for _, tc := range []struct {
		name, doc string
		values    []string
	}{
		{"fits", object(jsonScopes, `"hosts": {"`+name+`": {"capacity": {"cpus": 1, "memory": "64GiB"}}}`, on(`, "cpus": 2`)), nil},
		{"privileged", object(jsonScopes, host(""), on(`, "privileged": true`)), nil},
		{"capability", object(jsonScopes, host(""), on(`, "capabilities": ["SYS_ADMIN"]`)), []string{"SYS_ADMIN"}},
		{"docker hub", object(jsonScopes, host(`, "egress": {"internet": false}`), on(`, "image": "alpine:3"`)), nil},
		{"registry address", object(jsonScopes, host(`, "egress": {"internet": false}`), on(`, "image": "10.0.0.5:5000/runner"`)), nil},
		{"protected mount", object(jsonScopes, host(""), on(`, "mounts": [{"bind": "/run/manade", "target": "/x"}]`)), nil},
		{"subnet resolver", object(jsonScopes, host(`, "dns": ["10.20.0.53"], "network": {"subnet": "10.20.0.0/24"}`), jsonProfile("")), nil},
		{"subnet allow", object(jsonScopes, host(`, "network": {"subnet": "10.20.5.0/24"}, "egress": {"allow": [{"to": "10.20.0.0/16", "ports": [22]}]}`), jsonProfile("")), nil},
		{"elevated host", object(jsonScopes, host(`, "egress": {"allow": [{"to": "10.0.0.5", "ports": [22]}]}`), on("")), nil},
		{"error text", object(jsonScopes, host(`, "dns": ["nope"]`), jsonProfile("")), nil},
		{
			"error text of one refusal", object(jsonScopes,
				`"hosts": {"default": {}, "`+name+`": {"dns": ["nope"]}}`, jsonProfile("")), nil,
		},
		{
			"nested mounts", object(jsonScopes, jsonHost,
				`"profiles": {"p": {}, "`+name+`": {"hosts": ["default"], "mounts": [{"bind": "/srv", "target": "/s"}, {"bind": "/srv/data", "target": "/d"}]}}`), nil,
		},
		{
			"nested across profiles", object(jsonScopes, jsonHost,
				`"profiles": {"p": {"hosts": ["default"], "mounts": [{"bind": "/srv/data", "target": "/d"}]}, "`+name+`": {"hosts": ["default"], "mounts": [{"bind": "/srv", "target": "/s"}]}}`), nil,
		},
		{"scope default deleting", object(`"scopes": [{"repo": "acme/app", "default_profile": "`+name+`"}]`, jsonHost, `"profiles": {"p": {}, "`+name+`": {"deleting": true}}`), nil},
		{"scope default retiring", object(twoScopes, jsonHost, `"profiles": {"p": {}, "`+name+`": {"retiring": ["acme/web"]}}`), nil},
		{"scope only usable", object(twoScopes, jsonHost, `"profiles": {"p": {"scopes": ["acme/app"]}, "`+name+`": {"retiring": ["acme/web"]}}`), nil},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			_, err := parseFixture([]byte(tc.doc), nil, Facts{})
			fe, ok := errors.AsType[FieldErrors](err)
			if !ok || len(fe) == 0 {
				t.Fatalf("err = %v, want refusals", err)
			}
			noCanary(t, "the error's text", err.Error())
			for _, e := range fe {
				noCanary(t, "the wording at "+e.Path, e.Message)
				for _, v := range tc.values {
					if strings.Contains(e.Message, v) {
						t.Errorf("the wording at %s repeats %s: %s", e.Path, v, e.Message)
					}
				}
			}
		})
	}
}

// An error that is not a worded refusal is recorded by its class, never by
// its text.
func TestAnUnwordedErrorIsNotRepeated(t *testing.T) {
	t.Parallel()
	var p problems
	p.add("history.runs", errors.New(canary))
	if len(p.errs) != 1 || p.errs[0].Code != errcode.FieldMalformed {
		t.Fatalf("refusals = %+v, want one malformed refusal", p.errs)
	}
	noCanary(t, "the wording", p.errs[0].Message)
}

func TestNoHostEnvironmentRefusalEchoesItsValue(t *testing.T) {
	for name, env := range map[string]map[string]string{
		"echo URL":      {"MANADE_HOST": "nas", "MANADE_IPV6_ECHO": "https://u:" + canary + "@echo.example/"},
		"echo plain":    {"MANADE_HOST": "nas", "MANADE_IPV6_ECHO": "http://echo.example/?k=" + canary},
		"block6":        {"MANADE_HOST": "nas", "MANADE_BLOCK6": canary},
		"registry file": {"MANADE_HOST": "nas", "MANADE_REGISTRY_AUTH_FILE": "relative/" + canary},
		"registry path": {"MANADE_HOST": "nas", "MANADE_REGISTRY_AUTH_FILE": "/run//" + canary},
		"control plane": {"MANADE_HOST": "nas", "MANADE_CONTROL_PLANE": canary + ".example:7464"},
		"host name":     {"MANADE_HOST": canary + "_x"},
	} {
		t.Run(name, func(t *testing.T) {
			_, err := loadSelf(t, env)
			if err == nil {
				t.Fatalf("LoadSelf accepted %v", env)
			}
			noCanary(t, "the refusal", err.Error())
		})
	}
	t.Run("warnings", func(t *testing.T) {
		self, err := loadSelf(t, map[string]string{"MANADE_HOST": "nas", "MANADE_ALLOW_PRIVATE": canary, "MANADE_ALLOW_OPEN": canary})
		if err != nil {
			t.Fatal(err)
		}
		if len(self.Ceiling.Warnings) != 2 {
			t.Fatalf("warnings = %q, want two", self.Ceiling.Warnings)
		}
		for _, w := range self.Ceiling.Warnings {
			noCanary(t, "a warning", w)
		}
	})
}
