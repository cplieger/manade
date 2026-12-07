package host

import (
	"net/netip"
	"strings"
	"testing"
)

func TestProbeSets(t *testing.T) {
	k, _, g, _ := guardFixture(t)
	p := &probeSets{rules: g.rules, guard: func() *guard { return g }}
	src := netip.MustParseAddr("172.18.0.2")
	if err := p.SetSources(t.Context(), []netip.Addr{src}); err != nil {
		t.Fatal(err)
	}
	if err := p.SetTarget(t.Context(), netip.MustParseAddr("192.168.1.1")); err != nil {
		t.Fatal(err)
	}
	if err := p.Clear(t.Context()); err != nil {
		t.Fatal(err)
	}
	t.Run("each change is one nft transaction", func(t *testing.T) {
		files := k.payloads()
		last := files[len(files)-3:]
		if !strings.Contains(last[0], "add element inet manade manade-probe4 { 172.18.0.2 }") || !strings.Contains(last[1], "add element inet manade manade-target4 { 192.168.1.1 }") ||
			last[2] != "flush set inet manade manade-probe4\nflush set inet manade manade-target4\n" {
			t.Errorf("payloads = %q", last)
		}
	})
	t.Run("the counters are read with each rule's counts", func(t *testing.T) {
		if _, err := p.Counts(t.Context()); err != nil {
			t.Fatal(err)
		}
		if cmds := k.commands(); cmds[len(cmds)-1] != "nft -j list ruleset" {
			t.Errorf("ran %q, want the counters read from nft's listing", cmds)
		}
	})
}
