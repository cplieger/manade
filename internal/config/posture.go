package config

import (
	"slices"
	"strconv"
	"strings"
)

// Posture is what a runner on a host reaches (design §9.5 "A start requires
// its host posture"); each allow entry is written "<protocol> <prefix>
// <ports>" and each block6 entry as its prefix, each list sorted.
type Posture struct {
	Allow    []string `json:"allow,omitempty"`
	Block6   []string `json:"block6,omitempty"`
	Open     bool     `json:"open,omitzero"`
	Internet bool     `json:"internet,omitzero"`
	IPv6     bool     `json:"ipv6,omitzero"`
}

// NoWiderThan reports whether a runner at p reaches nothing a runner at q
// does not: p is not open, on the internet or on IPv6 where q is not, has
// no allow entry q lacks and, on IPv6, lacks no block6 entry q has (a
// posture off IPv6 reaches no IPv6 and holds no block6). Entries compare
// as written, so a reshaping that keeps reach (a port range split) is
// wider: a wait, never a widening missed.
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
	ports := make([]string, 0, len(a.Ports))
	for _, r := range a.Ports {
		s := strconv.Itoa(int(r.First))
		if r.Last != r.First {
			s += "-" + strconv.Itoa(int(r.Last))
		}
		ports = append(ports, s)
	}
	return protocol + " " + a.To.String() + " " + strings.Join(ports, ",")
}
