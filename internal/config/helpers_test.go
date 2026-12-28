package config

import (
	"net/netip"
	"slices"
	"strings"
	"testing"
)

const hex64 = "0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef"

// valid answers settings no rule has anything against: host h with room and
// job rules, and profile p on it for one repository.
func valid() *Settings {
	s := Defaults()
	h, p := s.Hosts["default"], s.Profiles["default"]
	h.Room = &Room{MilliCPUs: 4000, Memory: 8 << 30}
	p.Hosts, p.Access = []string{"h"}, []string{"github:1"}
	s.Hosts, s.Profiles = map[string]Host{"h": h}, map[string]Profile{"p": p}
	return s
}

// changed answers valid settings with host h and profile p changed by change,
// which may be nil.
func changed(change func(h *Host, p *Profile)) *Settings {
	s := valid()
	if change != nil {
		h, p := s.Hosts["h"], s.Profiles["p"]
		change(&h, &p)
		s.Hosts["h"], s.Profiles["p"] = h, p
	}
	return s
}

// lines writes findings one per line, "path: code", one that stops a profile
// with its name in front.
func lines(all []Finding) string {
	out := make([]string, len(all))
	for i := range all {
		out[i] = all[i].String()
		if s := all[i].Stops; s != "" {
			out[i] = s + "! " + out[i]
		}
	}
	return strings.Join(out, "\n")
}

// checkFindings holds got to the lines of want, and each of them to what every
// finding is: a valid field, resting on itself among others.
func checkFindings(t *testing.T, got []Finding, want string) {
	t.Helper()
	if l := lines(got); l != want {
		t.Errorf("findings:\n%s\nwant:\n%s", l, want)
	}
	for _, f := range got {
		if !f.Valid() || !slices.Contains(f.RestsOn, f.Path) {
			t.Errorf("%s: valid %t, rests on %q", f.String(), f.Valid(), f.RestsOn)
		}
	}
}

func pfx(s string) netip.Prefix { return netip.MustParsePrefix(s) }

func pfxs(ss ...string) []netip.Prefix {
	out := make([]netip.Prefix, len(ss))
	for i, s := range ss {
		out[i] = pfx(s)
	}
	return out
}

func addrs(ss ...string) []netip.Addr {
	out := make([]netip.Addr, len(ss))
	for i, s := range ss {
		out[i] = netip.MustParseAddr(s)
	}
	return out
}

// open is an allow entry to dest, an address or a prefix, on TCP ports first to
// last.
func open(dest string, first, last uint16) Allow {
	var d Destination
	if err := d.UnmarshalText([]byte(dest)); err != nil {
		panic("fixture: " + dest)
	}
	return Allow{To: d, Protocol: ProtocolTCP, Ports: []PortRange{{first, last}}}
}

// wantErr asserts err holds every substring.
func wantErr(t *testing.T, err error, subs ...string) {
	t.Helper()
	if err == nil {
		t.Fatalf("err = nil, want %q", subs)
	}
	for _, s := range subs {
		if !strings.Contains(err.Error(), s) {
			t.Errorf("err = %q, want it to contain %q", err, s)
		}
	}
}
