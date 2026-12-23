package config

import (
	"errors"
	"slices"
	"strings"
	"testing"

	"github.com/cplieger/go/errcode"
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
	const (
		poolState   = "refused: the pool's state, never part of a host's section"
		dialAddress = "want ip:port: hosts dial an IP address"
		wildcard    = "want the control plane's own IP, not a wildcard address"
	)
	for _, tc := range []struct {
		name, doc string
		want      fieldRefusal
	}{
		{"noOwnHost", `{"hosts": {}}`, fieldRefusal{"hosts[nas]", errcode.FieldRequired, "required", nil}},
		{"capacity", `{"hosts": {"nas": {"capacity": {"cpus": 2, "memory": "4GiB"}}}}`, fieldRefusal{"hosts[nas].capacity", errcode.FieldUnknown, "refused: capacity is the pool's setting, never part of a host's section", nil}},
		{"accepting", `{"hosts": {"nas": {"accepting": false}}}`, fieldRefusal{"hosts[nas].accepting", errcode.FieldUnknown, "refused: a drain is the pool's setting, never part of a host's section", nil}},
		{"profileHosts", `{"hosts": {"nas": {}}, "profiles": {"p": {"hosts": ["nas"]}}}`, fieldRefusal{"profiles[p].hosts", errcode.FieldUnknown, "refused: the profile's hosts are the pool's; a section lists only the profiles this host serves", nil}},
		{"profileDeleting", `{"hosts": {"nas": {}}, "profiles": {"p": {"deleting": true}}}`, fieldRefusal{"profiles[p].deleting", errcode.FieldUnknown, poolState, nil}},
		{"profileRetiring", `{"hosts": {"nas": {}}, "profiles": {"p": {"retiring": ["acme/app"]}}}`, fieldRefusal{"profiles[p].retiring", errcode.FieldUnknown, poolState, nil}},
		{"profileAccess", `{"hosts": {"nas": {}}, "profiles": {"p": {"access": "all"}}}`, fieldRefusal{"profiles[p].access", errcode.FieldUnknown, "refused: the profile's access is the pool's; a section names no repository", nil}},
		{"scopes", `{"hosts": {"nas": {}}, "scopes": []}`, fieldRefusal{documentPath, errcode.FieldUnknown, "the document holds an unknown key", nil}},
		{"queue", `{"hosts": {"nas": {}}, "queue": {}}`, fieldRefusal{documentPath, errcode.FieldUnknown, "the document holds an unknown key", nil}},
		{"addressNoPort", `{"hosts": {"nas": {}}, "pool": {"host_address": "192.168.1.77"}}`, fieldRefusal{"pool.host_address", errcode.FieldMalformed, dialAddress, nil}},
		{"addressNoHost", `{"hosts": {"nas": {}}, "pool": {"host_address": ":7464"}}`, fieldRefusal{"pool.host_address", errcode.FieldMalformed, dialAddress, nil}},
		{"addressPortZero", `{"hosts": {"nas": {}}, "pool": {"host_address": "192.168.1.77:0"}}`, fieldRefusal{"pool.host_address", errcode.FieldMalformed, dialAddress, nil}},
		{"addressName", `{"hosts": {"nas": {}}, "pool": {"host_address": "cp.example:7464"}}`, fieldRefusal{"pool.host_address", errcode.FieldMalformed, dialAddress, nil}},
		{"addressWildcard4", `{"hosts": {"nas": {}}, "pool": {"host_address": "0.0.0.0:7464"}}`, fieldRefusal{"pool.host_address", errcode.FieldMalformed, wildcard, nil}},
		{"addressWildcard6", `{"hosts": {"nas": {}}, "pool": {"host_address": "[::]:7464"}}`, fieldRefusal{"pool.host_address", errcode.FieldMalformed, wildcard, nil}},
		{"addressSocket", `{"hosts": {"nas": {}}, "pool": {"host_address": "unix:///run/manade/hosts.sock"}}`, fieldRefusal{"pool.host_address", errcode.FieldMalformed, dialAddress, nil}},
		{"notAnObject", `[]`, fieldRefusal{documentPath, errcode.FieldMalformed, "want an object", nil}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			_, err := sectionFixture(nasSelf(), []byte(tc.doc))
			wantRefusals(t, err, tc.want)
		})
	}
}

// A section refuses what the settings document refuses for the same host and
// profile, at the same paths: both run the one parser. The document names the
// host by its place in the profile's hosts, the section as this host.
func TestParseSectionMatchesTheDocument(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name, host, profile string
		want, document      []fieldRefusal
	}{
		{
			"privilegedOnAClosedHost", `{}`, `"privileged": true`,
			[]fieldRefusal{{"profiles[p].privileged", errcode.FieldMalformed, "privileged: true is refused on this host, whose egress is not open; set privileged: false, or give the profile an open host", nil}},
			[]fieldRefusal{{"profiles[p].privileged", errcode.FieldMalformed, "privileged: true is refused on the host it lists at hosts[0], whose egress is not open; set privileged: false, or give the profile an open host", nil}},
		},
		{"allowOutsidePrivate", `{"egress": {"allow": [{"to": "8.8.8.8", "ports": [53]}]}}`, `"cpus": 1`, []fieldRefusal{{"hosts[nas].egress.allow[0].to", errcode.FieldMalformed, "is not private: allow names destinations inside 10.0.0.0/8, 100.64.0.0/10, 169.254.0.0/16, 172.16.0.0/12 or 192.168.0.0/16, and egress.internet governs public ones", nil}}, nil},
		{
			"dockerHubOffTheInternet", `{"egress": {"internet": false}}`, `"image": "library/ubuntu:24.04"`,
			[]fieldRefusal{{"profiles[p].image", errcode.FieldMalformed, "is on Docker Hub, which this host cannot reach with egress.internet: false; use an image on ghcr.io or on a registry its allow entries cover", nil}},
			[]fieldRefusal{{"profiles[p].image", errcode.FieldMalformed, "is on Docker Hub, which the host it lists at hosts[0] cannot reach with egress.internet: false; use an image on ghcr.io or on a registry its allow entries cover", nil}},
		},
		{
			"aProtectedMount", `{}`, `"mounts": [{"bind": "/run/manade/x", "target": "/m"}]`,
			[]fieldRefusal{{"profiles[p].mounts[0].bind", errcode.FieldMalformed, "reaches /run/manade, which this host protects; mount another path, or give the profile an open host", nil}},
			[]fieldRefusal{{"profiles[p].mounts[0].bind", errcode.FieldMalformed, "reaches /run/manade, which the host it lists at hosts[0] protects; mount another path, or give the profile an open host", nil}},
		},
		{"aBadSize", `{}`, `"memory": "lots"`, []fieldRefusal{{"profiles[p].memory", errcode.FieldMalformed, "want a whole number with a unit (B, KiB, MiB, GiB or TiB)", nil}}, nil},
		{"ipv6ResolverWithoutIPv6", `{"dns": ["2606:4700:4700::1111"]}`, `"cpus": 1`, []fieldRefusal{{"hosts[nas].dns[0]", errcode.FieldMalformed, "lies outside MANADE_ALLOW_PRIVATE; list it there on this host's machine", nil}, {"hosts[nas].dns[0]", errcode.FieldMalformed, "is IPv6, which needs egress.ipv6: true: without it the host turns IPv6 off in its own network", nil}}, nil},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			section := `{"hosts": {"nas": ` + tc.host + `}, "profiles": {"p": {` + tc.profile + `}}}`
			document := `{"scopes": [{"repo": "acme/app", "default_profile": "p"}], "hosts": {"nas": ` + tc.host + `}, "profiles": {"p": {"hosts": ["nas"], "access": ["github:501"], ` + tc.profile + `}}}`
			self := nasSelf()
			_, serr := sectionFixture(self, []byte(section))
			_, derr := parseFixture([]byte(document), nil, Facts{Ceilings: map[string]*Ceiling{"nas": &self.Ceiling}})
			wantRefusals(t, serr, tc.want...)
			if tc.document == nil {
				tc.document = tc.want
			}
			wantRefusals(t, derr, tc.document...)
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
