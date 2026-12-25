package wall

import (
	"net/netip"
	"strings"
	"testing"
)

func TestPublic(t *testing.T) {
	for addr, want := range map[string]bool{
		"1.1.1.1": true, "140.82.121.6": true, "::ffff:140.82.121.6": true,
		"192.168.1.77": false, "::ffff:192.168.1.77": false, "10.1.2.3": false, "172.17.0.1": false, "172.32.0.1": true,
		"100.100.100.100": false, "169.254.169.254": false, "127.0.0.1": false, "0.0.0.0": false, "239.1.1.1": false, "255.255.255.255": false,
		"2606:4700::1111": false,
	} {
		if got := Public(netip.MustParseAddr(addr)); got != want {
			t.Errorf("Public(%s) = %t, want %t", addr, got, want)
		}
	}
}

func TestRules_everyChainIsClosedByDefault(t *testing.T) {
	text, err := Rules{Resolvers: []netip.Addr{netip.MustParseAddr("1.1.1.1"), netip.MustParseAddr("192.168.1.87")}, CallPort: 7464, GatePort: 3128}.NFT()
	if err != nil {
		t.Fatal(err)
	}
	if hooks, drops := strings.Count(text, " hook "), strings.Count(text, "policy drop;"); hooks != 3 || drops != 3 {
		t.Errorf("%d chains, %d of them drop by default, want 3 and 3:\n%s", hooks, drops, text)
	}
	if !strings.HasPrefix(text, "table inet manade {}\ndelete table inet manade\n") {
		t.Error("the rules do not replace the ones that stand in one step")
	}
	if !strings.Contains(text, "ip daddr { 1.1.1.1, 192.168.1.87 } meta l4proto { tcp, udp } th dport 53 accept") {
		t.Errorf("the name servers are not opened on port 53 alone:\n%s", text)
	}
}

func TestRules_refusals(t *testing.T) {
	one := []netip.Addr{netip.MustParseAddr("1.1.1.1")}
	for name, r := range map[string]Rules{
		"no name server":       {CallPort: 1, GatePort: 2},
		"IPv6 name server":     {Resolvers: []netip.Addr{netip.MustParseAddr("2606:4700::1111")}, CallPort: 1, GatePort: 2},
		"loopback name server": {Resolvers: []netip.Addr{netip.MustParseAddr("127.0.0.11")}, CallPort: 1, GatePort: 2},
		"no call port":         {Resolvers: one, GatePort: 2},
		"one port for both":    {Resolvers: one, CallPort: 2, GatePort: 2},
	} {
		if _, err := r.NFT(); err == nil {
			t.Errorf("%s: accepted", name)
		}
	}
}
