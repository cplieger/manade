package host

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"sync"
	"time"

	"github.com/cplieger/manade/internal/egress"
	"github.com/cplieger/manade/internal/host/netsetup"
	"github.com/cplieger/manade/internal/host/platform"
)

// ruleLoader loads rule sets with `nft -f` and reads them back.
type ruleLoader struct {
	Run  platform.Command
	Root platform.Root
}

// load loads rs in one transaction, then reads the kernel back and
// compares, so a load the kernel took differently fails like one it
// refused.
func (l *ruleLoader) load(ctx context.Context, rs *egress.Ruleset) error {
	if err := l.nft(ctx, rs.NFT); err != nil {
		return fmt.Errorf("loading the egress rules: %w", err)
	}
	return l.check(ctx, rs)
}

// check reads the kernel's rules back and compares them with rs.
func (l *ruleLoader) check(ctx context.Context, rs *egress.Ruleset) error {
	listing, err := l.readBack(ctx)
	if err != nil {
		return fmt.Errorf("reading the egress rules back: %w", err)
	}
	return rs.Compare(listing)
}

// addLearned adds ls to the loaded rule set's learned sets, renewing the
// timeout of any already there; it is a resolver.SetWriter.
func (l *ruleLoader) addLearned(ctx context.Context, ls []egress.Learned) error {
	if err := l.nft(ctx, egress.Refresh(ls)); err != nil {
		return fmt.Errorf("adding learned GitHub addresses: %w", err)
	}
	return nil
}

// nft loads payload as one `nft -f` transaction.
func (l *ruleLoader) nft(ctx context.Context, payload string) error {
	_, err := l.Run(ctx, []byte(payload), "nft", "-f", "-")
	return err
}

func (l *ruleLoader) readBack(ctx context.Context) ([]byte, error) {
	return l.Run(ctx, nil, "nft", "-j", "list", "ruleset")
}

// What the 5-second check restores, as guardHooks.Restored names it.
const (
	restoredRules      = "rules"
	restoredIPv6       = "ipv6"
	restoredBridgeNF6  = "bridge-nf-call-ip6tables"
	restoredResolvConf = "resolv.conf"
)

// guardHooks are told what the 5-second check did. Either may be nil.
type guardHooks struct {
	// Restored is called once per restored item, after it was restored.
	Restored func(what string)
	// Checked is called after each check that ended with everything in
	// place.
	Checked func()
}

// wanted is what the 5-second check holds in place.
type wanted struct {
	// Loading, when set, is held from each load's generation to its load.
	Loading sync.Locker
	// Generate builds the rule set from what the host holds at the time, so
	// a restore carries the learned addresses.
	Generate func() (*egress.Ruleset, error)
	// IPv6Off holds IPv6 off in the namespace; BridgeNF6 holds
	// bridge-nf-call-ip6tables at 1.
	IPv6Off   bool
	BridgeNF6 bool
}

// guard holds the host's rules and namespace settings in place. Its methods
// are safe for concurrent use; a check and a swap run one at a time.
type guard struct {
	rules *ruleLoader
	log   *slog.Logger
	hooks guardHooks
	want  wanted
	mu    sync.Mutex
}

// newGuard answers a guard holding want, which the caller has loaded.
func newGuard(rules *ruleLoader, want wanted, log *slog.Logger, hooks guardHooks) *guard {
	return &guard{rules: rules, want: want, log: log, hooks: hooks}
}

// checkInterval is how often run checks.
const checkInterval = 5 * time.Second

// run checks every checkInterval until ctx ends, answering nil then, or
// until a restore fails, answering why: the caller then stops the daemon,
// since jobs may no longer run under the host's policy.
func (g *guard) run(ctx context.Context) error {
	t := time.NewTicker(checkInterval)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return nil
		case <-t.C:
			if err := g.check(ctx); err != nil {
				if ctx.Err() != nil {
					return nil
				}
				return err
			}
		}
	}
}

// check restores whatever has left its wanted state, logging each restore
// at ERROR, and fails only when a restore fails. The Checked hook runs after
// the lock is released, so its slow call holds up no swap or probe read.
func (g *guard) check(ctx context.Context) error {
	if err := g.restore(ctx); err != nil {
		return err
	}
	if g.hooks.Checked != nil {
		g.hooks.Checked()
	}
	return nil
}

func (g *guard) restore(ctx context.Context) error {
	g.mu.Lock()
	defer g.mu.Unlock()
	rs, err := g.want.Generate()
	if err != nil {
		return err
	}
	if cerr := g.rules.check(ctx, rs); cerr != nil {
		if err := g.load(ctx, g.want); err != nil {
			return fmt.Errorf("restoring the egress rules: %w", err)
		}
		g.restored(restoredRules, cerr)
	}
	if err := g.hold(func(s *setting) { g.restored(s.what, errors.New(s.why)) }); err != nil {
		return fmt.Errorf("restoring %w", err)
	}
	return nil
}

// hold sets each wanted setting that does not hold, calling set after each;
// g.mu is held.
func (g *guard) hold(set func(s *setting)) error {
	for _, s := range g.settings() {
		if !s.wanted {
			continue
		}
		if ok, err := s.holds(); err == nil && ok {
			continue
		}
		if err := s.set(); err != nil {
			return fmt.Errorf("%s: %w", s.what, err)
		}
		set(&s)
	}
	return nil
}

type setting struct {
	holds     func() (bool, error)
	set       func() error
	what, why string
	wanted    bool
}

func (g *guard) settings() []setting {
	r, w := g.rules.Root, g.want
	return []setting{
		{
			what: restoredIPv6, why: "IPv6 was on in the host's namespace", wanted: w.IPv6Off,
			holds: func() (bool, error) { return netsetup.IPv6Off(r) },
			set:   func() error { return netsetup.TurnIPv6Off(r) },
		},
		{
			what: restoredBridgeNF6, why: "bridge-nf-call-ip6tables was not 1", wanted: w.BridgeNF6,
			holds: func() (bool, error) { return netsetup.BridgeNF6On(r) },
			set:   func() error { return netsetup.SetBridgeNF6(r) },
		},
		{
			what: restoredResolvConf, why: "resolv.conf was replaced", wanted: true,
			holds: func() (bool, error) { return netsetup.ResolvConfHolds(r, netsetup.ResolvConf()) },
			set:   func() error { return netsetup.WriteResolvConf(r, netsetup.ResolvConf()) },
		},
	}
}

func (g *guard) restored(what string, why error) {
	g.log.Error("host.system_setting.restored", "detail", "it was changed from outside", "what", what, "error", why)
	if g.hooks.Restored != nil {
		g.hooks.Restored(what)
	}
}

// swap loads want's rules, resolv.conf and namespace settings and holds
// them from now on. When the rules fail to load it loads the ones it held
// again and keeps holding them, answering the failure as kept. fatal is a
// failure a restore would answer: the old rules failing to load again, or a
// setting that cannot be written.
func (g *guard) swap(ctx context.Context, want wanted) (kept, fatal error) {
	g.mu.Lock()
	defer g.mu.Unlock()
	if err := g.load(ctx, want); err != nil {
		kept = step("egress", egressFailed, err)
		if gerr := g.load(ctx, g.want); gerr != nil {
			return kept, fmt.Errorf("restoring the old egress rules after a failed swap: %w", gerr)
		}
		return kept, nil
	}
	g.want = want
	if err := g.hold(func(*setting) {}); err != nil {
		return nil, fmt.Errorf("setting %w", err)
	}
	return nil, nil
}

// refresh runs apply, a change the host makes itself to what the rules are
// generated from, such as a learned /64, then loads the rule set generated
// after it. apply runs under the guard's lock, so no check generates from
// the change before it is loaded and counts its own load a restore. A
// failure is one a restore would answer, and the caller stops the host.
func (g *guard) refresh(ctx context.Context, apply func()) error {
	g.mu.Lock()
	defer g.mu.Unlock()
	apply()
	if err := g.load(ctx, g.want); err != nil {
		return fmt.Errorf("loading the egress rules again: %w", err)
	}
	return nil
}

// bring turns IPv6 off in the namespace where g.want holds it off, then
// loads g.want's rules: a posture's first load. Its failure is a
// *stepError naming which of the two failed.
func (g *guard) bring(ctx context.Context) error {
	g.mu.Lock()
	defer g.mu.Unlock()
	if g.want.IPv6Off {
		if err := netsetup.TurnIPv6Off(g.rules.Root); err != nil {
			return step("egress", "IPv6 could not be turned off in the host's namespace", err)
		}
	}
	return step("egress", egressFailed, g.load(ctx, g.want))
}

// load generates want's rule set and loads it, holding want.Loading.
func (g *guard) load(ctx context.Context, want wanted) error {
	if want.Loading != nil {
		want.Loading.Lock()
		defer want.Loading.Unlock()
	}
	rs, err := want.Generate()
	if err != nil {
		return err
	}
	return g.rules.load(ctx, rs)
}

// probeCounts reads the probe counters of the rule set the guard holds; a
// rule set that no longer matches fails, as the next check restores it.
func (g *guard) probeCounts(ctx context.Context) (egress.ProbeCounts, error) {
	g.mu.Lock()
	defer g.mu.Unlock()
	rs, err := g.want.Generate()
	if err != nil {
		return egress.ProbeCounts{}, err
	}
	listing, err := g.rules.readBack(ctx)
	if err != nil {
		return egress.ProbeCounts{}, fmt.Errorf("reading the probe counters: %w", err)
	}
	return rs.ProbeCounts(listing)
}
