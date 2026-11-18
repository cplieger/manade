package host

import (
	"context"
	"fmt"
	"net"
	"net/netip"
	"slices"
	"strconv"
	"strings"

	"github.com/cplieger/manade/internal/config"
	"github.com/cplieger/manade/internal/egress"
	"github.com/cplieger/manade/internal/host/netsetup"
)

// dialState is an enrolled host's dial targets as its rules hold them.
type dialState struct {
	// cp is what the exception sets hold, nil on a socket host.
	cp *egress.ControlPlane
	// prev are the targets before the last change when that change only
	// removed targets, nil otherwise.
	prev *egress.Dials
	// names are the addresses each target's name last resolved to, kept
	// when a later lookup fails.
	names map[string][]netip.Addr
	// note names a target whose family the namespace lacks.
	note  string
	dials egress.Dials
}

type nameLookup func(ctx context.Context, name string) ([]netip.Addr, error)

// role is one dial target's part of a ControlPlane.
type role struct {
	t    *egress.Target
	addr string
	d    egress.DialTarget
}

func roles(cp *egress.ControlPlane, d egress.Dials) []role {
	return []role{
		{d: egress.TargetNewest, t: &cp.Newest, addr: d.Newest},
		{d: egress.TargetLastGood, t: &cp.LastGood, addr: d.LastGood},
		{d: egress.TargetJoin, t: &cp.Join, addr: d.Join},
	}
}

// resolveDials answers d's state, each name resolved through lookup or,
// when that fails, to the addresses last holds for it.
func (n *hostNet) resolveDials(ctx context.Context, d egress.Dials, last *dialState, lookup nameLookup) *dialState {
	st := &dialState{dials: d, cp: &egress.ControlPlane{}, names: map[string][]netip.Addr{}}
	for _, r := range roles(st.cp, d) {
		host, port, err := splitTarget(r.addr)
		if err != nil {
			if r.addr != "" {
				n.log.Warn("A dial target is not host:port, so its exception sets stay empty", "address", r.addr, "error", err)
			}
			continue
		}
		r.t.Port = port
		if ip, perr := netip.ParseAddr(host); perr == nil {
			r.t.Addrs = []netip.Addr{ip.Unmap()}
			continue
		}
		addrs, seen := st.names[host]
		if !seen {
			addrs, err = lookup(ctx, host)
			if err != nil || len(addrs) == 0 {
				n.log.Warn("A dial target's name did not resolve, so its exception sets keep their last addresses", "name", host, "error", err)
				addrs = last.namesOf(host)
			}
			st.names[host] = addrs
		}
		r.t.Addrs = slices.Clone(addrs)
	}
	return st
}

func (st *dialState) namesOf(host string) []netip.Addr {
	if st == nil {
		return nil
	}
	return st.names[host]
}

func splitTarget(addr string) (host string, port uint16, err error) {
	host, p, err := net.SplitHostPort(addr)
	if err != nil {
		return "", 0, err
	}
	n, err := strconv.ParseUint(p, 10, 16)
	if err != nil || n == 0 {
		return "", 0, fmt.Errorf("port %q", p)
	}
	return host, uint16(n), nil
}

// bootLookup resolves name through the resolvers the machine gave the
// container, which the rules do not hold yet.
func (n *hostNet) bootLookup(ctx context.Context, name string) ([]netip.Addr, error) {
	err := fmt.Errorf("no resolver the machine gave the container answered for %s", name)
	for _, server := range n.Original.Addrs {
		if server.IsLoopback() {
			continue
		}
		addrs, lerr := n.seams.Lookup(ctx, server, name)
		if lerr == nil && len(addrs) > 0 {
			return addrs, nil
		}
		if lerr != nil {
			err = lerr
		}
	}
	return nil, err
}

// ownLookup resolves name through the host's own resolver.
func (n *hostNet) ownLookup(ctx context.Context, name string) ([]netip.Addr, error) {
	return n.seams.Lookup(ctx, netsetup.ForwarderAddr, name)
}

// needs6 reports a target the host dials over IPv6 alone: an IPv6 literal,
// or a name that resolved to IPv6 addresses only.
func (st *dialState) needs6() bool {
	if st.cp == nil {
		return false
	}
	return slices.ContainsFunc(roles(st.cp, st.dials), func(r role) bool { return only6(r.t.Addrs) })
}

func only6(addrs []netip.Addr) bool {
	return len(addrs) > 0 && !slices.ContainsFunc(addrs, netip.Addr.Is4)
}

// controlPlane answers the exception sets' targets, nil on a socket host.
func (n *hostNet) controlPlane() *egress.ControlPlane { return n.dial.Load().cp }

// policyHash is section h's policy hash under the dial targets the rules
// hold; narrowedFrom is the hash before the last change of them when that
// change only removed targets, empty otherwise.
func (n *hostNet) policyHash(h *config.Host) string {
	return egress.PolicyHash(h, n.dial.Load().dials)
}

func (n *hostNet) narrowedFrom(h *config.Host) string {
	if prev := n.dial.Load().prev; prev != nil {
		return egress.PolicyHash(h, *prev)
	}
	return ""
}

// ipv6Off reports whether the namespace has IPv6 off under the running
// posture.
func (n *hostNet) ipv6Off() bool {
	h := n.posture.Load().host.Load()
	return !h.Egress.Open && !h.Egress.IPv6 && !n.keep6
}

// lacksFamily reports a dial address in a family the namespace lacks: an
// IPv6 literal while IPv6 is off there, which only a boot changes (§7.2).
// A name is decided at the next boot.
func (n *hostNet) lacksFamily(addr string) bool {
	host, _, err := splitTarget(addr)
	if err != nil {
		return false
	}
	a, err := netip.ParseAddr(host)
	return err == nil && a.Is6() && !a.Is4In6() && n.ipv6Off()
}

// setDials makes d the targets the rules hold, d's names resolved through
// the host's own resolver, and loads the rules again. A failure is one a
// restore would answer, and the caller stops the host.
func (n *hostNet) setDials(ctx context.Context, d egress.Dials, enrolled bool) error {
	n.dialMu.Lock()
	defer n.dialMu.Unlock()
	cur := n.dial.Load()
	if cur.dials == d && (cur.cp != nil) == enrolled {
		return nil
	}
	next := &dialState{}
	if enrolled {
		next = n.resolveDials(ctx, d, cur, n.ownLookup)
		next.note = n.familyNote(next)
		if d.Narrows(cur.dials) {
			next.prev = &cur.dials
		}
	}
	return n.rulesGuard().refresh(ctx, func() { n.dial.Store(next) })
}

// reresolve resolves the targets' names again through the host's own
// resolver and replaces the elements of each set whose addresses changed,
// with no moment of an empty set; the rules and the policy hash stay.
func (n *hostNet) reresolve(ctx context.Context) error {
	n.dialMu.Lock()
	defer n.dialMu.Unlock()
	cur := n.dial.Load()
	if cur.cp == nil {
		return nil
	}
	next := n.resolveDials(ctx, cur.dials, cur, n.ownLookup)
	next.prev, next.note = cur.prev, n.familyNote(next)
	var payload strings.Builder
	was := roles(cur.cp, cur.dials)
	for i, r := range roles(next.cp, next.dials) {
		if !sameAddrs(was[i].t.Addrs, r.t.Addrs) {
			payload.WriteString(egress.ReplaceTarget(n.Kernel.Backend, r.d, r.t.Addrs))
		}
	}
	if payload.Len() == 0 {
		n.dial.Store(next)
		return nil
	}
	return n.rulesGuard().replaceSets(ctx, payload.String(), func() { n.dial.Store(next) })
}

func sameAddrs(a, b []netip.Addr) bool {
	a, b = slices.Clone(a), slices.Clone(b)
	slices.SortFunc(a, netip.Addr.Compare)
	slices.SortFunc(b, netip.Addr.Compare)
	return slices.Equal(a, b)
}

// familyNote names a target whose name resolves to IPv6 alone while the
// namespace has IPv6 off.
func (n *hostNet) familyNote(st *dialState) string {
	if !n.ipv6Off() {
		return ""
	}
	for _, r := range roles(st.cp, st.dials) {
		if only6(r.t.Addrs) {
			return fmt.Sprintf("the dial target %s resolves to IPv6 addresses only, and this host's namespace has IPv6 off; the host decides again at its next start", r.addr)
		}
	}
	return ""
}
