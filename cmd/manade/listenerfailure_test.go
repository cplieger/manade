package main

import (
	"errors"
	"fmt"
	"net"
	"os"
	"strings"
	"syscall"
	"testing"
)

// A listener's stop error is logged in fixed words, its operation and the
// class of its cause, whichever error carries the address or socket path.
func TestAListenerStopIsWordedByItsClass(t *testing.T) {
	addr := &net.TCPAddr{IP: net.IPv4(192, 0, 2, 7), Port: 4242}
	const path = "/srv/canary7x/hosts.sock"
	sock := &net.UnixAddr{Name: path, Net: "unix"}
	for _, tc := range []struct {
		name string
		err  error
		want string
	}{
		{"closed", fmt.Errorf("hosts listener: %w", &net.OpError{Op: "accept", Net: "tcp", Addr: addr, Err: net.ErrClosed}), "accept: use of closed network connection"},
		{"an errno", &net.OpError{Op: "accept", Net: "unix", Addr: sock, Err: os.NewSyscallError("accept4", syscall.EMFILE)}, "accept: too many open files"},
		{"another cause", &net.OpError{Op: "accept", Net: "tcp", Addr: addr, Err: errors.New("tls: a handshake from 192.0.2.7:4242")}, "accept failed"},
		{"a path error", fmt.Errorf("hosts socket: %w", &os.PathError{Op: "remove", Path: path, Err: syscall.EACCES}), "remove: permission denied"},
		{"an operation of the adapter's own", &net.OpError{Op: "canary7x-op", Net: "tcp", Addr: addr, Err: net.ErrClosed}, "serve: use of closed network connection"},
		{"no operation", errors.New("the ops listener on 192.0.2.7:4242 failed"), "serve failed"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got := listenerFailure(tc.err).Error()
			if got != tc.want {
				t.Errorf("listenerFailure = %q, want %q", got, tc.want)
			}
			for _, v := range []string{"192.0.2.7", "4242", "canary7x"} {
				if strings.Contains(got, v) {
					t.Errorf("listenerFailure = %q, which names %s", got, v)
				}
			}
		})
	}
}
