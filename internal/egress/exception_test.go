package egress

import (
	"net/netip"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/cplieger/manade/internal/config"
)

func scenarioInput(t *testing.T, name string) Input {
	t.Helper()
	for _, sc := range scenarios() {
		if sc.name == name {
			return sc.in
		}
	}
	t.Fatalf("no scenario %s", name)
	return Input{}
}

func chainOf(t *testing.T, rs *Ruleset, hook string) []rule {
	t.Helper()
	for _, c := range rs.chains {
		if c.hook == hook {
			return c.rules
		}
	}
	t.Fatalf("no chain %s", hook)
	return nil
}

// index answers the position of the first rule of rules that is no counter
// and matches, or -1.
func index(rules []rule, match func(*rule) bool) int {
	return slices.IndexFunc(rules, func(r rule) bool { return r.action != count && match(&r) })
}

var exceptionSets = []string{setCP4, setCP6, setLast4, setLast6, setJoin4, setJoin6}

// The forward chain drops the exception sets right after the established
// and related accepts, ahead of the BLOCK drops and every allow accept, so an
// allow entry covering the control plane's address never reopens it; the
// output chain accepts each target's marked dials right after the
// established accept, ahead of the IPv6 drop.
func TestGenerateExceptionOrder(t *testing.T) {
	t.Parallel()
	for _, name := range []string{"enrolled", "enrolled-ipv6-target", "enrolled-ipv6"} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			in := scenarioInput(t, name)
			rs, err := Generate(&in)
			if err != nil {
				t.Fatal(err)
			}
			fwd, out := chainOf(t, rs, hookForward), chainOf(t, rs, hookOutput)
			established := index(fwd, func(r *rule) bool { return r.ct == ctRelated })
			firstAllow := index(fwd, func(r *rule) bool { return r.action == accept && r.ct == "" })
			lastSetDrop := -1
			for i, r := range fwd {
				if r.action == reject && r.daddrSet != "" {
					lastSetDrop = i
				}
			}
			if first := index(fwd, func(r *rule) bool { return r.action == reject && r.daddrSet != "" }); first != established+2 {
				t.Errorf("the first exception drop is at %d, want right after the related accept at %d and its counter", first, established)
			}
			if lastSetDrop > firstAllow {
				t.Errorf("an exception drop at %d follows the first allow accept at %d", lastSetDrop, firstAllow)
			}
			if b := index(fwd, func(r *rule) bool { return r.action == reject && len(r.daddr) > 0 }); b < lastSetDrop {
				t.Errorf("a prefix drop at %d precedes the last exception drop at %d", b, lastSetDrop)
			}
			outEst := index(out, func(r *rule) bool { return r.ct == ctOwn })
			for i, r := range out {
				if r.mark && (r.action != accept || i <= outEst) {
					t.Errorf("output rule %d carries the mark: %s", i, r.nft())
				}
			}
			firstMark := index(out, func(r *rule) bool { return r.mark })
			if firstMark != outEst+1 {
				t.Errorf("the first marked accept is at %d, want %d", firstMark, outEst+1)
			}
			if v6drop := index(out, func(r *rule) bool { return r.family == ipv6 && r.action == drop }); v6drop >= 0 && v6drop < firstMark {
				t.Errorf("the IPv6 drop at %d precedes the marked accepts at %d", v6drop, firstMark)
			}
		})
	}
}

// Every rule carrying the mark is a marked output accept of TCP to one
// exception set on its target's port, and no other rule carries it.
func TestGenerateMarkOnlyOnTheExceptionAccepts(t *testing.T) {
	t.Parallel()
	in := scenarioInput(t, "enrolled-ipv6-target")
	rs, err := Generate(&in)
	if err != nil {
		t.Fatal(err)
	}
	want := map[string]uint16{setCP4: 7464, setCP6: 7464, setLast4: 7464, setLast6: 7464, setJoin4: 8443, setJoin6: 8443}
	got := map[string]uint16{}
	for _, c := range rs.chains {
		for _, r := range c.rules {
			if !r.mark {
				continue
			}
			if c.hook != hookOutput || r.action != accept || r.proto != config.ProtocolTCP || len(r.dports) != 1 || r.dports[0].First != r.dports[0].Last {
				t.Errorf("chain %s carries the mark on %s", c.hook, r.nft())
				continue
			}
			got[r.daddrSet] = r.dports[0].First
		}
	}
	for set, port := range want {
		if got[set] != port {
			t.Errorf("set %s is accepted on port %d, want %d", set, got[set], port)
		}
	}
	if len(got) != len(want) {
		t.Errorf("marked accepts %v, want %v", got, want)
	}
}

// Each marked accept carries a counter statement, without which nftables
// counts nothing, so the listing shows the supervisor's dials that passed
// it.
func TestGenerateMarkedAcceptsCount(t *testing.T) {
	t.Parallel()
	in := scenarioInput(t, "enrolled-ipv6-target")
	rs, err := Generate(&in)
	if err != nil {
		t.Fatal(err)
	}
	n := 0
	for line := range strings.Lines(rs.NFT) {
		if !strings.Contains(line, "meta mark") {
			continue
		}
		n++
		if !strings.HasSuffix(strings.TrimSpace(line), " counter accept") {
			t.Errorf("a marked accept does not count: %s", strings.TrimSpace(line))
		}
	}
	if n != 6 {
		t.Errorf("%d marked accepts rendered, want 6", n)
	}
}

// The neighbour discovery accept sits between the marked accepts and the
// IPv6 drop on a host with ipv6 off only when its namespace keeps IPv6 for
// a dial target.
func TestGenerateNeighbourDiscoveryForAnIPv6Target(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name string
		keep bool
	}{{"kept", true}, {"turnedOff", false}} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			in := scenarioInput(t, "enrolled-ipv6-target")
			in.KeepIPv6 = tc.keep
			rs, err := Generate(&in)
			if err != nil {
				t.Fatal(err)
			}
			out := chainOf(t, rs, hookOutput)
			nd := index(out, func(r *rule) bool { return slices.Equal(r.icmp6, neighbours) })
			lastMark := -1
			for i, r := range out {
				if r.mark {
					lastMark = i
				}
			}
			v6drop := index(out, func(r *rule) bool { return r.family == ipv6 && r.action == drop })
			switch {
			case !tc.keep && nd >= 0:
				t.Errorf("output accepts neighbour discovery at %d with no IPv6 kept", nd)
			case tc.keep && (nd != lastMark+1 || v6drop != nd+1):
				t.Errorf("neighbour discovery at %d, marked accepts end at %d, IPv6 drop at %d", nd, lastMark, v6drop)
			}
		})
	}
}

// A counter ahead of an exception drop keeps the set's match beside the
// probe's, so it counts only a probe packet to the control plane.
func TestGenerateExceptionCountersKeepTheSet(t *testing.T) {
	t.Parallel()
	in := scenarioInput(t, "enrolled")
	rs, err := Generate(&in)
	if err != nil {
		t.Fatal(err)
	}
	if want := `iifname "manade*" ip daddr @manade-cp4 ip saddr @manade-probe4 ip daddr @manade-target4 counter`; !strings.Contains(rs.NFT, want) {
		t.Errorf("payload lacks %q", want)
	}
}

// A socket host renders no exception set and no marked rule.
func TestGenerateSocketHostHasNoException(t *testing.T) {
	t.Parallel()
	in := scenarioInput(t, "internet")
	rs, err := Generate(&in)
	if err != nil {
		t.Fatal(err)
	}
	for _, s := range rs.sets {
		if slices.Contains(exceptionSets, s.name) {
			t.Errorf("the rule set declares %s", s.name)
		}
	}
	if strings.Contains(rs.NFT, "mark") {
		t.Error("the payload renders a mark")
	}
}

func TestGenerateRefusesABadControlPlane(t *testing.T) {
	t.Parallel()
	host := &config.Host{Name: "remote", DNS: config.DefaultDNS, Egress: config.Egress{Internet: true}}
	for _, tc := range []struct {
		name string
		in   Input
		want string
	}{
		{"addressesWithNoPort", Input{Host: host, ControlPlane: &ControlPlane{
			Newest: Target{Addrs: []netip.Addr{addr("192.168.1.80")}, Port: 7464},
			Join:   Target{Addrs: []netip.Addr{addr("192.168.1.81")}},
		}}, "dial target 3 has addresses and no port"},
		{"ipv6KeptOnASocketHost", Input{Host: host, KeepIPv6: true}, "IPv6 kept for a dial target on a host with none"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			if _, err := Generate(&tc.in); err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Errorf("Generate = %v, want %q", err, tc.want)
			}
		})
	}
}

// testdata/readback/enrolled-replaced.* is what the kernel listed after the
// enrolled scenario was loaded and manade-cp4 and manade-cp6 were replaced
// 300 times, alternating two element sets, while a reader listed the live
// set and never found it empty: their elements and counters differ from the
// load's listing, and Compare reads the same rules.
func TestCompareReadsAReplacementAsUnchanged(t *testing.T) {
	t.Parallel()
	loaded := readBack(t, "enrolled")
	replaced := edit(t, readFixture(t, "enrolled-replaced.nft.json"), `"right": "@manade-cp4"}}, {"match": {"op": "==", "left": {"payload": {"protocol": "ip", "field": "saddr"}}, "right": "@manade-probe4"}}, {"match": {"op": "==", "left": {"payload": {"protocol": "ip", "field": "daddr"}}, "right": "@manade-target4"}}, {"counter": {"packets": 0, "bytes": 0}}`,
		`"right": "@manade-cp4"}}, {"match": {"op": "==", "left": {"payload": {"protocol": "ip", "field": "saddr"}}, "right": "@manade-probe4"}}, {"match": {"op": "==", "left": {"payload": {"protocol": "ip", "field": "daddr"}}, "right": "@manade-target4"}}, {"counter": {"packets": 7, "bytes": 420}}`)
	if !strings.Contains(string(loaded), `"elem": ["192.168.1.80"]`) || !strings.Contains(string(replaced), `"192.168.1.81"`) {
		t.Fatal("the fixtures no longer differ as this test needs")
	}
	if err := generate(t, "enrolled").Compare(replaced); err != nil {
		t.Error(err)
	}
}

// A listing that lost an exception set, or whose marked accept moved off
// its port, differs.
func TestCompareNoticesAnExceptionChange(t *testing.T) {
	t.Parallel()
	rb := readBack(t, "enrolled")
	for _, tc := range []struct {
		name string
		rb   []byte
		want string
	}{
		{"setMissing", edit(t, rb, `{"set": {"family": "inet", "name": "manade-cpjoin6", "table": "manade", "type": "ipv6_addr", "handle": 11}}, `, ""), "set manade-cpjoin6 is missing"},
		{"markedPort", edit(t, rb, `"right": "@manade-cplast6"}}, {"match": {"op": "==", "left": {"payload": {"protocol": "tcp", "field": "dport"}}, "right": 7464}}`,
			`"right": "@manade-cplast6"}}, {"match": {"op": "==", "left": {"payload": {"protocol": "tcp", "field": "dport"}}, "right": 7465}}`), "chain output: rule 6 is"},
		{"unmarked", edit(t, rb, `{"match": {"op": "==", "left": {"meta": {"key": "mark"}}, "right": 19790}}, {"match": {"op": "==", "left": {"payload": {"protocol": "ip", "field": "daddr"}}, "right": "@manade-cp4"}}`,
			`{"match": {"op": "==", "left": {"payload": {"protocol": "ip", "field": "daddr"}}, "right": "@manade-cp4"}}`), "chain output: rule 3 is"},
		{"markedUncounted", edit(t, rb, `"right": "@manade-cp4"}}, {"match": {"op": "==", "left": {"payload": {"protocol": "tcp", "field": "dport"}}, "right": 7464}}, {"counter": {"packets": 0, "bytes": 0}}, {"accept": null}`,
			`"right": "@manade-cp4"}}, {"match": {"op": "==", "left": {"payload": {"protocol": "tcp", "field": "dport"}}, "right": 7464}}, {"accept": null}`), "chain output: rule 3 is"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			if err := generate(t, "enrolled").Compare(tc.rb); err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Errorf("Compare = %v, want %q", err, tc.want)
			}
		})
	}
}

// The lookups of a control plane's name are marked too: they go to the container's own
// resolvers alone, on the port of the DNS, and stand ahead of the IPv6 drop. No job gets a
// way there.
func TestGenerateTheLookupsOfAName(t *testing.T) {
	t.Parallel()
	in := scenarioInput(t, "enrolled")
	before, err := Generate(&in)
	if err != nil {
		t.Fatal(err)
	}
	cp := *in.ControlPlane
	cp.Resolvers = []netip.Addr{netip.MustParseAddr("192.168.1.1"), netip.MustParseAddr("fd00::1")}
	in.ControlPlane = &cp
	rs, err := Generate(&in)
	if err != nil {
		t.Fatal(err)
	}
	out := chainOf(t, rs, hookOutput)
	v6drop := index(out, func(r *rule) bool { return r.family == ipv6 && r.action == drop })
	for _, a := range cp.Resolvers {
		at := index(out, func(r *rule) bool {
			return r.mark && slices.Equal(r.daddr, []netip.Prefix{netip.PrefixFrom(a, a.BitLen())})
		})
		if at < 0 || at > v6drop {
			t.Errorf("the lookups at %s are let through at %d, the IPv6 drop is at %d", a, at, v6drop)
			continue
		}
		if r := out[at]; r.action != accept || r.proto != config.ProtocolBoth || !slices.Equal(r.dports, []config.PortRange{{First: 53, Last: 53}}) {
			t.Errorf("the lookups at %s: %s", a, r.nft())
		}
	}
	if a, b := chainOf(t, before, hookForward), chainOf(t, rs, hookForward); len(a) != len(b) {
		t.Errorf("the forward chain has %d rules and had %d", len(b), len(a))
	}
}

func TestADialTargetsText(t *testing.T) {
	t.Parallel()
	v4, v6 := netip.MustParseAddr("192.168.1.77"), netip.MustParseAddr("fd00::1")
	for text, want := range map[string]struct {
		t        Target
		name, ok bool
	}{
		"192.168.1.77:7464":                           {Target{Addrs: []netip.Addr{v4}, Port: 7464}, false, true},
		"[fd00::1]:7464":                              {Target{Addrs: []netip.Addr{v6}, Port: 7464}, false, true},
		Dial("cp.example:7464", nil):                  {Target{Port: 7464}, true, true},
		Dial("cp.example:7464", []netip.Addr{v4, v6}): {Target{Addrs: []netip.Addr{v4, v6}, Port: 7464}, true, true},
		"":               {},
		"cp.example":     {},
		"192.168.1.77:0": {Target{Addrs: []netip.Addr{v4}}, false, false},
	} {
		if got, name, ok := ParseDial(text); !reflect.DeepEqual(got, want.t) || name != want.name || ok != want.ok {
			t.Errorf("%q: %+v, %t, %t; want %+v", text, got, name, ok, want)
		}
	}
}
