package netsetup

import (
	"context"
	"crypto/rand"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"net/netip"
	"slices"
	"strings"

	"github.com/cplieger/go/filesafe"
	"github.com/cplieger/manade/internal/config"
)

// dockerPools are Docker's default local address pools in the order its
// allocator takes them
// (https://github.com/moby/moby/blob/docker-v29.0.0/daemon/libnetwork/ipamutils/utils.go).
var dockerPools = func() []netip.Prefix {
	var out []netip.Prefix
	for i := 17; i <= 31; i++ {
		out = append(out, netip.PrefixFrom(netip.AddrFrom4([4]byte{172, byte(i), 0, 0}), 16))
	}
	for i := 0; i < 256; i += 16 {
		out = append(out, netip.PrefixFrom(netip.AddrFrom4([4]byte{192, 168, byte(i), 0}), 20))
	}
	return out
}()

// errNoSubnet is a job subnet that cannot be picked or a configured one
// that clashes with the namespace's routes.
var errNoSubnet = errors.New("netsetup: job subnet")

// Conflicts answers what of h's section the job subnet s takes from the
// host, each at its field: a resolver inside it, whose lookups the bridge
// would capture, and an allow entry it overlaps, which jobs could no longer
// reach.
func Conflicts(s netip.Prefix, h *config.Host) []config.FieldError {
	at := config.HostPath(h.Name)
	var out []config.FieldError
	for i, r := range h.DNS {
		if s.Contains(r) {
			out = append(out, config.FieldError{
				Path:    fmt.Sprintf("%s.dns[%d]", at, i),
				Message: "lies inside the job subnet, whose bridge would capture the host's own lookups",
			})
		}
	}
	for i, a := range h.Egress.Allow {
		if s.Overlaps(a.To) {
			out = append(out, config.FieldError{
				Path:    fmt.Sprintf("%s.egress.allow[%d].to", at, i),
				Message: "overlaps the job subnet, so jobs could not reach it",
			})
		}
	}
	return out
}

// PickSubnet answers the first of Docker's default pools that overlaps no
// on-link route, no resolver or allow entry of h and holds none of dials,
// the control plane's addresses, whose route the bridge would capture. The
// daemon's own pick reserves only its resolv.conf's nameservers and the
// on-link routes.
func PickSubnet(h *config.Host, onLink []netip.Prefix, dials []netip.Addr) (netip.Prefix, error) {
	for _, p := range dockerPools {
		if len(Conflicts(p, h)) == 0 && !overlapping(p, onLink) && !slices.ContainsFunc(dials, p.Contains) {
			return p, nil
		}
	}
	return netip.Prefix{}, fmt.Errorf("%w: every pool of 172.17.0.0/16 to 172.31.0.0/16 and 192.168.0.0/16 in /20s overlaps an on-link route, a resolver, an allow entry or the control plane's address; set %s.network.subnet",
		errNoSubnet, config.HostPath(h.Name))
}

// CheckSubnet refuses a configured job subnet that overlaps an on-link route
// of the namespace, which the bridge would shadow, or holds one of dials.
func CheckSubnet(h *config.Host, onLink []netip.Prefix, dials []netip.Addr) error {
	switch {
	case overlapping(h.Subnet, onLink):
		return fmt.Errorf("%w: %s.network.subnet overlaps an on-link route of the host's network; pick another subnet", errNoSubnet, config.HostPath(h.Name))
	case slices.ContainsFunc(dials, h.Subnet.Contains):
		return fmt.Errorf("%w: %s.network.subnet holds the control plane's address, whose route the job bridge would capture; pick another subnet", errNoSubnet, config.HostPath(h.Name))
	}
	return nil
}

func overlapping(p netip.Prefix, routes []netip.Prefix) bool {
	return slices.ContainsFunc(routes, func(r netip.Prefix) bool { return r.Addr().Is4() == p.Addr().Is4() && r.Overlaps(p) })
}

// job6Limit caps the saved job prefix's file.
const job6Limit = 256

// JobPrefix6 answers the job network's IPv6 /64: the one saved at path, so
// the network keeps its prefix across restarts, unless it overlaps an
// on-link route; otherwise a new random ULA /64 (RFC 4193), saved
// atomically. random is crypto/rand's Reader in production.
func JobPrefix6(ctx context.Context, path string, onLink []netip.Prefix, random io.Reader) (netip.Prefix, error) {
	b, err := filesafe.ReadBounded(ctx, path, job6Limit)
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return netip.Prefix{}, fmt.Errorf("the saved job IPv6 prefix: %w", err)
	}
	if p, perr := netip.ParsePrefix(strings.TrimSpace(string(b))); err == nil && perr == nil && isULA64(p) && !overlapping(p, onLink) {
		return p, nil
	}
	if random == nil {
		random = rand.Reader
	}
	for range 8 {
		var a [16]byte
		a[0] = 0xfd
		if _, err := io.ReadFull(random, a[1:6]); err != nil {
			return netip.Prefix{}, fmt.Errorf("drawing a job IPv6 prefix: %w", err)
		}
		p := netip.PrefixFrom(netip.AddrFrom16(a), 64)
		if overlapping(p, onLink) {
			continue
		}
		if _, err := filesafe.WriteFile(ctx, path, []byte(p.String()+"\n"), filesafe.WithMode(0o600), filesafe.WithMkdirAll(true)); err != nil {
			return netip.Prefix{}, fmt.Errorf("saving the job IPv6 prefix: %w", err)
		}
		return p, nil
	}
	return netip.Prefix{}, fmt.Errorf("%w: 8 random ULA /64s each overlapped an on-link route", errNoSubnet)
}

func isULA64(p netip.Prefix) bool {
	a := p.Addr()
	return a.Is6() && !a.Is4In6() && a.As16()[0] == 0xfd && p.Bits() == 64 && p == p.Masked()
}
