package host

import (
	"context"
	"errors"
	"log/slog"
	"net/netip"
	"os"
	"slices"
	"strings"
	"testing"
	"testing/synctest"

	"github.com/cplieger/manade/internal/config"
	"github.com/cplieger/manade/internal/egress"
	"github.com/cplieger/manade/internal/host/platform"
)

const (
	resolvRendered = "nameserver 127.0.0.1\n"
	disableAll     = "/proc/sys/net/ipv6/conf/all/disable_ipv6"
	disableDefault = "/proc/sys/net/ipv6/conf/default/disable_ipv6"
)

func generateFor(t *testing.T, h *config.Host) func() (*egress.Ruleset, error) {
	t.Helper()
	return func() (*egress.Ruleset, error) {
		return egress.Generate(&egress.Input{Job4: netip.MustParsePrefix("172.30.0.0/24"), Host: h})
	}
}

func mustGenerate(t *testing.T, h *config.Host) *egress.Ruleset {
	t.Helper()
	rs, err := generateFor(t, h)()
	if err != nil {
		t.Fatal(err)
	}
	return rs
}

func TestRulesLoad(t *testing.T) {
	t.Run("one transaction, read back", func(t *testing.T) {
		k := newFakeNFT(false)
		l := &ruleLoader{Run: k.run, Root: tree(t, nil)}
		rs := mustGenerate(t, section())
		if err := l.load(t.Context(), rs); err != nil {
			t.Fatal(err)
		}
		if got := k.payloads(); len(got) != 1 || got[0] != rs.NFT {
			t.Errorf("nft -f - read %d payloads, want the rule set's once", len(got))
		}
		if !slices.Contains(k.commands(), "nft -j list ruleset") {
			t.Errorf("ran %q, want the rules read back", k.commands())
		}
	})
	t.Run("a refused load names the rules", func(t *testing.T) {
		k := newFakeNFT(false)
		k.fail["nft -f"] = errors.New("Error: Could not process rule")
		l := &ruleLoader{Run: k.run, Root: tree(t, nil)}
		if err := l.load(t.Context(), mustGenerate(t, section())); err == nil || !strings.Contains(err.Error(), "loading the egress rules") {
			t.Errorf("load = %v", err)
		}
	})
}

// guardFixture is a loaded host the guard holds: IPv4 only, IPv6 off,
// resolv.conf written.
func guardFixture(t *testing.T) (*fakeNFT, platform.Root, *guard, *[]string) {
	t.Helper()
	k := newFakeNFT(false)
	r := tree(t, map[string]string{disableAll: "1\n", disableDefault: "1\n", "/etc/resolv.conf": resolvRendered})
	l := &ruleLoader{Run: k.run, Root: r}
	want := wanted{Generate: generateFor(t, section()), IPv6Off: true}
	rs, _ := want.Generate()
	if err := l.load(t.Context(), rs); err != nil {
		t.Fatal(err)
	}
	var restored []string
	g := newGuard(l, want, slog.New(slog.DiscardHandler), guardHooks{Restored: func(w string) { restored = append(restored, w) }})
	return k, r, g, &restored
}

func TestGuardCheck(t *testing.T) {
	t.Run("nothing moved restores nothing", func(t *testing.T) {
		_, _, g, restored := guardFixture(t)
		checked := 0
		g.hooks.Checked = func() { checked++ }
		if err := g.check(t.Context()); err != nil || len(*restored) != 0 || checked != 1 {
			t.Errorf("Check = %v, restored %q, checked %d", err, *restored, checked)
		}
	})
	t.Run("the checked hook runs with the guard free", func(t *testing.T) {
		_, _, g, _ := guardFixture(t)
		free := false
		g.hooks.Checked = func() {
			if free = g.mu.TryLock(); free {
				g.mu.Unlock()
			}
		}
		if err := g.check(t.Context()); err != nil || !free {
			t.Errorf("Check = %v, guard free in the hook %v", err, free)
		}
	})
	t.Run("a failed restore calls no checked hook", func(t *testing.T) {
		k, _, g, _ := guardFixture(t)
		checked := 0
		g.hooks.Checked = func() { checked++ }
		k.edit(func(tb map[string]*nftTableState) { tb["inet manade"].chains["output"].rules = nil })
		k.fail["nft -f"] = errors.New("refused")
		if err := g.check(t.Context()); err == nil || checked != 0 {
			t.Errorf("Check = %v, checked %d, want the failure and no hook", err, checked)
		}
	})
	t.Run("flushed rules are loaded again and counted", func(t *testing.T) {
		k, _, g, restored := guardFixture(t)
		want := k.chain("forward")
		k.edit(func(tb map[string]*nftTableState) { tb["inet manade"].chains["forward"].rules = nil })
		if err := g.check(t.Context()); err != nil {
			t.Fatal(err)
		}
		if !slices.Equal(*restored, []string{restoredRules}) || !slices.Equal(k.chain("forward"), want) {
			t.Errorf("restored %q, forward back %t", *restored, slices.Equal(k.chain("forward"), want))
		}
	})
	t.Run("IPv6 back on is turned off again", func(t *testing.T) {
		_, r, g, restored := guardFixture(t)
		writeAt(t, r, disableAll, "0\n")
		if err := g.check(t.Context()); err != nil || !slices.Equal(*restored, []string{restoredIPv6}) || readAt(t, r, disableAll) != "1\n" {
			t.Errorf("Check = %v, restored %q, disable_ipv6 %q", err, *restored, readAt(t, r, disableAll))
		}
	})
	t.Run("a replaced resolv.conf is written again", func(t *testing.T) {
		_, r, g, restored := guardFixture(t)
		writeAt(t, r, "/etc/resolv.conf", "nameserver 127.0.0.11\n")
		if err := g.check(t.Context()); err != nil || !slices.Equal(*restored, []string{restoredResolvConf}) || readAt(t, r, "/etc/resolv.conf") != resolvRendered {
			t.Errorf("Check = %v, restored %q, resolv.conf %q", err, *restored, readAt(t, r, "/etc/resolv.conf"))
		}
	})
	t.Run("bridge-nf-call-ip6tables cleared is set again", func(t *testing.T) {
		_, r, g, restored := guardFixture(t)
		writeAt(t, r, platform.BridgeNFCall6, "0\n")
		g.want.BridgeNF6, g.want.IPv6Off = true, false
		if err := g.check(t.Context()); err != nil || !slices.Equal(*restored, []string{restoredBridgeNF6}) || readAt(t, r, platform.BridgeNFCall6) != "1\n" {
			t.Errorf("Check = %v, restored %q, sysctl %q", err, *restored, readAt(t, r, platform.BridgeNFCall6))
		}
	})
	t.Run("a failed restore is answered", func(t *testing.T) {
		k, _, g, restored := guardFixture(t)
		k.edit(func(tb map[string]*nftTableState) { tb["inet manade"].chains["output"].rules = nil })
		k.fail["nft -f"] = errors.New("Error: Could not process rule")
		if err := g.check(t.Context()); err == nil || !strings.Contains(err.Error(), "restoring the egress rules") || len(*restored) != 0 {
			t.Errorf("Check = %v, restored %q, want the failure and no restore counted", err, *restored)
		}
	})
}

func TestGuardRun(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		k, _, g, _ := guardFixture(t)
		ctx, cancel := context.WithCancel(t.Context())
		defer cancel()
		k.edit(func(tb map[string]*nftTableState) { tb["inet manade"].chains["output"].rules = nil })
		k.fail["nft -f"] = errors.New("refused")
		done := make(chan error, 1)
		go func() { done <- g.run(ctx) }()
		synctest.Wait()
		select {
		case err := <-done:
			t.Fatalf("Run ended before its first check: %v", err)
		default:
		}
		err := <-done
		if err == nil {
			t.Error("Run = nil after a failed restore, want the failure")
		}
	})
	synctest.Test(t, func(t *testing.T) {
		_, _, g, _ := guardFixture(t)
		ctx, cancel := context.WithCancel(t.Context())
		done := make(chan error, 1)
		go func() { done <- g.run(ctx) }()
		cancel()
		if err := <-done; err != nil {
			t.Errorf("Run = %v on a cancelled context, want nil", err)
		}
	})
}

func TestGuardSwap(t *testing.T) {
	t.Run("a new section is loaded and held", func(t *testing.T) {
		k, _, g, _ := guardFixture(t)
		h := section("10.0.0.50/32")
		kept, fatal := g.swap(t.Context(), wanted{Generate: generateFor(t, h), IPv6Off: true})
		if kept != nil || fatal != nil {
			t.Fatalf("Swap = %v, %v", kept, fatal)
		}
		if !slices.ContainsFunc(k.chain("forward"), func(r string) bool { return strings.Contains(r, "10.0.0.50") }) {
			t.Error("the new allow entry is not loaded")
		}
	})
	t.Run("a section the kernel took but did not read back is unloaded", func(t *testing.T) {
		k, _, g, _ := guardFixture(t)
		old := k.chain("forward")
		k.failOnce["nft -j list ruleset"] = errors.New("netlink: Error: Device or resource busy")
		kept, fatal := g.swap(t.Context(), wanted{Generate: generateFor(t, section("10.0.0.50/32")), IPv6Off: true})
		if kept == nil || fatal != nil {
			t.Fatalf("Swap = %v, %v, want kept", kept, fatal)
		}
		if !slices.Equal(k.chain("forward"), old) {
			t.Error("the half-loaded section's rules stayed in the kernel")
		}
	})
	t.Run("a section that fails to load keeps the old rules", func(t *testing.T) {
		k, r, g, _ := guardFixture(t)
		old := k.chain("forward")
		bad := wanted{Generate: func() (*egress.Ruleset, error) { return nil, errors.New("no backend") }}
		kept, fatal := g.swap(t.Context(), bad)
		if kept == nil || fatal != nil {
			t.Fatalf("Swap = %v, %v, want kept", kept, fatal)
		}
		if got := failureText(kept); got != "the egress rules did not apply" {
			t.Errorf("the kept failure = %q, want the rules named", got)
		}
		if !slices.Equal(k.chain("forward"), old) || readAt(t, r, "/etc/resolv.conf") != resolvRendered {
			t.Error("a kept swap changed the rules or resolv.conf")
		}
	})
}

// A posture's first load names what failed: the namespace's IPv6 setting
// or the rules.
func TestGuardBring(t *testing.T) {
	for name, tc := range map[string]struct {
		prepare func(t *testing.T, k *fakeNFT, r platform.Root)
		want    string
	}{
		"the IPv6 setting": {func(t *testing.T, _ *fakeNFT, r platform.Root) {
			if err := os.Remove(r.Path(disableDefault)); err != nil {
				t.Fatal(err)
			}
			if err := os.Mkdir(r.Path(disableDefault), 0o755); err != nil {
				t.Fatal(err)
			}
		}, "IPv6 could not be turned off in the host's namespace: is a directory"},
		"the rules": {func(_ *testing.T, k *fakeNFT, _ platform.Root) {
			k.fail["nft -f -"] = errors.New("canary 10.0.0.50")
		}, "the egress rules did not apply"},
	} {
		t.Run(name, func(t *testing.T) {
			k := newFakeNFT(false)
			r := tree(t, map[string]string{disableAll: "0\n", disableDefault: "0\n", "/etc/resolv.conf": resolvRendered})
			tc.prepare(t, k, r)
			g := newGuard(&ruleLoader{Run: k.run, Root: r}, wanted{Generate: generateFor(t, section()), IPv6Off: true}, slog.New(slog.DiscardHandler), guardHooks{})
			if got := failureText(g.bring(t.Context())); got != tc.want {
				t.Errorf("bring's failure = %q, want %q", got, tc.want)
			}
		})
	}
}

// heldLocker records whether it is held.
type heldLocker struct{ held bool }

func (l *heldLocker) Lock()   { l.held = true }
func (l *heldLocker) Unlock() { l.held = false }

func TestGuardLoadsUnderLoading(t *testing.T) {
	k := newFakeNFT(false)
	l := &ruleLoader{Run: k.run, Root: tree(t, map[string]string{"/etc/resolv.conf": resolvRendered, disableAll: "1\n", disableDefault: "1\n"})}
	lock := &heldLocker{}
	var held []string
	want := func(name string) wanted {
		return wanted{Loading: lock, IPv6Off: true, Generate: func() (*egress.Ruleset, error) {
			if lock.held {
				held = append(held, name)
			}
			return egress.Generate(&egress.Input{Job4: netip.MustParsePrefix("172.30.0.0/24"), Host: section()})
		}}
	}
	g := newGuard(l, want("restore"), slog.New(slog.DiscardHandler), guardHooks{})
	if err := g.check(t.Context()); err != nil {
		t.Fatal(err)
	}
	if err := g.refresh(t.Context(), func() {}); err != nil {
		t.Fatal(err)
	}
	if kept, fatal := g.swap(t.Context(), want("swap")); kept != nil || fatal != nil {
		t.Fatal(kept, fatal)
	}
	// The check's own generation only compares, so it needs no lock; each
	// of the three loads must generate under it.
	if !slices.Equal(held, []string{"restore", "restore", "swap"}) || lock.held {
		t.Errorf("generations under Loading = %q, want one per load; held after: %v", held, lock.held)
	}
}
