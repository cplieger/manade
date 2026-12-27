package host

import (
	"context"
	"errors"
	"net"
	"syscall"

	"github.com/cplieger/go/ownersock"
	"github.com/cplieger/manade/internal/connerr"
	"github.com/cplieger/manade/internal/egress"
)

// controlPlaneDialer dials the host's channel to a control plane on another
// machine. Each TCP socket it opens carries egress.Mark, which only the
// output chain's exception accepts match, so no other socket of the host
// passes them.
func controlPlaneDialer() *net.Dialer {
	return &net.Dialer{Control: markTCP}
}

// errSocketServer is a hosts socket another program may be serving.
var errSocketServer = connerr.Fixed("the program that serves the hosts socket could not be shown to run as the control plane's user")

// dialSocket dials the control plane's socket at path. It answers a
// connection only a process of serverUID serves: whoever else holds the
// socket would read the host's state and order its runners.
func dialSocket(path string, serverUID int) func(context.Context) (net.Conn, error) {
	return func(ctx context.Context) (net.Conn, error) {
		c, err := ownersock.Dial(ctx, path, serverUID)
		if e, ok := errors.AsType[*ownersock.Error](err); ok && e.Code == ownersock.CodePeerRefused {
			return nil, errSocketServer
		}
		return c, err
	}
}

func markTCP(_, _ string, c syscall.RawConn) error {
	var serr error
	if err := c.Control(func(fd uintptr) {
		serr = syscall.SetsockoptInt(int(fd), syscall.SOL_SOCKET, syscall.SO_MARK, egress.Mark)
	}); err != nil {
		return err
	}
	return serr
}
