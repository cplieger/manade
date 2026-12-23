package config

import (
	"errors"
	"net/netip"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/cplieger/go/errcode"
)

// A member the document leaves unset reads as unset, and a scope as its
// target with its own defaults.
func TestBuildLeavesUnsetMembersUnset(t *testing.T) {
	cfg := mustBuildJSON(t, &Config{}, object(jsonScopes, jsonHost, jsonProfile("")))
	t.Run("subnetPickedByTheHost", func(t *testing.T) {
		if s := host(t, cfg, "default").Subnet; s.IsValid() {
			t.Errorf("subnet = %v, want none", s)
		}
	})
	t.Run("scope", func(t *testing.T) {
		want := Scope{Key: "acme/app", Owner: "acme", Repo: "app", DefaultProfile: "p", Kind: ScopeRepo, path: "scopes[0]"}
		if len(cfg.Scopes) != 1 || cfg.Scopes[0] != want {
			t.Errorf("scopes = %+v, want %+v", cfg.Scopes, want)
		}
	})
}

func TestParsePoolName(t *testing.T) {
	cfg, err := parseFixture([]byte(object(jsonScopes, jsonHost, jsonProfile(""), `"pool": {"name": "ci-2"}`)), nil, Facts{})
	if err != nil {
		t.Fatal(err)
	}
	if cfg.PoolName != "ci-2" {
		t.Errorf("pool.name = %q, want ci-2", cfg.PoolName)
	}
}

func TestParseHistorySettings(t *testing.T) {
	cfg, err := parseFixture([]byte(object(jsonScopes, jsonHost, jsonProfile(""),
		`"history": {"runs": "400d", "evidence": "1d"}`)), nil, Facts{})
	if err != nil {
		t.Fatal(err)
	}
	if want := (History{Runs: 400 * 24 * time.Hour, Evidence: 24 * time.Hour}); cfg.History != want {
		t.Errorf("history = %+v, want %+v", cfg.History, want)
	}
}

// GitHub holds a variable's name in upper case and matches it in any case,
// so the model holds the name as GitHub does, whatever case the document
// writes it in.
func TestParseRunnerVariable(t *testing.T) {
	cfg, err := parseFixture([]byte(object(jsonScopes, jsonHost, jsonProfile(""), `"pool": {"runner_variable": "_CI_size2"}`)), nil, Facts{})
	if err != nil {
		t.Fatal(err)
	}
	if cfg.RunnerVariable != "_CI_SIZE2" {
		t.Errorf("pool.runner_variable = %q, want _CI_SIZE2", cfg.RunnerVariable)
	}
}

// Parse answers no model with its refusal.
func TestParseRefusal(t *testing.T) {
	cfg, err := parseFixture([]byte(`{"pool": {"name": ""}, "queue": {"head_reserve_after": "0s"}}`), nil, Facts{})
	if cfg != nil {
		t.Errorf("Parse = %+v, want no model", cfg)
	}
	wantErr(t, err, "queue.head_reserve_after")
}

// The control plane's document may leave a host's budget unset: a host
// with none builds with a zero budget.
func TestBuildHostWithoutCapacity(t *testing.T) {
	cfg := mustBuildJSON(t, &Config{}, object(jsonScopes, `"hosts": {"default": {}}`, jsonProfile("")))
	if c := host(t, cfg, "default").Capacity; c != (Capacity{}) {
		t.Errorf("capacity = %+v, want none", c)
	}
}

// A document with no scope is a first run's: nothing is served yet.
func TestBuildWithoutScopes(t *testing.T) {
	cfg := mustBuildJSON(t, &Config{}, `{"hosts": {"default": {}}, "profiles": {"default": {}}}`)
	if len(cfg.Scopes) != 0 || profile(t, cfg, "default") == nil {
		t.Errorf("scopes = %+v, want none", cfg.Scopes)
	}
}

func TestBuildHosts(t *testing.T) {
	const d = `{
		"images": {"refresh": "2h"},
		"scopes": [{"repo": "acme/app", "default_profile": "p"}],
		"hosts": {
			"default": {
				"capacity": {"cpus": 8, "memory": "24GiB", "disk": "100GiB", "max_runners": 6},
				"images": {"refresh": "30m"}
			},
			"nas": {
				"capacity": {"cpus": 2, "memory": "3GiB"},
				"dns": ["10.0.0.53", "2001:db8::53"],
				"network": {"subnet": "10.200.0.0/24"},
				"egress": {
					"ipv6": true,
					"block6": ["2001:db8:1::/48"],
					"allow": [
						{"to": "10.0.0.50", "ports": [5432]},
						{"to": "192.168.2.0/24", "ports": ["8000-8100", 9000], "protocol": "both"},
						{"to": "fd00::1", "ports": [53], "protocol": "udp"}
					]
				}
			},
			"lan": {"capacity": {"cpus": 1.5, "memory": "512MiB"}, "egress": {"open": true}}
		},
		"profiles": {"p": {"hosts": ["nas", "default"], "access": ["github:501"], "cpus": 1, "memory": "512MiB"}}
	}`
	cfg := mustBuildJSON(t, &Config{}, d)
	t.Run("sortedByName", func(t *testing.T) {
		var names []string
		for _, h := range cfg.Hosts {
			names = append(names, h.Name)
		}
		if !slices.Equal(names, []string{"default", "lan", "nas"}) {
			t.Errorf("hosts = %v", names)
		}
	})
	t.Run("default", func(t *testing.T) {
		h := host(t, cfg, "default")
		if h.Capacity != (Capacity{MilliCPUs: 8000, Memory: 24 << 30, Disk: 100 << 30, MaxRunners: 6}) {
			t.Errorf("capacity = %+v", h.Capacity)
		}
		if h.ImageRefresh != 30*time.Minute {
			t.Errorf("images.refresh = %v, want its own 30m", h.ImageRefresh)
		}
	})
	t.Run("nas", func(t *testing.T) {
		h := host(t, cfg, "nas")
		if h.ImageRefresh != 2*time.Hour {
			t.Errorf("images.refresh = %v, want the top level's 2h", h.ImageRefresh)
		}
		if want := []netip.Addr{netip.MustParseAddr("10.0.0.53"), netip.MustParseAddr("2001:db8::53")}; !slices.Equal(h.DNS, want) {
			t.Errorf("dns = %v", h.DNS)
		}
		if h.Subnet != netip.MustParsePrefix("10.200.0.0/24") {
			t.Errorf("subnet = %v", h.Subnet)
		}
	})
	t.Run("nasEgress", func(t *testing.T) {
		e := host(t, cfg, "nas").Egress
		if !e.Internet || !e.IPv6 || e.Open {
			t.Errorf("egress = %+v", e)
		}
		if !slices.Equal(e.Block6, []netip.Prefix{netip.MustParsePrefix("2001:db8:1::/48")}) {
			t.Errorf("block6 = %v", e.Block6)
		}
		want := []Allow{
			{To: netip.MustParsePrefix("10.0.0.50/32"), Ports: []PortRange{{5432, 5432}}, Protocol: ProtocolTCP},
			{To: netip.MustParsePrefix("192.168.2.0/24"), Ports: []PortRange{{8000, 8100}, {9000, 9000}}, Protocol: ProtocolBoth},
			{To: netip.MustParsePrefix("fd00::1/128"), Ports: []PortRange{{53, 53}}, Protocol: ProtocolUDP},
		}
		if !slices.EqualFunc(e.Allow, want, func(a, b Allow) bool {
			return a.To == b.To && a.Protocol == b.Protocol && slices.Equal(a.Ports, b.Ports)
		}) {
			t.Errorf("allow = %+v\nwant %+v", e.Allow, want)
		}
	})
	t.Run("lan", func(t *testing.T) {
		h := host(t, cfg, "lan")
		if h.Capacity.MilliCPUs != 1500 || !h.Egress.Open {
			t.Errorf("lan = %+v", h)
		}
	})
	t.Run("profileHostsInOrder", func(t *testing.T) {
		if got := profile(t, cfg, "p").Hosts; !slices.Equal(got, []string{"nas", "default"}) {
			t.Errorf("hosts = %v", got)
		}
	})
}

// onHosts is a document with the hosts members hosts and profile p on the
// hosts names lists.
func onHosts(hosts, names string) string {
	return object(jsonScopes, `"hosts": {`+hosts+`}`,
		`"profiles": {"p": {"hosts": [`+names+`], "access": ["github:501"], "cpus": 1, "memory": "512MiB"}}`)
}

func TestParseHostAddress(t *testing.T) {
	cfg, err := parseFixture([]byte(object(jsonScopes, jsonHost, jsonProfile(""), `"pool": {"host_address": "192.168.1.77:7464"}`)), nil, Facts{})
	if err != nil {
		t.Fatal(err)
	}
	if cfg.HostAddress != "192.168.1.77:7464" {
		t.Errorf("pool.host_address = %q, want 192.168.1.77:7464", cfg.HostAddress)
	}
}

func TestBuildRefusals(t *testing.T) {
	hosted := func(section string) string {
		return onHosts(`"h": {"capacity": {"cpus": 1, "memory": "1GiB"}, `+section+`}`, `"h"`)
	}
	withMember := func(member string) string { return object(jsonScopes, jsonHost, jsonProfile(""), member) }
	scoped := func(rows string) string { return object(`"scopes": [`+rows+`]`, jsonHost, jsonProfile("")) }
	profiled := func(body string) string { return object(jsonScopes, jsonHost, jsonProfile(body)) }
	capacity := func(c string) string { return onHosts(`"h": {"capacity": {`+c+`}}`, `"h"`) }
	tests := []struct {
		name, doc string
		want      []string
	}{
		{"unknownTopLevel", withMember(`"orchestrator": "x"`), []string{"the document holds an unknown key"}},
		{"poolNameLong", withMember(`"pool": {"name": "a-fifteen-chars"}`), []string{"pool.name: want 1 to 14 lowercase letters"}},
		{"poolNameUpper", withMember(`"pool": {"name": "Manade"}`), []string{"pool.name: want 1 to 14 lowercase letters"}},
		{"poolNameDigitFirst", withMember(`"pool": {"name": "1pool"}`), []string{"pool.name: want 1 to 14 lowercase letters"}},
		{"runnerVariableDigitFirst", withMember(`"pool": {"runner_variable": "2RUNNER"}`), []string{"pool.runner_variable: want letters, digits or underscores"}},
		{"runnerVariableDash", withMember(`"pool": {"runner_variable": "MANADE-RUNNER"}`), []string{"pool.runner_variable: want letters, digits or underscores"}},
		{"runnerVariableGitHub", withMember(`"pool": {"runner_variable": "github_runner"}`), []string{"pool.runner_variable: want letters, digits or underscores"}},
		{"runnerVariableNotASCII", withMember(`"pool": {"runner_variable": "runner\u0131"}`), []string{"pool.runner_variable: want letters, digits or underscores"}},
		{"hostAddressName", withMember(`"pool": {"host_address": "cp.example:7464"}`), []string{"pool.host_address: want ip:port"}},
		{"hostAddressWildcard4", withMember(`"pool": {"host_address": "0.0.0.0:7464"}`), []string{"pool.host_address: want the control plane's own IP"}},
		{"hostAddressWildcard6", withMember(`"pool": {"host_address": "[::]:7464"}`), []string{"pool.host_address: want the control plane's own IP"}},
		{"runsBelow", withMember(`"history": {"runs": "6d"}`), []string{"history.runs: want whole days from 7d to 400d"}},
		{"runsAbove", withMember(`"history": {"runs": "401d"}`), []string{"history.runs: want whole days from 7d to 400d"}},
		{"runsHours", withMember(`"history": {"runs": "2160h"}`), []string{"history.runs: want whole days"}},
		{"runsSigned", withMember(`"history": {"runs": "+90d"}`), []string{"history.runs: want whole days"}},
		{"runsBare", withMember(`"history": {"runs": 90}`), []string{"history.runs: want whole days"}},
		{"evidenceBelow", withMember(`"history": {"evidence": "0d"}`), []string{"history.evidence: want whole days from 1d to 30d"}},
		{"evidenceAbove", withMember(`"history": {"evidence": "31d"}`), []string{"history.evidence: want whole days from 1d to 30d"}},
		{"historyUnknown", withMember(`"history": {"blobs": "7d"}`), []string{"history: holds an unknown key"}},
		{"poolUnknown", withMember(`"pool": {"owner": "x"}`), []string{"pool: holds an unknown key"}},
		{"topLevelCapacity", withMember(`"capacity": {"cpus": 1, "memory": "1GiB"}`), []string{"the document holds an unknown key"}},
		{"address", hosted(`"address": "https://nas:7464"`), []string{"hosts[h].address: refused: hosts dial the control plane"}},
		{"registryAuth", hosted(`"registry_auth": "/auth.json"`), []string{"hosts[h].registry_auth: refused: set MANADE_REGISTRY_AUTH or MANADE_REGISTRY_AUTH_FILE"}},
		{"ipv6Echo", hosted(`"egress": {"ipv6": true, "ipv6_echo": "https://echo.example"}`), []string{"hosts[h].egress.ipv6_echo: refused: set MANADE_IPV6_ECHO"}},
		{"scopeNoTarget", scoped(`{"runner_group": "g", "default_profile": "p"}`), []string{"scopes[0]: set exactly one of repo, org or enterprise"}},
		{"scopeTwoTargets", scoped(`{"repo": "acme/app", "org": "acme", "default_profile": "p"}`), []string{"scopes[0]: set exactly one"}},
		{"scopeRepoShape", scoped(`{"repo": "acme", "default_profile": "p"}`), []string{"scopes[0].repo: want owner/name"}},
		{"scopeOrgShape", scoped(`{"org": "-acme", "default_profile": "p"}`), []string{"scopes[0].org: want an organization name"}},
		{"scopeEnterpriseShape", scoped(`{"enterprise": "a_b", "default_profile": "p"}`), []string{"scopes[0].enterprise: want an enterprise slug"}},
		{"scopeRepeated", scoped(`{"repo": "acme/app", "default_profile": "p"}, {"repo": "ACME/app", "default_profile": "p"}`), []string{"scopes[1]: repeats an earlier scope"}},
		{"scopeInstallation", scoped(`{"repo": "acme/app", "default_profile": "p", "installation_id": 0}`), []string{"scopes[0].installation_id: want a whole number from 1"}},
		{"scopeState", scoped(`{"repo": "acme/app", "default_profile": "p", "state": "paused"}`), []string{"scopes[0].state: want one of served, stopping"}},
		{"scopeDefaultName", scoped(`{"repo": "acme/app", "default_profile": "Big"}`), []string{"scopes[0].default_profile: want a lowercase DNS label"}},
		{"topLevelNetwork", withMember(`"network": {"subnet": "10.0.0.0/24"}`), []string{"the document holds an unknown key"}},
		{"profileNetwork", profiled(`"network": "host"`), []string{"profiles[p]: holds an unknown key"}},
		{"bridgeSubnet", hosted(`"network": {"bridge_subnet": "172.30.1.0/24"}`), []string{"hosts[h].network: holds an unknown key"}},
		{"noProfiles", object(jsonScopes, jsonHost), []string{"profiles: define at least one profile"}},
		{"hostMemoryMissing", capacity(`"cpus": 1`), []string{"hosts[h].capacity.memory: required"}},
		{"hostCPUsMissing", capacity(`"memory": "1GiB"`), []string{"hosts[h].capacity.cpus: required"}},
		{"hostMemoryBad", capacity(`"cpus": 1, "memory": "1G"`), []string{"hosts[h].capacity.memory: want a whole number with a unit"}},
		{"hostDiskBad", capacity(`"cpus": 1, "memory": "1GiB", "disk": 0`), []string{"hosts[h].capacity.disk: want more than 0"}},
		{"hostMaxRunnersBad", capacity(`"cpus": 1, "memory": "1GiB", "max_runners": 0`), []string{"hosts[h].capacity.max_runners: want a whole number from 1"}},
		{"dnsEmpty", hosted(`"dns": []`), []string{"hosts[h].dns: list at least one resolver"}},
		{"dnsLoopback", hosted(`"dns": ["127.0.0.1"]`), []string{"hosts[h].dns[0]: want a unicast resolver"}},
		{"dnsLinkLocal", hosted(`"dns": ["1.1.1.1", "fe80::1"]`), []string{"hosts[h].dns[1]: want a unicast resolver"}},
		{"dnsName", hosted(`"dns": ["one.one.one.one"]`), []string{"hosts[h].dns[0]"}},
		{"subnetPublic", hosted(`"network": {"subnet": "8.8.0.0/16"}`), []string{"hosts[h].network.subnet: want a private IPv4 subnet"}},
		{"subnetNarrow", hosted(`"network": {"subnet": "10.0.0.0/29"}`), []string{"hosts[h].network.subnet"}},
		{"subnetUnmasked", hosted(`"network": {"subnet": "10.0.0.1/24"}`), []string{"hosts[h].network.subnet"}},
		{"subnetIPv6", hosted(`"network": {"subnet": "fd00::/64"}`), []string{"hosts[h].network.subnet"}},
		{"topRefreshShort", withMember(`"images": {"refresh": "5m"}`), []string{"images.refresh: want at least 10m"}},
		{"hostRefreshBad", hosted(`"images": {"refresh": "soon"}`), []string{"hosts[h].images.refresh: want a positive duration"}},
		{"internetBad", hosted(`"egress": {"internet": "yes"}`), []string{"hosts[h].egress.internet: want true or false"}},
		{"openBad", hosted(`"egress": {"open": 1}`), []string{"hosts[h].egress.open: want true or false"}},
		{"ipv6Bad", hosted(`"egress": {"ipv6": "on"}`), []string{"hosts[h].egress.ipv6: want true or false"}},
		{"block6IPv4", hosted(`"egress": {"ipv6": true, "block6": ["10.0.0.0/8"]}`), []string{"hosts[h].egress.block6[0]: want an IPv6 prefix"}},
		{"block6Unmasked", hosted(`"egress": {"ipv6": true, "block6": ["2001:db8::1/48"]}`), []string{"hosts[h].egress.block6[0]"}},
		{"allowNoTo", hosted(`"egress": {"allow": [{"ports": [1]}]}`), []string{"hosts[h].egress.allow[0].to: required"}},
		{"allowToName", hosted(`"egress": {"allow": [{"to": "db.lan", "ports": [1]}]}`), []string{"hosts[h].egress.allow[0].to: want an IP address or a prefix"}},
		{"allowNoPorts", hosted(`"egress": {"allow": [{"to": "10.0.0.1"}]}`), []string{"hosts[h].egress.allow[0].ports: required"}},
		{"allowPortZero", hosted(`"egress": {"allow": [{"to": "10.0.0.1", "ports": [0]}]}`), []string{"hosts[h].egress.allow[0].ports[0]: want a port"}},
		{"allowPortHigh", hosted(`"egress": {"allow": [{"to": "10.0.0.1", "ports": [1, 65536]}]}`), []string{"hosts[h].egress.allow[0].ports[1]"}},
		{"allowRangeBackwards", hosted(`"egress": {"allow": [{"to": "10.0.0.1", "ports": ["9-8"]}]}`), []string{"hosts[h].egress.allow[0].ports[0]"}},
		{"allowProtocol", hosted(`"egress": {"allow": [{"to": "10.0.0.1", "ports": [1], "protocol": "icmp"}]}`), []string{"hosts[h].egress.allow[0].protocol: want tcp, udp or both"}},
		{"headReserveBad", withMember(`"queue": {"head_reserve_after": "0s"}`), []string{"queue.head_reserve_after"}},
		{"profileHostsEmpty", profiled(`"hosts": []`), []string{"profiles[p].hosts: list at least one host"}},
		{"profileHostsRepeat", profiled(`"hosts": ["default", "default"]`), []string{"profiles[p].hosts[1]: repeats an earlier host"}},
		{"profileHostsBadName", profiled(`"hosts": ["Default"]`), []string{"profiles[p].hosts[0]: want a lowercase DNS label"}},
		{"profileRuntime", profiled(`"runtime": "sysbox-runc"`), []string{"profiles[p].runtime: want one of runc"}},
		{"dockerImageUnprivileged", profiled(`"runner_image": "docker", "allow_privilege_escalation": true, "capabilities": "docker-default", "access": ["github:501"]`), []string{"profiles[p].privileged: runner_image: docker needs privileged: true"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			wantErr(t, buildFixture(&Config{}, []byte(tt.doc), nil, Facts{}), tt.want...)
		})
	}
}

func TestHostNames(t *testing.T) {
	tests := []struct {
		name string
		ok   bool
	}{
		{"default", true},
		{"nas-2", true},
		{"a", true},
		{strings.Repeat("a", 63), true},
		{strings.Repeat("a", 64), false},
		{"10.0.0.1", false},
		{"[::1]", false},
		{"a/b", false},
		{"..", false},
		{"Nas", false},
		{"-nas", false},
		{"nas-", false},
		{"nas_2", false},
		{"ca", true},
		{"orchestrator", true},
	}
	for _, tt := range tests {
		t.Run(strings.NewReplacer("/", "slash", ".", "dot").Replace(tt.name), func(t *testing.T) {
			d := onHosts(`"`+tt.name+`": {"capacity": {"cpus": 1, "memory": "1GiB"}}`, `"default"`)
			err := buildFixture(&Config{}, []byte(d), nil, Facts{})
			refused := err != nil && strings.Contains(refusalText(err), "want a lowercase DNS label")
			if refused == tt.ok {
				t.Errorf("host %q: err = %v, want accepted %v", tt.name, err, tt.ok)
			}
		})
	}
}

// A key its table refuses is refused at the table, and nothing under it is
// checked: no path names that entry, so a refusal under it would name a
// setting the table does not hold. A host's section takes only that host's
// name under hosts. The table's minimum counts the keys it takes.
func TestARefusedTableKeyIsRefusedAtItsTable(t *testing.T) {
	t.Parallel()
	const (
		anotherHost = "a section holds only this host's settings, named by its MANADE_HOST"
		hostRule    = "want a lowercase DNS label: letters, digits and dashes, at most 63, not starting or ending with a dash"
		profileRule = "want a lowercase DNS label: letters, digits and dashes, at most 32, not starting or ending with a dash"
	)
	const host, profile = `"default": {}`, `"p": {}`
	for _, tc := range []struct {
		name, doc    string
		section, raw bool
		want         []fieldRefusal
	}{
		{
			"host", object(`"hosts": {`+host+`, "`+canary+`_h": {"dns": ["x"]}}`, `"profiles": {`+profile+`}`),
			false, false,
			[]fieldRefusal{{hostsTable, errcode.FieldPattern, hostRule, nil}},
		},
		{
			"profile", object(`"hosts": {`+host+`}`, `"profiles": {`+profile+`, "`+canary+`_p": {"cpus": "x"}}`),
			false, false,
			[]fieldRefusal{{profilesTable, errcode.FieldPattern, profileRule, nil}},
		},
		{
			"the only profile", object(`"hosts": {`+host+`}`, `"profiles": {"`+canary+`_p": {}}`),
			false, false,
			[]fieldRefusal{{profilesTable, errcode.FieldPattern, profileRule, nil}, {profilesTable, errcode.FieldRange, "define at least one profile", &errcode.Range{Min: new(int64(1)), Of: errcode.RangeItems}}},
		},
		{
			"repository", object(`"hosts": {`+host+`}`, `"profiles": {`+profile+`}`, `"repositories": {"`+canary+`": {"default_profile": "x_"}}`),
			false, false,
			[]fieldRefusal{{repositoriesTable, errcode.FieldPattern, "want a repository identity such as github:583231", nil}},
		},
		{
			"section profile", `{"hosts": {"nas": {}}, "profiles": {"` + canary + `_p": {"hosts": []}}}`,
			true, false,
			[]fieldRefusal{{profilesTable, errcode.FieldPattern, profileRule, nil}},
		},
		{
			"section host", `{"hosts": {"nas": {}, "lan": {"dns": ["x"]}}}`,
			true, false,
			[]fieldRefusal{{hostsTable, errcode.FieldUnknown, anotherHost, nil}},
		},
		{
			"host above a value of another kind", `{"hosts": {"` + canary + `_h": {"dns": [5]}}}`,
			false, true,
			[]fieldRefusal{{hostsTable, errcode.FieldPattern, hostRule, nil}},
		},
		{
			"section host above a value of another kind", `{"hosts": {"` + canary + `_h": {"dns": [5]}}}`,
			true, true,
			[]fieldRefusal{{hostsTable, errcode.FieldUnknown, anotherHost, nil}},
		},
		{
			"section's other host above a value of another kind", `{"hosts": {"nas": {}, "lan": {"dns": [5]}}}`,
			true, true,
			[]fieldRefusal{{hostsTable, errcode.FieldUnknown, anotherHost, nil}},
		},
		{
			"section's other host above an unknown key", `{"hosts": {"nas": {}, "lan": {"` + canary + `": 1}}}`,
			true, true,
			[]fieldRefusal{{hostsTable, errcode.FieldUnknown, anotherHost, nil}},
		},
		{
			"section with no own host", `{"hosts": {}}`,
			true, false,
			[]fieldRefusal{{"hosts[nas]", errcode.FieldRequired, "required", nil}},
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			var err error
			switch {
			case tc.section && tc.raw:
				_, err = ParseSection(nasSelf(), []byte(tc.doc))
			case tc.section:
				_, err = sectionFixture(nasSelf(), []byte(tc.doc))
			case tc.raw:
				err = parseInto(&Config{}, []byte(tc.doc), nil, Facts{})
			default:
				err = buildFixture(&Config{}, []byte(tc.doc), nil, Facts{})
			}
			for _, e := range paths(t, err) {
				noCanary(t, "the path", e)
			}
			wantRefusals(t, err, tc.want...)
		})
	}
}

// One rule refusing two keys of a table, or one setting twice, answers one
// refusal; refusals at one path that differ in code or wording stay apart.
func TestEachDistinctRefusalIsAnsweredOnce(t *testing.T) {
	t.Parallel()
	const (
		anotherHost = "a section holds only this host's settings, named by its MANADE_HOST"
		hostRule    = "want a lowercase DNS label: letters, digits and dashes, at most 63, not starting or ending with a dash"
		profileRule = "want a lowercase DNS label: letters, digits and dashes, at most 32, not starting or ending with a dash"
	)
	for _, tc := range []struct {
		name, doc string
		section   bool
		want      []fieldRefusal
	}{
		{
			"two host keys one rule refuses", object(`"hosts": {"default": {}, "`+canary+`_h": {}, "`+canary+`_i": {}}`, `"profiles": {"p": {}}`),
			false,
			[]fieldRefusal{{hostsTable, errcode.FieldPattern, hostRule, nil}},
		},
		{
			"a section's two other hosts", `{"hosts": {"nas": {}, "lan": {}, "lab": {}}}`,
			true,
			[]fieldRefusal{{hostsTable, errcode.FieldUnknown, anotherHost, nil}},
		},
		{
			"a subnet holding two of the host's resolvers",
			object(`"hosts": {"default": {"dns": ["10.20.0.53", "10.20.0.54"], "network": {"subnet": "10.20.0.0/24"}}}`, `"profiles": {"p": {}}`),
			false,
			[]fieldRefusal{{"hosts[default].network.subnet", errcode.FieldMalformed, "contains one of this host's dns resolvers: the job network would capture the host's own lookups", nil}},
		},
		{
			"three repository keys refused two ways", object(`"hosts": {"default": {}}`, `"profiles": {"p": {}}`, `"repositories": {"gitlab:3": {}, "gitlab:4": {}, "`+canary+`": {}}`),
			false,
			[]fieldRefusal{
				{repositoriesTable, errcode.FieldPattern, "want a repository identity such as github:583231", nil},
				{repositoriesTable, "forge_unknown", "names a forge this build does not serve", nil},
			},
		},
		{
			"two refusals at one table that differ", object(`"hosts": {"default": {}}`, `"profiles": {"`+canary+`_p": {}, "`+canary+`_q": {}}`),
			false,
			[]fieldRefusal{{profilesTable, errcode.FieldPattern, profileRule, nil}, {profilesTable, errcode.FieldRange, "define at least one profile", &errcode.Range{Min: new(int64(1)), Of: errcode.RangeItems}}},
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

// A value the document cannot decode is refused at its path, as the one
// refusal the decode answers.
func TestDecodeRefusals(t *testing.T) {
	for _, tc := range []struct{ name, doc, path, want string }{
		{"notObject", `[1]`, documentPath, "want an object"},
		{"syntax", `{"hosts": `, "hosts", "want one JSON object"},
		{"trailing", `{} {}`, documentPath, "want one JSON object"},
		{"duplicateKey", `{"queue": {}, "queue": {}}`, documentPath, "repeats a key"},
		{"unknownHostKey", `{"hosts": {"nas": {"cpus": 2}}}`, "hosts[nas]", "holds an unknown key"},
		{"numericHostName", `{"hosts": {"10": {"x": 1}}}`, "hosts[10]", "holds an unknown key"},
		{"listIndex", `{"scopes": [{"repo": "a/b"}, {"x": 1}]}`, "scopes[1]", "holds an unknown key"},
		{"nestedIndex", `{"profiles": {"p": {"tmpfs": [{"path": "/t", "y": 1}]}}}`, "profiles[p].tmpfs[0]", "holds an unknown key"},
		{"listForObject", `{"hosts": []}`, "hosts", "want an object"},
		{"stringForList", `{"hosts": {"nas": {"dns": "1.1.1.1"}}}`, "hosts[nas].dns", "want a list"},
		{"numberForString", `{"profiles": {"p": {"image": 7}}}`, "profiles[p].image", "want a string"},
		{"refusedRepositoryKey", `{"repositories": {"nope": {"default_profile": 5}}}`, "repositories", repositoryIdentityRule},
	} {
		t.Run(tc.name, func(t *testing.T) {
			err := buildFixture(&Config{}, []byte(tc.doc), nil, Facts{})
			var fe FieldErrors
			if !errors.As(err, &fe) || len(fe) != 1 || fe[0].Path != tc.path || !strings.Contains(fe[0].Message, tc.want) {
				t.Errorf("err = %#v, want one refusal at %q holding %q", err, tc.path, tc.want)
			}
		})
	}
	t.Run("objectForScalar", func(t *testing.T) {
		err := buildFixture(&Config{}, []byte(`{"profiles": {"p": {"cpus": {"n": 1}}}}`), nil, Facts{})
		if fe := refusal(t, err, "profiles[p].cpus"); !strings.Contains(fe.Message, "want a string, a number, true or false") {
			t.Errorf("refusal = %+v", fe)
		}
	})
}

// A scalar is read as written, whichever JSON kind carries it.
func TestDecodeScalars(t *testing.T) {
	const d = `{"scopes": [{"repo": "acme/app", "default_profile": "p", "installation_id": 42}],
		"hosts": {"default": {"capacity": {"cpus": 1.5, "memory": "2GiB", "max_runners": "3"}, "egress": {"ipv6": true, "allow": [{"to": "fd00::1", "ports": [53, "8000-8100"]}]}}},
		"profiles": {"p": {"access": ["github:501"], "cpus": "0.5", "memory": "512MiB", "allow_root": false}}}`
	cfg := &Config{}
	if err := buildFixture(cfg, []byte(d), nil, Facts{}); err != nil {
		t.Fatal(err)
	}
	if c := host(t, cfg, "default").Capacity; c != (Capacity{MilliCPUs: 1500, Memory: 2 << 30, MaxRunners: 3}) {
		t.Errorf("capacity = %+v", c)
	}
	if a := host(t, cfg, "default").Egress.Allow; len(a) != 1 || !slices.Equal(a[0].Ports, []PortRange{{53, 53}, {8000, 8100}}) {
		t.Errorf("allow = %+v", a)
	}
	if p := profile(t, cfg, "p"); p.MilliCPUs != 500 || p.AllowRoot {
		t.Errorf("profile = %+v", p)
	}
	if cfg.Scopes[0].InstallationID != 42 {
		t.Errorf("installation_id = %d", cfg.Scopes[0].InstallationID)
	}
}

// Every refusal of one document is reported, each at its own path.
func TestBuildReportsEveryPath(t *testing.T) {
	d := object(jsonScopes, `"hosts": {"default": {"capacity": {"cpus": 0}, "dns": ["127.0.0.1"]}}`, jsonProfile(`"memory": "1MiB", "user": "root"`))
	got := paths(t, buildFixture(&Config{}, []byte(d), nil, Facts{}))
	want := []string{"hosts[default].capacity.cpus", "hosts[default].capacity.memory", "hosts[default].dns[0]", "profiles[p].user", "profiles[p].memory"}
	if !slices.Equal(got, want) {
		t.Errorf("paths = %q, want %q", got, want)
	}
}

// A key reaches the scope its settings entry named: what the pool reads a
// scale set of a scope the settings dropped under.
func TestScopeOfAKeyIsItsParsedScope(t *testing.T) {
	cfg := mustBuildJSON(t, &Config{}, object(
		`"scopes": [{"repo": "acme/app", "default_profile": "p"}, {"org": "acme", "default_profile": "p"}, {"enterprise": "big", "default_profile": "p"}]`,
		jsonHost, jsonProfile(`"scopes": ["acme/app", "acme", "enterprises/big"]`),
	))
	for i := range cfg.Scopes {
		want := cfg.Scopes[i]
		t.Run(strings.ReplaceAll(want.Key, "/", "_"), func(t *testing.T) {
			got := ScopeOf(want.Key)
			if got.Key != want.Key || got.Kind != want.Kind || got.Owner != want.Owner || got.Repo != want.Repo || got.RunnerGroup != want.RunnerGroup {
				t.Errorf("ScopeOf(%q) = %+v, want %+v", want.Key, got, want)
			}
		})
	}
}
