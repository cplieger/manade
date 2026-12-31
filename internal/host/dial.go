package host

import (
	"context"
	"errors"
	"net"
	"net/netip"
	"strconv"
	"syscall"

	"github.com/cplieger/go/ownersock"
	"github.com/cplieger/manade/internal/connerr"
	"github.com/cplieger/manade/internal/egress"
	"github.com/cplieger/manade/internal/host/netsetup"
	"github.com/cplieger/manade/internal/host/resolver"
	"github.com/cplieger/manade/internal/hostlink"
)

// controlPlaneDialer dials the host's channel to the control plane over TLS.
// Each TCP socket it opens carries egress.Mark, which only the output
// chain's exception accepts match, so no other socket of the host passes
// them.
func controlPlaneDialer() *net.Dialer {
	return &net.Dialer{Control: markOwn}
}

// lookupControlPlane looks a control plane's name up at the resolvers that the container
// was given, which know the names of the home network where network.dns names others. Its
// sockets carry the mark too. Without any it asks as the rest of the host does.
func lookupControlPlane(given func() (egress.Resolvers, error)) func(context.Context, string) ([]netip.Addr, error) {
	return func(ctx context.Context, name string) (found []netip.Addr, err error) {
		own, err := given()
		if err != nil || len(own.Addrs) == 0 {
			return netsetup.Resolver().LookupNetIP(ctx, "ip", name)
		}
		for _, server := range own.Addrs {
			r := &net.Resolver{PreferGo: true, Dial: func(ctx context.Context, network, _ string) (net.Conn, error) {
				return controlPlaneDialer().DialContext(ctx, network, netip.AddrPortFrom(server, resolver.Port).String())
			}}
			lctx, cancel := context.WithTimeout(ctx, egress.LookupTimeout)
			found, err = r.LookupNetIP(lctx, "ip", name+".") // no search list
			cancel()
			if dns, ok := errors.AsType[*net.DNSError](err); err == nil || ok && dns.IsNotFound {
				return found, err
			}
		}
		return nil, err
	}
}

// errSocketServer is a hosts socket the control plane may not have opened.
var errSocketServer = connerr.Fixed("the hosts socket was not opened by user " + strconv.Itoa(hostlink.SocketUID) +
	"; run the control plane as its image's own user, without user remapping, or connect this host with a join code")

// dialSocket dials the control plane's socket at path. It closes the
// connection before the first byte unless the kernel names serverUID as the
// user that opened the listener: any other one would read the host's state
// and order its runners.
func dialSocket(path string, serverUID int) func(context.Context) (net.Conn, error) {
	return func(ctx context.Context) (net.Conn, error) {
		c, err := ownersock.Dial(ctx, path, serverUID)
		if e, ok := errors.AsType[*ownersock.Error](err); ok && e.Code == ownersock.CodePeerRefused {
			return nil, errSocketServer
		}
		return c, err
	}
}

func markOwn(_, _ string, c syscall.RawConn) error {
	var serr error
	if err := c.Control(func(fd uintptr) {
		serr = syscall.SetsockoptInt(int(fd), syscall.SOL_SOCKET, syscall.SO_MARK, egress.Mark)
	}); err != nil {
		return err
	}
	return serr
}
