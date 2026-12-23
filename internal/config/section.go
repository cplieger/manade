package config

import (
	"net/netip"
	"time"

	"github.com/cplieger/go/errcode"
)

// docSection is a host's section: the settings document's vocabulary
// holding only what that host applies.
type docSection struct {
	Hosts    map[string]docHost    `json:"hosts"`
	Profiles map[string]docProfile `json:"profiles"`
	Images   docImages             `json:"images"`
	Pool     struct {
		HostAddress string `json:"host_address"`
	} `json:"pool"`
}

// ParseSection validates settings, the section the control plane delivered
// to host self, with the parser every write path runs, against self's
// ceiling. self.Name is a name CheckHostName takes, as readSelf checks of
// MANADE_HOST. A section names hosts[<self.Name>] alone, the profiles that host
// serves with no host list, images.refresh and pool.host_address; capacity,
// a drain, a profile's host order and the pool's state are the pool's, never
// a host's. It answers the model holding that one host, each profile listing
// it, or FieldErrors.
func ParseSection(self *Self, settings []byte) (*Config, error) {
	var d docSection
	if err := decode(settings, &d, sectionKeys(self.Name)); err != nil {
		return nil, err
	}
	var p problems
	cfg := &Config{Self: self, ceilings: map[string]*Ceiling{self.Name: &self.Ceiling}}
	present(&p, "images.refresh", string(d.Images.Refresh))
	refresh := parseRefresh(&p, "images.refresh", string(d.Images.Refresh))
	if h, ok := d.host(self.Name, refresh, &p); ok {
		cfg.Hosts = []Host{h}
	}
	cfg.Profiles = d.profiles(self.Name, &p)
	if a := d.Pool.HostAddress; a != "" {
		p.add("pool.host_address", CheckDialAddress(a))
		cfg.HostAddress = a
	}
	if err := p.err(); err != nil {
		return nil, err
	}
	cfg.check(&p)
	if err := p.err(); err != nil {
		return nil, err
	}
	return cfg, nil
}

const sectionHostRule = "a section holds only this host's settings, named by its MANADE_HOST"

// sectionKeys is the key rule of host self's section: its hosts map takes
// self's name alone, and its other maps keep the document's rules.
func sectionKeys(self string) keyRule {
	return func(table, key string) error {
		if table == hostsTable && key != self {
			return &problemError{text: sectionHostRule, code: errcode.FieldUnknown}
		}
		return documentKeys(table, key)
	}
}

// host parses the section's one host, name, the one hosts key its section
// takes.
func (d *docSection) host(name string, refresh time.Duration, p *problems) (Host, bool) {
	if len(entries(p, sectionKeys(name), hostsTable, d.Hosts)) == 0 {
		p.required(HostPath(name))
		return Host{}, false
	}
	dh := d.Hosts[name]
	path := HostPath(name)
	if dh.Capacity != nil {
		p.refuse(path+".capacity", errcode.FieldUnknown, "refused: capacity is the pool's setting, never part of a host's section")
	}
	if dh.Accepting != "" {
		p.refuse(path+".accepting", errcode.FieldUnknown, "refused: a drain is the pool's setting, never part of a host's section")
	}
	// The pool's settings are refused above; cleared, the host parse reads
	// neither.
	dh.Capacity, dh.Accepting = nil, ""
	h := dh.parse(name, path, refresh, p)
	h.Accepting = true
	return h, true
}

// profiles parses the section's profiles, each served by host, refusing
// what is the pool's: their host order and state.
func (d *docSection) profiles(host string, p *problems) []Profile {
	out := make([]Profile, 0, len(d.Profiles))
	for _, name := range entries(p, sectionKeys(host), profilesTable, d.Profiles) {
		dp := d.Profiles[name]
		at := profilePath(name) + "."
		if dp.Hosts != nil {
			p.refuse(at+"hosts", errcode.FieldUnknown, "refused: the profile's hosts are the pool's; a section lists only the profiles this host serves")
		}
		if dp.Deleting != "" {
			p.refuse(at+"deleting", errcode.FieldUnknown, "refused: the pool's state, never part of a host's section")
		}
		if dp.Retiring != nil {
			p.refuse(at+"retiring", errcode.FieldUnknown, "refused: the pool's state, never part of a host's section")
		}
		if dp.Access != nil {
			p.refuse(at+"access", errcode.FieldUnknown, "refused: the profile's access is the pool's; a section names no repository")
		}
		dp.Hosts, dp.Deleting, dp.Retiring, dp.Access = nil, "", nil, nil
		pr := dp.parse(name, p)
		pr.Hosts = []string{host}
		out = append(out, pr)
	}
	return out
}

// CheckDialAddress refuses an address a host could not dial without a
// lookup: an IPv4 literal or a bracketed IPv6 literal, with a port from 1 to
// 65535, and never the unspecified address, which names no machine. The
// error quotes nothing of raw.
func CheckDialAddress(raw string) error {
	ap, err := netip.ParseAddrPort(raw)
	switch {
	case err != nil || ap.Port() == 0 || ap.Addr().Zone() != "" || ap.Addr().Is4In6():
		return invalid("want ip:port: hosts dial an IP address")
	case ap.Addr().IsUnspecified():
		return invalid("want the control plane's own IP, not a wildcard address")
	}
	return nil
}
