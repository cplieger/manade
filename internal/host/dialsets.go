package host

import (
	"context"
	"fmt"
	"net"
	"net/netip"
	"slices"
	"strconv"

	"github.com/cplieger/manade/internal/config"
	"github.com/cplieger/manade/internal/egress"
)

// dialState is an enrolled host's dial targets as its rules hold them.
type dialState struct {
	// cp is what the exception sets hold, nil on a socket host.
	cp *egress.ControlPlane
	// prev are the targets before the last change when that change only
	// removed targets, nil otherwise.
	prev  *egress.Dials
	dials egress.Dials
}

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

// literalDials answers d's state, each target an IP literal and port; a
// target that is not one (an identity written before literals were
// required) leaves its sets empty.
func (n *hostNet) literalDials(d egress.Dials) *dialState {
	st := &dialState{dials: d, cp: &egress.ControlPlane{}}
	for _, r := range roles(st.cp, d) {
		if r.addr == "" {
			continue
		}
		ap, err := netip.ParseAddrPort(r.addr)
		if err != nil || ap.Port() == 0 {
			n.log.Warn("A dial target is not ip:port, so its exception sets stay empty")
			continue
		}
		r.t.Port, r.t.Addrs = ap.Port(), []netip.Addr{ap.Addr().Unmap()}
	}
	return st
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

// needs6 reports a target the host dials over IPv6: an IPv6 literal.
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
func (n *hostNet) lacksFamily(addr string) bool {
	host, _, err := splitTarget(addr)
	if err != nil {
		return false
	}
	a, err := netip.ParseAddr(host)
	return err == nil && a.Is6() && !a.Is4In6() && n.ipv6Off()
}

// setDials makes d the targets the rules hold and loads the rules again in
// one transaction. A failure is one a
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
		next = n.literalDials(d)
		if d.Narrows(cur.dials) {
			next.prev = &cur.dials
		}
	}
	return n.rulesGuard().refresh(ctx, func() { n.dial.Store(next) })
}
