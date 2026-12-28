package egress

import (
	"bytes"
	"net/netip"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/cplieger/manade/internal/config"
)

// job4 is the job network of every rule set the tests generate.
var job4 = pfx("172.30.0.0/24")

func pfx(s string) netip.Prefix { return netip.MustParsePrefix(s) }
func addr(s string) netip.Addr  { return netip.MustParseAddr(s) }

func ports(rs ...[2]uint16) []config.PortRange {
	out := make([]config.PortRange, len(rs))
	for i, r := range rs {
		out[i] = config.PortRange{First: r[0], Last: r[1]}
	}
	return out
}

var learnedGitHub = []Learned{
	{Addr: addr("140.82.112.3"), Left: time.Hour},
	{Addr: addr("140.82.112.4"), Left: 30*time.Minute + 200*time.Millisecond},
	{Addr: addr("2606:50c0:8000::153"), Left: 20 * time.Minute},
	{Addr: addr("140.82.112.5")},
}

// scenario is one host shape the goldens cover.
type scenario struct {
	in   Input
	name string
}

func scenarios() []scenario {
	job6 := pfx("fdc6:6d61:6e61:6465::/64")
	learned := State{Self64: pfx("2a01:e0a:1259:2710::/64"), Own64: pfx("2a01:e0a:1259:2711::/64")}
	v6Host := func(internet bool) *config.Host {
		return &config.Host{
			Name: "v6",
			DNS:  []netip.Addr{addr("1.1.1.1"), addr("2606:4700:4700::1111")}, Egress: config.Egress{
				Internet: internet, IPv6: true,
				Block6: []netip.Prefix{pfx("2a01:e0a:1::/48")},
				Allow: []config.Allow{
					{To: config.Destination{Prefix: pfx("10.0.0.50/32")}, Protocol: config.ProtocolTCP, Ports: ports([2]uint16{5432, 5432})},
					{To: config.Destination{Prefix: pfx("fd00::5/128")}, Protocol: config.ProtocolUDP, Ports: ports([2]uint16{53, 53})},
				},
			},
		}
	}
	offState := State{GitHub: learnedGitHub}
	off6State := State{Own64: learned.Own64, GitHub: learnedGitHub}
	return []scenario{
		{name: "internet", in: Input{Job4: job4, Host: &config.Host{
			Name: "default",
			DNS:  config.DefaultDNS, Egress: config.Egress{Internet: true, Allow: []config.Allow{
				{To: config.Destination{Prefix: pfx("10.0.0.50/32")}, Protocol: config.ProtocolTCP, Ports: ports([2]uint16{5432, 5432})},
				{To: config.Destination{Prefix: pfx("192.168.2.0/24")}, Protocol: config.ProtocolBoth, Ports: ports([2]uint16{8000, 8100}, [2]uint16{9000, 9000})},
			}},
		}, State: State{Own4: []netip.Addr{addr("198.51.100.8"), addr("198.51.100.7")}}}},
		{name: "internet-off", in: Input{Job4: job4, Host: &config.Host{
			Name: "offline",
			DNS:  []netip.Addr{addr("192.168.1.53"), addr("1.1.1.1"), addr("192.168.1.53")}, Egress: config.Egress{},
		}, State: offState}},
		{name: "ipv6", in: Input{Job4: job4, Host: v6Host(true), Job6: job6, State: learned}},
		{name: "ipv6-unlearned", in: Input{Job4: job4, Host: v6Host(true), Job6: job6}},
		{name: "ipv6-internet-off", in: Input{Job4: job4, Host: v6Host(false), Job6: job6, State: off6State}},
		{name: "open", in: Input{Job4: job4, Host: &config.Host{Name: "open", DNS: config.DefaultDNS, Egress: config.Egress{Open: true, Internet: true}}}},
		{name: "block6", in: block6Input()},
		{name: "enrolled", in: enrolledInput()},
		{name: "enrolled-ipv6-target", in: Input{
			Job4: job4,
			Host: &config.Host{Name: "offline", DNS: config.DefaultDNS},
			ControlPlane: &ControlPlane{
				Newest:   Target{Addrs: []netip.Addr{addr("2001:db8:7::77")}, Port: 7464},
				LastGood: Target{Addrs: []netip.Addr{addr("2001:db8:7::77")}, Port: 7464},
				Join:     Target{Addrs: []netip.Addr{addr("198.51.100.7")}, Port: 8443},
			},
			KeepIPv6: true,
			State:    offState,
		}},
		{name: "enrolled-ipv6", in: Input{
			Job4:  job4,
			Host:  v6Host(true),
			Job6:  job6,
			Block: []netip.Prefix{pfx("2001:db8:9::/48")},
			ControlPlane: &ControlPlane{
				Newest:   Target{Addrs: []netip.Addr{addr("203.0.113.10"), addr("2001:db8:7::10")}, Port: 7464},
				LastGood: Target{Addrs: []netip.Addr{addr("203.0.113.10")}, Port: 7464},
				Join:     Target{Addrs: []netip.Addr{addr("2001:db8:7::20"), addr("203.0.113.20")}, Port: 7465},
			},
			State: learned,
		}},
	}
}

// enrolledInput is an enrolled host with ipv6 off whose control plane is on
// the LAN, with an allow entry for the /24 that holds it, no join token and
// a newest address that repeats one in another family's form.
func enrolledInput() Input {
	return Input{
		Job4: job4,
		Host: &config.Host{
			Name: "remote",
			DNS:  config.DefaultDNS, Egress: config.Egress{Internet: true, Allow: []config.Allow{
				{To: config.Destination{Prefix: pfx("192.168.1.0/24")}, Protocol: config.ProtocolTCP, Ports: ports([2]uint16{7464, 7464})},
			}},
		},
		ControlPlane: &ControlPlane{
			Newest:   Target{Addrs: []netip.Addr{addr("192.168.1.80"), addr("::ffff:192.168.1.80")}, Port: 7464},
			LastGood: Target{Addrs: []netip.Addr{addr("192.168.1.77")}, Port: 7464},
		},
	}
}

// block6Input is a host whose MANADE_ALLOW_PRIVATE is 2001:db8:1::/48 and
// MANADE_BLOCK 2001:db8:1:5::/64, with an allow entry for the /48 and a
// resolver inside it.
func block6Input() Input {
	return Input{
		Job4: job4,
		Host: &config.Host{
			Name: "v6",
			DNS:  []netip.Addr{addr("1.1.1.1"), addr("2001:db8:1:7::53")}, Egress: config.Egress{
				Internet: true, IPv6: true,
				Allow: []config.Allow{{To: config.Destination{Prefix: pfx("2001:db8:1::/48")}, Protocol: config.ProtocolTCP, Ports: ports([2]uint16{443, 443})}},
			},
		},
		Job6:  pfx("fdc6:6d61:6e61:6465::/64"),
		Block: []netip.Prefix{pfx("2001:db8:1:5::/64"), pfx("212.27.38.253/32")},
		State: State{Self64: pfx("2a01:e0a:1259:2710::/64"), Own64: pfx("2a01:e0a:1259:2711::/64")},
	}
}

func TestGenerateGolden(t *testing.T) {
	t.Parallel()
	for _, sc := range scenarios() {
		t.Run(sc.name, func(t *testing.T) {
			t.Parallel()
			rs, err := Generate(&sc.in)
			if err != nil {
				t.Fatal(err)
			}
			checkGolden(t, filepath.Join("testdata", "golden", sc.name+".nft.golden"), []byte(rs.NFT))
		})
	}
}

func checkGolden(t *testing.T, path string, got []byte) {
	t.Helper()
	if os.Getenv("UPDATE_GOLDEN") == "1" {
		if err := os.WriteFile(path, got, 0o644); err != nil {
			t.Fatal(err)
		}
		return
	}
	want, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("%v; regenerate with UPDATE_GOLDEN=1 go test ./internal/egress/ -run TestGenerateGolden", err)
	}
	if !bytes.Equal(got, want) {
		t.Errorf("%s differs; regenerate with UPDATE_GOLDEN=1 go test ./internal/egress/ -run TestGenerateGolden\ngot:\n%s", path, got)
	}
}

func TestGenerateLearnedTimeoutCeiling(t *testing.T) {
	t.Parallel()
	// A DNS TTL may reach 2^31-1 s (RFC 2181 section 8).
	in := Input{
		Job4: job4,
		Host: &config.Host{Name: "offline", DNS: config.DefaultDNS},
		State: State{GitHub: []Learned{
			{Addr: addr("140.82.112.3"), Left: 2147483 * time.Second},
			{Addr: addr("140.82.112.4"), Left: 2147483*time.Second + time.Millisecond},
			{Addr: addr("140.82.112.5"), Left: (1<<31 - 1) * time.Second},
		}},
	}
	rs, err := Generate(&in)
	if err != nil {
		t.Fatal(err)
	}
	if w := "140.82.112.3 timeout 2147483s, 140.82.112.4 timeout 2147483s, 140.82.112.5 timeout 2147483s"; !strings.Contains(rs.NFT, w) {
		t.Errorf("payload lacks %q:\n%s", w, rs.NFT)
	}
}

// A GitHub name has no private answer, and the learned set's accept comes
// before the private and IPv6 drops, so such an answer must not open them;
// no IPv6 address enters, the machine's /64 being unknown on such a host.
func TestGenerateLearnedLeavesBlockedOut(t *testing.T) {
	t.Parallel()
	const hour = time.Hour
	in := Input{
		Job4: job4,
		Host: &config.Host{
			Name: "offline",
			DNS:  config.DefaultDNS, Egress: config.Egress{
				IPv6: true, Block6: []netip.Prefix{pfx("2a01:e0a:1::/48")},
			},
		},
		Job6:  pfx("fdc6:6d61:6e61:6465::/64"),
		State: State{Own64: pfx("2a01:e0a:1259:2711::/64")},
	}
	kept := []string{"140.82.112.3"}
	left := []string{
		"2606:50c0:8000::153", "2a01:e0a:1259:2710::9",
		"10.1.2.3", "192.168.0.9", "172.16.5.5", "100.64.0.1", "169.254.169.254",
		"224.0.0.251", "239.255.255.250", "255.255.255.255", "127.0.0.1", "0.0.0.0",
		"fc00::1", "fd12::5", "fe80::1", "2001:db8::1", "64:ff9b::a01:203",
		"2a01:e0a:1:5::1", "2a01:e0a:1259:2711::9", "::1",
	}
	for _, a := range slices.Concat(kept, left) {
		in.State.GitHub = append(in.State.GitHub, Learned{Addr: addr(a), Left: hour})
	}
	in.State.GitHub = append(in.State.GitHub, Learned{Addr: addr("::ffff:10.9.9.9"), Left: hour})
	left = append(left, "10.9.9.9")
	rs, err := Generate(&in)
	if err != nil {
		t.Fatal(err)
	}
	for _, a := range kept {
		if !strings.Contains(rs.NFT, " "+a+" timeout") {
			t.Errorf("payload lacks the learned %s:\n%s", a, rs.NFT)
		}
	}
	for _, a := range left {
		if strings.Contains(rs.NFT, " "+a+" timeout") {
			t.Errorf("payload holds the blocked %s:\n%s", a, rs.NFT)
		}
	}
}

// A MANADE_BLOCK drop comes ahead of the allow accepts in the forward and
// output chains and ahead of the resolver accepts in the output chain, so an
// allow entry for the /48 that holds it leaves the /64 unreached.
func TestGenerateBlock6ComesFirst(t *testing.T) {
	t.Parallel()
	in := block6Input()
	block, allow, resolver := pfx("2001:db8:1:5::/64"), pfx("2001:db8:1::/48"), pfx("2001:db8:1:7::53/128")
	rs, err := Generate(&in)
	if err != nil {
		t.Fatal(err)
	}
	at := func(hook string, a action, p netip.Prefix) int {
		for _, c := range rs.chains {
			if c.hook != hook {
				continue
			}
			for i, r := range c.rules {
				if r.action == a && slices.Contains(r.daddr, p) {
					return i
				}
			}
		}
		t.Fatalf("chain %s has no rule %d to %s", hook, a, p)
		return 0
	}
	for hook, blocked := range map[string]action{hookForward: reject, hookOutput: drop} {
		if d, a := at(hook, blocked, block), at(hook, accept, allow); d > a {
			t.Errorf("%s drops %s at %d, after the allow accept at %d", hook, block, d, a)
		}
	}
	if d, r := at(hookOutput, drop, block), at(hookOutput, accept, resolver); d > r {
		t.Errorf("output drops %s at %d, after the resolver accept at %d", block, d, r)
	}
}

// D2: a job reaches port 53 only at the host's configured resolvers. The
// forward chain drops job DNS to every other address of each family, after
// the allow entries and with no accept behind it.
func TestGenerateDropsJobDNSOutsideTheResolvers(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name      string
		host      *config.Host
		want4     []netip.Prefix
		want6     []netip.Prefix
		ipv6Rules bool
	}{
		{
			name:      "bothFamilies",
			host:      &config.Host{Name: "h", DNS: []netip.Addr{addr("1.1.1.1"), addr("8.8.8.8"), addr("2606:4700:4700::1111")}, Egress: config.Egress{Internet: true, IPv6: true}},
			want4:     []netip.Prefix{pfx("1.1.1.1/32"), pfx("8.8.8.8/32")},
			want6:     []netip.Prefix{pfx("2606:4700:4700::1111/128")},
			ipv6Rules: true,
		},
		{
			name:      "noIPv6Resolver",
			host:      &config.Host{Name: "h", DNS: []netip.Addr{addr("1.1.1.1")}, Egress: config.Egress{Internet: true, IPv6: true}},
			want4:     []netip.Prefix{pfx("1.1.1.1/32")},
			ipv6Rules: true,
		},
		{
			name:  "ipv4Only",
			host:  &config.Host{Name: "h", DNS: []netip.Addr{addr("9.9.9.9")}, Egress: config.Egress{Internet: true}},
			want4: []netip.Prefix{pfx("9.9.9.9/32")},
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			in := Input{Job4: job4, Host: tc.host, Job6: pfx("fdc6:6d61:6e61:6465::/64"), State: State{Self64: pfx("2a01:e0a:1259:2710::/64")}}
			rs, err := Generate(&in)
			if err != nil {
				t.Fatal(err)
			}
			var fwd chain
			for _, c := range rs.chains {
				if c.hook == hookForward {
					fwd = c
				}
			}
			found := map[family]bool{}
			for i, r := range fwd.rules {
				if r.action != reject || !slices.Equal(r.dports, ports([2]uint16{53, 53})) {
					continue
				}
				f := r.matchFamily()
				found[f] = true
				want := map[family][]netip.Prefix{ipv4: tc.want4, ipv6: tc.want6}[f]
				if r.proto != config.ProtocolBoth || r.iif != jobBridges || !slices.Equal(r.daddr, want) || r.notDaddr != (len(want) > 0) {
					t.Errorf("job DNS drop %+v, want TCP and UDP from the job bridges to all but %v", r, want)
				}
				for _, after := range fwd.rules[i+1:] {
					if after.action == accept {
						t.Errorf("forward accepts %+v after the job DNS drop", after)
					}
				}
			}
			if !found[ipv4] || found[ipv6] != tc.ipv6Rules {
				t.Errorf("job DNS drops by family = %v, want IPv4 and IPv6 %v", found, tc.ipv6Rules)
			}
		})
	}
}

// Every section a ceiling accepts renders rules in which the host's own
// /64, its learned /64 and each MANADE_BLOCK prefix are dropped before any
// accept reaches them: the ceiling lists none of them.
func TestGenerateKeepsTheCeilingsDrops(t *testing.T) {
	t.Parallel()
	own64, self64 := pfx("2001:db8:2:1::/64"), pfx("2001:db8:2:2::/64")
	for _, tc := range []struct {
		name, host string
		ceiling    config.Ceiling
	}{
		{
			"ula", `{"egress": {"ipv6": true, "allow": [{"to": "fd00::5", "ports": ["53"], "protocol": "udp"}]}, "dns": ["fd00::53"]}`,
			config.Ceiling{IPv6: true, Private: []netip.Prefix{pfx("fd00::/8")}, Block: []netip.Prefix{pfx("2001:db8:3::/48")}},
		},
		{
			"aCoveringAllow", `{"egress": {"ipv6": true, "allow": [{"to": "2001:db8:1::/48", "ports": ["443"], "protocol": "tcp"}]}, "dns": ["2001:db8:1:7::53"]}`,
			config.Ceiling{IPv6: true, Private: []netip.Prefix{pfx("2001:db8:1::/48")}, Block: []netip.Prefix{pfx("2001:db8:1:5::/64")}},
		},
		{
			"block6LeavingOutTheHosts", `{"egress": {"ipv6": true, "block6": ["2001:db8:9::/48"]}, "dns": ["1.1.1.1"]}`,
			config.Ceiling{IPv6: true, Block: []netip.Prefix{pfx("2001:db8:1:5::/64")}},
		},
		{
			"pinned", `{"egress": {"internet": false, "ipv6": true, "allow": [{"to": "2001:db8:1::/48", "ports": ["443"], "protocol": "tcp"}]}, "dns": ["1.1.1.1"]}`,
			config.Ceiling{NoInternet: true, IPv6: true, Private: []netip.Prefix{pfx("2001:db8:1::/48")}, Block: []netip.Prefix{pfx("2001:db8:1:5::/64")}},
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			self := &config.Self{Name: "nas", Ceiling: tc.ceiling}
			cfg, err := config.ParsePart(self, []byte(`{"image_refresh_ms": 3600000, "network": `+tc.host+`}`))
			if err != nil {
				t.Fatal(err)
			}
			in := Input{Job4: job4, Host: &cfg.Hosts[0], Job6: pfx("fdc6:6d61:6e61:6465::/64"), Block: tc.ceiling.Block, State: State{Own64: own64, Self64: self64}}
			rs, err := Generate(&in)
			if err != nil {
				t.Fatal(err)
			}
			for _, kept := range slices.Concat([]netip.Prefix{own64, self64}, tc.ceiling.Block) {
				for _, c := range rs.chains {
					if c.hook == hookForward || c.hook == hookOutput {
						checkDroppedFirst(t, c, kept)
					}
				}
			}
		})
	}
}

// A job learns at once that its connection is blocked; what reaches a job, or
// the host itself, is dropped without a word.
func TestGenerateRejectsOnlyWhatJobsSendOut(t *testing.T) {
	t.Parallel()
	for _, sc := range scenarios() {
		rs, err := Generate(&sc.in)
		if err != nil {
			t.Fatal(err)
		}
		for _, c := range rs.chains {
			for i := range c.rules {
				r := &c.rules[i]
				if want := c.hook == hookForward && r.iif == jobBridges && r.oif == (iface{}); r.action.blocks() && (r.action == reject) != want {
					t.Errorf("%s, chain %s, rule %d rejects: %v, want %v", sc.name, c.hook, i, !want, want)
				}
			}
		}
	}
}

// An address learned while a job runs ends what the job has open there.
func TestGenerateRefusesTheMachinesOwnAddressFirst(t *testing.T) {
	t.Parallel()
	in := scenarioInput(t, "internet")
	rs, err := Generate(&in)
	if err != nil {
		t.Fatal(err)
	}
	fwd := chainOf(t, rs, hookForward)
	own := index(fwd, func(r *rule) bool {
		return r.nft() == `iifname "manade*" ip daddr { 198.51.100.7, 198.51.100.8 } reject with icmpx admin-prohibited`
	})
	if open := index(fwd, func(r *rule) bool { return r.action == accept }); own < 0 || open < own {
		t.Errorf("the machine's own addresses are refused at %d, the first accept is at %d", own, open)
	}
	for _, r := range chainOf(t, rs, hookOutput) {
		if strings.Contains(r.nft(), "198.51.100.7") {
			t.Errorf("the host itself is kept from its address: %s", r.nft())
		}
	}
}

// Whoever names the machine's addresses by hand waits for nothing learned.
func TestGenerateOpensIPv6WhereTheOwnAddressesAreNamed(t *testing.T) {
	t.Parallel()
	for named, want := range map[bool]bool{false: false, true: true} {
		in := scenarioInput(t, "ipv6-unlearned")
		in.OwnNamed = named
		rs, err := Generate(&in)
		if err != nil {
			t.Fatal(err)
		}
		got := index(chainOf(t, rs, hookForward), func(r *rule) bool {
			return r.nft() == `iifname "manade*" ip6 daddr != 2000::/3 reject with icmpx admin-prohibited`
		}) >= 0
		if got != want {
			t.Errorf("addresses named %v: jobs reach the internet over IPv6: %v, want %v", named, got, want)
		}
	}
}

// A job that forges its address opens a connection between two others and
// then sends to one of them as the other. So a packet's sender is checked
// before the kernel tracks it (-200) or puts fragments together (-400).
func TestGenerateDropsForgedSendersFirst(t *testing.T) {
	t.Parallel()
	for _, sc := range scenarios() {
		if sc.in.Host.Egress.Open {
			continue
		}
		rs, err := Generate(&sc.in)
		if err != nil {
			t.Fatal(err)
		}
		c := &rs.chains[0]
		if c.hook != hookPrerouting || c.priority() >= -400 {
			t.Fatalf("%s: the first chain hooks %s at %d", sc.name, c.hook, c.priority())
		}
		want := []string{`iifname "manade*" ip saddr != 172.30.0.0/24 drop`, `iifname "manade*" meta nfproto ipv6 drop`}
		if sc.in.Host.Egress.IPv6 {
			want[1] = `iifname "manade*" ip6 saddr != { ::, fdc6:6d61:6e61:6465::/64, fe80::/10 } drop`
		}
		var got []string
		for i := range c.rules {
			got = append(got, c.rules[i].nft())
		}
		if !slices.Equal(got, want) {
			t.Errorf("%s: prerouting = %q, want %q", sc.name, got, want)
		}
	}
	if _, err := Generate(&Input{Host: &config.Host{Name: "none"}}); err == nil {
		t.Error("Generate built rules without the job network's subnet")
	}
}

// The kernel's answer to a hop-by-hop option it does not know (RFC 8200
// §4.2) meets no accept of a destination on its way off the machine.
func TestGenerateDropsOptionErrorsAheadOfEveryDestination(t *testing.T) {
	t.Parallel()
	for _, sc := range scenarios() {
		if !sc.in.Host.Egress.IPv6 {
			continue
		}
		rs, err := Generate(&sc.in)
		if err != nil {
			t.Fatal(err)
		}
		out := chainOf(t, rs, hookOutput)
		at := index(out, func(r *rule) bool {
			return r.nft() == `oifname != "manade*" icmpv6 type parameter-problem drop`
		})
		first := index(out, func(r *rule) bool { return r.action == accept && (len(r.daddr) > 0 || r.daddrSet != "" && !r.mark) })
		if at < 0 || first >= 0 && first < at {
			t.Errorf("%s: the drop of option errors is at %d, the first accept of a destination at %d", sc.name, at, first)
		}
	}
}

// The host answers a job's blocked packet at the address it claims to come
// from. Such an answer, which the kernel calls related, meets the output
// chain's drops like any packet of the host's own, so a job cannot have the
// host carry its bytes to the LAN. Nor does a job's own ICMP error pass for
// being related.
func TestGeneratePassesNoRelatedPacketOfAJob(t *testing.T) {
	t.Parallel()
	for _, sc := range scenarios() {
		rs, err := Generate(&sc.in)
		if err != nil {
			t.Fatal(err)
		}
		for _, c := range rs.chains {
			for i := range c.rules {
				if r := &c.rules[i]; (c.hook == hookOutput || c.hook == hookForward && !r.iif.not) && r.action == accept && strings.Contains(r.ct, "related") {
					t.Errorf("%s: %s rule %d accepts %s", sc.name, c.hook, i, r.ct)
				}
			}
		}
	}
}

// checkDroppedFirst fails unless chain c blocks p before any accept naming a
// destination that overlaps it.
func checkDroppedFirst(t *testing.T, c chain, p netip.Prefix) {
	t.Helper()
	for _, r := range c.rules {
		overlaps := slices.ContainsFunc(r.daddr, p.Overlaps)
		switch {
		case r.action.blocks() && slices.ContainsFunc(r.daddr, func(d netip.Prefix) bool { return d.Bits() <= p.Bits() && d.Contains(p.Addr()) }):
			return
		case r.action == accept && overlaps:
			t.Errorf("chain %s accepts %v before it drops %s", c.hook, r.daddr, p)
			return
		}
	}
	t.Errorf("chain %s never drops %s", c.hook, p)
}
