package config

import (
	"errors"
	"log/slog"
	"maps"
	"net/netip"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/cplieger/go/core/envx"
	"github.com/cplieger/go/core/slogx/capture"
)

// clearEnv unsets every variable LoadSelf reads, so the runner's own
// environment cannot leak into a case.
func clearEnv(t *testing.T) {
	t.Helper()
	for _, key := range []string{
		"LOG_LEVEL", "MANADE_HOST", "MANADE_JOIN_TOKEN", "MANADE_JOIN_TOKEN_FILE", "MANADE_CONTROL_PLANE",
		"MANADE_ADDRESS_ECHO", "MANADE_REGISTRY_AUTH", "MANADE_REGISTRY_AUTH_FILE",
		"MANADE_ALLOW_OPEN", "MANADE_ALLOW_INTERNET", "MANADE_ALLOW_IPV6", "MANADE_ALLOW_PRIVATE", "MANADE_BLOCK",
		"GITHUB_APP_PRIVATE_KEY", "GITHUB_APP_PRIVATE_KEY_FILE", "GITHUB_TOKEN", "GITHUB_TOKEN_FILE",
	} {
		t.Setenv(key, "")
		os.Unsetenv(key)
	}
}

// loadSelf loads a host's environment env.
func loadSelf(t *testing.T, env map[string]string) (*Self, error) {
	t.Helper()
	clearEnv(t)
	for k, v := range env {
		t.Setenv(k, v)
	}
	return LoadSelf()
}

func TestLoadSelf(t *testing.T) {
	t.Run("defaults", func(t *testing.T) {
		self, err := loadSelf(t, map[string]string{})
		if err != nil {
			t.Fatal(err)
		}
		want := Self{Name: "default", AddressEcho: "https://cloudflare.com/cdn-cgi/trace", LogLevel: slog.LevelInfo}
		if !reflect.DeepEqual(*self, want) {
			t.Errorf("self = %+v, want %+v", *self, want)
		}
	})
	t.Run("name", func(t *testing.T) {
		self, err := loadSelf(t, map[string]string{"MANADE_HOST": "nas"})
		if err != nil || self.Name != "nas" || !self.NameSet {
			t.Errorf("self = %+v, %v; want the name nas, set", self, err)
		}
	})
	t.Run("formerlyReservedName", func(t *testing.T) {
		self, err := loadSelf(t, map[string]string{"MANADE_HOST": "orchestrator"})
		if err != nil || self.Name != "orchestrator" {
			t.Errorf("self = %+v, %v; want the name accepted", self, err)
		}
	})
	t.Run("noEcho", func(t *testing.T) {
		for block, warned := range map[string]int{"": 1, "198.51.100.7": 0} {
			cfg, err := loadSelf(t, map[string]string{"MANADE_ADDRESS_ECHO": "none", "MANADE_BLOCK": block})
			if err != nil || cfg.AddressEcho != "" || len(cfg.Ceiling.Warnings) != warned {
				t.Errorf("MANADE_BLOCK=%q: echo %q, warnings %q, %v; want %d", block, cfg.AddressEcho, cfg.Ceiling.Warnings, err, warned)
			}
		}
		env := map[string]string{"MANADE_ADDRESS_ECHO": "none", "MANADE_BLOCK": "198.51.100.7", "MANADE_ALLOW_IPV6": "true"}
		_, err := loadSelf(t, env)
		wantErr(t, err, "list this machine's IPv6 network in MANADE_BLOCK")
		env["MANADE_ALLOW_INTERNET"] = "false"
		if _, err := loadSelf(t, env); err != nil {
			t.Errorf("without the internet: %v", err)
		}
		delete(env, "MANADE_ALLOW_INTERNET")
		env["MANADE_BLOCK"] += ",2001:db8:1::/48"
		if _, err := loadSelf(t, env); err != nil {
			t.Errorf("with the IPv6 network named: %v", err)
		}
	})
	t.Run("ownEcho", func(t *testing.T) {
		cfg, err := loadSelf(t, map[string]string{"MANADE_HOST": "nas", "MANADE_ADDRESS_ECHO": "https://echo.example/ip"})
		if err != nil || cfg.AddressEcho != "https://echo.example/ip" {
			t.Errorf("echo = %+v, %v; want the host's own", cfg, err)
		}
	})
	t.Run("logLevel", func(t *testing.T) {
		cfg, err := loadSelf(t, map[string]string{"MANADE_HOST": "nas", "LOG_LEVEL": "debug"})
		if err != nil || cfg.LogLevel != slog.LevelDebug || cfg.LogLevelInvalid {
			t.Errorf("self = %+v, %v; want debug", cfg, err)
		}
		cfg, err = loadSelf(t, map[string]string{"MANADE_HOST": "nas", "LOG_LEVEL": "loud"})
		if err != nil || cfg.LogLevel != slog.LevelInfo || !cfg.LogLevelInvalid {
			t.Errorf("self = %+v, %v; want info flagged invalid", cfg, err)
		}
	})
	tests := []struct {
		name string
		env  map[string]string
		want []string
	}{
		{"nameIPLiteral", map[string]string{"MANADE_HOST": "10.0.0.1"}, []string{"MANADE_HOST: want a lowercase DNS label"}},
		{"nameSlash", map[string]string{"MANADE_HOST": "../nas"}, []string{"MANADE_HOST: want a lowercase DNS label"}},
		{"nameUpper", map[string]string{"MANADE_HOST": "NAS"}, []string{"MANADE_HOST: want a lowercase DNS label"}},
		{"echoNotHTTPS", map[string]string{"MANADE_HOST": "nas", "MANADE_ADDRESS_ECHO": "http://echo.example"}, []string{"MANADE_ADDRESS_ECHO: want an https:// URL"}},
		{"echoUserinfo", map[string]string{"MANADE_HOST": "nas", "MANADE_ADDRESS_ECHO": "https://u@echo.example"}, []string{"MANADE_ADDRESS_ECHO: want an https:// URL"}},
		{"registryAuthRelative", map[string]string{"MANADE_HOST": "nas", "MANADE_REGISTRY_AUTH_FILE": "auth.json"}, []string{"MANADE_REGISTRY_AUTH_FILE: want an absolute path"}},
		{"registryAuthUnclean", map[string]string{"MANADE_HOST": "nas", "MANADE_REGISTRY_AUTH_FILE": "/run/secrets//registry"}, []string{"MANADE_REGISTRY_AUTH_FILE: secret file path rejected"}},
		{"registryAuthDotDot", map[string]string{"MANADE_HOST": "nas", "MANADE_REGISTRY_AUTH_FILE": "/run/../registry"}, []string{"MANADE_REGISTRY_AUTH_FILE: secret file path rejected"}},
		{"registryAuthBlankFile", map[string]string{"MANADE_HOST": "nas", "MANADE_REGISTRY_AUTH": "{}", "MANADE_REGISTRY_AUTH_FILE": " "}, []string{"MANADE_REGISTRY_AUTH_FILE: secret file path is blank"}},
		{"registryAuthEmptyFile", map[string]string{"MANADE_HOST": "nas", "MANADE_REGISTRY_AUTH_FILE": ""}, []string{"MANADE_REGISTRY_AUTH_FILE: secret file path is blank"}},
		{"controlPlaneNoPort", map[string]string{"MANADE_CONTROL_PLANE": "192.168.1.77"}, []string{cpWant}},
		{"controlPlaneName", map[string]string{"MANADE_CONTROL_PLANE": "cp.example:7464"}, []string{cpWant}},
		{"controlPlaneUnbracketed6", map[string]string{"MANADE_CONTROL_PLANE": "fd00::1:7464"}, []string{cpWant}},
		{"controlPlaneZone", map[string]string{"MANADE_CONTROL_PLANE": "[fe80::1%eth0]:7464"}, []string{cpWant}},
		{"controlPlanePortZero", map[string]string{"MANADE_CONTROL_PLANE": "192.168.1.77:0"}, []string{cpWant}},
		{"controlPlaneRelativeSocket", map[string]string{"MANADE_CONTROL_PLANE": "unix://hosts.sock"}, []string{cpWant}},
		{"controlPlaneURL", map[string]string{"MANADE_CONTROL_PLANE": "https://192.168.1.77:7464"}, []string{cpWant}},
		{"credentialGiven", map[string]string{"MANADE_HOST": "nas", "GITHUB_TOKEN": "test-token"}, []string{"GITHUB_TOKEN: a host is never given the control plane's GitHub credential"}},
		{"keyFileGiven", map[string]string{"MANADE_HOST": "nas", "GITHUB_APP_PRIVATE_KEY_FILE": "/secrets/github-app.pem"}, []string{"GITHUB_APP_PRIVATE_KEY_FILE: a host is never given"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			_, err := loadSelf(t, tt.env)
			wantErr(t, err, tt.want...)
			if err != nil && strings.Contains(err.Error(), "test-token") {
				t.Errorf("err = %q quotes the credential", err)
			}
			if cp := tt.env["MANADE_CONTROL_PLANE"]; err != nil && cp != "" && strings.Contains(err.Error(), cp) {
				t.Errorf("err = %q quotes MANADE_CONTROL_PLANE's value", err)
			}
		})
	}
}

// What a host says of its variables goes to its log, and an address or a path
// can hold a key.
func TestAHostQuotesNoValue(t *testing.T) {
	for name, value := range map[string]string{
		"MANADE_HOST":                 "SENTINEL/nas",
		"MANADE_ADDRESS_ECHO":         "https://u:sentinel@echo.example",
		"MANADE_BLOCK":                "10.0.0.0/8, sentinel",
		"MANADE_ALLOW_PRIVATE":        "sentinel",
		"MANADE_ALLOW_OPEN":           "sentinel",
		"MANADE_ALLOW_INTERNET":       "sentinel",
		"MANADE_ALLOW_IPV6":           "sentinel",
		"MANADE_CONTROL_PLANE":        "https://sentinel.example:7464",
		"MANADE_REGISTRY_AUTH_FILE":   "sentinel/auth.json",
		"MANADE_JOIN_TOKEN_FILE":      "sentinel/join",
		"GITHUB_TOKEN":                "sentinel",
		"GITHUB_APP_PRIVATE_KEY_FILE": "/run/secrets/sentinel.pem",
	} {
		checkQuotesNothing(t, name, value)
	}
	for _, echo := range []string{"http://echo.example/?key=sentinel", "https://echo.example/%zz/sentinel", "https://echo.example/#sentinel"} {
		checkQuotesNothing(t, "MANADE_ADDRESS_ECHO", echo)
	}
}

func checkQuotesNothing(t *testing.T, name, value string) {
	t.Helper()
	self, err := loadSelf(t, map[string]string{name: value})
	var said []string
	if err != nil {
		said = append(said, err.Error())
	}
	if self != nil {
		said = append(append(said, self.Ceiling.Warnings...), self.JoinTokenProblem)
	}
	all := strings.Join(said, "\n")
	if !strings.Contains(all, name) {
		t.Errorf("%s=%q: said %q, want a fault that names the variable", name, value, all)
	}
	if strings.Contains(strings.ToLower(all), "sentinel") {
		t.Errorf("%s: %q quotes the value", name, all)
	}
}

const cpWant = "MANADE_CONTROL_PLANE: want ip:port or unix://path, not a host name"

func TestLoadSelfJoinAndControlPlane(t *testing.T) {
	t.Run("token", func(t *testing.T) {
		self, err := loadSelf(t, map[string]string{"MANADE_JOIN_TOKEN": "manade-join-1.abc"}) // gitleaks:allow
		if err != nil || self.JoinToken.Reveal() != "manade-join-1.abc" || self.NameSet {
			t.Errorf("self = %+v, %v; want the token and MANADE_HOST unset", self, err)
		}
	})
	t.Run("tokenFile", func(t *testing.T) {
		path := filepath.Join(t.TempDir(), "token")
		if err := os.WriteFile(path, []byte("manade-join-1.abc\n"), 0o600); err != nil {
			t.Fatal(err)
		}
		self, err := loadSelf(t, map[string]string{"MANADE_JOIN_TOKEN_FILE": path})
		if err != nil || self.JoinToken.Reveal() != "manade-join-1.abc" || self.JoinTokenFile != path {
			t.Errorf("self = %+v, %v; want the file's token and its path", self, err)
		}
		self, err = loadSelf(t, map[string]string{"MANADE_JOIN_TOKEN_FILE": path, "MANADE_JOIN_TOKEN": "manade-join-1.x"}) // gitleaks:allow
		if err != nil || self.JoinToken.Reveal() != "manade-join-1.abc" {
			t.Errorf("self = %+v, %v; want the file's token over the variable's", self, err)
		}
	})
	t.Run("tokenFileGoneOrEmpty", func(t *testing.T) {
		empty := filepath.Join(t.TempDir(), "empty")
		if err := os.WriteFile(empty, nil, 0o600); err != nil {
			t.Fatal(err)
		}
		for _, path := range []string{empty + ".gone", empty, t.TempDir()} {
			self, err := loadSelf(t, map[string]string{"MANADE_JOIN_TOKEN_FILE": path})
			if err != nil || self.JoinToken.Reveal() != "" || self.JoinTokenFile != path || !strings.Contains(self.JoinTokenProblem, "MANADE_JOIN_TOKEN_FILE") {
				t.Errorf("self = %+v, %v; want the start to go on and the problem kept", self, err)
			}
		}
	})
	t.Run("tokenFileByARelativePath", func(t *testing.T) {
		_, err := loadSelf(t, map[string]string{"MANADE_JOIN_TOKEN_FILE": "secrets/join"})
		wantErr(t, err, "MANADE_JOIN_TOKEN_FILE: want an absolute path")
	})
	t.Run("address", func(t *testing.T) {
		self, err := loadSelf(t, map[string]string{"MANADE_CONTROL_PLANE": "192.168.1.77:7464"})
		if err != nil || self.ControlPlane != (ControlPlaneAddr{Addr: "192.168.1.77:7464"}) {
			t.Errorf("self = %+v, %v; want the address", self, err)
		}
	})
	t.Run("address6", func(t *testing.T) {
		self, err := loadSelf(t, map[string]string{"MANADE_CONTROL_PLANE": "[fd00::7]:7464"})
		if err != nil || self.ControlPlane != (ControlPlaneAddr{Addr: "[fd00::7]:7464"}) {
			t.Errorf("self = %+v, %v; want the bracketed IPv6 address", self, err)
		}
	})
	t.Run("socket", func(t *testing.T) {
		self, err := loadSelf(t, map[string]string{"MANADE_CONTROL_PLANE": "unix:///run/manade/other.sock"})
		if err != nil || self.ControlPlane != (ControlPlaneAddr{Socket: "/run/manade/other.sock"}) {
			t.Errorf("self = %+v, %v; want the socket", self, err)
		}
	})
}

func TestLoadSelfRegistryAuth(t *testing.T) {
	t.Run("value", func(t *testing.T) {
		const secret = `{"auths": {"r.example": {"auth": "s3cret"}}}`
		cfg, err := loadSelf(t, map[string]string{"MANADE_HOST": "nas", "MANADE_REGISTRY_AUTH": secret})
		if err != nil {
			t.Fatal(err)
		}
		if a := cfg.RegistryAuth; a.File != "" || a.Value.Reveal() != secret {
			t.Errorf("registry auth = %+v, want the value", a)
		}
	})
	t.Run("fileKeepsItsPath", func(t *testing.T) {
		cfg, err := loadSelf(t, map[string]string{"MANADE_HOST": "nas", "MANADE_REGISTRY_AUTH_FILE": "/run/secrets/registry"})
		if err != nil {
			t.Fatal(err)
		}
		if a := cfg.RegistryAuth; a.File != "/run/secrets/registry" || a.Value.Reveal() != "" {
			t.Errorf("registry auth = %+v, want the file's path", a)
		}
	})
	t.Run("theFileOverTheVariable", func(t *testing.T) {
		logs := capture.Default(t)
		cfg, err := loadSelf(t, map[string]string{"MANADE_REGISTRY_AUTH": "{}", "MANADE_REGISTRY_AUTH_FILE": "/run/secrets/registry"})
		if err != nil {
			t.Fatal(err)
		}
		if a := cfg.RegistryAuth; a.File != "/run/secrets/registry" || a.Value.Reveal() != "" {
			t.Errorf("registry auth = %+v, want the file's path alone", a)
		}
		if got := logs.CountExact("envx.secret.key_ignored"); got != 1 {
			t.Errorf("%d warnings about the variable, want 1", got)
		}
	})
	t.Run("aFileEverybodyCanReadIsWarnedOf", func(t *testing.T) {
		path := filepath.Join(t.TempDir(), "auth.json")
		if err := os.WriteFile(path, []byte("{}"), 0o600); err != nil {
			t.Fatal(err)
		}
		link := path + "-link"
		if err := os.Symlink(path, link); err != nil {
			t.Fatal(err)
		}
		for mode, want := range map[os.FileMode]int{0o600: 0, 0o640: 0, 0o644: 1} {
			if err := os.Chmod(path, mode); err != nil {
				t.Fatal(err)
			}
			for _, named := range []string{path, link} {
				logs := capture.Default(t)
				if _, err := loadSelf(t, map[string]string{"MANADE_REGISTRY_AUTH_FILE": named}); err != nil {
					t.Fatal(err)
				}
				if got := logs.CountExact("envx.secret.file_reachable"); got != want {
					t.Errorf("mode %o, a link %v: %d warnings, want %d", mode, named == link, got, want)
				}
			}
		}
	})
	t.Run("none", func(t *testing.T) {
		cfg, err := loadSelf(t, map[string]string{"MANADE_HOST": "nas"})
		if err != nil {
			t.Fatal(err)
		}
		if a := cfg.RegistryAuth; a.File != "" || a.Value.Reveal() != "" {
			t.Errorf("registry auth = %+v, want none", a)
		}
	})
}

// The shipped compose files set no ceiling variable, so a new host is
// closed: no open egress, no IPv6 and no private destination.
func TestLoadSelfCeilingDefaults(t *testing.T) {
	self, err := loadSelf(t, map[string]string{"MANADE_HOST": "nas"})
	if err != nil {
		t.Fatal(err)
	}
	if c := self.Ceiling; !reflect.DeepEqual(c, Ceiling{}) {
		t.Errorf("ceiling = %+v, want the zero ceiling", c)
	}
}

// Each ceiling variable's fail direction (tier 3): a toggle reads true only
// as "true", anything else but "false" reading false with a warning; a
// malformed MANADE_ALLOW_PRIVATE entry is skipped with a warning, which
// narrows reach; a malformed MANADE_BLOCK entry refuses start, since
// skipping it would widen reach.
func TestLoadSelfCeiling(t *testing.T) {
	for _, tc := range []struct {
		env      map[string]string
		want     Ceiling
		name     string
		warnings []string
	}{
		{name: "openTrue", env: map[string]string{"MANADE_ALLOW_OPEN": "true"}, want: Ceiling{Open: true}},
		{name: "openFalse", env: map[string]string{"MANADE_ALLOW_OPEN": "false"}},
		{name: "openMisspelt", env: map[string]string{"MANADE_ALLOW_OPEN": "TRUE"}, warnings: []string{"MANADE_ALLOW_OPEN: the value is neither true nor false, so it reads false"}},
		{name: "openOne", env: map[string]string{"MANADE_ALLOW_OPEN": "1"}, warnings: []string{"MANADE_ALLOW_OPEN: the value is neither"}},
		{name: "internetFalse", env: map[string]string{"MANADE_ALLOW_INTERNET": "false"}, want: Ceiling{NoInternet: true}},
		{name: "internetTrue", env: map[string]string{"MANADE_ALLOW_INTERNET": "true"}},
		{name: "internetMisspelt", env: map[string]string{"MANADE_ALLOW_INTERNET": "yes"}, want: Ceiling{NoInternet: true}, warnings: []string{"MANADE_ALLOW_INTERNET: the value is neither"}},
		{name: "ipv6True", env: map[string]string{"MANADE_ALLOW_IPV6": "true"}, want: Ceiling{IPv6: true}},
		{name: "ipv6Misspelt", env: map[string]string{"MANADE_ALLOW_IPV6": "on"}, warnings: []string{"MANADE_ALLOW_IPV6: the value is neither"}},
		{
			name: "private", env: map[string]string{"MANADE_ALLOW_PRIVATE": "10.0.0.0/8, fd00::/8,192.168.1.53"},
			want: Ceiling{Private: []netip.Prefix{pfx("10.0.0.0/8"), pfx("fd00::/8"), pfx("192.168.1.53/32")}},
		},
		{
			name: "privateMalformedSkipped", env: map[string]string{"MANADE_ALLOW_PRIVATE": "10.0.0.0/8,lan,10.0.0.1/8"},
			want:     Ceiling{Private: []netip.Prefix{pfx("10.0.0.0/8")}},
			warnings: []string{"MANADE_ALLOW_PRIVATE: skipped entry 2,", "MANADE_ALLOW_PRIVATE: skipped entry 3,"},
		},
		{
			name: "block6", env: map[string]string{"MANADE_BLOCK": "2001:db8:1::/48 , 2001:db8:2::/48"},
			want: Ceiling{Block: []netip.Prefix{pfx("2001:db8:1::/48"), pfx("2001:db8:2::/48")}},
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			env := map[string]string{"MANADE_HOST": "nas"}
			maps.Copy(env, tc.env)
			self, err := loadSelf(t, env)
			if err != nil {
				t.Fatal(err)
			}
			got := self.Ceiling
			warnings := got.Warnings
			got.Warnings = nil
			if !reflect.DeepEqual(got, tc.want) {
				t.Errorf("ceiling = %+v, want %+v", got, tc.want)
			}
			if len(warnings) != len(tc.warnings) {
				t.Fatalf("warnings = %q, want %d", warnings, len(tc.warnings))
			}
			for i, w := range tc.warnings {
				if !strings.Contains(warnings[i], w) {
					t.Errorf("warning %d = %q, want it to hold %q", i, warnings[i], w)
				}
			}
		})
	}
	for _, tc := range []struct{ name, raw, want string }{
		{"blockMalformed", "2001:db8:1::/48,,lan", `MANADE_BLOCK: entry 3: want an IP address or a prefix such as 10.0.0.0/24`},
		{"blockUnmasked", "2001:db8:1::1/48", `MANADE_BLOCK: entry 1: want an IP address or a prefix`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			_, err := loadSelf(t, map[string]string{"MANADE_HOST": "nas", "MANADE_BLOCK": tc.raw})
			wantErr(t, err, tc.want)
		})
	}
	t.Run("aBadToggleNamesNoOtherVariable", func(t *testing.T) {
		self, err := loadSelf(t, map[string]string{"MANADE_HOST": "nas", "MANADE_ALLOW_OPEN": "maybe", "MANADE_ALLOW_IPV6": "true"})
		if err != nil || !self.Ceiling.IPv6 || self.Ceiling.Open || !slices.ContainsFunc(self.Ceiling.Warnings, func(w string) bool { return strings.HasPrefix(w, "MANADE_ALLOW_OPEN:") }) {
			t.Errorf("self = %+v, %v", self, err)
		}
	})
}

func TestLoadSelfRefusesABlankSecret(t *testing.T) {
	for form, want := range map[string]error{"MANADE_REGISTRY_AUTH": envx.ErrBlankSecret, "MANADE_REGISTRY_AUTH_FILE": envx.ErrBlankSecretFilePath} {
		t.Run(form, func(t *testing.T) {
			_, err := loadSelf(t, map[string]string{form: ""})
			if !errors.Is(err, want) || !strings.Contains(err.Error(), form) {
				t.Errorf("LoadSelf = %v, want %v naming %s", err, want, form)
			}
		})
	}
}

// Whoever takes the spent token out of the environment file leaves the
// variable blank.
func TestLoadSelfKeepsABlankJoinTokenAsAProblem(t *testing.T) {
	for _, form := range []string{"MANADE_JOIN_TOKEN", "MANADE_JOIN_TOKEN_FILE"} {
		self, err := loadSelf(t, map[string]string{form: ""})
		if err != nil || !strings.Contains(self.JoinTokenProblem, form) {
			t.Errorf("blank %s: self = %+v, %v; want the start to go on and the problem kept", form, self, err)
		}
	}
}
