package config

import (
	"net/http"
	"net/url"
	"os"
	"slices"
	"strings"
	"testing"
)

func clearControlPlaneEnv(t *testing.T) {
	t.Helper()
	for _, key := range []string{
		"DATA_DIR", "LOG_LEVEL", "HTTPS_PROXY", "https_proxy", "HTTP_PROXY", "http_proxy", "NO_PROXY", "no_proxy", "OPS_LISTEN_ADDR", "ALLOWED_HOSTS",
		"HOSTS_LISTEN_ADDR", "KEY_PATH",
	} {
		t.Setenv(key, "")
		os.Unsetenv(key)
	}
}

func TestLoadControlPlaneDefaults(t *testing.T) {
	clearControlPlaneEnv(t)
	cp, err := LoadControlPlane()
	if err != nil {
		t.Fatal(err)
	}
	if cp.DataDir != "/data" {
		t.Errorf("LoadControlPlane() = %+v, want /data at info", cp)
	}
	if cp.OpsAddr != ":29261" || len(cp.AllowedHosts) != 0 {
		t.Errorf("OpsAddr, AllowedHosts = %q, %q; want :29261 and none", cp.OpsAddr, cp.AllowedHosts)
	}
	if cp.HostsAddr != ":29262" || cp.KeyPath != "/data/keys/manade.key" {
		t.Errorf("HostsAddr, KeyPath = %q, %q; want :29262 and /data/keys/manade.key", cp.HostsAddr, cp.KeyPath)
	}
}

// KEY_PATH defaults to a directory of its own in DATA_DIR and must be
// absolute.
func TestLoadControlPlaneKeyPath(t *testing.T) {
	t.Run("theDefaultFollowsDataDir", func(t *testing.T) {
		clearControlPlaneEnv(t)
		t.Setenv("DATA_DIR", "/srv/manade")
		cp, err := LoadControlPlane()
		if err != nil || cp.KeyPath != "/srv/manade/keys/manade.key" {
			t.Errorf("KeyPath = %v, %v; want /srv/manade/keys/manade.key", cp, err)
		}
	})
	t.Run("set", func(t *testing.T) {
		clearControlPlaneEnv(t)
		t.Setenv("KEY_PATH", "/run/keys/manade.key")
		cp, err := LoadControlPlane()
		if err != nil || cp.KeyPath != "/run/keys/manade.key" {
			t.Errorf("KeyPath = %v, %v; want /run/keys/manade.key", cp, err)
		}
	})
	t.Run("relative", func(t *testing.T) {
		clearControlPlaneEnv(t)
		t.Setenv("KEY_PATH", "canary/manade.key")
		_, err := LoadControlPlane()
		if err == nil || !strings.Contains(err.Error(), "KEY_PATH") || strings.Contains(err.Error(), "canary") {
			t.Errorf("LoadControlPlane() = %v, want an error naming KEY_PATH and not its value", err)
		}
	})
}

// HOSTS_LISTEN_ADDR unset is :29262; set empty, it opens no TLS listener.
func TestLoadControlPlaneHostsAddr(t *testing.T) {
	for _, tc := range []struct{ name, value, want string }{
		{"empty", "", ""},
		{"set", "192.168.1.77:7464", "192.168.1.77:7464"},
		{"trimmed", " :17464\u200b\n", ":17464"},
		{"aServiceName", ":http", ":http"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			clearControlPlaneEnv(t)
			t.Setenv("HOSTS_LISTEN_ADDR", tc.value)
			cp, err := LoadControlPlane()
			if err != nil || cp.HostsAddr != tc.want {
				t.Errorf("HostsAddr = %v, %v; want %q", cp, err, tc.want)
			}
		})
	}
}

func TestLoadControlPlaneRefusesAMalformedHostsAddr(t *testing.T) {
	for _, value := range []string{"7464", "canary:", "[::1:7464", "::1:7464"} {
		t.Run(strings.Trim(value, ":[]"), func(t *testing.T) {
			clearControlPlaneEnv(t)
			t.Setenv("HOSTS_LISTEN_ADDR", value)
			_, err := LoadControlPlane()
			if err == nil || !strings.Contains(err.Error(), "HOSTS_LISTEN_ADDR") || strings.Contains(err.Error(), strings.Trim(value, ":[]")) {
				t.Errorf("LoadControlPlane() = %v, want a refusal naming HOSTS_LISTEN_ADDR and not %q", err, value)
			}
		})
	}
}

// Two listeners on one socket refuse start naming both variables, the unset
// HOSTS_LISTEN_ADDR counted at :29262.
func TestLoadControlPlaneRefusesTwoListenersOnOneSocket(t *testing.T) {
	for _, tc := range []struct{ name, ops, hosts string }{
		{"theDefaultHostsPort", ":29262", "unset"},
		{"anUnspecifiedHost", "0.0.0.0:7000", "127.0.0.1:7000"},
		{"oneAddress", "192.168.1.77:7000", "192.168.1.77:7000"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			clearControlPlaneEnv(t)
			t.Setenv("OPS_LISTEN_ADDR", tc.ops)
			if tc.hosts != "unset" {
				t.Setenv("HOSTS_LISTEN_ADDR", tc.hosts)
			}
			_, err := LoadControlPlane()
			if err == nil || !strings.Contains(err.Error(), "OPS_LISTEN_ADDR") || !strings.Contains(err.Error(), "HOSTS_LISTEN_ADDR") {
				t.Errorf("LoadControlPlane() = %v, want a refusal naming both listeners", err)
			}
		})
	}
	t.Run("otherAddresses", func(t *testing.T) {
		clearControlPlaneEnv(t)
		t.Setenv("OPS_LISTEN_ADDR", "192.168.1.77:7000")
		t.Setenv("HOSTS_LISTEN_ADDR", "192.168.1.78:7000")
		if _, err := LoadControlPlane(); err != nil {
			t.Errorf("LoadControlPlane() = %v, want two addresses on one port accepted", err)
		}
	})
}

// OPS_LISTEN_ADDR is edge-trimmed and an empty value is the default, so
// the ops listener cannot be turned off.
func TestLoadControlPlaneOpsAddr(t *testing.T) {
	for value, want := range map[string]string{"127.0.0.1:9000": "127.0.0.1:9000", " :9000\u200b\n": ":9000", "  ": ":29261"} {
		t.Run(strings.TrimSpace(value), func(t *testing.T) {
			clearControlPlaneEnv(t)
			t.Setenv("OPS_LISTEN_ADDR", value)
			cp, err := LoadControlPlane()
			if err != nil {
				t.Fatal(err)
			}
			if cp.OpsAddr != want {
				t.Errorf("OpsAddr = %q, want %q", cp.OpsAddr, want)
			}
		})
	}
}

// Every entry keeps its place, blanks and unusable ones included: the host
// check drops and reports an unusable one, never start.
func TestLoadControlPlaneAllowedHosts(t *testing.T) {
	clearControlPlaneEnv(t)
	t.Setenv("ALLOWED_HOSTS", " manade , ,https://bad.lan,prometheus.lan")
	cp, err := LoadControlPlane()
	if err != nil {
		t.Fatal(err)
	}
	if want := []string{"manade", "", "https://bad.lan", "prometheus.lan"}; !slices.Equal(cp.AllowedHosts, want) {
		t.Errorf("AllowedHosts = %q, want %q", cp.AllowedHosts, want)
	}
}

func TestLoadControlPlaneReadsItsEnvironment(t *testing.T) {
	clearControlPlaneEnv(t)
	t.Setenv("DATA_DIR", "/srv/manade")
	cp, err := LoadControlPlane()
	if err != nil {
		t.Fatal(err)
	}
	if cp.DataDir != "/srv/manade" {
		t.Errorf("LoadControlPlane() = %+v, want /srv/manade", cp)
	}
}

func TestLoadControlPlaneRefusesARelativeDataDir(t *testing.T) {
	clearControlPlaneEnv(t)
	t.Setenv("DATA_DIR", "canary")
	_, err := LoadControlPlane()
	if err == nil || !strings.Contains(err.Error(), "DATA_DIR") || strings.Contains(err.Error(), "canary") {
		t.Errorf("LoadControlPlane() = %v, want an error naming DATA_DIR and not its value", err)
	}
}

// The way out follows the three variables that every program takes.
func TestLoadControlPlaneProxy(t *testing.T) {
	for name, tc := range map[string]struct {
		env  map[string]string
		want string
	}{
		"none":                  {nil, ""},
		"for https":             {map[string]string{"HTTPS_PROXY": "http://ci:pass@proxy.lan:3128"}, "http://ci:pass@proxy.lan:3128"},
		"small letters first":   {map[string]string{"HTTPS_PROXY": "http://one.lan:3128", "https_proxy": "http://two.lan:3128"}, "http://two.lan:3128"},
		"for http alone":        {map[string]string{"HTTP_PROXY": "http://proxy.lan:3128"}, ""},
		"not for GitHub's name": {map[string]string{"HTTPS_PROXY": "http://proxy.lan:3128", "NO_PROXY": "github.com"}, ""},
	} {
		t.Run(name, func(t *testing.T) {
			clearControlPlaneEnv(t)
			for k, v := range tc.env {
				t.Setenv(k, v)
			}
			cp, err := LoadControlPlane()
			if err != nil {
				t.Fatal(err)
			}
			got := ""
			if u, err := cp.Proxy(&http.Request{URL: &url.URL{Scheme: "https", Host: "api.github.com"}}); err != nil {
				t.Error(err)
			} else if u != nil {
				got = u.String()
			}
			if got != tc.want {
				t.Errorf("GitHub is called by %q, want %q", got, tc.want)
			}
		})
	}
}

// A proxy that cannot be one ends the start, and no error quotes it: it can hold a password.
func TestLoadControlPlaneRefusesAProxy(t *testing.T) {
	for _, raw := range []string{"ftp://user:hunter2@p:21", "http://user:hunter2@p:3128/x", "user:hunter2@"} {
		clearControlPlaneEnv(t)
		t.Setenv("HTTPS_PROXY", raw)
		if _, err := LoadControlPlane(); err == nil || !strings.Contains(err.Error(), "HTTPS_PROXY") || strings.Contains(err.Error(), "hunter2") {
			t.Errorf("LoadControlPlane() = %v, want a refusal that names HTTPS_PROXY and not its value", err)
		}
	}
}
