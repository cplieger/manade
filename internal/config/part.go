package config

import (
	"encoding/json/v2"
	"errors"
	"maps"
	"net/netip"
	"slices"
	"strings"

	"github.com/cplieger/go/core/errcode"
	"github.com/cplieger/go/core/jsonx"
)

// hostPart is what one host is sent of the settings, and all it applies: its own
// network and the container of each profile it serves.
type hostPart struct {
	// Containers are by profile name.
	Containers   map[string]Container `json:"containers"`
	HostAddress  string               `json:"host_address"`
	Network      Network              `json:"network"`
	ImageRefresh Millis               `json:"image_refresh_ms"`
}

// Part answers the part of host h of c, in one text for equal settings.
func (c *Config) Part(h *Host) ([]byte, error) {
	p := hostPart{Network: h.Network, Containers: map[string]Container{}, HostAddress: c.Installation.HostAddress, ImageRefresh: c.Pool.ImageRefresh}
	for i := range c.Profiles {
		if pr := &c.Profiles[i]; slices.Contains(pr.Hosts, h.Name) {
			p.Containers[pr.Name] = pr.Container
		}
	}
	return json.Marshal(&p, json.Deterministic(true))
}

// PartError is a part a host cannot run: one that does not decode, or whose
// network a rule refuses.
type PartError struct{ Findings []Finding }

func (e *PartError) Error() string {
	lines := make([]string, len(e.Findings))
	for i := range e.Findings {
		lines[i] = e.Findings[i].String()
	}
	return "config: the part is refused: " + strings.Join(lines, "; ")
}

// String is f for a log: its path and its code.
func (f *Finding) String() string { return f.Path + ": " + string(f.Code) }

// The paths of a part's members.
const (
	partNetwork    = "network"
	partContainers = "containers"
)

// ParsePart reads the part the control plane sent host self and judges it by
// the rules of the settings and by what only the host knows, its ceiling and
// its own folders. It answers the model holding that one host with the profiles
// it serves, or a *PartError. A profile a rule stops is left out. The other
// findings against a profile do not stop it, since a host cannot tell one that
// was saved before its rule.
func ParsePart(self *Self, data []byte) (*Config, error) {
	var p hostPart
	if err := decode(data, &p); err != nil {
		return nil, err
	}
	var f findings
	if p.HostAddress != "" && CheckDialAddress(p.HostAddress) != nil {
		f.refuse("host_address", errcode.FieldPattern)
	}
	pl := &placement{net: &p.Network, at: partNetwork, protected: self.Protected()}
	f.network(pl, controlPlaneAddrs(p.HostAddress, self.ControlPlane.Addr), &self.Ceiling)
	if len(f.all) > 0 {
		return nil, &PartError{Findings: f.all}
	}
	names := slices.Sorted(maps.Keys(p.Containers))
	for _, name := range names {
		if !profileNameRe.MatchString(name) {
			f.refuse(partContainers, errcode.FieldPattern)
			continue
		}
		at := partContainers + "[" + name + "]"
		c := p.Containers[name]
		f.container(name, &c, at)
		f.placed(name, &c, at, pl, partContainers)
	}
	f.nesting(pl)
	cfg := &Config{
		Self: self, Findings: f.all, Pool: Pool{ImageRefresh: max(p.ImageRefresh, MillisOf(minRefresh))}, Installation: Installation{HostAddress: p.HostAddress},
		Hosts: []Host{{Name: self.Name, Network: p.Network}},
	}
	for _, name := range names {
		if profileNameRe.MatchString(name) && !slices.ContainsFunc(f.all, func(x Finding) bool { return x.Stops == name }) {
			cfg.Profiles = append(cfg.Profiles, Profile{Name: name, Hosts: []string{self.Name}, Container: p.Containers[name]})
		}
	}
	return cfg, nil
}

// decode reads a part, or answers its first mistake as the one refusal: a
// decode stops there. No text of the part is in it but the valid name of a
// profile, its only map.
func decode(data []byte, p *hostPart) error {
	err := jsonx.Unmarshal(data, p, jsonx.Limits{RefuseUnknownFields: true})
	if err == nil {
		return nil
	}
	e, ok := errors.AsType[*jsonx.Error](err)
	if !ok {
		return err
	}
	code := errcode.FieldMalformed
	switch e.Kind {
	case jsonx.UnknownField:
		code = errcode.FieldUnknown
	case jsonx.TooLong, jsonx.TooManyElements, jsonx.TooDeep:
		code = errcode.FieldRange
	}
	path := e.Path(func(name string) (string, bool) {
		if !profileNameRe.MatchString(name) {
			name = "*"
		}
		return name, true
	})
	return &PartError{Findings: []Finding{{Path: path, Code: code}}}
}

// CheckDialAddress refuses an address a host could not dial without a
// lookup: an IPv4 literal or a bracketed IPv6 literal, with a port from 1 to
// 65535, and never the unspecified address, which names no machine. The
// error quotes nothing of raw.
func CheckDialAddress(raw string) error {
	ap, err := netip.ParseAddrPort(raw)
	switch {
	case err != nil || ap.Port() == 0 || ap.Addr().Zone() != "" || ap.Addr().Is4In6():
		return errors.New("want ip:port: hosts dial an IP address")
	case ap.Addr().IsUnspecified():
		return errors.New("want the control plane's own IP, not a wildcard address")
	}
	return nil
}
