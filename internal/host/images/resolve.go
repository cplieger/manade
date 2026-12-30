package images

import (
	"context"
	"errors"
	"net/netip"
	"strings"
	"time"

	"github.com/cplieger/manade/internal/config"
)

// errResolve is a registry name the host's lookup did not resolve.
var errResolve = errors.New("the image's registry did not resolve")

// refusal is a registry an internet: false host may not reach; detail is
// what the status says.
type refusal struct{ detail string }

// refusedUnlisted is the detail of a registry given by a name GitHub's list
// lacks, on a host with no allow entry.
const refusedUnlisted = "the image's registry is outside GitHub's own names, which are all a host with egress.internet: false and no allow entry reaches; " +
	"use an image on ghcr.io, add an allow entry covering the registry's address, or set egress.internet: true, which opens the internet to every job of this host"

// refusedDetail is a refusal's detail: the addresses outside the allow
// entries, typed values the host's lookup answered, and never the registry
// or the entries, which are the host's settings.
func refusedDetail(outside []netip.Addr) string {
	return "the image's registry resolved to " + join(outside) + ", outside the host's allow entries on its port, which egress.internet: false confines its pulls to; " +
		"add an allow entry covering them, or set egress.internet: true, which opens the internet to every job of this host; the host checks the registry's answer again each time it looks for newer images"
}

func join(addrs []netip.Addr) string {
	s := make([]string, len(addrs))
	for i, a := range addrs {
		s[i] = a.String()
	}
	return strings.Join(s, ", ")
}

// resolve decides whether r may be pulled now. Only a registry given by name
// on an internet: false host with an allow entry is resolved: an address the
// config already checked, and a name in GitHub's list, are reached as they
// are, and without an entry no other name is. A lookup that fails is an
// error, which takes the backoff like a failed pull.
func (m *Manager) resolve(ctx context.Context, r *ref) (served bool, err error) {
	m.mu.Lock()
	h := m.host
	m.mu.Unlock()
	name, port := config.Registry(r.name)
	if h.Egress.Open || h.Egress.Internet || name == "" || (m.byName != nil && m.byName(name)) {
		m.setRefused(r, nil)
		return true, nil
	}
	if _, perr := netip.ParseAddr(name); perr == nil {
		m.setRefused(r, nil)
		return true, nil
	}
	if len(h.Egress.Allow) == 0 {
		m.refuse(r, refusedUnlisted, "")
		return false, nil
	}
	addrs, err := m.lookup(ctx, name)
	if err != nil || len(addrs) == 0 {
		return false, errResolve
	}
	var outside []netip.Addr
	for _, a := range addrs {
		if !h.Egress.AllowsTCP(a.Unmap(), port) {
			outside = append(outside, a)
		}
	}
	if len(outside) == 0 {
		m.setRefused(r, nil)
		return true, nil
	}
	m.refuse(r, refusedDetail(outside), join(outside))
	return false, nil
}

// refuse sets r refused with detail and logs it once, with the addresses
// outside the allow entries, "" when none was looked up.
func (m *Manager) refuse(r *ref, detail, outside string) {
	m.setRefused(r, &refusal{detail: detail})
	m.mu.Lock()
	names := profileNames(r)
	m.mu.Unlock()
	m.log.Warn("image.registry.refused", "detail", "the host may not reach the image's registry, so the profile is not ready", "profiles", names, "reason", "refused", "outside", outside)
}

func (m *Manager) setRefused(r *ref, ref *refusal) {
	m.mu.Lock()
	defer m.mu.Unlock()
	r.refused, r.resolved = ref, time.Now()
}
