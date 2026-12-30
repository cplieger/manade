package host

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"log/slog"
	"net/netip"
	"slices"
	"sync"
	"time"

	"github.com/cplieger/go/core/filesafe"
	"github.com/cplieger/manade/internal/config"
	"github.com/cplieger/manade/internal/hostapi"
)

const (
	// ownFile keeps the machine's public IPv4 addresses over a restart.
	ownFile = stateDir + "/own-addresses.json"
	// ownKept is how long an address stays blocked after it was last seen,
	// so two lines whose answers alternate stay blocked both.
	ownKept = 7 * 24 * time.Hour
	// ownMax bounds the addresses held; past it the one seen longest ago goes.
	ownMax = 64
	// ownRetry is the wait after a failed ask, ownQuiet how long asks fail
	// before a host that knows an address says so.
	ownRetry = time.Minute
	ownQuiet = time.Hour
	// ownFileLimit caps the file, a few kilobytes at ownMax.
	ownFileLimit = 64 << 10
)

// ownAddress is a public IPv4 address the machine was seen behind.
type ownAddress struct {
	SeenAt  time.Time  `json:"seen_at"`
	Address netip.Addr `json:"address"`
}

// ownAddresses are the addresses seen in the last ownKept, which jobs are
// refused, and how the last ask went. They outlive a posture and a restart.
// One that is due goes at the next answer, with the rules that hold it: gone
// in between, the guard would take its rule for a change from outside.
type ownAddresses struct {
	// failing is when asks began to fail, zero while they answer.
	failing time.Time
	log     *slog.Logger
	err     error
	path    string
	seen    []ownAddress
	mu      sync.Mutex
	// asked is one ask since the posture began come back, answered or not;
	// told is a failure already logged. known is an answer of this run, or
	// one of the last ownKept before it.
	asked, told, known bool
}

// newOwnAddresses reads the addresses kept at path. A file that cannot be
// read or is not one keeps none: the next answer writes it anew.
func newOwnAddresses(ctx context.Context, path string, log *slog.Logger) *ownAddresses {
	o := &ownAddresses{path: path, log: log, err: errNotAsked}
	b, err := filesafe.ReadBounded(ctx, path, ownFileLimit)
	if errors.Is(err, fs.ErrNotExist) {
		return o
	}
	if err == nil {
		err = json.Unmarshal(b, &o.seen)
	}
	if err != nil {
		log.Warn("host.own_address.read_failed", "detail", "the machine asks for its own addresses again", "error", err)
		o.seen = nil
	}
	o.seen = slices.DeleteFunc(o.seen, func(a ownAddress) bool { return !public4(a.Address) })
	o.known = slices.ContainsFunc(o.seen, func(a ownAddress) bool { return !a.due(time.Now()) })
	return o
}

var errNotAsked = errors.New("the host has not asked for it yet")

func (a ownAddress) due(now time.Time) bool { return now.Sub(a.SeenAt) >= ownKept }

// public4 reports an IPv4 address of the internet.
func public4(a netip.Addr) bool {
	return a.Is4() && a.IsGlobalUnicast() && !slices.ContainsFunc(config.PrivateRanges, func(p netip.Prefix) bool { return p.Contains(a) })
}

// ask makes the next hold wait for an ask that comes back after now.
func (o *ownAddresses) ask() {
	o.mu.Lock()
	defer o.mu.Unlock()
	o.asked, o.err = false, errNotAsked
}

// held answers the addresses to block, the newest first.
func (o *ownAddresses) held() []netip.Addr {
	o.mu.Lock()
	defer o.mu.Unlock()
	return o.heldLocked()
}

func (o *ownAddresses) heldLocked() []netip.Addr {
	out := make([]netip.Addr, len(o.seen))
	for i, a := range o.seen {
		out[i] = a.Address
	}
	return out
}

// moves reports whether add of a changes what is held.
func (o *ownAddresses) moves(a netip.Addr, now time.Time) bool {
	o.mu.Lock()
	defer o.mu.Unlock()
	return !slices.ContainsFunc(o.seen, func(x ownAddress) bool { return x.Address == a }) ||
		slices.ContainsFunc(o.seen, func(x ownAddress) bool { return x.Address != a && x.due(now) })
}

// add holds a as seen at now and lets go of each other one due.
func (o *ownAddresses) add(a netip.Addr, now time.Time) {
	o.mu.Lock()
	defer o.mu.Unlock()
	o.seen = slices.DeleteFunc(o.seen, func(x ownAddress) bool { return x.Address == a || x.due(now) })
	o.seen = append([]ownAddress{{Address: a, SeenAt: now}}, o.seen[:min(len(o.seen), ownMax-1)]...)
}

// save writes what is held for the next start.
func (o *ownAddresses) save(ctx context.Context) {
	o.mu.Lock()
	b, err := json.Marshal(o.seen)
	o.mu.Unlock()
	if err == nil {
		_, err = filesafe.WriteFile(ctx, o.path, b, filesafe.WithMode(0o600), filesafe.WithMkdirAll(true))
	}
	if err != nil {
		o.log.Warn("host.own_address.save_failed", "detail", "after a restart the host asks for it before it starts a job", "error", err)
	}
}

// ended records how an ask went, nil for an answer, once the rules hold it.
func (o *ownAddresses) ended(err error) {
	o.mu.Lock()
	defer o.mu.Unlock()
	o.asked, o.err = true, err
	o.known = o.known || err == nil
	switch {
	case err == nil:
		if o.told {
			o.log.Info("host.own_address.recovered")
		}
		o.failing, o.told = time.Time{}, false
		return
	case o.failing.IsZero():
		o.failing = time.Now()
	}
	if o.told || o.known && time.Since(o.failing) < ownQuiet {
		return
	}
	o.told = true
	if o.known {
		o.log.Warn("host.own_address.outdated", "detail", "the machine's own address could not be asked for in the last hour; the ones known stay blocked for jobs", "error", err)
	} else {
		o.log.Warn("host.own_address.unknown", "detail", "the host starts no job until it knows the address that the internet sees", "error", err, "remedy", ownRemedy)
	}
}

const ownRemedy = "let the host reach MANADE_ADDRESS_ECHO over IPv4, or set it to none and list this machine's public addresses in MANADE_BLOCK, which then keeps the host itself from them too"

// hold answers why no job may start yet, "" for no reason: the posture has
// not asked, or no address is known, one kept from longer ago than ownKept
// aside: it stays blocked, but the machine may have moved since.
func (o *ownAddresses) hold() (reason hostapi.Reason, detail string) {
	o.mu.Lock()
	defer o.mu.Unlock()
	if o.asked && o.known {
		return "", ""
	}
	return hostapi.ReasonOwnAddressUnknown, fmt.Sprintf("the machine's own public address, which jobs must not reach, is not known: %v; %s", o.err, ownRemedy)
}

func (o *ownAddresses) status() *hostapi.OwnAddressStatus {
	o.mu.Lock()
	defer o.mu.Unlock()
	st := &hostapi.OwnAddressStatus{Blocked: o.heldLocked()}
	if o.err != nil {
		st.Reason = o.err.Error()
	}
	return st
}

// learnOwn asks the echo endpoint for the machine's public IPv4 address at
// once, then every echoInterval, or ownRetry after a failure, until ctx
// ends, answering nil then. A new address loads posture p's rules again,
// and a failed load ends it with the failure.
func (n *hostNet) learnOwn(ctx context.Context, p *posture) error {
	for {
		err := n.learnOwnOnce(ctx, p)
		if ctx.Err() != nil {
			return nil
		}
		wait := echoInterval
		if _, unknown := errors.AsType[*askError](err); unknown {
			wait = ownRetry
		} else if err != nil {
			return err
		}
		t := time.NewTimer(wait)
		select {
		case <-ctx.Done():
			t.Stop()
			return nil
		case <-t.C:
		}
	}
}

// askError is an ask that brought no address.
type askError struct{ error }

func (n *hostNet) learnOwnOnce(ctx context.Context, p *posture) error {
	a, err := askEcho(ctx, n.echo, "tcp4", n.echoURL)
	if err == nil && !public4(a) {
		err = errors.New("MANADE_ADDRESS_ECHO answered an address that is not a public IPv4 address")
	}
	if ctx.Err() != nil {
		return nil
	}
	if err != nil {
		n.own.ended(err)
		return &askError{err}
	}
	now := time.Now()
	if !n.own.moves(a, now) {
		n.own.add(a, now)
	} else if err := p.guard.refresh(ctx, func() { n.own.add(a, now) }); err != nil {
		return err
	} else {
		n.log.Info("host.own_address.blocked", "detail", "jobs cannot reach the addresses that this machine was seen at", "addresses", n.own.held())
	}
	n.own.ended(nil)
	n.own.save(ctx)
	return nil
}

// asksOwn reports a posture whose jobs could reach the machine's own
// address: one with the internet and rules, on a host told where to ask.
func (n *hostNet) asksOwn(p *posture) bool {
	e := &p.host.Load().Egress
	return e.Internet && !e.Open && n.echoURL != ""
}

// ownHold is ownAddresses.hold for the running posture.
func (n *hostNet) ownHold() (reason hostapi.Reason, detail string) {
	if !n.asksOwn(n.posture.Load()) {
		return "", ""
	}
	return n.own.hold()
}

// ownStatus answers what is known of the machine's own address, nil on a
// posture that asks nothing.
func (n *hostNet) ownStatus() *hostapi.OwnAddressStatus {
	if !n.asksOwn(n.posture.Load()) {
		return nil
	}
	return n.own.status()
}
