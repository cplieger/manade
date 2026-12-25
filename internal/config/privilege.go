package config

import "slices"

// Privilege is what a profile's runners may do and reach beyond a confined job:
// each elevated field it sets, with its value, in Grants' order, and the
// posture of each host it lists.
type Privilege struct {
	Postures map[string]Posture `json:"postures,omitempty"`
	Grants   []string           `json:"grants,omitempty"`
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
			pv.Postures[hn] = h.Egress.Posture()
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
