package config

import (
	"errors"
	"slices"
	"strings"
	"testing"
)

// nasSelf is the environment of host nas, whose ceiling lists 10.0.0.0/8.
func nasSelf() *Self {
	return &Self{Name: "nas", Ceiling: Ceiling{Private: pfxs("10.0.0.0/8")}}
}

func TestParseSection(t *testing.T) {
	t.Parallel()
	const d = `{"hosts": {"nas": {"dns": ["9.9.9.9"], "egress": {"allow": [{"to": "10.0.0.50", "ports": [5432]}]}, "network": {"subnet": "10.250.1.0/24"}}},
		"profiles": {"p": {"scopes": ["acme/app"], "cpus": 1, "memory": "512MiB"}, "q": {"cpus": 2, "memory": "1GiB", "scopes": ["acme/app"]}},
		"images": {"refresh": "30m"}, "pool": {"host_address": "192.168.1.77:7464"}}`
	cfg, err := sectionFixture(nasSelf(), []byte(d))
	if err != nil {
		t.Fatal(err)
	}
	if len(cfg.Hosts) != 1 || cfg.Hosts[0].Name != "nas" {
		t.Fatalf("hosts = %+v, want nas alone", cfg.Hosts)
	}
	h := &cfg.Hosts[0]
	t.Run("theHost", func(t *testing.T) {
		if h.Subnet.String() != "10.250.1.0/24" || len(h.Egress.Allow) != 1 || h.DNS[0].String() != "9.9.9.9" || h.ImageRefresh.Minutes() != 30 {
			t.Errorf("host = %+v", h)
		}
	})
	t.Run("theDialAddress", func(t *testing.T) {
		if cfg.HostAddress != "192.168.1.77:7464" {
			t.Errorf("host address = %q, want 192.168.1.77:7464", cfg.HostAddress)
		}
	})
	t.Run("eachProfileServedByTheHost", func(t *testing.T) {
		if len(cfg.Profiles) != 2 {
			t.Fatalf("profiles = %+v", cfg.Profiles)
		}
		for _, p := range cfg.Profiles {
			if !slices.Equal(p.Hosts, []string{"nas"}) {
				t.Errorf("profile %s hosts = %q, want [nas]", p.Name, p.Hosts)
			}
		}
	})
	t.Run("self", func(t *testing.T) {
		if cfg.Self == nil || cfg.Self.Name != "nas" {
			t.Errorf("self = %+v", cfg.Self)
		}
	})
}

// A host just joined serves no profile yet, and its section says so.
func TestParseSectionWithNoProfile(t *testing.T) {
	t.Parallel()
	cfg, err := sectionFixture(nasSelf(), []byte(`{"hosts": {"nas": {}}}`))
	if err != nil {
		t.Fatal(err)
	}
	if len(cfg.Profiles) != 0 || len(cfg.Hosts) != 1 {
		t.Errorf("cfg = %+v", cfg)
	}
}

func TestParseSectionRefusals(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct{ name, doc, path string }{
		{"noOwnHost", `{"hosts": {}}`, "hosts[nas]"},
		{"anotherHost", `{"hosts": {"nas": {}, "lan": {}}}`, hostsTable},
		{"capacity", `{"hosts": {"nas": {"capacity": {"cpus": 2, "memory": "4GiB"}}}}`, "hosts[nas].capacity"},
		{"accepting", `{"hosts": {"nas": {"accepting": false}}}`, "hosts[nas].accepting"},
		{"profileHosts", `{"hosts": {"nas": {}}, "profiles": {"p": {"hosts": ["nas"]}}}`, "profiles[p].hosts"},
		{"profileDeleting", `{"hosts": {"nas": {}}, "profiles": {"p": {"deleting": true}}}`, "profiles[p].deleting"},
		{"profileRetiring", `{"hosts": {"nas": {}}, "profiles": {"p": {"retiring": ["acme/app"]}}}`, "profiles[p].retiring"},
		{"scopes", `{"hosts": {"nas": {}}, "scopes": []}`, documentPath},
		{"queue", `{"hosts": {"nas": {}}, "queue": {}}`, documentPath},
		{"addressNoPort", `{"hosts": {"nas": {}}, "pool": {"host_address": "192.168.1.77"}}`, "pool.host_address"},
		{"addressNoHost", `{"hosts": {"nas": {}}, "pool": {"host_address": ":7464"}}`, "pool.host_address"},
		{"addressPortZero", `{"hosts": {"nas": {}}, "pool": {"host_address": "192.168.1.77:0"}}`, "pool.host_address"},
		{"addressName", `{"hosts": {"nas": {}}, "pool": {"host_address": "cp.example:7464"}}`, "pool.host_address"},
		{"addressWildcard4", `{"hosts": {"nas": {}}, "pool": {"host_address": "0.0.0.0:7464"}}`, "pool.host_address"},
		{"addressWildcard6", `{"hosts": {"nas": {}}, "pool": {"host_address": "[::]:7464"}}`, "pool.host_address"},
		{"addressSocket", `{"hosts": {"nas": {}}, "pool": {"host_address": "unix:///run/manade/hosts.sock"}}`, "pool.host_address"},
		{"notAnObject", `[]`, documentPath},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			_, err := sectionFixture(nasSelf(), []byte(tc.doc))
			if got := paths(t, err); !slices.Contains(got, tc.path) {
				t.Errorf("paths = %q, want %q among them", got, tc.path)
			}
		})
	}
}

// A section refuses what the settings document refuses for the same host and
// profile, at the same paths: both run the one parser.
func TestParseSectionMatchesTheDocument(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct{ name, host, profile string }{
		{"privilegedOnAClosedHost", `{}`, `"privileged": true`},
		{"allowOutsidePrivate", `{"egress": {"allow": [{"to": "8.8.8.8", "ports": [53]}]}}`, `"cpus": 1`},
		{"dockerHubOffTheInternet", `{"egress": {"internet": false}}`, `"image": "library/ubuntu:24.04"`},
		{"aProtectedMount", `{}`, `"mounts": [{"bind": "/run/manade/x", "target": "/m"}]`},
		{"aBadSize", `{}`, `"memory": "lots"`},
		{"ipv6ResolverWithoutIPv6", `{"dns": ["2606:4700:4700::1111"]}`, `"cpus": 1`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			section := `{"hosts": {"nas": ` + tc.host + `}, "profiles": {"p": {` + tc.profile + `}}}`
			document := `{"scopes": [{"repo": "acme/app", "default_profile": "p"}], "hosts": {"nas": ` + tc.host + `}, "profiles": {"p": {"hosts": ["nas"], "access": ["github:501"], ` + tc.profile + `}}}`
			self := nasSelf()
			_, serr := sectionFixture(self, []byte(section))
			derr := buildFixture(&Config{Self: self}, []byte(document), nil, Facts{Ceilings: map[string]*Ceiling{"nas": &self.Ceiling}})
			got, want := paths(t, serr), paths(t, derr)
			if len(want) == 0 {
				t.Fatal("setup: the document is accepted")
			}
			if !slices.Equal(got, want) {
				t.Errorf("section paths = %q, document paths = %q", got, want)
			}
		})
	}
}

func TestAHostAddressNamingAHostIsRefused(t *testing.T) {
	t.Parallel()
	_, err := sectionFixture(nasSelf(), []byte(`{"hosts": {"nas": {}}, "pool": {"host_address": "cp.example:7464"}}`))
	var fe FieldErrors
	if !errors.As(err, &fe) || len(fe) != 1 || fe[0].Path != "pool.host_address" || fe[0].Message != "want ip:port: hosts dial an IP address" {
		t.Fatalf("err = %v, want one pool.host_address refusal", err)
	}
	if strings.Contains(refusalText(err), "cp.example") {
		t.Errorf("err = %q quotes the value", err)
	}
	cfg, err := sectionFixture(nasSelf(), []byte(`{"hosts": {"nas": {}}, "pool": {"host_address": "[fd00::7]:7464"}}`))
	if err != nil || cfg.HostAddress != "[fd00::7]:7464" {
		t.Errorf("cfg, err = %+v, %v; want the bracketed IPv6 address", cfg, err)
	}
}

// Jobs never reach the control plane's address, whatever an allow entry
// says, so an entry holding it is refused where it is saved.
func TestAnAllowOverTheControlPlaneIsRefused(t *testing.T) {
	t.Parallel()
	allow := func(to string) string {
		return `{"hosts": {"nas": {"egress": {"allow": [{"to": "10.0.0.9", "ports": [80]}, {"to": "` + to + `", "ports": [445]}]}}}, "pool": {"host_address": "10.0.0.50:7464"}}`
	}
	for name, to := range map[string]string{"theAddress": "10.0.0.50", "aCoveringPrefix": "10.0.0.0/24"} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			_, err := sectionFixture(nasSelf(), []byte(allow(to)))
			wantErr(t, err, "hosts[nas].egress.allow[1].to: holds the control plane's address")
		})
	}
	t.Run("anotherAddress", func(t *testing.T) {
		t.Parallel()
		if _, err := sectionFixture(nasSelf(), []byte(allow("10.0.1.0/24"))); err != nil {
			t.Errorf("ParseSection = %v, want an allow beside the control plane accepted", err)
		}
	})
	t.Run("theHostsOwnOverride", func(t *testing.T) {
		t.Parallel()
		self := nasSelf()
		self.ControlPlane.Addr = "10.0.0.60:7464"
		_, err := sectionFixture(self, []byte(`{"hosts": {"nas": {"egress": {"allow": [{"to": "10.0.0.60", "ports": [445]}]}}}}`))
		wantErr(t, err, "hosts[nas].egress.allow[0].to: holds the control plane's address")
	})
	t.Run("theSettings", func(t *testing.T) {
		t.Parallel()
		d := `{"scopes": [{"repo": "acme/app", "default_profile": "p"}], "hosts": {"default": {"egress": {"allow": [{"to": "192.168.1.0/24", "ports": [445]}]}}},
			"profiles": {"p": {"scopes": ["acme/app"]}}, "pool": {"host_address": "192.168.1.77:7464"}}`
		_, err := parseFixture([]byte(d), nil, Facts{})
		wantErr(t, err, "hosts[default].egress.allow[0].to: holds the control plane's address")
	})
}
