// Package wall keeps the jobs of an executor away from the network around it.
//
// Every job has a Docker network of its own. A job that may use the internet
// has one whose bridge begins with [OpenPrefix]; it reaches public addresses
// and nothing else. Any other job has one that begins with [ShutPrefix] and
// leads to the [Gate] alone, which lets it through to GitHub by name.
//
// The rules live in the network namespace of the executor's container, never
// in the server's. What they do not name is dropped.
package wall

import (
	"errors"
	"fmt"
	"net/netip"
	"slices"
	"strings"
)

// How the bridges of the jobs' networks begin. An interface name holds at most
// 15 characters.
const (
	OpenPrefix = "mjo-"
	ShutPrefix = "mjs-"

	table = "manade"
)

// Closed are the IPv4 ranges no job reaches: private, shared, link-local and
// other addresses that are not on the internet.
var Closed = []netip.Prefix{
	netip.MustParsePrefix("0.0.0.0/8"),
	netip.MustParsePrefix("10.0.0.0/8"),
	netip.MustParsePrefix("100.64.0.0/10"),
	netip.MustParsePrefix("127.0.0.0/8"),
	netip.MustParsePrefix("169.254.0.0/16"),
	netip.MustParsePrefix("172.16.0.0/12"),
	netip.MustParsePrefix("192.0.0.0/24"),
	netip.MustParsePrefix("192.168.0.0/16"),
	netip.MustParsePrefix("198.18.0.0/15"),
	netip.MustParsePrefix("224.0.0.0/3"),
}

// Public reports whether a is an address on the IPv4 internet.
func Public(a netip.Addr) bool {
	a = a.Unmap()
	return a.Is4() && !slices.ContainsFunc(Closed, func(p netip.Prefix) bool { return p.Contains(a) })
}

// Rules is what the wall is built from.
type Rules struct {
	// Resolvers are the name servers the jobs' lookups go to. One in the home
	// network is reached on port 53 and nowhere else.
	Resolvers []netip.Addr
	// CallPort is the port on which the centre calls the executor.
	CallPort uint16
	// GatePort is the port of the [Gate].
	GatePort uint16
}

// NFT is the rules as `nft -f` takes them. They replace the wall that stands in
// one step, so there is no moment without one.
func (r Rules) NFT() (string, error) {
	if len(r.Resolvers) == 0 {
		return "", errors.New("wall: no name server is given")
	}
	if r.CallPort == 0 || r.GatePort == 0 || r.CallPort == r.GatePort {
		return "", errors.New("wall: two different ports are needed")
	}
	resolvers := make([]string, len(r.Resolvers))
	for i, a := range r.Resolvers {
		if a = a.Unmap(); !a.Is4() || a.IsUnspecified() || a.IsLoopback() || a.IsMulticast() {
			return "", fmt.Errorf("wall: %s is no IPv4 name server", a)
		}
		resolvers[i] = a.String()
	}
	closed := make([]string, len(Closed))
	for i, p := range Closed {
		closed[i] = p.String()
	}
	return fmt.Sprintf(`table inet %[1]s {}
delete table inet %[1]s
table inet %[1]s {
	set closed {
		type ipv4_addr
		flags interval
		elements = { %[2]s }
	}
	chain forward {
		type filter hook forward priority filter - 10; policy drop;
		ct state established,related accept
		iifname "%[4]s*" oifname != { "%[4]s*", "%[5]s*" } meta nfproto ipv4 ip daddr != @closed accept
		counter comment "forward"
	}
	chain input {
		type filter hook input priority filter - 10; policy drop;
		iifname "lo" accept
		ct state established,related accept
		iifname "%[5]s*" meta nfproto ipv4 tcp dport %[7]d accept
		iifname != { "%[4]s*", "%[5]s*" } meta nfproto ipv4 tcp dport %[6]d accept
		counter comment "input"
	}
	chain output {
		type filter hook output priority filter - 10; policy drop;
		oifname "lo" accept
		ct state established,related accept
		ip daddr { %[3]s } meta l4proto { tcp, udp } th dport 53 accept
		oifname != { "%[4]s*", "%[5]s*" } meta nfproto ipv4 ip daddr != @closed accept
		counter comment "output"
	}
}
`, table, strings.Join(closed, ", "), strings.Join(resolvers, ", "), OpenPrefix, ShutPrefix, r.CallPort, r.GatePort), nil
}
