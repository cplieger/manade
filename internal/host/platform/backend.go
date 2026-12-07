package platform

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os/exec"
	"strings"
	"time"
)

// Command runs one program to completion with stdin, which may be nil, and
// answers its standard output; its error carries the tail of the program's
// standard error.
type Command func(ctx context.Context, stdin []byte, name string, args ...string) ([]byte, error)

// Exec is the Command that runs the real program.
func Exec(ctx context.Context, stdin []byte, name string, args ...string) ([]byte, error) {
	var out, errOut bytes.Buffer
	cmd := exec.CommandContext(ctx, name, args...)
	cmd.Stdin = bytes.NewReader(stdin)
	cmd.Stdout, cmd.Stderr = &out, &errOut
	// A killed program's own children may hold its output pipes open.
	cmd.WaitDelay = time.Second
	if err := cmd.Run(); err != nil {
		return out.Bytes(), fmt.Errorf("%s %s: %w: %s", name, strings.Join(args, " "), err, tail(errOut.String()))
	}
	return out.Bytes(), nil
}

// commandTimeout bounds one rule command, so a program that hangs fails
// the load, restore or probe step it serves instead of holding it for ever.
var commandTimeout = time.Minute

// xtablesWait is the -w seconds an iptables-family call waits for the
// xtables lock: below commandTimeout, so a held lock fails the call by
// name before the bound cuts it.
const xtablesWait = "30"

// Bounded answers run with each call held to commandTimeout.
func Bounded(run Command) Command {
	return func(ctx context.Context, stdin []byte, name string, args ...string) ([]byte, error) {
		cctx, cancel := context.WithTimeout(ctx, commandTimeout)
		defer cancel()
		out, err := run(cctx, stdin, name, args...)
		if err != nil && ctx.Err() == nil && errors.Is(cctx.Err(), context.DeadlineExceeded) {
			err = fmt.Errorf("%s did not finish within %s: %w", name, commandTimeout, err)
		}
		return out, err
	}
}

// tail answers the last 512 bytes of s, trimmed.
func tail(s string) string {
	s = strings.TrimSpace(s)
	if len(s) > 512 {
		s = s[len(s)-512:]
	}
	return s
}

// Kernel is the tables the kernel lacks.
type Kernel struct {
	// RawOff is a kernel without the iptables raw table, so dockerd runs
	// with Docker's raw rules off.
	RawOff bool
	// IPv6NAT is the kernel's IPv6 nat table, which egress.ipv6 needs.
	IPv6NAT bool
}

// ProbeKernel probes the raw and IPv6 nat tables through the image's
// iptables, the nf_tables variant.
func ProbeKernel(ctx context.Context, run Command) *Kernel {
	ok := func(name string, args ...string) bool {
		_, err := run(ctx, nil, name, args...)
		return err == nil
	}
	return &Kernel{
		RawOff:  !ok("iptables", "-w", xtablesWait, "-t", "raw", "-n", "-L"),
		IPv6NAT: ok("ip6tables", "-w", xtablesWait, "-t", "nat", "-n", "-L"),
	}
}

// The bridge netfilter sysctls. Before Linux 5.3 they exist only in the
// machine's initial network namespace.
const (
	bridgeNFCall4 = "/proc/sys/net/bridge/bridge-nf-call-iptables"
	BridgeNFCall6 = "/proc/sys/net/bridge/bridge-nf-call-ip6tables"
)

// BridgeNF reports which bridge netfilter sysctls the host's own network
// namespace has.
func BridgeNF(r Root) (v4, v6 bool) { return r.exists(bridgeNFCall4), r.exists(BridgeNFCall6) }
