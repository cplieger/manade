package config

import (
	"strings"
	"testing"
)

// ceilingCase is a network under a ceiling and the finding it gets on the host
// itself, or none.
type ceilingCase struct {
	change  func(h *Host)
	want    string
	ceiling Ceiling
}

func egress(e Egress) func(*Host) { return func(h *Host) { h.Egress = e } }

func dns(e Egress, resolvers ...string) func(*Host) {
	return func(h *Host) { h.Egress, h.DNS = e, addrs(resolvers...) }
}

// The host's own and learned /64 in these cases are 2001:db8:2:1::/64 and
// 2001:db8:2:2::/64, which no ceiling below lists.
var ceilingCases = map[string]ceilingCase{
	"open without the line":      {egress(Egress{Open: true, Internet: true}), ".egress.open: host_forbids", Ceiling{}},
	"open on a pinned host":      {egress(Egress{Open: true, Internet: true}), ".egress.open: host_forbids", Ceiling{Open: true, NoInternet: true}},
	"internet on a pinned host":  {egress(Egress{Internet: true}), ".egress.internet: host_forbids", Ceiling{NoInternet: true}},
	"ipv6 without the line":      {egress(Egress{IPv6: true}), ".egress.ipv6: host_forbids", Ceiling{}},
	"allow outside the line":     {egress(Egress{Allow: []Allow{open("10.0.0.50", 5432, 5432)}}), ".egress.allow[0].to: host_forbids", Ceiling{Private: pfxs("192.168.0.0/16")}},
	"allow without a line":       {egress(Egress{Allow: []Allow{open("10.0.0.0/24", 5432, 5432)}}), ".egress.allow[0].to: host_forbids", Ceiling{}},
	"ipv6 allow outside":         {egress(Egress{IPv6: true, Allow: []Allow{open("fd00:2::5", 5432, 5432)}}), ".egress.allow[0].to: host_forbids", Ceiling{IPv6: true, Private: pfxs("fd00:1::/48")}},
	"allow over the own /64":     {egress(Egress{IPv6: true, Allow: []Allow{open("2001:db8:2:1::/64", 443, 443)}}), ".egress.allow[0].to: host_forbids", Ceiling{IPv6: true, Private: pfxs("2001:db8:1::/48")}},
	"allow over the learned /64": {egress(Egress{IPv6: true, Allow: []Allow{open("2001:db8:2::/48", 443, 443)}}), ".egress.allow[0].to: host_forbids", Ceiling{IPv6: true, Private: pfxs("2001:db8:1::/48")}},
	"allow over a block, outside": {
		egress(Egress{IPv6: true, Allow: []Allow{open("2001:db8:1::/48", 443, 443)}}), ".egress.allow[0].to: host_forbids",
		Ceiling{IPv6: true, Private: pfxs("2001:db8:1:7::/64"), Block: pfxs("2001:db8:1:5::/64")},
	},
	"allow inside a block": {
		egress(Egress{IPv6: true, Allow: []Allow{open("2001:db8:1:5::/80", 443, 443)}}), ".egress.allow[0].to: host_blocks",
		Ceiling{IPv6: true, Private: pfxs("2001:db8:1::/48"), Block: pfxs("2001:db8:1:5::/64")},
	},
	"public allow, pinned":         {egress(Egress{Allow: []Allow{open("8.8.4.4", 443, 443)}}), ".egress.allow[0].to: address_not_private", Ceiling{NoInternet: true}},
	"public resolver, pinned":      {dns(Egress{}, "1.1.1.1", "9.9.9.9"), ".dns[1]: host_forbids", Ceiling{NoInternet: true}},
	"public ipv6 resolver, pinned": {dns(Egress{IPv6: true}, "2606:4700:4700::1111"), ".dns[0]: host_forbids", Ceiling{NoInternet: true, IPv6: true, Private: pfxs("2606:4700::/32")}},
	"private resolver, no line":    {dns(Egress{}, "192.168.1.53"), ".dns[0]: host_forbids", Ceiling{}},
	"ipv6 resolver outside":        {dns(Egress{IPv6: true}, "fd00::53"), ".dns[0]: host_forbids", Ceiling{IPv6: true, Private: pfxs("fd00:1::/48")}},
	"link-local resolver":          {dns(Egress{IPv6: true}, "fe80::1"), ".dns[0]: pattern", Ceiling{IPv6: true, Private: pfxs("fe80::/10")}},
	"resolver in the learned /64":  {dns(Egress{IPv6: true}, "2001:db8:2:2::53"), ".dns[0]: host_forbids", Ceiling{IPv6: true, Private: pfxs("fd00::/8")}},
	"resolver inside a block":      {dns(Egress{IPv6: true}, "2001:db8:1:5::53"), ".dns[0]: host_blocks", Ceiling{IPv6: true, Private: pfxs("2001:db8:1::/48"), Block: pfxs("2001:db8:1:5::/64")}},

	"the defaults":           {egress(Egress{}), "", Ceiling{}},
	"the defaults, pinned":   {egress(Egress{}), "", Ceiling{NoInternet: true}},
	"a mapped resolver":      {dns(Egress{}, "::ffff:10.0.0.53"), "", Ceiling{Private: pfxs("10.0.0.0/8")}},
	"an open host's":         {dns(Egress{Open: true, Internet: true}, "192.168.1.53"), "", Ceiling{Open: true}},
	"a covered learned /64":  {dns(Egress{IPv6: true}, "2001:db8:2:2::53"), "", Ceiling{IPv6: true, Private: pfxs("2001:db8:2:2::/64")}},
	"a block of its own":     {egress(Egress{IPv6: true, Block6: pfxs("2001:db8:9::/48")}), "", Ceiling{IPv6: true, Block: pfxs("2001:db8:1:5::/64")}},
	"global ipv6, pinned":    {egress(Egress{IPv6: true, Allow: []Allow{open("2001:db8:1::/48", 443, 443)}}), "", Ceiling{NoInternet: true, IPv6: true, Private: pfxs("2001:db8:1::/48")}},
	"allow around the block": {egress(Egress{IPv6: true, Allow: []Allow{open("2001:db8:1::/48", 443, 443)}}), "", Ceiling{IPv6: true, Private: pfxs("2001:db8:1::/48"), Block: pfxs("2001:db8:1:5::/64")}},
	"within the ceiling": {
		dns(Egress{IPv6: true, Allow: []Allow{open("10.0.0.50", 5432, 5432), open("fd00::5", 53, 53)}}, "10.0.0.53", "fd00::53", "1.1.1.1"), "",
		Ceiling{IPv6: true, Private: pfxs("10.0.0.0/8", "fd00::/8")},
	},
}

// The host judges its part by its own ceiling, and the control plane the same
// network by the ceiling the host last reported: both find the same.
func TestTheCeilingHoldsOnBothSides(t *testing.T) {
	t.Parallel()
	for name, tc := range ceilingCases {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			s := changed(func(h *Host, _ *Profile) { tc.change(h) })
			cfg := s.Config(nil)
			part, err := cfg.Part(&cfg.Hosts[0])
			if err != nil {
				t.Fatal(err)
			}
			_, err = ParsePart(&Self{Name: "h", Ceiling: tc.ceiling}, part)
			got, want := "", tc.want
			if pe, ok := err.(*PartError); ok {
				got = lines(pe.Findings)
			}
			if want != "" {
				want = "network" + want
			}
			if got != want {
				t.Errorf("the host finds %q, want %q", got, want)
			}
			if want != "" {
				want = "hosts[h]." + want
			}
			checkFindings(t, Check(s, map[string]*Ceiling{"h": &tc.ceiling}), want)
		})
	}
}

// A host that has never reported its ceiling is judged without one.
func TestNoReportedCeiling(t *testing.T) {
	t.Parallel()
	for name, change := range map[string]func(*Host){
		"open": egress(Egress{Open: true, Internet: true}),
		"ipv6": dns(Egress{IPv6: true, Allow: []Allow{open("fd00::5", 53, 53)}}, "192.168.1.53"),
	} {
		s := changed(func(h *Host, _ *Profile) { change(h) })
		if got := lines(Check(s, map[string]*Ceiling{"lan": {}})); strings.TrimSpace(got) != "" {
			t.Errorf("%s: %s, want nothing", name, got)
		}
	}
}
