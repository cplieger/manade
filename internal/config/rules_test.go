package config

import (
	"strings"
	"testing"

	"github.com/cplieger/go/errcode"
)

// oneHost builds scopes, one host h whose section adds lines (each indented
// four spaces) and one profile p on h whose flow mapping holds body.
func oneHost(lines, body string) string {
	return scopes + "hosts:\n  h:\n    capacity: {cpus: 4, memory: 8GiB}\n" + lines +
		"profiles:\n  p: {hosts: [h], access: ['github:501']" + body + "}\n"
}

func TestHostEgressRules(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name, lines string
		want        []string
	}{
		{"openBesideInternetOff", "    egress: {open: true, internet: false}\n", []string{"hosts[h].egress.internet: refused beside egress.open: true"}},
		{"openBesideAllow", "    egress: {open: true, allow: [{to: 10.0.0.5, ports: [22]}]}\n", []string{"hosts[h].egress.allow: refused beside egress.open: true"}},
		{"openBesideIPv6", "    egress: {open: true, ipv6: true}\n", []string{"hosts[h].egress.ipv6: refused beside egress.open: true"}},
		{"openBesideBlock6", "    egress: {open: true, block6: [\"2001:db8:1::/48\"]}\n", []string{"hosts[h].egress.block6: refused beside egress.open: true", "hosts[h].egress.block6: needs egress.ipv6: true"}},
		{"block6WithoutIPv6", "    egress: {block6: [\"2001:db8:1::/48\"]}\n", []string{"hosts[h].egress.block6: needs egress.ipv6: true"}},
		{"allowIPv6WithoutIPv6", "    egress: {allow: [{to: \"fd00::5\", ports: [22]}]}\n", []string{"hosts[h].egress.allow[0].to: is IPv6, which needs egress.ipv6: true"}},
		{"allowPublic", "    egress: {allow: [{to: 10.0.0.5, ports: [22]}, {to: 8.8.8.8, ports: [53]}]}\n", []string{"hosts[h].egress.allow[1].to: is not private", "192.168.0.0/16"}},
		{"allowStraddlesPrivate", "    egress: {allow: [{to: 172.0.0.0/8, ports: [22]}]}\n", []string{"hosts[h].egress.allow[0].to: is not private"}},
		{"allowIPv6LinkLocal", "    egress: {ipv6: true, allow: [{to: \"fe80::1\", ports: [22]}]}\n", []string{"hosts[h].egress.allow[0].to: lies outside fc00::/7 or 2000::/3"}},
		{"allowIPv4Mapped", "    egress: {ipv6: true, allow: [{to: \"::ffff:10.0.0.5\", ports: [22]}]}\n", []string{"hosts[h].egress.allow[0].to: lies outside"}},
		{"subnetContainsResolver", "    dns: [1.1.1.1, 10.20.0.53]\n    network: {subnet: 10.20.0.0/24}\n", []string{"hosts[h].network.subnet: contains one of this host's dns resolvers"}},
		{"subnetOverlapsAllow", "    network: {subnet: 10.20.5.0/24}\n    egress: {allow: [{to: 10.20.0.0/16, ports: [22]}]}\n", []string{"hosts[h].network.subnet: overlaps this host's egress.allow[0]"}},
		{"subnetInsideAllow", "    network: {subnet: 10.20.0.0/16}\n    egress: {allow: [{to: 10.20.5.7, ports: [22]}]}\n", []string{"hosts[h].network.subnet: overlaps this host's egress.allow[0]"}},
		{"dnsIPv6WithoutIPv6", "    dns: [1.1.1.1, \"2606:4700:4700::1111\"]\n", []string{"hosts[h].dns[1]: is IPv6, which needs egress.ipv6: true"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			wantErr(t, buildDoc(&Config{}, oneHost(tc.lines, "")), tc.want...)
		})
	}
}

func TestHostEgressAccepted(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct{ name, lines string }{
		{"openAlone", "    egress: {open: true}\n"},
		{"openFalseBesideInternet", "    egress: {open: false, internet: false}\n"},
		{"allowEveryPrivateRange", "    egress: {allow: [{to: 10.0.0.0/8, ports: [1]}, {to: 100.64.0.0/10, ports: [1]}, {to: 169.254.169.254, ports: [80]}, {to: 172.16.0.0/12, ports: [1]}, {to: 192.168.1.0/24, ports: [1]}]}\n"},
		{"allowIPv6", "    egress: {ipv6: true, allow: [{to: \"fd00::/8\", ports: [22]}, {to: \"2001:db8:5::7\", ports: [443]}]}\n"},
		{"ipv6InternetOffNoEcho", "    egress: {ipv6: true, internet: false}\n"},
		{"block6WithIPv6", "    egress: {ipv6: true, block6: [\"2001:db8:1::/48\"]}\n"},
		{"subnetBesideResolverAndAllow", "    dns: [10.20.1.53]\n    network: {subnet: 10.20.0.0/24}\n    egress: {allow: [{to: 10.20.2.0/24, ports: [22]}]}\n"},
		{"dnsIPv6WithIPv6", "    dns: [\"2606:4700:4700::1111\"]\n    egress: {ipv6: true}\n"},
		{"dnsIPv6OnOpenHost", "    dns: [\"2606:4700:4700::1111\"]\n    egress: {open: true}\n"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			mustBuild(t, &Config{}, oneHost(tc.lines, ""))
		})
	}
}

func TestElevatedHostNeedsAccess(t *testing.T) {
	t.Parallel()
	const doc = scopes + `hosts:
  default: {capacity: {cpus: 4, memory: 8GiB}}
  lan:
    capacity: {cpus: 2, memory: 4GiB}
    egress: {allow: [{to: 10.0.0.50, ports: [5432]}]}
  dev:
    capacity: {cpus: 2, memory: 4GiB}
    egress: {open: true}
profiles:
  plain: {}
  integration: {hosts: [default, lan]}
  build: {hosts: [dev]}
  listed: {hosts: [lan, dev], access: ['github:501']}
`
	err := buildDoc(&Config{}, doc)
	wantErr(t, err,
		"profiles[integration].access: required: the host it lists at hosts[1] has allow entries, so every profile it serves lists the repositories it serves",
		"profiles[build].access: required: the host it lists at hosts[0] is open")
	for _, ok := range []string{"profiles[plain]", "profiles[listed]"} {
		if err != nil && strings.Contains(refusalText(err), ok+".") {
			t.Errorf("err = %v, want nothing on %s", err, ok)
		}
	}
}

func TestProfileHostsMustExist(t *testing.T) {
	t.Parallel()
	t.Run("named", func(t *testing.T) {
		t.Parallel()
		doc := scopes + "hosts:\n  h: {capacity: {cpus: 1, memory: 1GiB}}\nprofiles:\n  p: {hosts: [h, nas]}\n"
		wantErr(t, buildDoc(&Config{}, doc), "profiles[p].hosts[1]: names no host; define it under hosts or list another")
	})
	t.Run("defaultLeftOut", func(t *testing.T) {
		t.Parallel()
		doc := scopes + "hosts:\n  h: {capacity: {cpus: 1, memory: 1GiB}}\nprofiles:\n  p: {}\n"
		wantErr(t, buildDoc(&Config{}, doc), "profiles[p].hosts[0]: names no host; define it under hosts or list another")
	})
}

func TestProfileMustFitItsHosts(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct{ name, body, want string }{
		{"cpus", ", cpus: 5", "profiles[p].cpus: never fits the capacity.cpus of the host it lists at hosts[0]; raise that capacity or list another host"},
		{"memory", ", memory: 9GiB", "profiles[p].memory: never fits the capacity.memory of the host it lists at hosts[0]"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			wantErr(t, buildDoc(&Config{}, oneHost("", tc.body)), tc.want)
		})
	}
	t.Run("disk", func(t *testing.T) {
		t.Parallel()
		d := scopes + "hosts:\n  h: {capacity: {cpus: 4, memory: 8GiB, disk: 10GiB}}\nprofiles:\n  p: {hosts: [h], memory: 1GiB, disk: 11GiB}\n"
		wantErr(t, buildDoc(&Config{}, d), "profiles[p].disk: never fits the capacity.disk of the host it lists at hosts[0]")
	})
	t.Run("equalFits", func(t *testing.T) {
		t.Parallel()
		mustBuild(t, &Config{}, oneHost("", ", cpus: 4, memory: 8GiB"))
	})
	t.Run("noBudgetYet", func(t *testing.T) {
		t.Parallel()
		mustBuild(t, &Config{}, scopes+"hosts:\n  h: {}\nprofiles:\n  p: {hosts: [h], cpus: 64, memory: 1TiB}\n")
	})
	t.Run("eachHostOfTheProfile", func(t *testing.T) {
		t.Parallel()
		d := scopes + "hosts:\n  big: {capacity: {cpus: 8, memory: 16GiB}}\n  nas: {capacity: {cpus: 2, memory: 4GiB}}\nprofiles:\n  p: {hosts: [nas, big], cpus: 4, memory: 2GiB}\n"
		wantErr(t, buildDoc(&Config{}, d), "profiles[p].cpus: never fits the capacity.cpus of the host it lists at hosts[0]")
	})
}

func TestConfinedHostRefusals(t *testing.T) {
	t.Parallel()
	const refused = "is refused on the host it lists at hosts[0], whose egress is not open; "
	const open = ", or give the profile an open host"
	for _, tc := range []struct{ name, body, want string }{
		{"privileged", ", privileged: true", "profiles[p].privileged: privileged: true " + refused + "set privileged: false" + open},
		{"hostSocket", ", docker: host-socket", "profiles[p].docker: docker: host-socket " + refused + "set docker: none" + open},
		{"sysAdmin", ", capabilities: [NET_ADMIN, SYS_ADMIN, SYS_PTRACE]", "profiles[p].capabilities: a capability outside Docker's default set and NET_ADMIN " + refused + "take it out" + open},
		{"netBroadcast", ", capabilities: [NET_BROADCAST]", "profiles[p].capabilities: a capability outside Docker's default set and NET_ADMIN"},
		{"dockerImage", ", runner_image: docker, allow_privilege_escalation: true, privileged: true", "profiles[p].privileged: privileged: true " + refused + "choose another runner image, since runner_image: docker needs it" + open},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			wantErr(t, buildDoc(&Config{}, oneHost("", tc.body)), tc.want)
		})
	}
	for _, tc := range []struct{ name, body string }{
		{"netAdmin", ", capabilities: [NET_ADMIN, NET_RAW]"},
		{"dockerDefault", ", capabilities: docker-default"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			mustBuild(t, &Config{}, oneHost("", tc.body))
		})
	}
	t.Run("openHostTakesAll", func(t *testing.T) {
		t.Parallel()
		body := ", privileged: true, docker: host-socket, capabilities: [SYS_ADMIN], mounts: [{bind: /var/run/docker.sock, target: /var/run/docker.sock}]"
		mustBuild(t, &Config{}, oneHost("    egress: {open: true}\n", body))
	})
	t.Run("eachHostOfTheProfile", func(t *testing.T) {
		t.Parallel()
		doc := scopes + `hosts:
  dev: {capacity: {cpus: 2, memory: 4GiB}, egress: {open: true}}
  h: {capacity: {cpus: 2, memory: 4GiB}}
profiles:
  p: {hosts: [dev, h], access: ['github:501'], privileged: true}
`
		wantErr(t, buildDoc(&Config{}, doc), "profiles[p].privileged: privileged: true is refused on the host it lists at hosts[1], whose egress is not open")
	})
}

func TestInternetOffRegistry(t *testing.T) {
	t.Parallel()
	const off = "    egress: {internet: false}\n"
	allow := func(entry string) string { return "    egress: {internet: false, allow: [" + entry + "]}\n" }
	const off6 = "    egress: {internet: false, ipv6: true}\n"
	for _, tc := range []struct{ name, lines, image, want string }{
		{"hubShortName", off, "alpine:3.22", "profiles[p].image: is on Docker Hub, which the host it lists at hosts[0] cannot reach with egress.internet: false"},
		{"hubOrgName", off, "acme/runner:1", "is on Docker Hub"},
		{"hubDockerIO", off, "docker.io/library/alpine", "is on Docker Hub"},
		{"hubIndex", off, "index.docker.io/acme/runner", "is on Docker Hub"},
		{"hubRegistry1", off, "registry-1.docker.io/acme/runner", "is on Docker Hub"},
		{"ipNoAllow", off, "10.0.0.5:5000/runner", "profiles[p].image: is on a registry no allow entry of the host it lists at hosts[0] covers on its TCP port"},
		{"ipOtherPort", allow("{to: 10.0.0.0/24, ports: [443]}"), "10.0.0.5:5000/runner", "covers on its TCP port"},
		{"ipUDPOnly", allow("{to: 10.0.0.0/24, ports: [5000], protocol: udp}"), "10.0.0.5:5000/runner", "covers on its TCP port"},
		{"ipBelowRange", allow("{to: 10.0.0.0/24, ports: [\"6000-7000\"]}"), "10.0.0.5:5000/runner", "covers on its TCP port"},
		{"ipOtherAddress", allow("{to: 10.0.1.0/24, ports: [443]}"), "10.0.0.5/runner", "covers on its TCP port"},
		{"ipv6NoAllow", off6, "[fd00::5]:5000/runner", "profiles[p].image: is on a registry no allow entry of the host it lists at hosts[0] covers on its TCP port"},
		{"mappedNoAllow", off, "[::ffff:a00:5]:5000/runner", "is on a registry no allow entry of the host it lists at hosts[0] covers on its TCP port"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			wantErr(t, buildDoc(&Config{}, oneHost(tc.lines, ", image: \""+tc.image+"\"")), tc.want)
		})
	}
	for _, tc := range []struct{ name, lines, image string }{
		{"ghcr", off, "ghcr.io/acme/runner:1"},
		{"namedRegistry", off, "registry.example/acme/runner:1"},
		{"localhost", off, "localhost:5000/runner"},
		{"ipAllowed", allow("{to: 10.0.0.0/24, ports: [5000]}"), "10.0.0.5:5000/runner"},
		{"ipAllowedRange", allow("{to: 10.0.0.5, ports: [\"400-500\"], protocol: both}"), "10.0.0.5/runner"},
		{"hubWithInternet", "", "alpine:3.22"},
		{"ipv6Allowed", "    egress: {internet: false, ipv6: true, allow: [{to: \"fd00::/64\", ports: [5000]}]}\n", "[fd00::5]:5000/runner"},
		{"mappedAllowed", allow("{to: 10.0.0.0/24, ports: [5000]}"), "[::ffff:a00:5]:5000/runner"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			mustBuild(t, &Config{}, oneHost(tc.lines, ", image: \""+tc.image+"\""))
		})
	}
	t.Run("shippedImage", func(t *testing.T) {
		t.Parallel()
		mustBuild(t, &Config{}, oneHost(off, ", runner_image: build"))
	})
	t.Run("registryPortOutOfRange", func(t *testing.T) {
		t.Parallel()
		wantErr(t, buildDoc(&Config{}, oneHost("", ", image: \"10.0.0.5:70000/runner\"")), "profiles[p].image: want a registry port from 1 to 65535")
	})
}

// The cases follow distribution/reference's splitDockerDomain.
func TestRegistry(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		ref, name string
		port      uint16
	}{
		{"alpine", "", 443},
		{"alpine:3.22", "", 443},
		{"library/alpine", "", 443},
		{"docker.io/library/alpine", "", 443},
		{"Docker.IO/acme/x", "", 443},
		{"docker.\u0130o/acme/x", "docker.\u0130o", 443},
		{"ghcr.io/acme/runner", "ghcr.io", 443},
		{"localhost/runner", "localhost", 443},
		{"localhost:5000/runner", "localhost", 5000},
		{"registry:5000/runner", "registry", 5000},
		{"Registry/runner", "Registry", 443},
		{"10.0.0.5/runner@sha256:" + hex64, "10.0.0.5", 443},
		{"10.0.0.5:0/runner", "10.0.0.5", 0},
		{"[fd00::5]:5000/runner", "fd00::5", 5000},
		{"[fd00::5]/runner:1", "fd00::5", 443},
	} {
		t.Run(tc.ref, func(t *testing.T) {
			t.Parallel()
			if name, port := Registry(tc.ref); name != tc.name || port != tc.port {
				t.Errorf("Registry(%q) = %q, %d; want %q, %d", tc.ref, name, port, tc.name, tc.port)
			}
		})
	}
}

// A document in the settings' own JSON parses as written.
func TestJSONDocument(t *testing.T) {
	t.Parallel()
	const d = `{
  "scopes": [
    {"repo": "acme/app", "default_profile": "medium"},
    {"repo": "acme/infra", "default_profile": "integration"}
  ],
  "hosts": {
    "default": {"capacity": {"cpus": 8, "memory": "24GiB"}},
    "nas": {"capacity": {"cpus": 2, "memory": "3GiB"}},
    "lan": {"capacity": {"cpus": 2, "memory": "4GiB"}, "egress": {"allow": [{"to": "10.0.0.50", "ports": [5432]}]}}
  },
  "profiles": {
    "small": {"cpus": 1, "memory": "1536MiB", "hosts": ["nas", "default"]},
    "medium": {"cpus": 2, "memory": "2GiB", "hosts": ["nas", "default"]},
    "large": {"cpus": 4, "memory": "8GiB"},
    "integration": {"hosts": ["lan"], "access": ["github:501"]}
  }
}`
	cfg := &Config{}
	if err := buildFixture(cfg, []byte(d), nil, Facts{}); err != nil {
		t.Fatal(err)
	}
	if len(cfg.Hosts) != 3 || len(cfg.Profiles) != 4 || len(cfg.Scopes) != 2 {
		t.Errorf("hosts %d, profiles %d, scopes %d; want 3, 4 and 2", len(cfg.Hosts), len(cfg.Profiles), len(cfg.Scopes))
	}
}

// A rule between settings reads only settings that stand: the rules run on
// a document every setting of which its own rule took, so a refused or
// missing setting is refused once, at its own path, and no rule derives a
// second refusal from it.
func TestARuleBetweenSettingsReadsNoRefusedSetting(t *testing.T) {
	t.Parallel()
	const host = `"hosts": {"default": {}}`
	const (
		notBool     = "want true or false"
		profileRule = "want a lowercase DNS label: letters, digits and dashes, at most 32, not starting or ending with a dash"
	)
	for _, tc := range []struct {
		name, doc string
		section   bool
		want      []fieldRefusal
	}{
		{
			"a repository's default naming a refused profile",
			object(host, `"profiles": {"p": {}, "`+canary+`_P": {}}`, `"repositories": {"github:501": {"default_profile": "`+canary+`_P", "write_variable": false}}`),
			false,
			[]fieldRefusal{
				{"repositories[github:501].default_profile", errcode.FieldPattern, profileRule, nil},
				{profilesTable, errcode.FieldPattern, profileRule, nil},
			},
		},
		{
			"a missing docker", object(host, jsonProfile(`"docker": null`)),
			false,
			[]fieldRefusal{{"profiles[p].docker", errcode.FieldRequired, "required", nil}},
		},
		{
			"a refused read_only under a writable bind's ancestor",
			object(host, jsonProfile(`"mounts": [{"bind": "/srv", "target": "/s", "read_only": "no"}, {"bind": "/srv/data", "target": "/d", "read_only": true}]`)),
			false,
			[]fieldRefusal{{"profiles[p].mounts[0].read_only", errcode.FieldMalformed, notBool, nil}},
		},
		{
			"the profile's own rules over a refused setting",
			object(host, jsonProfile(`"runner_image": "docker", "privileged": "no"`)),
			false,
			[]fieldRefusal{{"profiles[p].privileged", errcode.FieldMalformed, notBool, nil}},
		},
		{
			"a section's capacity", `{"hosts": {"nas": {"capacity": {"cpus": "lots", "memory": "4GiB"}}}}`,
			true,
			[]fieldRefusal{{"hosts[nas].capacity", errcode.FieldUnknown, "refused: capacity is the pool's setting, never part of a host's section", nil}},
		},
		{
			"a section's accepting", `{"hosts": {"nas": {"accepting": "no"}}}`,
			true,
			[]fieldRefusal{{"hosts[nas].accepting", errcode.FieldUnknown, "refused: a drain is the pool's setting, never part of a host's section", nil}},
		},
		{
			"a section profile's own rules over a refused setting", `{"hosts": {"nas": {}}, "profiles": {"p": {"runner_image": "docker", "privileged": "no"}}}`,
			true,
			[]fieldRefusal{{"profiles[p].privileged", errcode.FieldMalformed, notBool, nil}},
		},
		{
			"memory plus swap beside a refused setting",
			object(`"hosts": {"default": {"capacity": {"cpus": 16, "memory": "8388607TiB"}}}`, `"history": {"runs": "oops"}`, jsonProfile(`"memory": "8388607TiB", "swap": "1TiB"`)),
			false,
			[]fieldRefusal{{"history.runs", errcode.FieldMalformed, "want whole days from 7d to 400d", nil}},
		},
		{
			"a section profile's own rules once every setting stands", `{"hosts": {"nas": {}}, "profiles": {"p": {"runner_image": "docker"}}}`,
			true,
			[]fieldRefusal{
				{"profiles[p].allow_privilege_escalation", errcode.FieldMalformed, "runner_image: docker needs allow_privilege_escalation: true, because dockerd starts through sudo", nil},
				{"profiles[p].privileged", errcode.FieldMalformed, "runner_image: docker needs privileged: true, because a job's own daemon needs it, so it runs only on an open host", nil},
			},
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			var err error
			if tc.section {
				_, err = sectionFixture(nasSelf(), []byte(tc.doc))
			} else {
				err = buildFixture(&Config{}, []byte(tc.doc), nil, Facts{})
			}
			for _, e := range paths(t, err) {
				noCanary(t, "the path", e)
			}
			wantRefusals(t, err, tc.want...)
		})
	}
}
