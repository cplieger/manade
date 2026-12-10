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

// refusal is a registry an internet: false host resolved outside its allow
// entries; detail is what the status says.
type refusal struct{ detail string }

// refusedDetail is a refusal's detail: the addresses outside the allow
// entries, typed values the host's lookup answered, and never the registry
// or the entries, which are the host's settings.
func refusedDetail(outside []netip.Addr) string {
	return "the image's registry resolved to " + join(outside) + ", outside the host's allow entries on its port, which egress.internet: false confines its pulls to; " +
		"add an allow entry covering them, or the registry's answer must move inside the entries, which the host checks again at each images.refresh"
}

func join(addrs []netip.Addr) string {
	s := make([]string, len(addrs))
	for i, a := range addrs {
		s[i] = a.String()
	}
	return strings.Join(s, ", ")
}

// resolve decides whether r may be pulled now. Only a registry given by name
// on an internet: false host is resolved: an address the config already
// checked, and a name in GitHub's list, are reached as they are. A lookup
// that fails is an error, which takes the backoff like a failed pull.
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
	m.setRefused(r, &refusal{detail: refusedDetail(outside)})
	m.mu.Lock()
	names := profileNames(r)
	m.mu.Unlock()
	m.log.Warn("A profile is not ready: its registry resolved outside the host's allow entries", "profiles", names, "reason", "refused", "outside", join(outside))
	return false, nil
}

func (m *Manager) setRefused(r *ref, ref *refusal) {
	m.mu.Lock()
	defer m.mu.Unlock()
	r.refused, r.resolved = ref, time.Now()
}
