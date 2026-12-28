package config

import (
	"errors"
	"net/netip"
	"slices"
	"strconv"
	"strings"
)

// Egress is what a host's jobs reach beyond GitHub.
type Egress struct {
	Allow []Allow `json:"allow"`
	// Block6 are IPv6 prefixes no job reaches.
	Block6   []netip.Prefix `json:"block6"`
	Internet bool           `json:"internet"`
	// Open loads no egress rule at all. It stands with Internet true and
	// nothing else.
	Open bool `json:"open"`
	IPv6 bool `json:"ipv6"`
}

// Allow is one private destination jobs may reach.
type Allow struct {
	To       Destination `json:"to"`
	Protocol Protocol    `json:"protocol"`
	Ports    []PortRange `json:"ports"`
}

// AllowsTCP reports whether an allow entry passes TCP to addr on port.
func (e *Egress) AllowsTCP(addr netip.Addr, port uint16) bool {
	return slices.ContainsFunc(e.Allow, func(a Allow) bool {
		return a.Protocol != ProtocolUDP && a.To.Contains(addr) &&
			slices.ContainsFunc(a.Ports, func(r PortRange) bool { return r.First <= port && port <= r.Last })
	})
}

// Protocol is an allow entry's transport.
type Protocol string

// The protocols.
const (
	ProtocolTCP  Protocol = "tcp"
	ProtocolUDP  Protocol = "udp"
	ProtocolBoth Protocol = "both"
)

// values lists the protocols.
func (Protocol) values() []string {
	return []string{string(ProtocolTCP), string(ProtocolUDP), string(ProtocolBoth)}
}

// Destination is an address range, written as a masked prefix or as one
// address.
type Destination struct{ netip.Prefix }

var errDestination = errors.New("want an IP address or a prefix such as 10.0.0.0/24")

// UnmarshalText reads an address as its own /32 or /128.
func (d *Destination) UnmarshalText(b []byte) error {
	p, err := parsePrefix(string(b))
	if err != nil {
		return errDestination
	}
	d.Prefix = p
	return nil
}

// parsePrefix accepts an address, read as its own /32 or /128, or a masked
// prefix. Its error quotes nothing of raw.
func parsePrefix(raw string) (netip.Prefix, error) {
	if a, err := netip.ParseAddr(raw); err == nil && a.Zone() == "" {
		return netip.PrefixFrom(a, a.BitLen()), nil
	}
	p, err := netip.ParsePrefix(raw)
	if err != nil || p != p.Masked() {
		return netip.Prefix{}, errDestination
	}
	return p, nil
}

// PortRange is an inclusive port range, written 8000-8100; a single port has
// First == Last and is written alone.
type PortRange struct{ First, Last uint16 }

var errPorts = errors.New("want a port from 1 to 65535 or a range such as 8000-8100")

func (r PortRange) String() string {
	s := strconv.Itoa(int(r.First))
	if r.Last != r.First {
		s += "-" + strconv.Itoa(int(r.Last))
	}
	return s
}

// MarshalText writes r as UnmarshalText reads it.
func (r PortRange) MarshalText() ([]byte, error) { return []byte(r.String()), nil }

// UnmarshalText reads a port or a range of them.
func (r *PortRange) UnmarshalText(b []byte) error {
	lo, hi, isRange := strings.Cut(string(b), "-")
	if !isRange {
		hi = lo
	}
	first, err1 := strconv.ParseUint(lo, 10, 16)
	last, err2 := strconv.ParseUint(hi, 10, 16)
	if err1 != nil || err2 != nil || first == 0 || last < first {
		return errPorts
	}
	r.First, r.Last = uint16(first), uint16(last)
	return nil
}
