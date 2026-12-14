package config

import (
	"strings"
	"testing"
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
