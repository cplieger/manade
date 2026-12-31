package config

import (
	"encoding/json/jsontext"
	"encoding/json/v2"
	"errors"
	"maps"
	"net/netip"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"github.com/cplieger/go/core/errcode"
	"github.com/cplieger/go/core/jsonx"
)

// hostPart is what one host is sent of the settings, and all it applies: its own
// network and the container of each profile it serves. The host reads each container
// by itself, so that one it cannot read stops no other.
type hostPart[C Container | jsontext.Value] struct {
	// Containers are by profile name.
	Containers   map[string]C `json:"containers"`
	HostAddress  string       `json:"host_address"`
	Network      Network      `json:"network"`
	ImageRefresh Millis       `json:"image_refresh_ms"`
}

// Part answers the part of host h of c, in one text for equal settings.
func (c *Config) Part(h *Host) ([]byte, error) {
	p := hostPart[Container]{Network: h.Network, Containers: map[string]Container{}, HostAddress: c.Installation.HostAddress, ImageRefresh: c.Pool.ImageRefresh}
	for i := range c.Profiles {
		if pr := &c.Profiles[i]; slices.Contains(pr.Hosts, h.Name) {
			p.Containers[pr.Name] = pr.Container
		}
	}
	return json.Marshal(&p, json.Deterministic(true))
}

// PartError is a part a host cannot run: one that does not decode outside its
// containers, or whose network a rule refuses.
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
// it serves, or a *PartError. A profile a rule stops is left out, and so is one with a
// key that this version does not know, which can be a protection. The other
// findings against a profile do not stop it, since a host cannot tell one that
// was saved before its rule.
func ParsePart(self *Self, data []byte) (*Config, error) {
	var p hostPart[jsontext.Value]
	if path, code := read(data, &p); code != "" {
		return nil, &PartError{Findings: []Finding{{Path: path, Code: code}}}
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
	names, containers := slices.Sorted(maps.Keys(p.Containers)), map[string]Container{}
	for _, name := range names {
		if !profileNameRe.MatchString(name) {
			f.refuse(partContainers, errcode.FieldPattern)
			continue
		}
		at := partContainers + "[" + name + "]"
		var c Container
		if path, code := read(p.Containers[name], &c); code != "" {
			f.stop(name, strings.TrimSuffix(at+"."+path, "."), code)
			continue
		}
		containers[name] = c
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
			cfg.Profiles = append(cfg.Profiles, Profile{Name: name, Hosts: []string{self.Name}, Container: containers[name]})
		}
	}
	return cfg, nil
}

// read decodes data into v, or answers where its first mistake is and which: a decode
// stops there. No text of data is in it but the valid name of a profile, its only map.
func read(data []byte, v any) (path string, code errcode.Code) {
	err := jsonx.Unmarshal(data, v, jsonx.Limits{RefuseUnknownFields: true})
	if err == nil {
		return "", ""
	}
	e, ok := errors.AsType[*jsonx.Error](err)
	if !ok {
		return "", errcode.FieldMalformed
	}
	code = errcode.FieldMalformed
	switch e.Kind {
	case jsonx.UnknownField:
		code = errcode.FieldUnknown
	case jsonx.TooLong, jsonx.TooManyElements, jsonx.TooDeep:
		code = errcode.FieldRange
	}
	return e.Path(func(name string) (string, bool) {
		if !profileNameRe.MatchString(name) {
			name = "*"
		}
		return name, true
	}), code
}

// CheckDialAddress refuses an address a host could not dial: it wants an IPv4 literal, a
// bracketed IPv6 literal or a name of the DNS, with a port from 1 to 65535, and never the
// unspecified address, which names no machine. The error quotes nothing of raw.
func CheckDialAddress(raw string) error {
	ap, err := netip.ParseAddrPort(raw)
	switch {
	case err != nil:
		if _, _, ok := DialName(raw); ok {
			return nil
		}
		return errDialAddress
	case ap.Port() == 0 || ap.Addr().Zone() != "" || ap.Addr().Is4In6():
		return errDialAddress
	case ap.Addr().IsUnspecified():
		return errors.New("want the control plane's own address, not a wildcard address")
	}
	return nil
}

var errDialAddress = errors.New("want ip:port or name:port")

// dialNameRe is a name of the DNS whose last label is no number, or a program could read
// it as an address.
var dialNameRe = regexp.MustCompile(`^(?i:(?:[a-z0-9_](?:[a-z0-9_-]{0,61}[a-z0-9_])?\.)*[a-z](?:[a-z0-9-]{0,61}[a-z0-9])?)$`)

// DialName splits a dial address that is a name and a port; ok is false for any other.
func DialName(raw string) (name string, port uint16, ok bool) {
	name, p, found := strings.Cut(raw, ":")
	n, err := strconv.ParseUint(p, 10, 16)
	if !found || err != nil || n == 0 || p[0] == '0' || len(name) > 253 || !dialNameRe.MatchString(name) {
		return "", 0, false
	}
	return name, uint16(n), true
}
