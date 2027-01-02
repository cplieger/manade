package config

import (
	"log/slog"
	"maps"
	"reflect"
	"slices"
	"strings"
	"testing"
)

// ruleCase is one change of valid settings and the findings it gets, none for
// "".
type ruleCase struct {
	change func(h *Host, p *Profile)
	want   string
}

func runRules(t *testing.T, cases map[string]ruleCase) {
	t.Helper()
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			checkFindings(t, Check(changed(tc.change), nil), tc.want)
		})
	}
}

func TestTheDefaultsAndTheFixtureBreakNoRule(t *testing.T) {
	t.Parallel()
	checkFindings(t, Check(Defaults(), nil), "")
	checkFindings(t, Check(valid(), nil), "")
}

func TestRulesOfTheEgress(t *testing.T) {
	t.Parallel()
	const e = "hosts[h].network.egress"
	runRules(t, map[string]ruleCase{
		"open alone":        {func(h *Host, _ *Profile) { h.Egress = Egress{Open: true, Internet: true} }, ""},
		"open, no internet": {func(h *Host, _ *Profile) { h.Egress = Egress{Open: true} }, e + ".internet: beside_open"},
		"open beside allow": {func(h *Host, _ *Profile) {
			h.Egress = Egress{Open: true, Internet: true, Allow: []Allow{open("10.0.0.5", 22, 22)}}
		}, e + ".allow: beside_open"},
		"open beside ipv6": {func(h *Host, _ *Profile) { h.Egress = Egress{Open: true, Internet: true, IPv6: true} }, e + ".ipv6: beside_open"},
		"open beside block6": {func(h *Host, _ *Profile) {
			h.Egress = Egress{Open: true, Internet: true, Block6: pfxs("2001:db8:1::/48")}
		}, e + ".block6: beside_open"},
		"block6 without ipv6":   {func(h *Host, _ *Profile) { h.Egress.Block6 = pfxs("2001:db8:1::/48") }, e + ".block6[0]: needs_ipv6"},
		"block6 with ipv6":      {func(h *Host, _ *Profile) { h.Egress = Egress{IPv6: true, Block6: pfxs("2001:db8:1::/48")} }, ""},
		"block6 of ipv4":        {func(h *Host, _ *Profile) { h.Egress = Egress{IPv6: true, Block6: pfxs("10.0.0.0/8")} }, e + ".block6[0]: pattern"},
		"block6 unmasked":       {func(h *Host, _ *Profile) { h.Egress = Egress{IPv6: true, Block6: pfxs("2001:db8::1/48")} }, e + ".block6[0]: pattern"},
		"allow ipv6 without it": {func(h *Host, _ *Profile) { h.Egress.Allow = []Allow{open("fd00::5", 22, 22)} }, e + ".allow[0].to: needs_ipv6"},
		"allow ipv6": {func(h *Host, _ *Profile) {
			h.Egress = Egress{IPv6: true, Allow: []Allow{open("fd00::/8", 22, 22), open("2001:db8:5::7", 443, 443)}}
		}, ""},
		"allow a public address": {func(h *Host, _ *Profile) { h.Egress.Allow = []Allow{open("10.0.0.5", 22, 22), open("8.8.8.8", 53, 53)} }, e + ".allow[1].to: address_not_private"},
		"allow half private":     {func(h *Host, _ *Profile) { h.Egress.Allow = []Allow{open("172.0.0.0/8", 22, 22)} }, e + ".allow[0].to: address_not_private"},
		"allow link-local ipv6":  {func(h *Host, _ *Profile) { h.Egress = Egress{IPv6: true, Allow: []Allow{open("fe80::1", 22, 22)}} }, e + ".allow[0].to: address_not_private"},
		"allow mapped ipv4": {func(h *Host, _ *Profile) {
			h.Egress = Egress{IPv6: true, Allow: []Allow{open("::ffff:10.0.0.5", 22, 22)}}
		}, e + ".allow[0].to: address_not_private"},
		"allow every private range": {func(h *Host, _ *Profile) {
			h.Egress.Allow = []Allow{open("10.0.0.0/8", 1, 1), open("100.64.0.0/10", 1, 1), open("169.254.169.254", 80, 80), open("172.16.0.0/12", 1, 1), open("192.168.1.0/24", 1, 1)}
		}, ""},
		"allow port null": {func(h *Host, _ *Profile) {
			h.Egress.Allow = []Allow{open("10.0.0.5", 22, 22)}
			h.Egress.Allow[0].Ports = append(h.Egress.Allow[0].Ports, PortRange{})
		}, e + ".allow[0].ports[1]: pattern"},
		"allow nothing at all": {func(h *Host, _ *Profile) { h.Egress.Allow = []Allow{{}} }, e + ".allow[0].ports: required\n" + e + ".allow[0].protocol: enum\n" + e + ".allow[0].to: required"},
	})
}

func TestRulesOfTheResolversAndTheSubnet(t *testing.T) {
	t.Parallel()
	const n = "hosts[h].network"
	runRules(t, map[string]ruleCase{
		"no resolver":         {func(h *Host, _ *Profile) { h.DNS = nil }, n + ".dns: required"},
		"loopback resolver":   {func(h *Host, _ *Profile) { h.DNS = addrs("127.0.0.1") }, n + ".dns[0]: pattern"},
		"link-local resolver": {func(h *Host, _ *Profile) { h.DNS = addrs("1.1.1.1", "fe80::1") }, n + ".dns[1]: pattern"},
		"mapped resolver":     {func(h *Host, _ *Profile) { h.DNS = addrs("::ffff:10.0.0.53") }, n + ".dns[0]: pattern"},
		"multicast resolver":  {func(h *Host, _ *Profile) { h.DNS = addrs("224.0.0.251") }, n + ".dns[0]: pattern"},
		"ipv6 without it":     {func(h *Host, _ *Profile) { h.DNS = addrs("1.1.1.1", "2606:4700:4700::1111") }, n + ".dns[1]: needs_ipv6"},
		"ipv6 with it":        {func(h *Host, _ *Profile) { h.DNS, h.Egress.IPv6 = addrs("2606:4700:4700::1111"), true }, ""},
		"ipv6 on an open host": {func(h *Host, _ *Profile) {
			h.DNS, h.Egress = addrs("2606:4700:4700::1111"), Egress{Open: true, Internet: true}
		}, ""},
		"subnet":                  {func(h *Host, _ *Profile) { h.Subnet = pfx("172.30.0.0/24") }, ""},
		"public subnet":           {func(h *Host, _ *Profile) { h.Subnet = pfx("8.8.0.0/16") }, n + ".subnet: pattern"},
		"narrow subnet":           {func(h *Host, _ *Profile) { h.Subnet = pfx("10.0.0.0/29") }, n + ".subnet: pattern"},
		"wide subnet":             {func(h *Host, _ *Profile) { h.Subnet = pfx("10.0.0.0/7") }, n + ".subnet: pattern"},
		"unmasked subnet":         {func(h *Host, _ *Profile) { h.Subnet = pfx("10.0.0.1/24") }, n + ".subnet: pattern"},
		"ipv6 subnet":             {func(h *Host, _ *Profile) { h.Subnet = pfx("fd00::/64") }, n + ".subnet: pattern"},
		"subnet holds a resolver": {func(h *Host, _ *Profile) { h.DNS, h.Subnet = addrs("1.1.1.1", "10.20.0.53"), pfx("10.20.0.0/24") }, n + ".subnet: subnet_taken"},
		"subnet inside an allow": {func(h *Host, _ *Profile) {
			h.Subnet, h.Egress.Allow = pfx("10.20.5.0/24"), []Allow{open("10.20.0.0/16", 22, 22)}
		}, n + ".subnet: subnet_taken"},
		"subnet around an allow": {func(h *Host, _ *Profile) {
			h.Subnet, h.Egress.Allow = pfx("10.20.0.0/16"), []Allow{open("10.20.5.7", 22, 22)}
		}, n + ".subnet: subnet_taken"},
		"subnet beside both": {func(h *Host, _ *Profile) {
			h.DNS, h.Subnet, h.Egress.Allow = addrs("10.20.1.53"), pfx("10.20.0.0/24"), []Allow{open("10.20.2.0/24", 22, 22)}
		}, ""},
	})
}

func TestRulesOfTheRepositories(t *testing.T) {
	t.Parallel()
	for name, tc := range map[string]struct {
		key  string
		repo Repository
		want string
	}{
		"served by all":      {"github:7", Repository{DefaultProfile: "default"}, ""},
		"listed":             {"github:8", Repository{DefaultProfile: "listed"}, ""},
		"not listed":         {"github:7", Repository{DefaultProfile: "listed"}, "repositories[github:7].default_profile: profile_refuses"},
		"no profile":         {"github:7", Repository{}, "repositories[github:7].default_profile: required"},
		"an unknown profile": {"github:7", Repository{DefaultProfile: "gone"}, "repositories[github:7].default_profile: profile_unknown"},
		"not a number":       {"acme/secret", Repository{DefaultProfile: "default"}, "repositories: pattern"},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			s := Defaults()
			listed := s.Profiles["default"]
			listed.Access = []string{"github:8"}
			s.Profiles["listed"] = listed
			s.Repositories = map[string]Repository{tc.key: tc.repo}
			checkFindings(t, Check(s, nil), tc.want)
		})
	}
}

func TestRulesOfTheAccounts(t *testing.T) {
	t.Parallel()
	for name, tc := range map[string]struct {
		key, profile string
		want         string
	}{
		"served by all":      {"github:7", "default", ""},
		"for some alone":     {"github:7", "listed", "accounts[github:7].default_profile: profile_refuses"},
		"no profile":         {"github:7", "", "accounts[github:7].default_profile: required"},
		"an unknown profile": {"github:7", "gone", "accounts[github:7].default_profile: profile_unknown"},
		"not a number":       {"acme", "default", "accounts: pattern"},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			s := Defaults()
			listed := s.Profiles["default"]
			listed.Access = []string{"github:7"} // a repository with the account's number
			s.Profiles["listed"] = listed
			s.Accounts = map[string]Repository{tc.key: {DefaultProfile: tc.profile}}
			checkFindings(t, Check(s, nil), tc.want)
		})
	}
}

func TestRulesOfThePool(t *testing.T) {
	t.Parallel()
	for name, tc := range map[string]struct {
		change func(*Settings)
		want   string
	}{
		"a name too long":            {func(s *Settings) { s.Pool.Name = "a-fifteen-chars" }, "pool.name: pattern"},
		"a name in upper case":       {func(s *Settings) { s.Pool.Name = "Manade" }, "pool.name: pattern"},
		"a name beginning with one":  {func(s *Settings) { s.Pool.Name = "1pool" }, "pool.name: pattern"},
		"another name":               {func(s *Settings) { s.Pool.Name = "ci-2" }, ""},
		"another variable":           {func(s *Settings) { s.Pool.RunnerVariable = "_CI_size2" }, ""},
		"a variable beginning with":  {func(s *Settings) { s.Pool.RunnerVariable = "2RUNNER" }, "pool.runner_variable: pattern"},
		"a variable with a dash":     {func(s *Settings) { s.Pool.RunnerVariable = "MANADE-RUNNER" }, "pool.runner_variable: pattern"},
		"GitHub's own variable":      {func(s *Settings) { s.Pool.RunnerVariable = "github_runner" }, "pool.runner_variable: pattern"},
		"no log level of ours":       {func(s *Settings) { s.Log.Level = "loud" }, "log.level: enum"},
		"no log format of ours":      {func(s *Settings) { s.Log.Format = "yaml" }, "log.format: enum"},
		"no reserve":                 {func(s *Settings) { s.Pool.HeadReserve = 0 }, "pool.head_reserve_ms: range"},
		"images too often":           {func(s *Settings) { s.Pool.ImageRefresh = 5 * 60 * 1000 }, "pool.image_refresh_ms: range"},
		"runs too short":             {func(s *Settings) { s.History.Runs = 6 }, "history.runs_days: range"},
		"runs too long":              {func(s *Settings) { s.History.Runs = 401 }, "history.runs_days: range"},
		"the ends of the history":    {func(s *Settings) { s.History = History{Runs: 400, Evidence: 1, Journal: 90} }, ""},
		"no evidence":                {func(s *Settings) { s.History.Evidence = 0 }, "history.evidence_days: range"},
		"the journal too long":       {func(s *Settings) { s.History.Journal = 3651 }, "history.journal_days: range"},
		"the journal too short":      {func(s *Settings) { s.History.Journal = 89 }, "history.journal_days: range"},
		"evidence too long":          {func(s *Settings) { s.History.Evidence = 401 }, "history.evidence_days: range"},
		"an address":                 {func(s *Settings) { s.Installation.HostAddress = "192.168.1.77:7464" }, ""},
		"an address by name":         {func(s *Settings) { s.Installation.HostAddress = "cp.example:7464" }, ""},
		"a name with a space":        {func(s *Settings) { s.Installation.HostAddress = "cp example:7464" }, "installation.host_address: pattern"},
		"every address":              {func(s *Settings) { s.Installation.HostAddress = "0.0.0.0:7464" }, "installation.host_address: pattern"},
		"every IPv6 address":         {func(s *Settings) { s.Installation.HostAddress = "[::]:7464" }, "installation.host_address: pattern"},
		"an address without a port":  {func(s *Settings) { s.Installation.HostAddress = "192.168.1.77" }, "installation.host_address: pattern"},
		"an address with port 0":     {func(s *Settings) { s.Installation.HostAddress = "192.168.1.77:0" }, "installation.host_address: pattern"},
		"a socket":                   {func(s *Settings) { s.Installation.HostAddress = "unix:///run/manade/hosts.sock" }, "installation.host_address: pattern"},
		"an allow over the address":  {func(s *Settings) { overTheAddress(s, "10.0.0.50") }, "hosts[h].network.egress.allow[1].to: holds_control_plane"},
		"an allow around it":         {func(s *Settings) { overTheAddress(s, "10.0.0.0/24") }, "hosts[h].network.egress.allow[1].to: holds_control_plane"},
		"an allow beside it":         {func(s *Settings) { overTheAddress(s, "10.0.1.0/24") }, ""},
		"no profile at all":          {func(s *Settings) { s.Profiles = nil }, ""},
		"a host without room":        {func(s *Settings) { h := s.Hosts["h"]; h.Room = nil; s.Hosts["h"] = h }, ""},
		"a profile named with a cap": {func(s *Settings) { s.Profiles["Large"] = s.Profiles["p"] }, "profiles: pattern"},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			s := valid()
			tc.change(s)
			checkFindings(t, Check(s, nil), tc.want)
		})
	}
}

// A log level that another version saved is one that logs.
func TestALogLevelNobodyKnows(t *testing.T) {
	t.Parallel()
	for level, want := range map[LogLevel]slog.Level{"loud": slog.LevelInfo, "": slog.LevelInfo, "debug": slog.LevelDebug, "error": slog.LevelError} {
		if got := level.Slog(); got != want {
			t.Errorf("%q logs from %v on, want %v", level, got, want)
		}
	}
}

// What manade does before anybody has set anything. A shorter history deletes
// what is older.
func TestTheDefaults(t *testing.T) {
	t.Parallel()
	const minute = 60_000
	want := &Settings{
		Pool:    Pool{Name: "manade", RunnerVariable: "MANADE_RUNNER", HeadReserve: 2 * minute, ImageRefresh: 60 * minute},
		History: History{Runs: 90, Evidence: 7, Journal: 400},
		Log:     Log{Level: "info", Format: "json"},
		Hosts:   map[string]Host{"default": {Accepting: true, DNS: addrs("1.1.1.1", "8.8.8.8")}},
		Profiles: map[string]Profile{"default": {
			Access: []string{"*"}, Hosts: []string{"*"},
			Container: Container{Image: "base", MilliCPUs: 2000, Memory: 4294967296, PIDs: 4096, MaxLifetime: 120 * minute, IdleTimeout: 10 * minute},
		}},
	}
	if got := Defaults(); !reflect.DeepEqual(got, want) {
		t.Errorf("the settings before anybody saved any:\n%+v\nwant:\n%+v", got, want)
	}
}

// overTheAddress opens to on host h, whose control plane is at 10.0.0.50.
func overTheAddress(s *Settings, to string) {
	h := s.Hosts["h"]
	h.Egress.Allow = []Allow{open("10.0.0.9", 80, 80), open(to, 445, 445)}
	s.Hosts["h"], s.Installation.HostAddress = h, "10.0.0.50:7464"
}

func TestAHostsName(t *testing.T) {
	t.Parallel()
	for name, ok := range map[string]bool{
		"default": true, "nas-2": true, "a": true, "ca": true, strings.Repeat("a", 63): true,
		strings.Repeat("a", 64): false, "10.0.0.1": false, "::1": false, "a/b": false, "..": false, "Nas": false, "-nas": false, "nas-": false, "nas_2": false,
	} {
		if IsHostName(name) != ok {
			t.Errorf("IsHostName(%q) = %t", name, !ok)
		}
	}
	s := valid()
	s.Hosts["Nas"] = s.Hosts["h"]
	checkFindings(t, Check(s, nil), "hosts: pattern")
	if c := s.Config(nil, nil); len(c.Hosts) != 1 || c.Hosts[0].Name != "h" {
		t.Errorf("hosts = %+v, want h alone", c.Hosts)
	}
}

func TestRulesOfTheRoom(t *testing.T) {
	t.Parallel()
	const r, c = "hosts[h].room", "profiles[p].container"
	runRules(t, map[string]ruleCase{
		"no processors":         {func(h *Host, _ *Profile) { h.Room.MilliCPUs = 0 }, r + ".milli_cpus: range"},
		"no memory":             {func(h *Host, _ *Profile) { h.Room.Memory = 0 }, r + ".memory_bytes: range"},
		"a negative disk":       {func(h *Host, _ *Profile) { h.Room.Disk = -1 }, r + ".disk_bytes: range"},
		"too many runners":      {func(h *Host, _ *Profile) { h.Room.MaxRunners = 10001 }, r + ".max_runners: range"},
		"a job with more cpus":  {func(_ *Host, p *Profile) { p.MilliCPUs = 5000 }, c + ".milli_cpus: over_room"},
		"a job with more":       {func(_ *Host, p *Profile) { p.Memory = 9 << 30 }, c + ".memory_bytes: over_room"},
		"a job with more disk":  {func(h *Host, p *Profile) { h.Room.Disk, p.Disk = 10<<30, 11<<30 }, c + ".disk_bytes: over_room"},
		"a disk with no limit":  {func(_ *Host, p *Profile) { p.Disk = 11 << 30 }, ""},
		"a job as large":        {func(_ *Host, p *Profile) { p.MilliCPUs, p.Memory = 4000, 8<<30 }, ""},
		"no room set":           {func(h *Host, p *Profile) { h.Room, p.MilliCPUs, p.Memory = nil, 64000, 1<<40 }, ""},
		"one of two is smaller": {func(h *Host, p *Profile) { p.MilliCPUs = 4000; h.Room.MilliCPUs = 2000 }, c + ".milli_cpus: over_room"},
	})
}

func TestRulesOfTheHostList(t *testing.T) {
	t.Parallel()
	runRules(t, map[string]ruleCase{
		"none":                 {func(_ *Host, p *Profile) { p.Hosts = nil }, "profiles[p].hosts: required"},
		"unknown":              {func(_ *Host, p *Profile) { p.Hosts = []string{"h", "nas"} }, "profiles[p].hosts[1]: host_unknown"},
		"named twice":          {func(_ *Host, p *Profile) { p.Hosts = []string{"h", "h"} }, "profiles[p].hosts[1]: duplicate"},
		"every one":            {func(_ *Host, p *Profile) { p.Hosts = []string{"*"} }, ""},
		"every one and one":    {func(_ *Host, p *Profile) { p.Hosts = []string{"h", "*"} }, "profiles[p].hosts[1]: star_alone"},
		"every one, too small": {func(_ *Host, p *Profile) { p.Hosts, p.MilliCPUs = []string{"*"}, 5000 }, ""},
		"every one, not open":  {func(_ *Host, p *Profile) { p.Hosts, p.Privileged = []string{"*"}, true }, "p! profiles[p].container.privileged: needs_open_host"},
	})
}

// A kind of job for every host asks each of them for what protects it, and none for its
// room.
func TestAProfileOnEveryHost(t *testing.T) {
	t.Parallel()
	s := changed(func(_ *Host, p *Profile) { p.Hosts, p.Access, p.MilliCPUs = []string{"*"}, []string{"*"}, 5000 })
	large := s.Hosts["h"]
	large.Room = &Room{MilliCPUs: 8000, Memory: 8 << 30}
	s.Hosts["nas"] = large
	checkFindings(t, Check(s, nil), "")
	if p, _ := s.Config(nil, nil).Profile("p"); !slices.Equal(p.Hosts, []string{"h", "nas"}) {
		t.Errorf("hosts = %q, want both by name", p.Hosts)
	}
	large.Egress = Egress{Open: true, Internet: true}
	s.Hosts["nas"] = large
	checkFindings(t, Check(s, nil), "p! profiles[p].access: access_all_elevated")
}

func TestWhomAProfileServes(t *testing.T) {
	t.Parallel()
	every := func(change func(h *Host, p *Profile)) func(h *Host, p *Profile) {
		return func(h *Host, p *Profile) { p.Access = []string{"*"}; change(h, p) }
	}
	openHost := func(change func(p *Profile)) func(h *Host, p *Profile) {
		return every(func(h *Host, p *Profile) { h.Egress = Egress{Open: true, Internet: true}; change(p) })
	}
	const refused = "p! profiles[p].access: access_all_elevated"
	runRules(t, map[string]ruleCase{
		"every one":            {every(func(*Host, *Profile) {}), ""},
		"none":                 {func(_ *Host, p *Profile) { p.Access = nil }, ""},
		"a name":               {func(_ *Host, p *Profile) { p.Access = []string{"acme/app"} }, "profiles[p].access[0]: pattern"},
		"another site":         {func(_ *Host, p *Profile) { p.Access = []string{"gitlab:1"} }, "profiles[p].access[0]: pattern"},
		"number zero":          {func(_ *Host, p *Profile) { p.Access = []string{"github:0"} }, "profiles[p].access[0]: pattern"},
		"one twice":            {func(_ *Host, p *Profile) { p.Access = []string{"github:1", "github:1"} }, "profiles[p].access[1]: duplicate"},
		"every one and one":    {func(_ *Host, p *Profile) { p.Access = []string{"*", "github:1"} }, "p! profiles[p].access[0]: star_alone"},
		"a whole account":      {func(_ *Host, p *Profile) { p.Access = []string{"github-account:7", "github:1"} }, ""},
		"an account number 0":  {func(_ *Host, p *Profile) { p.Access = []string{"github-account:0"} }, "profiles[p].access[0]: pattern"},
		"an account, as root":  {func(_ *Host, p *Profile) { p.Access, p.AllowRoot = []string{"github-account:7"}, true }, ""},
		"with escalation":      {openHost(func(p *Profile) { p.AllowPrivilegeEscalation, p.Privileged = true, true }), refused},
		"with a capability":    {every(func(_ *Host, p *Profile) { p.Capabilities = []string{"NET_ADMIN"} }), refused},
		"as root":              {every(func(_ *Host, p *Profile) { p.AllowRoot = true }), refused},
		"with the socket":      {openHost(func(p *Profile) { p.DockerSocket = true }), refused},
		"privileged":           {openHost(func(p *Profile) { p.Privileged = true }), refused},
		"with a volume":        {every(func(_ *Host, p *Profile) { p.Mounts = []Mount{{Source: "cache", Target: "/cache"}} }), refused},
		"on an open host":      {openHost(func(*Profile) {}), refused},
		"on one with an allow": {every(func(h *Host, _ *Profile) { h.Egress.Allow = []Allow{open("10.0.0.50", 5432, 5432)} }), refused},
		"a list on an open host": {func(h *Host, p *Profile) {
			h.Egress, p.Privileged = Egress{Open: true, Internet: true}, true
		}, ""},
	})
	t.Run("what it rests on", func(t *testing.T) {
		t.Parallel()
		got := Check(changed(openHost(func(p *Profile) { p.Privileged = true })), nil)
		want := []string{"profiles[p].access", "profiles[p].container.privileged", "profiles[p].hosts", "hosts[h].network.egress.open", "hosts[h].network.egress.allow"}
		if len(got) != 1 || !slices.Equal(got[0].RestsOn, want) {
			t.Errorf("findings %+v, want one that rests on %q", got, want)
		}
	})
}

// A profile lists hosts there are, each once: the pool looks each up by name.
func TestConfigListsTheHostsThereAre(t *testing.T) {
	t.Parallel()
	s := changed(func(_ *Host, p *Profile) { p.Hosts = []string{"gone", "h", "h"} })
	if p, _ := s.Config(nil, nil).Profile("p"); !slices.Equal(p.Hosts, []string{"h"}) {
		t.Errorf("hosts = %q, want h once", p.Hosts)
	}
	if got := s.Profiles["p"].Hosts; len(got) != 3 {
		t.Errorf("the settings' own list became %q", got)
	}
}

func TestWhichFindingStopsAHost(t *testing.T) {
	t.Parallel()
	s := changed(func(h *Host, p *Profile) { h.DNS, h.Room.Memory, p.MaxRunners = nil, 0, -1 })
	s.Installation.HostAddress = "cp.example"
	stops := map[string]bool{}
	for _, f := range Check(s, nil) {
		stops[f.Path] = f.StopsHost()
	}
	want := map[string]bool{"installation.host_address": true, "hosts[h].network.dns": true, "hosts[h].room.memory_bytes": false, "profiles[p].max_runners": false}
	if !maps.Equal(stops, want) {
		t.Errorf("findings that stop a host = %v, want %v", stops, want)
	}
}

// Settings answer their hosts and profiles in name order, each with its name.
func TestConfigSortsByName(t *testing.T) {
	t.Parallel()
	s := valid()
	s.Hosts["nas"], s.Hosts["a"] = s.Hosts["h"], s.Hosts["h"]
	scopes := []Scope{{Key: "acme/app"}}
	c := s.Config(scopes, []Repo{{Key: "acme/app"}})
	var names []string
	for _, h := range c.Hosts {
		names = append(names, h.Name)
	}
	if want := slices.Sorted(maps.Keys(s.Hosts)); !slices.Equal(names, want) {
		t.Errorf("hosts = %q, want %q", names, want)
	}
	if p, ok := c.Profile("p"); !ok || p.Name != "p" || p.Memory != 4<<30 {
		t.Errorf("profile p = %+v, %t", p, ok)
	}
	if h, ok := c.Host("nas"); !ok || h.Budget().Memory != 8<<30 {
		t.Errorf("host nas = %+v, %t", h, ok)
	}
	if _, ok := c.Host("lan"); ok || len(c.Scopes) != 1 || len(c.Repos) != 1 || c.Pool != s.Pool || c.History != s.History {
		t.Errorf("config = %+v", c)
	}
}

// The usual kind of job of a whole account has to be for all or for that account. Whose a
// repository is stands nowhere in the settings, so there any account may be the one.
func TestTheUsualKindOfAnAccount(t *testing.T) {
	t.Parallel()
	for name, tc := range map[string]struct {
		access   string
		at, want string
	}{
		"for all":           {"*", "accounts", ""},
		"for this account":  {"github-account:7", "accounts", ""},
		"for another one":   {"github-account:8", "accounts", "accounts[github:7].default_profile"},
		"for a repository":  {"github:7", "accounts", "accounts[github:7].default_profile"},
		"of a repository":   {"github-account:8", "repositories", ""},
		"of no such number": {"github:8", "repositories", "repositories[github:7].default_profile"},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			s := changed(func(_ *Host, p *Profile) { p.Access = []string{tc.access} })
			one := map[string]Repository{"github:7": {DefaultProfile: "p"}}
			if tc.at == "accounts" {
				s.Accounts = one
			} else {
				s.Repositories = one
			}
			found := ""
			for _, f := range Check(s, nil) {
				found += f.Path
			}
			if found != tc.want {
				t.Errorf("found %q, want %q", found, tc.want)
			}
		})
	}
}
