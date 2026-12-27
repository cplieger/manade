package host

import (
	"net/netip"
	"testing"

	"github.com/cplieger/manade/internal/config"
	"github.com/cplieger/manade/internal/egress"
)

// The fake's listing of a loaded rule set reads back as egress's own
// comparer expects, so a host test on it exercises the real compare.
func TestTheFakeNFTKernelListsWhatItLoaded(t *testing.T) {
	internetOff := section("10.0.0.50/32")
	internetOff.Egress.Internet = false
	open := section()
	open.Egress.Open = true
	for name, h := range map[string]*config.Host{"internet": section(), "allow": section("10.0.0.50/32"), "internetOff": internetOff, "open": open} {
		t.Run(name, func(t *testing.T) {
			k := newFakeNFT(false)
			l := &ruleLoader{Run: k.run, Root: tree(t, nil)}
			rs, err := egress.Generate(&egress.Input{Job4: netip.MustParsePrefix("172.30.0.0/24"), Host: h})
			if err != nil {
				t.Fatal(err)
			}
			if err := l.load(t.Context(), rs); err != nil {
				t.Errorf("load = %v, want the fake's listing to compare equal", err)
			}
		})
	}
	t.Run("a rule taken out reads as differing", func(t *testing.T) {
		k := newFakeNFT(false)
		l := &ruleLoader{Run: k.run, Root: tree(t, nil)}
		rs, err := egress.Generate(&egress.Input{Job4: netip.MustParsePrefix("172.30.0.0/24"), Host: section()})
		if err != nil {
			t.Fatal(err)
		}
		if err := l.load(t.Context(), rs); err != nil {
			t.Fatal(err)
		}
		k.edit(func(tb map[string]*nftTableState) { tb["inet manade"].chains["forward"].rules = nil })
		if err := l.check(t.Context(), rs); err == nil {
			t.Error("check = nil, want the emptied forward chain named")
		}
	})
}
