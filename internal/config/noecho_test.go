package config

import (
	"errors"
	"slices"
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

// No refusal of a setting carries the value it refuses. Each case's refusal
// sits at the setting it names, saying its rule's words where another rule
// could refuse that setting too, so the case reaches its rule, and no path or
// wording holds the canary.
func TestNoSettingRefusalEchoesItsValue(t *testing.T) {
	t.Parallel()
	for name, c := range map[string]struct{ doc, at, says string }{
		"pool name":         {object(jsonScopes, jsonHost, jsonProfile(""), `"pool": {"name": "`+canary+`"}`), "pool.name", ""},
		"runner variable":   {object(jsonScopes, jsonHost, jsonProfile(""), `"pool": {"runner_variable": "`+canary+`-x"}`), "pool.runner_variable", ""},
		"host address":      {object(jsonScopes, jsonHost, jsonProfile(""), `"pool": {"host_address": "`+canary+`:7464"}`), "pool.host_address", ""},
		"history":           {object(jsonScopes, jsonHost, jsonProfile(""), `"history": {"runs": "`+canary+`"}`), "history.runs", ""},
		"refresh":           {object(jsonScopes, jsonHost, jsonProfile(""), `"images": {"refresh": "`+canary+`"}`), "images.refresh", ""},
		"image":             {object(jsonScopes, jsonHost, jsonProfile(`"image": "https://u:`+canary+`@reg.example/app"`)), "profiles[p].image", ""},
		"image port":        {object(jsonScopes, jsonHost, jsonProfile(`"image": "reg.example:99999/`+canary+`"`)), "profiles[p].image", ""},
		"user":              {object(jsonScopes, jsonHost, jsonProfile(`"user": "`+canary+`"`)), "profiles[p].user", ""},
		"max lifetime":      {object(jsonScopes, jsonHost, jsonProfile(`"max_lifetime": "`+canary+`"`)), "profiles[p].max_lifetime", ""},
		"memory":            {object(jsonScopes, jsonHost, jsonProfile(`"memory": "`+canary+`"`)), "profiles[p].memory", ""},
		"default profile":   {object(`"scopes": [{"repo": "acme/app", "default_profile": "`+canary+`"}]`, jsonHost, jsonProfile("")), "scopes[0].default_profile", ""},
		"missing profile":   {object(`"scopes": [{"repo": "acme/app", "default_profile": "q`+strings.ToLower(canary)+`"}]`, jsonHost, jsonProfile("")), "scopes[0].default_profile", ""},
		"repo":              {object(`"scopes": [{"repo": "`+canary+`", "default_profile": "p"}]`, jsonHost, jsonProfile("")), "scopes[0].repo", ""},
		"repeated scope":    {object(`"scopes": [{"repo": "acme/`+canary+`", "default_profile": "p"}, {"repo": "acme/`+canary+`", "default_profile": "p"}]`, jsonHost, jsonProfile("")), "scopes[1]", ""},
		"host key":          {object(jsonScopes, `"hosts": {"`+canary+`_h": {}}`, jsonProfile("")), "hosts", ""},
		"profile key":       {object(jsonScopes, jsonHost, `"profiles": {"`+canary+`_p": {}}`), "profiles", ""},
		"profile host":      {object(jsonScopes, jsonHost, jsonProfile(`"hosts": ["`+strings.ToLower(canary)+`"]`)), "profiles[p].hosts[0]", ""},
		"dns":               {object(jsonScopes, `"hosts": {"default": {"dns": ["`+canary+`"]}}`, jsonProfile("")), "hosts[default].dns[0]", ""},
		"allow port":        {object(jsonScopes, `"hosts": {"default": {"egress": {"allow": [{"to": "10.0.0.1", "ports": ["`+canary+`"]}]}}}`, jsonProfile("")), "hosts[default].egress.allow[0].ports[0]", ""},
		"allow to":          {object(jsonScopes, `"hosts": {"default": {"egress": {"allow": [{"to": "`+canary+`", "ports": [80]}]}}}`, jsonProfile("")), "hosts[default].egress.allow[0].to", ""},
		"protected mount":   {object(jsonScopes, jsonHost, jsonProfile(`"mounts": [{"bind": "/run/manade/`+canary+`", "target": "/x"}]`)), "profiles[p].mounts[0].bind", "protects"},
		"mount volume":      {object(jsonScopes, jsonHost, jsonProfile(`"mounts": [{"volume": "`+canary+`/x", "target": "/x"}]`)), "profiles[p].mounts[0].volume", ""},
		"subnet":            {object(jsonScopes, `"hosts": {"default": {"network": {"subnet": "`+canary+`"}}}`, jsonProfile("")), "hosts[default].network.subnet", ""},
		"unknown member":    {object(jsonScopes, jsonHost, jsonProfile(""), `"`+canary+`": 1`), "settings", ""},
		"registry on a hub": {object(jsonScopes, `"hosts": {"default": {"egress": {"internet": false}}}`, jsonProfile(`"image": "`+strings.ToLower(canary)+`/app"`)), "profiles[p].image", ""},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			_, err := parseFixture([]byte(c.doc), nil, Facts{})
			fe, ok := errors.AsType[FieldErrors](err)
			if !ok || !slices.ContainsFunc(fe, func(e FieldError) bool { return e.Path == c.at && strings.Contains(e.Message, c.says) }) {
				t.Fatalf("err = %v, want a refusal at %s saying %q", refusalText(err), c.at, c.says)
			}
			for _, e := range fe {
				noCanary(t, "the path", e.Path)
				noCanary(t, "the wording at "+e.Path, e.Message)
			}
		})
	}
}

// A refusal's wording names settings and positions only. A host's or a
// profile's name, and a value the operator chose, never appear in a Message,
// whichever rule words it, and the error's own text is a count, though a path
// keeps its key. Each case's refusal sits at its path with its code.
func TestNoRefusalWordingNamesAChosenName(t *testing.T) {
	t.Parallel()
	const name = "canary7x"
	host := func(body string) string {
		return `"hosts": {"` + name + `": {"capacity": {"cpus": 16, "memory": "64GiB"}` + body + `}}`
	}
	on := func(body string) string { return jsonProfile(`"hosts": ["` + name + `"]` + body) }
	twoScopes := `"scopes": [{"repo": "acme/app", "default_profile": "p"}, {"repo": "acme/web", "default_profile": "` + name + `"}]`
	onHost := `{"hosts": ["` + name + `h"]`
	acrossProfiles := `"profiles": {"p": ` + onHost + `}, "` + name + `b": ` + onHost + `, "mounts": [{"bind": "/srv/data", "target": "/d"}]}, "` +
		name + `": ` + onHost + `, "mounts": [{"bind": "/srv", "target": "/s"}]}}`
	hostP := "hosts[" + name + "]"
	for _, tc := range []struct {
		name, doc string
		values    []string
		at        string
		code      errcode.Code
	}{
		{"fits", object(jsonScopes, `"hosts": {"`+name+`": {"capacity": {"cpus": 1, "memory": "64GiB"}}}`, on(`, "cpus": 2`)), nil, "profiles[p].cpus", errcode.FieldRange},
		{"privileged", object(jsonScopes, host(""), on(`, "privileged": true`)), nil, "profiles[p].privileged", errcode.FieldMalformed},
		{"capability", object(jsonScopes, host(""), on(`, "capabilities": ["SYS_ADMIN"]`)), []string{"SYS_ADMIN"}, "profiles[p].capabilities", errcode.FieldMalformed},
		{"docker hub", object(jsonScopes, host(`, "egress": {"internet": false}`), on(`, "image": "alpine:3"`)), nil, "profiles[p].image", errcode.FieldMalformed},
		{"registry address", object(jsonScopes, host(`, "egress": {"internet": false}`), on(`, "image": "10.0.0.5:5000/runner"`)), nil, "profiles[p].image", errcode.FieldMalformed},
		{"protected mount", object(jsonScopes, host(""), on(`, "mounts": [{"bind": "/run/manade", "target": "/x"}]`)), nil, "profiles[p].mounts[0].bind", errcode.FieldMalformed},
		{"subnet resolver", object(jsonScopes, host(`, "dns": ["10.20.0.53"], "network": {"subnet": "10.20.0.0/24"}`), jsonProfile("")), nil, hostP + ".network.subnet", errcode.FieldMalformed},
		{"subnet allow", object(jsonScopes, host(`, "network": {"subnet": "10.20.5.0/24"}, "egress": {"allow": [{"to": "10.20.0.0/16", "ports": [22]}]}`), jsonProfile("")), nil, hostP + ".network.subnet", errcode.FieldMalformed},
		{"elevated host", object(jsonScopes, host(`, "egress": {"allow": [{"to": "10.0.0.5", "ports": [22]}]}`), on("")), nil, "profiles[p].access", codeAccessAllElevated},
		{"error text", object(jsonScopes, host(`, "dns": ["nope"]`), jsonProfile("")), nil, hostP + ".dns[0]", errcode.FieldMalformed},
		{
			"error text of one refusal", object(jsonScopes,
				`"hosts": {"default": {}, "`+name+`": {"dns": ["nope"]}}`, jsonProfile("")), nil, hostP + ".dns[0]", errcode.FieldMalformed,
		},
		{
			"nested mounts", object(jsonScopes, jsonHost,
				`"profiles": {"p": {}, "`+name+`": {"hosts": ["default"], "mounts": [{"bind": "/srv", "target": "/s"}, {"bind": "/srv/data", "target": "/d"}]}}`), nil,
			"profiles[" + name + "].mounts[0].bind", errcode.FieldMalformed,
		},
		{
			"nested across profiles", object(jsonScopes, `"hosts": {"`+name+`h": {"capacity": {"cpus": 16, "memory": "64GiB"}}}`, acrossProfiles), nil,
			"profiles[" + name + "].mounts[0].bind", errcode.FieldMalformed,
		},
		{"scope default deleting", object(`"scopes": [{"repo": "acme/app", "default_profile": "`+name+`"}]`, jsonHost, `"profiles": {"p": {}, "`+name+`": {"deleting": true}}`), nil, "scopes[0].default_profile", errcode.FieldMalformed},
		{"scope default retiring", object(twoScopes, jsonHost, `"profiles": {"p": {}, "`+name+`": {"retiring": ["acme/web"]}}`), nil, "scopes[1].default_profile", errcode.FieldMalformed},
		{"scope only usable", object(twoScopes, jsonHost, `"profiles": {"p": {"scopes": ["acme/app"]}, "`+name+`": {"retiring": ["acme/web"]}}`), nil, "scopes[1]", errcode.FieldMalformed},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			_, err := parseFixture([]byte(tc.doc), nil, Facts{})
			fe, ok := errors.AsType[FieldErrors](err)
			if !ok || len(fe) == 0 {
				t.Fatalf("err = %v, want refusals", err)
			}
			if tc.name == "error text of one refusal" && len(fe) != 1 {
				t.Fatalf("refusals:\n%s\nwant one", refusalText(err))
			}
			noCanary(t, "the error's text", err.Error())
			if !slices.ContainsFunc(fe, func(e FieldError) bool { return e.Path == tc.at && e.Code == tc.code }) {
				t.Errorf("refusals:\n%s\nwant one at %s with code %s", refusalText(err), tc.at, tc.code)
			}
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
