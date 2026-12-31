package config

import (
	"errors"
	"slices"
	"strings"
	"testing"
	"time"
)

// partOf is the part of host h under settings s.
func partOf(t *testing.T, s *Settings) []byte {
	t.Helper()
	cfg := s.Config(nil, nil)
	h, _ := cfg.Host("h")
	b, err := cfg.Part(h)
	if err != nil {
		t.Fatal(err)
	}
	return b
}

func TestAPartIsWhatOneHostApplies(t *testing.T) {
	t.Parallel()
	s := changed(func(h *Host, _ *Profile) {
		h.DNS, h.Subnet = addrs("9.9.9.9"), pfx("10.250.1.0/24")
		h.Egress.Allow = []Allow{open("10.0.0.50", 5432, 5432)}
	})
	s.Hosts["lan"] = s.Hosts["h"]
	q, elsewhere := s.Profiles["p"], s.Profiles["p"]
	q.Hosts, elsewhere.Hosts = []string{"lan", "h"}, []string{"lan"}
	s.Profiles["q"], s.Profiles["elsewhere"] = q, elsewhere
	s.Installation.HostAddress, s.Pool.ImageRefresh = "192.168.1.77:7464", 30*60*1000
	b := partOf(t, s)
	for _, never := range []string{"elsewhere", "github:1", "accepting", "room", "access", "lan"} {
		if strings.Contains(string(b), never) {
			t.Errorf("the part names %s: %s", never, b)
		}
	}
	self := &Self{Name: "h", Ceiling: Ceiling{Private: pfxs("10.0.0.0/8")}}
	cfg, err := ParsePart(self, b)
	if err != nil {
		t.Fatal(err)
	}
	h, ok := cfg.Host("h")
	if !ok || len(cfg.Hosts) != 1 || h.Subnet != pfx("10.250.1.0/24") || h.DNS[0].String() != "9.9.9.9" || len(h.Egress.Allow) != 1 {
		t.Errorf("hosts = %+v", cfg.Hosts)
	}
	if cfg.Self != self || cfg.Installation.HostAddress != "192.168.1.77:7464" || cfg.Pool.ImageRefresh != 30*60*1000 {
		t.Errorf("config = %+v", cfg)
	}
	var names []string
	for _, p := range cfg.Profiles {
		names = append(names, p.Name)
		if !slices.Equal(p.Hosts, []string{"h"}) || p.Memory != 4<<30 {
			t.Errorf("profile %+v", p)
		}
	}
	if !slices.Equal(names, []string{"p", "q"}) || len(cfg.Findings) != 0 {
		t.Errorf("profiles %q, findings %s", names, lines(cfg.Findings))
	}
	if again := partOf(t, s); string(again) != string(b) {
		t.Error("the same settings give another text")
	}
}

// A host leaves out what a rule stops, its own folders among it, and runs the
// rest; a limit that would be none is among it. What only reads as too large does not stop a profile that
// was saved before.
func TestAHostLeavesOutWhatARuleStops(t *testing.T) {
	t.Parallel()
	s := valid()
	add := func(name string, change func(p *Profile)) {
		p := s.Profiles["p"]
		change(&p)
		s.Profiles[name] = p
	}
	add("long", func(p *Profile) { p.MaxLifetime = MillisOf(144 * time.Hour) })
	add("unlimited", func(p *Profile) { p.Memory = 0 })
	add("escapes", func(p *Profile) { p.Privileged = true })
	add("registry", func(p *Profile) { p.Mounts = mounts("/run/secrets:ro") })
	add("socket", func(p *Profile) { p.Mounts = mounts("/srv:ro") })
	add("token", func(p *Profile) { p.Mounts = mounts("/keys/join:ro") })
	add("beside", func(p *Profile) { p.Mounts = mounts("/srv/data:ro", "/keys/other:ro") })
	self := &Self{Name: "h", RegistryAuth: RegistryAuth{File: "/run/secrets/registry"}, JoinTokenFile: "/keys/join", ControlPlane: ControlPlaneAddr{Socket: "/srv/cp/hosts.sock"}}
	cfg, err := ParsePart(self, partOf(t, s))
	if err != nil {
		t.Fatal(err)
	}
	var names []string
	for _, p := range cfg.Profiles {
		names = append(names, p.Name)
	}
	if want := []string{"beside", "long", "p"}; !slices.Equal(names, want) {
		t.Errorf("profiles = %q, want %q", names, want)
	}
	checkFindings(t, cfg.Findings, strings.Join([]string{
		"escapes! containers[escapes].privileged: needs_open_host",
		"containers[long].max_lifetime_ms: range",
		"registry! containers[registry].mounts[0].source: protected_path",
		"socket! containers[socket].mounts[0].source: protected_path",
		"token! containers[token].mounts[0].source: protected_path",
		"unlimited! containers[unlimited].memory_bytes: range",
	}, "\n"))
	if got := lines(Check(s, nil)); strings.Contains(got, "registry") || strings.Contains(got, "socket!") {
		t.Errorf("the control plane knows a host's own folders: %s", got)
	}
}

// A name no profile may have is left out and quoted nowhere: somebody can have
// pasted a key there.
func TestAHostLeavesOutANameNoProfileMayHave(t *testing.T) {
	t.Parallel()
	cfg, err := ParsePart(&Self{Name: "h"}, []byte(`{"network": {"dns": ["1.1.1.1"]}, "containers": {"ghs_Pasted": {"image": "base"}}}`))
	if err != nil {
		t.Fatal(err)
	}
	if len(cfg.Profiles) != 0 || cfg.Pool.ImageRefresh.Duration() != 10*time.Minute {
		t.Errorf("config = %+v, want no profile and the shortest refresh", cfg)
	}
	checkFindings(t, cfg.Findings, "containers: pattern")
}

// A key that this version does not know can be a protection, so its profile does not run
// here. The other profiles do.
func TestAHostLeavesOutAProfileItCannotRead(t *testing.T) {
	t.Parallel()
	good := string(partOf(t, valid()))
	for name, tc := range map[string]struct{ container, want string }{
		"a new key":           {`{"image": "base", "walled": true}`, "new! containers[new]: unknown"},
		"a new key in a list": {`{"image": "base", "tmpfs": [{"path": "/t", "y": 1}]}`, "new! containers[new].tmpfs[0]: unknown"},
		"another type":        {`{"image": "base", "memory_bytes": "4GiB"}`, "new! containers[new].memory_bytes: malformed"},
		"no object":           {`"base"`, "new! containers[new]: malformed"},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			part := strings.Replace(good, `"containers":{`, `"containers":{"new":`+tc.container+`,`, 1)
			cfg, err := ParsePart(&Self{Name: "h"}, []byte(part))
			if err != nil {
				t.Fatal(err)
			}
			if len(cfg.Profiles) != 1 || cfg.Profiles[0].Name != "p" || cfg.Profiles[0].Memory != 4<<30 {
				t.Errorf("profiles = %+v, want the one it can read", cfg.Profiles)
			}
			checkFindings(t, cfg.Findings, tc.want)
		})
	}
}

func TestAPartThatIsRefused(t *testing.T) {
	t.Parallel()
	const good = `"network": {"dns": ["1.1.1.1"]}, "image_refresh_ms": 3600000`
	for name, tc := range map[string]struct{ part, want string }{
		"no object":          {`[]`, ": malformed"},
		"no JSON":            {`{"network": `, "network: malformed"},
		"two":                {`{} {}`, ": malformed"},
		"a key twice":        {`{"network": {}, "network": {}}`, "network: malformed"},
		"nothing":            {`{}`, "network.dns: required"},
		"a new key":          {`{"queue": {}, ` + good + `}`, ": unknown"},
		"a profile twice":    {`{` + good + `, "containers": {"p": {}, "p": {}}}`, "containers[p]: malformed"},
		"a list for a map":   {`{"containers": []}`, "containers: malformed"},
		"a text for a list":  {`{"network": {"dns": "1.1.1.1"}}`, "network.dns: malformed"},
		"a name for an IP":   {`{"network": {"dns": ["one.one"]}}`, "network.dns[0]: malformed"},
		"under another name": {`{"containers": {"P Q": {}, "P Q": {}}}`, "containers[*]: malformed"},
		"half an address":    {`{` + good + `, "host_address": "cp.example"}`, "host_address: pattern"},
		"an open port":       {`{` + good + `, "host_address": "10.0.0.50:7464", "network": {"dns": ["1.1.1.1"], "egress": {"allow": [{"to": "10.0.0.50", "protocol": "tcp", "ports": ["445"]}]}}}`, "network: malformed"},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			cfg, err := ParsePart(&Self{Name: "h"}, []byte(tc.part))
			pe, ok := errors.AsType[*PartError](err)
			if !ok || cfg != nil {
				t.Fatalf("ParsePart = %+v, %v; want it refused", cfg, err)
			}
			if got := lines(pe.Findings); got != tc.want {
				t.Errorf("findings:\n%s\nwant:\n%s", got, tc.want)
			}
			if strings.Contains(err.Error(), "example") || strings.Contains(err.Error(), "P Q") {
				t.Errorf("err = %q quotes the part", err)
			}
		})
	}
}

// Jobs never reach the control plane's address, the one of this host's own
// start file among them.
func TestAnAllowOverTheControlPlaneOnTheHost(t *testing.T) {
	t.Parallel()
	s := changed(func(h *Host, _ *Profile) { h.Egress.Allow = []Allow{open("10.0.0.60", 445, 445)} })
	self := &Self{Name: "h", Ceiling: Ceiling{Private: pfxs("10.0.0.0/8")}, ControlPlane: ControlPlaneAddr{Addr: "10.0.0.60:7464"}}
	if _, err := ParsePart(self, partOf(t, s)); err == nil || !strings.HasSuffix(err.Error(), "network.egress.allow[0].to: holds_control_plane") {
		t.Errorf("err = %v", err)
	}
	self.ControlPlane.Addr = "10.0.1.60:7464"
	if _, err := ParsePart(self, partOf(t, s)); err != nil {
		t.Errorf("err = %v, want the part", err)
	}
}

func TestADialAddress(t *testing.T) {
	t.Parallel()
	for raw, ok := range map[string]bool{
		"192.168.1.77:7464": true, "[fd00::1]:7464": true, "cp.example:7464": true, "NAS:7464": true, "my_nas.home.arpa:1": true, "xn--nxasmq6b.example:7464": true, "3com.example:7464": true,
		"": false, "cp.example": false, "cp.example:": false, "cp.example:0": false, "cp.example:07464": false, "cp.example:65536": false, "cp.example.:7464": false, "cp..example:7464": false,
		"-cp.example:7464": false, "cp-.example:7464": false, "cp example:7464": false, "192.168.1:7464": false, "0x7f.1:7464": false, "1:7464": false, "[cp.example]:7464": false, "[192.168.1.77]:7464": false,
		"fd00::1:7464": false, "[fe80::1%eth0]:7464": false, "0.0.0.0:7464": false, "cp.example:7464 10.0.0.1": false, "http://cp.example:7464": false, strings.Repeat("a.", 127) + "example:7464": false,
	} {
		if err := CheckDialAddress(raw); (err == nil) != ok {
			t.Errorf("%q: %v, want it taken: %t", raw, err, ok)
		}
	}
}
