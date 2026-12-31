package host

import (
	"net/netip"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/cplieger/manade/internal/config"
	"github.com/cplieger/manade/internal/egress"
	"github.com/cplieger/manade/internal/hostlink"
)

// The exception sets follow the link's dial targets.
func TestTheLinksDialTargets(t *testing.T) {
	id, _ := testIdentity(t, "nas", time.Now().AddDate(1, 0, 0))
	id.Newest, id.LastGood = "10.0.0.1:7464", "10.0.0.2:7464"
	nasToken, nas := tokenFor(t, "nas", "10.0.0.9:7464")
	lanToken, _ := tokenFor(t, "lan", "10.0.0.9:7464")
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
		"a rename":                {self: selfWith(t, "lan", lanToken, ""), id: id, enrolled: true, want: egress.Dials{Join: "10.0.0.9:7464"}},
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
		l.changed = func() bool { changes++; return true }
		l.joinRefused("refused")
		if got, _ := l.dials(); got.Join != "" || changes != 1 {
			t.Errorf("dials = %+v after %d changes, want the join target gone after one", got, changes)
		}
	})
	t.Run("eachAddressWriteIsAChange", func(t *testing.T) {
		l := linkOf(t, selfWith(t, "", "", ""), id)
		var changes int
		l.changed = func() bool { changes++; return true }
		l.sectionAddress(t.Context(), "10.0.0.8:7464")
		l.upgraded(hostlink.Target{Addr: "10.0.0.8:7464"})
		if got, _ := l.dials(); got.Newest != "10.0.0.8:7464" || got.LastGood != "10.0.0.8:7464" || changes != 2 {
			t.Errorf("dials = %+v after %d changes", got, changes)
		}
	})
}

// netOf brings a floor host up on section h with dial targets d.
func netOf(t *testing.T, h *config.Host, d egress.Dials) (*upFixture, *hostNet) {
	t.Helper()
	f := newUpFixture(t)
	p := f.platform()
	p.Dials = func() (egress.Dials, bool) { return d, true }
	n, err := bringUp(t.Context(), h, p, guardHooks{})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = n.stop() })
	return f, n
}

// dialLookups answers the lookups of f that named a dial target's host.
func dialLookups(f *upFixture) []string {
	f.mu.Lock()
	defer f.mu.Unlock()
	return slices.DeleteFunc(slices.Clone(f.lookups), func(l string) bool { return strings.HasSuffix(l, " api.github.com") })
}

func TestTheExceptionSetsAreFilled(t *testing.T) {
	t.Run("atBootFromTheLiterals", func(t *testing.T) {
		f, n := netOf(t, section(), egress.Dials{Newest: "10.0.0.2:7464", LastGood: "10.0.0.3:7464"})
		if cp, last := f.kernel.set("manade-cp4"), f.kernel.set("manade-cplast4"); !slices.Equal(cp, []string{"10.0.0.2"}) || !slices.Equal(last, []string{"10.0.0.3"}) {
			t.Errorf("manade-cp4 = %q, manade-cplast4 = %q; want 10.0.0.2 and 10.0.0.3", cp, last)
		}
		if l := dialLookups(f); len(l) != 0 {
			t.Errorf("lookups = %q, want none for a dial target", l)
		}
		cp := n.controlPlane()
		if cp == nil || cp.Newest.Port != 7464 || !slices.Equal(cp.LastGood.Addrs, []netip.Addr{netip.MustParseAddr("10.0.0.3")}) || cp.Join.Port != 0 {
			t.Errorf("control plane = %+v", cp)
		}
	})
	t.Run("aNameHasWhatItsLookupFound", func(t *testing.T) {
		f, n := netOf(t, section(), egress.Dials{Newest: "10.0.0.2:7464", LastGood: "cp.lan:7464"})
		if cp := n.controlPlane(); len(cp.LastGood.Addrs) != 0 || cp.LastGood.Port != 7464 || len(cp.Newest.Addrs) != 1 || !slices.Equal(cp.Resolvers, n.Original.Addrs) || len(cp.Resolvers) == 0 {
			t.Errorf("control plane = %+v, want the name's sets empty before its first lookup, and the way to the container's resolvers %v", cp, n.Original.Addrs)
		}
		hash := n.policyHash(section())
		for _, found := range []string{"10.0.0.8", "10.0.0.9"} {
			if err := n.setDials(t.Context(), egress.Dials{Newest: "10.0.0.2:7464", LastGood: egress.Dial("cp.lan:7464", []netip.Addr{netip.MustParseAddr(found)})}, true); err != nil {
				t.Fatal(err)
			}
			if last := f.kernel.set("manade-cplast4"); !slices.Equal(last, []string{found}) {
				t.Errorf("manade-cplast4 = %q, want exactly %s", last, found)
			}
			if now := n.policyHash(section()); now == hash || n.narrowedFrom(section()) != "" {
				t.Error("another address of the name keeps the proof of the one before")
			} else {
				hash = now
			}
		}
		if l := dialLookups(f); len(l) != 0 {
			t.Errorf("lookups = %q, want none for a dial target", l)
		}
	})
	t.Run("aPromotedLastGoodReloadsTheRules", func(t *testing.T) {
		f, n := netOf(t, section(), egress.Dials{Newest: "10.0.0.4:7464", LastGood: "10.0.0.2:7464"})
		before := f.kernel.payloads()
		loads := len(before)
		if err := n.setDials(t.Context(), egress.Dials{Newest: "10.0.0.4:7464", LastGood: "10.0.0.4:7464"}, true); err != nil {
			t.Fatal(err)
		}
		if after := f.kernel.payloads(); len(after) != loads+1 || !isRuleLoad([]byte(after[len(after)-1]), "nft") {
			t.Errorf("nft loads = %d, want one rule load more than %d", len(after), loads)
		}
		if last := f.kernel.set("manade-cplast4"); !slices.Equal(last, []string{"10.0.0.4"}) {
			t.Errorf("manade-cplast4 = %q, want exactly 10.0.0.4", last)
		}
		if l := dialLookups(f); len(l) != 0 {
			t.Errorf("lookups = %q, want none for a dial target", l)
		}
	})
	t.Run("aSocketHostHasNone", func(t *testing.T) {
		f := newUpFixture(t)
		upNet(t, f, section())
		loaded := f.kernel.payloads()
		if strings.Contains(strings.Join(loaded, ""), "manade-cp") {
			t.Error("a socket host rendered exception sets")
		}
	})
	t.Run("aNewTargetReloadsTheRules", func(t *testing.T) {
		f, n := netOf(t, section(), egress.Dials{Newest: "10.0.0.2:7464", LastGood: "10.0.0.2:7464"})
		before := n.policyHash(section())
		if err := n.setDials(t.Context(), egress.Dials{Newest: "10.0.0.2:7464", LastGood: "10.0.0.2:7464", Join: "10.0.0.9:7465"}, true); err != nil {
			t.Fatal(err)
		}
		if join := f.kernel.set("manade-cpjoin4"); !slices.Equal(join, []string{"10.0.0.9"}) {
			t.Errorf("manade-cpjoin4 = %q, want the join target", join)
		}
		if !slices.ContainsFunc(f.kernel.chain("output"), func(r string) bool { return strings.Contains(r, "manade-cpjoin4") && strings.Contains(r, "7465") }) {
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
}

func TestTheNamespaceKeepsIPv6ForADialTarget(t *testing.T) {
	t.Run("anIPv6Literal", func(t *testing.T) {
		f, _ := netOf(t, section(), egress.Dials{Newest: "[2001:db8::2]:7464"})
		if readAt(t, f.root, disableAll) != "0\n" {
			t.Error("IPv6 turned off in a namespace whose dial target needs it")
		}
		if !slices.ContainsFunc(f.kernel.chain("output"), func(r string) bool { return strings.Contains(r, "nd-neighbor-solicit") }) {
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
		for addr, want := range map[string]bool{"[2001:db8::2]:7464": true, "10.0.0.7:7464": false, "": false} {
			if got := n.lacksFamily(addr); got != want {
				t.Errorf("lacksFamily(%q) = %t, want %t", addr, got, want)
			}
		}
	})
}

// A section moving an enrolled host's newest address to an IPv6 literal its
// namespace lacks is a restart.
func TestAnIPv6AddressTheNamespaceLacksRestarts(t *testing.T) {
	id, _ := testIdentity(t, "nas", time.Now().AddDate(1, 0, 0))
	id.Newest, id.LastGood = "10.0.0.2:7464", "10.0.0.2:7464"
	_, n := netOf(t, section(), egress.Dials{Newest: id.Newest, LastGood: id.LastGood})
	at := func(addr string) *accepted {
		return &accepted{cfg: &config.Config{Installation: config.Installation{HostAddress: addr}}}
	}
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
