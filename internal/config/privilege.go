package config

import (
	"slices"
	"strconv"
	"strings"
)

// Privilege is what a profile's runners may do and reach beyond a confined
// job: each elevated field it sets, with its value, in Grants' order, and
// the posture of each host it lists (design §9.5 "A permission change
// replaces the group").
type Privilege struct {
	Postures map[string]Posture `json:"postures,omitempty"`
	Grants   []string           `json:"grants,omitempty"`
}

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

// Privilege answers the privilege of the profile named name, the zero
// Privilege for a name no profile holds.
func (c *Config) Privilege(name string) Privilege {
	pr, ok := c.Profile(name)
	if !ok {
		return Privilege{}
	}
	var pv Privilege
	for _, g := range pr.grants() {
		if g.value == "" {
			pv.Grants = append(pv.Grants, g.name)
		} else {
			pv.Grants = append(pv.Grants, g.name+"="+g.value)
		}
	}
	for _, hn := range pr.Hosts {
		if h, ok := c.Host(hn); ok {
			if pv.Postures == nil {
				pv.Postures = map[string]Posture{}
			}
			pv.Postures[hn] = h.Egress.posture()
		}
	}
	return pv
}

// Changes reports whether q grants other than p: an elevated field, the
// posture of a host both list, or an elevated host only one lists.
func (p *Privilege) Changes(q *Privilege) bool {
	if !slices.Equal(p.Grants, q.Grants) {
		return true
	}
	for name, a := range p.Postures {
		if b, ok := q.Postures[name]; ok && !a.equal(&b) || !ok && a.elevated() {
			return true
		}
	}
	for name, b := range q.Postures {
		if _, ok := p.Postures[name]; !ok && b.elevated() {
			return true
		}
	}
	return false
}

// elevated reports a posture that reaches more than the internet.
func (p *Posture) elevated() bool { return p.Open || len(p.Allow) > 0 }

func (p *Posture) equal(q *Posture) bool {
	return p.Open == q.Open && p.Internet == q.Internet && p.IPv6 == q.IPv6 &&
		slices.Equal(p.Allow, q.Allow) && slices.Equal(p.Block6, q.Block6)
}

func (e *Egress) posture() Posture {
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
