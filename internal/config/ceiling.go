package config

import (
	"errors"
	"fmt"
	"net/netip"
	"slices"
	"strings"

	"github.com/cplieger/go/core/envx"
)

// Ceiling is what a host's own environment lets a delivered section set,
// which no section exceeds. The zero Ceiling is the shipped default: no
// open egress, the internet allowed, no IPv6 and no private destination.
type Ceiling struct {
	// Private is MANADE_ALLOW_PRIVATE: the private IPv4 and the IPv6
	// prefixes an allow entry or a resolver may lie inside.
	Private []netip.Prefix `json:"private,omitempty"`
	// Block is MANADE_BLOCK: addresses and prefixes of either family dropped
	// ahead of every accept a section controls.
	Block []netip.Prefix `json:"block,omitempty"`
	// Warnings name each value read as its narrower meaning.
	Warnings []string `json:"-"`
	// Open is MANADE_ALLOW_OPEN.
	Open bool `json:"open,omitempty"`
	// NoInternet is MANADE_ALLOW_INTERNET=false, which pins
	// egress.internet to false.
	NoInternet bool `json:"no_internet,omitempty"`
	// IPv6 is MANADE_ALLOW_IPV6.
	IPv6 bool `json:"ipv6,omitempty"`
}

// readCeiling reads the ceiling's variables. A toggle that is neither true
// nor false, and a malformed MANADE_ALLOW_PRIVATE entry, read as the
// narrower reach with a warning; a malformed MANADE_BLOCK entry is an
// error, since skipping it would widen reach.
func readCeiling() (Ceiling, error) {
	var c Ceiling
	c.Open = c.toggle(envx.K("MANADE_ALLOW_OPEN"), false)
	c.NoInternet = !c.toggle(envx.K("MANADE_ALLOW_INTERNET"), true)
	c.IPv6 = c.toggle(envx.K("MANADE_ALLOW_IPV6"), false)
	for _, e := range listEnv(envx.K("MANADE_ALLOW_PRIVATE")) {
		pfx, err := parsePrefix(e.raw)
		if err != nil {
			c.Warnings = append(c.Warnings, fmt.Sprintf("MANADE_ALLOW_PRIVATE: skipped entry %d, which is not an address or a masked prefix", e.pos))
			continue
		}
		c.Private = append(c.Private, pfx)
	}
	var errs []error
	for _, e := range listEnv(envx.K("MANADE_BLOCK")) {
		pfx, err := parsePrefix(e.raw)
		if err != nil {
			errs = append(errs, fmt.Errorf("MANADE_BLOCK: entry %d: %w", e.pos, err))
			continue
		}
		c.Block = append(c.Block, pfx)
	}
	return c, errors.Join(errs...)
}

// checkNamed holds a host told to learn none of the machine's addresses to
// its MANADE_BLOCK: without an IPv4 entry a router may lead jobs home, which
// is a warning; without an IPv6 one they would reach the machine's network
// itself, which is an error.
func (c *Ceiling) checkNamed() error {
	names := func(is func(netip.Addr) bool) bool {
		return slices.ContainsFunc(c.Block, func(p netip.Prefix) bool { return is(p.Addr()) })
	}
	if !names(netip.Addr.Is4) {
		c.Warnings = append(c.Warnings, "MANADE_ADDRESS_ECHO=none: jobs with internet access can reach this machine's own public IPv4 address; list it in MANADE_BLOCK")
	}
	if c.IPv6 && !c.NoInternet && !names(netip.Addr.Is6) {
		return errors.New("MANADE_ADDRESS_ECHO=none with MANADE_ALLOW_IPV6=true: list this machine's IPv6 network in MANADE_BLOCK, such as 2001:db8:1::/48")
	}
	return nil
}

// toggle reads key, which only true or false sets; unset is def, and any
// other value reads false, the narrower reach of every ceiling toggle.
func (c *Ceiling) toggle(key envx.Key, def bool) bool {
	switch raw := envx.String(key); raw {
	case "":
		return def
	case "true":
		return true
	case "false":
		return false
	default:
		c.Warnings = append(c.Warnings, key.String()+": the value is neither true nor false, so it reads false")
		return false
	}
}

// envEntry is one entry of a comma-separated variable and its position,
// counted from 1 with blank entries included.
type envEntry struct {
	raw string
	pos int
}

// listEnv answers key's non-blank comma-separated entries in order.
func listEnv(key envx.Key) []envEntry {
	var out []envEntry
	i := 0
	for entry := range strings.SplitSeq(envx.String(key), ",") {
		i++
		if entry = strings.TrimSpace(entry); entry != "" {
			out = append(out, envEntry{raw: entry, pos: i})
		}
	}
	return out
}

// globalUnicast6 is the IPv6 space a host pinned off the internet opens no
// resolver in.
var globalUnicast6 = netip.MustParsePrefix("2000::/3")

// check refuses what the ceiling does not let n, at path at, set; checkAllow
// bounds its allow entries. An open host's ceiling bounds no resolver, since it
// loads no egress rule.
func (c *Ceiling) check(f *findings, n *Network, at string) {
	e := &n.Egress
	for _, x := range []struct {
		field string
		over  bool
	}{{"open", e.Open && (!c.Open || c.NoInternet)}, {"internet", e.Internet && !e.Open && c.NoInternet}, {"ipv6", e.IPv6 && !c.IPv6}} {
		if x.over {
			f.refuse(at+".egress."+x.field, codeHostForbids)
		}
	}
	if !e.Open {
		c.checkResolvers(f, n, at+".dns")
	}
}

// checkResolvers passes over the resolvers that the settings' own rules refuse.
func (c *Ceiling) checkResolvers(f *findings, n *Network, list string) {
	for i, r := range n.DNS {
		one := netip.PrefixFrom(r, r.BitLen())
		public := r.Is4() && !within(one, PrivateRanges) || globalUnicast6.Contains(r)
		switch {
		case r.Is4In6() || !r.IsGlobalUnicast() || r.Is6() && !n.Egress.IPv6:
		case within(one, c.Block):
			f.refuse(entry(list, i), codeHostBlocks, list)
		case public && c.NoInternet && !slices.Contains(DefaultDNS, r), (r.Is6() || !public) && !within(one, c.Private):
			f.refuse(entry(list, i), codeHostForbids, list)
		}
	}
}

// checkAllow refuses an allow entry the ceiling does not reach, one the
// settings' own rules accept: a private IPv4 or an IPv6 prefix.
func (c *Ceiling) checkAllow(f *findings, to netip.Prefix, p, list string) {
	switch {
	case within(to, c.Block):
		f.refuse(p, codeHostBlocks, list)
	case !within(to, c.Private):
		f.refuse(p, codeHostForbids, list)
	}
}
