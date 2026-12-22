package config

import (
	"cmp"
	"slices"
	"strconv"
	"strings"
)

// Posture is what a runner on a host reaches. Each allow entry is written
// "<protocol> <prefix> <ports>", its port ranges sorted, and each block6
// entry as its prefix; each list is sorted, so an order grants nothing.
type Posture struct {
	Allow    []string `json:"allow,omitempty"`
	Block6   []string `json:"block6,omitempty"`
	Open     bool     `json:"open,omitzero"`
	Internet bool     `json:"internet,omitzero"`
	IPv6     bool     `json:"ipv6,omitzero"`
}

// NoWiderThan compares p with q entry by entry, conservatively: true when
// p is not open, on the internet or on IPv6 where q is not, has no allow
// entry q lacks and, on IPv6, lacks no block6 entry q has (a posture off
// IPv6 reaches no IPv6 and holds no block6). A reshaping that keeps reach,
// such as a port range split, answers false: a wait, never a widening
// missed.
func (p *Posture) NoWiderThan(q *Posture) bool {
	return (!p.Open || q.Open) && (!p.Internet || q.Internet) && (!p.IPv6 || q.IPv6) &&
		subset(p.Allow, q.Allow) && (!p.IPv6 || subset(q.Block6, p.Block6))
}

func subset(a, b []string) bool {
	return !slices.ContainsFunc(a, func(s string) bool { return !slices.Contains(b, s) })
}

// Posture answers the posture a runner under e has.
func (e *Egress) Posture() Posture {
	p := Posture{Open: e.Open, Internet: e.Internet, IPv6: e.IPv6}
	for _, a := range e.Allow {
		p.Allow = append(p.Allow, a.text())
	}
	for _, b := range e.Block6 {
		p.Block6 = append(p.Block6, b.String())
	}
	slices.Sort(p.Allow)
	slices.Sort(p.Block6)
	return p
}

func (a *Allow) text() string {
	protocol := map[Protocol]string{ProtocolTCP: "tcp", ProtocolUDP: "udp", ProtocolBoth: "both"}[a.Protocol]
	ranges := slices.SortedFunc(slices.Values(a.Ports), func(x, y PortRange) int {
		return cmp.Or(cmp.Compare(x.First, y.First), cmp.Compare(x.Last, y.Last))
	})
	ports := make([]string, 0, len(ranges))
	for _, r := range ranges {
		s := strconv.Itoa(int(r.First))
		if r.Last != r.First {
			s += "-" + strconv.Itoa(int(r.Last))
		}
		ports = append(ports, s)
	}
	return protocol + " " + a.To.String() + " " + strings.Join(ports, ",")
}
