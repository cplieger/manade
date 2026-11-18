package host

import (
	"context"
	"errors"
	"net/netip"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/cplieger/manade/internal/config"
	"github.com/cplieger/manade/internal/egress"
	"github.com/cplieger/manade/internal/hostlink"
)

// The exception sets follow the link's dial targets (§6.2, §8.2).
func TestTheLinksDialTargets(t *testing.T) {
	id, _ := testIdentity(t, "nas", time.Now().AddDate(1, 0, 0))
	id.Newest, id.LastGood = "new.example:7464", "10.0.0.2:7464"
	nasToken, nas := tokenFor(t, "nas", "join.example:7464")
	lanToken, _ := tokenFor(t, "lan", "join.example:7464")
	for name, tc := range map[string]struct {
		self     *config.Self
		id       *identity
		want     egress.Dials
		enrolled bool
	}{
		"a socket host":           {self: selfWith(t, "", "", "")},
		"an enrolled host":        {self: selfWith(t, "", "", ""), id: id, enrolled: true, want: egress.Dials{Newest: id.Newest, LastGood: id.LastGood}},
		"the override alone":      {self: selfWith(t, "", "", "10.0.0.5:7464"), id: id, enrolled: true, want: egress.Dials{Newest: "10.0.0.5:7464"}},
		"a first join":            {self: selfWith(t, "", nasToken, ""), enrolled: true, want: egress.Dials{Join: nas.Address}},
		"a first join's override": {self: selfWith(t, "", nasToken, "10.0.0.5:7464"), enrolled: true, want: egress.Dials{Newest: "10.0.0.5:7464"}},
		"a re-join":               {self: selfWith(t, "", nasToken, ""), id: id, enrolled: true, want: egress.Dials{Newest: id.Newest, LastGood: id.LastGood, Join: nas.Address}},
		"another host's token":    {self: selfWith(t, "", lanToken, ""), id: id, enrolled: true, want: egress.Dials{Newest: id.Newest, LastGood: id.LastGood}},
		"a rename":                {self: selfWith(t, "lan", lanToken, ""), id: id, enrolled: true, want: egress.Dials{Join: "join.example:7464"}},
		"a refused rename":        {self: selfWith(t, "lan", nasToken, ""), id: id, enrolled: true},
	} {
		t.Run(strings.ReplaceAll(name, "'", ""), func(t *testing.T) {
			got, enrolled := linkOf(t, tc.self, tc.id).dials()
			if got != tc.want || enrolled != tc.enrolled {
				t.Errorf("dials = %+v, %t; want %+v, %t", got, enrolled, tc.want, tc.enrolled)
			}
		})
	}
	t.Run("aRefusalEmptiesTheJoinTarget", func(t *testing.T) {
		l := linkOf(t, selfWith(t, "", nasToken, ""), id)
		var changes int
		l.changed = func() { changes++ }
		l.joinRefused("refused")
		if got, _ := l.dials(); got.Join != "" || changes != 1 {
			t.Errorf("dials = %+v after %d changes, want the join target gone after one", got, changes)
		}
	})
	t.Run("eachAddressWriteIsAChange", func(t *testing.T) {
		l := linkOf(t, selfWith(t, "", "", ""), id)
		var changes int
		l.changed = func() { changes++ }
		l.sectionAddress(t.Context(), "moved.example:7464")
		l.upgraded(hostlink.Target{Addr: "moved.example:7464"})
		if got, _ := l.dials(); got.Newest != "moved.example:7464" || got.LastGood != "moved.example:7464" || changes != 2 {
			t.Errorf("dials = %+v after %d changes", got, changes)
		}
	})
}

// netOf brings an iptables floor host up on section h with dial targets d,
// cp.lan resolving to 10.0.0.3 through any resolver.
func netOf(t *testing.T, h *config.Host, d egress.Dials) (*upFixture, *hostNet) {
	t.Helper()
	f := newUpFixture(t)
	p := f.platform()
	inner := p.Lookup
	p.Lookup = func(ctx context.Context, s netip.Addr, name string) ([]netip.Addr, error) {
		if name == "cp.lan" {
			f.mu.Lock()
			defer f.mu.Unlock()
			f.lookups = append(f.lookups, s.String()+" "+name)
			return f.cpAddrs, f.cpErr
		}
		return inner(ctx, s, name)
	}
	f.cpAddrs = []netip.Addr{netip.MustParseAddr("10.0.0.3")}
	p.Dials = func() (egress.Dials, bool) { return d, true }
	n, err := bringUp(t.Context(), h, p, guardHooks{})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = n.stop() })
	return f, n
}

func lastIPSet(f *upFixture) string {
	_, ipset := f.kernel.payloads()
	if len(ipset) == 0 {
		return ""
	}
	return ipset[len(ipset)-1]
}

func TestTheExceptionSetsAreFilled(t *testing.T) {
	t.Run("atBootThroughTheMachinesResolver", func(t *testing.T) {
		f, n := netOf(t, section(), egress.Dials{Newest: "10.0.0.2:7464", LastGood: "cp.lan:7464"})
		got := lastIPSet(f)
		for _, w := range []string{"add manade-cp4-next 10.0.0.2", "add manade-cplast4-next 10.0.0.3"} {
			if !strings.Contains(got, w) {
				t.Errorf("ipset payload lacks %q:\n%s", w, got)
			}
		}
		if !slices.Contains(f.lookups, "192.168.1.1 cp.lan") {
			t.Errorf("lookups = %q, want cp.lan asked of the machine's resolver", f.lookups)
		}
		cp := n.controlPlane()
		if cp == nil || cp.Newest.Port != 7464 || !slices.Equal(cp.LastGood.Addrs, f.cpAddrs) || cp.Join.Port != 0 {
			t.Errorf("control plane = %+v", cp)
		}
	})
	t.Run("aSocketHostHasNone", func(t *testing.T) {
		f := newUpFixture(t)
		upNet(t, f, section())
		_, ipset := f.kernel.payloads()
		if strings.Contains(strings.Join(ipset, ""), "manade-cp") {
			t.Error("a socket host rendered exception sets")
		}
	})
	t.Run("aNewTargetReloadsTheRules", func(t *testing.T) {
		f, n := netOf(t, section(), egress.Dials{Newest: "10.0.0.2:7464", LastGood: "10.0.0.2:7464"})
		before := n.policyHash(section())
		if err := n.setDials(t.Context(), egress.Dials{Newest: "10.0.0.2:7464", LastGood: "10.0.0.2:7464", Join: "10.0.0.9:7465"}, true); err != nil {
			t.Fatal(err)
		}
		if got := lastIPSet(f); !strings.Contains(got, "add manade-cpjoin4-next 10.0.0.9") {
			t.Errorf("ipset payload lacks the join target:\n%s", got)
		}
		if !slices.ContainsFunc(f.kernel.chain(false, "filter", "MANADE-OUT"), func(r string) bool { return strings.Contains(r, "manade-cpjoin4") && strings.Contains(r, "7465") }) {
			t.Error("no marked accept on the join target's port")
		}
		if n.policyHash(section()) == before || n.narrowedFrom(section()) != "" {
			t.Error("a new target kept the policy hash or reads as narrowing")
		}
	})
	t.Run("aRemovalOnlyNarrows", func(t *testing.T) {
		_, n := netOf(t, section(), egress.Dials{Newest: "10.0.0.2:7464", LastGood: "10.0.0.2:7464", Join: "10.0.0.9:7464"})
		before := n.policyHash(section())
		if err := n.setDials(t.Context(), egress.Dials{Newest: "10.0.0.9:7464", LastGood: "10.0.0.9:7464"}, true); err != nil {
			t.Fatal(err)
		}
		if n.narrowedFrom(section()) != before || n.policyHash(section()) == before {
			t.Error("the join answered does not narrow from the old policy hash")
		}
		if err := n.setDials(t.Context(), egress.Dials{Newest: "10.0.0.7:7464", LastGood: "10.0.0.9:7464"}, true); err != nil {
			t.Fatal(err)
		}
		if n.narrowedFrom(section()) != "" {
			t.Error("a new address after a narrowing still reads as narrowing")
		}
	})
	t.Run("aReResolutionSwapsTheElements", func(t *testing.T) {
		f, n := netOf(t, section(), egress.Dials{Newest: "cp.lan:7464", LastGood: "cp.lan:7464"})
		before, rules := n.policyHash(section()), f.kernel.save(false)
		f.cpAddrs = []netip.Addr{netip.MustParseAddr("10.0.0.4")}
		if err := n.reresolve(t.Context()); err != nil {
			t.Fatal(err)
		}
		got := lastIPSet(f)
		for _, w := range []string{"add manade-cp4-next 10.0.0.4", "swap manade-cp4-next manade-cp4", "swap manade-cplast4-next manade-cplast4"} {
			if !strings.Contains(got, w) {
				t.Errorf("payload lacks %q:\n%s", w, got)
			}
		}
		if !slices.Contains(f.lookups, "127.0.0.1 cp.lan") {
			t.Errorf("lookups = %q, want cp.lan asked of the host's own resolver", f.lookups)
		}
		if n.policyHash(section()) != before || string(f.kernel.save(false)) != string(rules) {
			t.Error("a re-resolution changed the policy hash or the rules")
		}
	})
	t.Run("aFailedLookupKeepsTheLastAddresses", func(t *testing.T) {
		f, n := netOf(t, section(), egress.Dials{Newest: "cp.lan:7464"})
		_, before := f.kernel.payloads()
		f.cpErr = errors.New("no answer")
		if err := n.reresolve(t.Context()); err != nil {
			t.Fatal(err)
		}
		if _, after := f.kernel.payloads(); len(after) != len(before) || !slices.Equal(n.controlPlane().Newest.Addrs, []netip.Addr{netip.MustParseAddr("10.0.0.3")}) {
			t.Error("a failed lookup replaced the set's elements")
		}
	})
}

func TestTheNamespaceKeepsIPv6ForADialTarget(t *testing.T) {
	t.Run("anIPv6Literal", func(t *testing.T) {
		f, _ := netOf(t, section(), egress.Dials{Newest: "[2001:db8::2]:7464"})
		if readAt(t, f.root, disableAll) != "0\n" {
			t.Error("IPv6 turned off in a namespace whose dial target needs it")
		}
		if !slices.ContainsFunc(f.kernel.chain(true, "filter", "MANADE-OUT"), func(r string) bool { return strings.Contains(r, "135") }) {
			t.Error("no neighbour discovery accept for the IPv6 dial target")
		}
	})
	t.Run("anIPv4Target", func(t *testing.T) {
		f, _ := netOf(t, section(), egress.Dials{Newest: "10.0.0.2:7464"})
		if readAt(t, f.root, disableAll) != "1\n" {
			t.Error("IPv6 left on for an IPv4 dial target")
		}
	})
	t.Run("aNewIPv6AddressRestarts", func(t *testing.T) {
		_, n := netOf(t, section(), egress.Dials{Newest: "10.0.0.2:7464"})
		for addr, want := range map[string]bool{"[2001:db8::2]:7464": true, "10.0.0.7:7464": false, "cp.example:7464": false, "": false} {
			if got := n.lacksFamily(addr); got != want {
				t.Errorf("lacksFamily(%q) = %t, want %t", addr, got, want)
			}
		}
	})
}

// A section moving an enrolled host's newest address to an IPv6 literal its
// namespace lacks is a restart (§7.2's dial address row).
func TestAnIPv6AddressTheNamespaceLacksRestarts(t *testing.T) {
	id, _ := testIdentity(t, "nas", time.Now().AddDate(1, 0, 0))
	id.Newest, id.LastGood = "10.0.0.2:7464", "10.0.0.2:7464"
	_, n := netOf(t, section(), egress.Dials{Newest: id.Newest, LastGood: id.LastGood})
	at := func(addr string) *accepted { return &accepted{cfg: &config.Config{HostAddress: addr}} }
	for name, tc := range map[string]struct {
		self *config.Self
		id   *identity
		addr string
		want bool
	}{
		"anIPv6Literal":      {self: selfWith(t, "", "", ""), id: id, addr: "[2001:db8::2]:7464", want: true},
		"anIPv4Literal":      {self: selfWith(t, "", "", ""), id: id, addr: "10.0.0.7:7464"},
		"theSameAddress":     {self: selfWith(t, "", "", ""), id: id, addr: id.Newest},
		"underTheOverride":   {self: selfWith(t, "", "", "10.0.0.5:7464"), id: id, addr: "[2001:db8::2]:7464"},
		"aSocketHost":        {self: selfWith(t, "", "", ""), addr: "[2001:db8::2]:7464"},
		"aSectionWithoutOne": {self: selfWith(t, "", "", ""), id: id},
	} {
		t.Run(name, func(t *testing.T) {
			s := &supervisor{self: tc.self, link: linkOf(t, tc.self, tc.id), net: n}
			if got := s.addressRestarts(at(tc.addr)); got != tc.want {
				t.Errorf("restarts = %t, want %t", got, tc.want)
			}
		})
	}
}

func TestAnIPv6OnlyNameIsNoted(t *testing.T) {
	f, n := netOf(t, section(), egress.Dials{Newest: "cp.lan:7464"})
	if n.dial.Load().note != "" {
		t.Fatal("an IPv4 name noted")
	}
	f.cpAddrs = []netip.Addr{netip.MustParseAddr("2001:db8::3")}
	if err := n.reresolve(t.Context()); err != nil {
		t.Fatal(err)
	}
	if note := n.dial.Load().note; !strings.Contains(note, "cp.lan:7464") || !strings.Contains(note, "next start") {
		t.Errorf("note = %q, want the target named and the next start", note)
	}
}
