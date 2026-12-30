// Package host is the runner host's supervisor: it brings up the host's
// network namespace, its egress rules and its own Docker daemon, in that
// order, and holds them in place while the host runs.
package host

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net"
	"net/netip"
	"os"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/cplieger/manade/internal/config"
	"github.com/cplieger/manade/internal/connerr"
	"github.com/cplieger/manade/internal/docker"
	"github.com/cplieger/manade/internal/egress"
	"github.com/cplieger/manade/internal/host/netsetup"
	"github.com/cplieger/manade/internal/host/platform"
	"github.com/cplieger/manade/internal/host/resolver"
	"github.com/cplieger/manade/internal/hostapi"
)

// The job network every runner joins, on the bridge the rules match.
const (
	jobNetwork = "manade"
	jobBridge  = "manade0"
)

// daemonStartTimeout bounds the wait for the daemon's first answer.
const daemonStartTimeout = 5 * time.Minute

// process is the running daemon.
type process interface {
	PID() int
	Done() <-chan struct{}
	Err() error
	Stop() error
}

// jobNetworks creates the job network on the host's daemon.
type jobNetworks interface {
	EnsureNetwork(ctx context.Context, spec *docker.NetworkSpec) error
	Close()
}

// seams is what bring-up reads and starts, the real kernel and daemon in
// production.
type seams struct {
	Run         platform.Command
	Lookup      netsetup.Lookup
	Random      io.Reader
	PickStorage func(dataRoot string) (platform.StoragePick, error)
	StartDaemon func(spec *daemonSpec) (process, error)
	// Dial connects to the started daemon; bring-up retries it until the
	// daemon answers.
	Dial func(ctx context.Context) (jobNetworks, error)
	// ListenDNS, FetchDomains and Echo serve the host's resolver, read an
	// internet: false host's domain list and learn an ipv6 host's /64;
	// listenDNS, resolver.FetchGitHub and echoDirect in production.
	ListenDNS    func(ctx context.Context) (net.PacketConn, net.Listener, error)
	FetchDomains resolver.Fetch
	// Upstreams answers where the resolver asks the configured resolvers:
	// resolver.Upstreams in production.
	Upstreams func(dns []netip.Addr) []netip.AddrPort
	Echo      echoFunc
	// EchoURL is the endpoint Echo asks, the host's MANADE_ADDRESS_ECHO;
	// empty asks none.
	EchoURL string
	Log     *slog.Logger
	Root    platform.Root
	// Block is the host's MANADE_BLOCK.
	Block []netip.Prefix
	// Dials answers the host's dial targets and whether it is enrolled;
	// nil is a socket host.
	Dials func() (egress.Dials, bool)
	// original is resolv.conf as the process's first boot read it: a boot
	// tried again in the same namespace reads the host's own file there.
	original struct {
		err  error
		v    egress.Resolvers
		once sync.Once
	}
}

// readOriginal answers the resolvers the container's resolv.conf named
// before any boot of this process rewrote it.
func (p *seams) readOriginal() (egress.Resolvers, error) {
	p.original.once.Do(func() { p.original.v, p.original.err = netsetup.ReadOriginal(p.Root) })
	return p.original.v, p.original.err
}

// stepError is a step of a section's apply that failed on what the
// part's field at decides: at a boot after the
// facts check, the section's failure, where any other boot failure is the
// host's own. words is the failure as failureText shows it.
type stepError struct {
	err   error
	at    string
	words string
}

// Error is the step's words and its cause's connerr.Text, never the
// cause's own text, which can quote the section's addresses, names and
// paths.
func (e *stepError) Error() string {
	if r := connerr.Text(e.err); r != "" {
		return e.words + ": " + r
	}
	return e.words
}
func (e *stepError) Unwrap() error { return e.err }

func step(at, words string, err error) error {
	if err == nil {
		return nil
	}
	return &stepError{at: at, words: words, err: err}
}

// failureText is a failed apply's text on the section's status and answer,
// the held starts and the log: its step's words and cause, or
// sectionFailed's for an error no step names, never the error's own text.
func failureText(err error) string {
	if se, ok := errors.AsType[*stepError](err); ok {
		return se.Error()
	}
	return (&stepError{words: sectionFailed, err: err}).Error()
}

// egressFailed words a failed load or read-back of the guard's rules;
// sectionFailed any other failure of an apply.
const (
	egressFailed  = "the egress rules did not apply"
	sectionFailed = "the section did not apply"
)

// hostNet is a host whose namespace, rules and daemon are up.
type hostNet struct {
	Daemon process
	rules  *ruleLoader
	log    *slog.Logger
	echo   echoFunc
	// echoURL is where echo asks for the machine's addresses.
	echoURL string
	// own are the machine's public IPv4 addresses.
	own   *ownAddresses
	seams *seams
	hooks guardHooks
	// resolver serves for the host's life.
	resolver *dnsServer
	// onRefused is told each name resolver answered as one that does not
	// exist.
	onRefused atomic.Pointer[func(name string)]
	// posture is the running section's; a rebuild replaces it whole through
	// hold.
	posture  atomic.Pointer[posture]
	rebuilds chan *rebuild
	// dial is what the exception sets hold.
	dial atomic.Pointer[dialState]
	// dns are the configured resolvers the host's resolver asks.
	dns     []netip.AddrPort
	Kernel  *platform.Kernel
	Storage platform.StoragePick
	Subnet  netip.Prefix
	Job6    netip.Prefix
	Own64   netip.Prefix
	// Gateway4 and Gateway6 are the host container's default gateways;
	// Addr6 its own IPv6 address, with ipv6.
	Gateway4 netip.Addr
	Gateway6 netip.Addr
	Addr6    netip.Addr
	Original egress.Resolvers
	// dialMu serialises dial's changes with a posture's replacement, so no
	// stale guard loads over a new one.
	dialMu     sync.Mutex
	NoBridgeNF bool
	// keep6 is the boot's fact that the namespace keeps IPv6 for a dial
	// target on a host whose section has it off.
	keep6 bool
}

// bringUp brings host h up in bring's order. A section h the host's network
// refuses answers a *hostapi.SectionRefusedError before it writes anything
// in the namespace, and a later step that fails on what h decides answers a
// *stepError. A failure before the daemon starts leaves no daemon and no
// resolver; one after stops both. Either turns IPv6 forwarding off again
// for an egress.ipv6 section.
func bringUp(ctx context.Context, h *config.Host, p *seams, hooks guardHooks) (*hostNet, error) {
	n, err := bring(ctx, h, p, hooks)
	if _, refused := errors.AsType[*hostapi.SectionRefusedError](err); err != nil && !refused && h.Egress.IPv6 {
		if ferr := netsetup.DisableIPv6Forwarding(p.Root); ferr != nil {
			p.Log.Error("host.ipv6_forwarding.reset_failed", "detail", "IPv6 forwarding was left on after a failed boot", "error", ferr)
		}
	}
	return n, err
}

// bring checks the cgroup namespace and the kernel, picks the storage
// driver and job subnets, writes resolv.conf, brings h's
// posture up (its rules loaded and compared), starts the host's resolver,
// reads an internet: false host's domain list, resolves GitHub's API name,
// and only then starts the daemon and creates the job network.
func bring(ctx context.Context, h *config.Host, p *seams, hooks guardHooks) (*hostNet, error) {
	if err := platform.CheckPrivateNamespace(p.Root); err != nil {
		return nil, err
	}
	if err := platform.CheckKernel(ctx, platform.Bounded(p.Run), p.Root); err != nil {
		return nil, err
	}
	n := &hostNet{log: p.Log, echo: p.Echo, echoURL: p.EchoURL, seams: p, hooks: hooks, rebuilds: make(chan *rebuild), dns: p.Upstreams(h.DNS)}
	var err error
	if n.Storage, err = p.PickStorage(dataRoot); err != nil {
		return nil, err
	}
	run := platform.Bounded(p.Run)
	n.Kernel = platform.ProbeKernel(ctx, run)
	facts, err := readNetFacts(p, n.Kernel, h, true)
	if err != nil {
		return nil, err
	}
	plan, refusals := facts.plan(h)
	if len(refusals) > 0 {
		return nil, &hostapi.SectionRefusedError{Errors: refusals}
	}
	n.rules = &ruleLoader{Run: run, Root: p.Root}
	if err := n.namespace(ctx, h, facts, plan); err != nil {
		return nil, err
	}
	n.dial.Store(&dialState{})
	if p.Dials != nil {
		if d, enrolled := p.Dials(); enrolled {
			n.dial.Store(n.literalDials(d))
		}
	}
	n.keep6 = !h.Egress.Open && !h.Egress.IPv6 && n.dial.Load().needs6()
	n.own = newOwnAddresses(ctx, p.Root.Path(ownFile), p.Log)
	pst := n.newPosture(h)
	n.posture.Store(pst)
	if err := pst.guard.bring(ctx); err != nil {
		return nil, err
	}
	if err := n.serveDNS(ctx); err != nil {
		return nil, err
	}
	if err := n.checkAndStart(ctx, pst); err != nil {
		return nil, errors.Join(err, n.resolver.shutdown())
	}
	return n, nil
}

// checkAndStart makes posture p ready, then starts the daemon.
func (n *hostNet) checkAndStart(ctx context.Context, p *posture) error {
	if err := n.ready(ctx, p); err != nil {
		return err
	}
	if p.guard.want.BridgeNF6 {
		if err := netsetup.SetBridgeNF6(n.rules.Root); err != nil {
			return step("egress.ipv6", platform.BridgeNFCall6+" could not be set to 1 in the host's namespace", err)
		}
	}
	return n.startDaemon(ctx, n.seams)
}

// netFacts is what a boot reads of the host's network before it writes
// anything there.
type netFacts struct {
	kernel *platform.Kernel
	routes netsetup.Routes
	// addrs6 are the namespace's global IPv6 addresses, read only for an
	// egress.ipv6 section when read6 is set.
	addrs6 []netip.Addr
	// dials are the control plane's addresses the host dials, which the job
	// subnet must not hold.
	dials []netip.Addr
	read6 bool
}

// dialAddrs answers the IP literals an enrolled host dials its control
// plane at.
func dialAddrs(p *seams) []netip.Addr {
	if p.Dials == nil {
		return nil
	}
	d, enrolled := p.Dials()
	if !enrolled {
		return nil
	}
	var out []netip.Addr
	for _, a := range []string{d.Newest, d.LastGood, d.Join} {
		if ap, err := netip.ParseAddrPort(a); err == nil {
			out = append(out, ap.Addr().Unmap())
		}
	}
	return out
}

// readNetFacts reads the routes of p's namespace, an enrolled host's dial
// addresses and, when read6 and section h has egress.ipv6, its global IPv6
// addresses. It writes nothing.
func readNetFacts(p *seams, k *platform.Kernel, h *config.Host, read6 bool) (*netFacts, error) {
	routes, err := netsetup.ReadRoutes(p.Root)
	if err != nil {
		return nil, err
	}
	f := &netFacts{kernel: k, routes: routes, read6: read6 && h.Egress.IPv6, dials: dialAddrs(p)}
	if f.read6 {
		if f.addrs6, err = netsetup.GlobalAddrs6(p.Root); err != nil {
			return nil, err
		}
	}
	return f, nil
}

// netPlan is the job subnet a section boots with and, for egress.ipv6, the
// /64 of the host's own address.
type netPlan struct {
	subnet netip.Prefix
	own64  netip.Prefix
}

// plan answers the job network section h boots with, or what of h the
// facts refuse: a network.subnet an on-link route shadows, no free pool for
// an unset one, and egress.ipv6 with no IPv6 address, default route or nat
// table; with the addresses unread, the nat table alone.
func (f *netFacts) plan(h *config.Host) (netPlan, []hostapi.SectionProblem) {
	var p netPlan
	var out []hostapi.SectionProblem
	var err error
	if h.Subnet.IsValid() {
		p.subnet, err = h.Subnet, netsetup.CheckSubnet(h, f.routes.OnLink, f.dials)
	} else {
		p.subnet, err = netsetup.PickSubnet(h, f.routes.OnLink, f.dials)
	}
	if err != nil {
		out = append(out, hostapi.SectionProblem{Path: "network.subnet", Message: strings.TrimPrefix(err.Error(), "netsetup: job subnet: ")})
	}
	switch {
	case !h.Egress.IPv6:
	case f.read6:
		if p.own64, err = netsetup.CheckIPv6(f.addrs6, f.routes, f.kernel.IPv6NAT); err != nil {
			out = append(out, hostapi.SectionProblem{Path: "network.egress.ipv6", Message: strings.TrimPrefix(err.Error(), "netsetup: egress.ipv6 is true, but ")})
		}
	case !f.kernel.IPv6NAT:
		out = append(out, hostapi.SectionProblem{Path: "network.egress.ipv6", Message: "the host's kernel has no IPv6 nat table, which egress.ipv6 needs"})
	}
	return p, out
}

// bootRefusals answers what of section h the host's network refuses, read
// as a boot on p reads it.
func bootRefusals(ctx context.Context, p *seams, h *config.Host) ([]hostapi.SectionProblem, error) {
	f, err := readNetFacts(p, platform.ProbeKernel(ctx, platform.Bounded(p.Run)), h, true)
	if err != nil {
		return nil, err
	}
	_, out := f.plan(h)
	return out, nil
}

// namespace writes resolv.conf and, for egress.ipv6, the namespace's IPv6
// forwarding and the job /64, over the facts and plan a boot checked.
func (n *hostNet) namespace(ctx context.Context, h *config.Host, f *netFacts, plan netPlan) error {
	p := n.seams
	var err error
	if n.Original, err = p.readOriginal(); err != nil {
		return err
	}
	err = netsetup.WriteResolvConf(p.Root, netsetup.ResolvConf())
	if err != nil {
		return err
	}
	n.Gateway4, n.Gateway6, n.Subnet = f.routes.Gateway4, f.routes.Gateway6, plan.subnet
	if !h.Egress.IPv6 {
		return nil
	}
	n.Own64, n.Addr6 = plan.own64, f.addrs6[0]
	if err = netsetup.EnableIPv6Forwarding(p.Root); err != nil {
		return step("egress.ipv6", "IPv6 forwarding could not be turned on in the host's namespace", err)
	}
	n.Job6, err = netsetup.JobPrefix6(ctx, p.Root.Path(stateDir+"/job-ipv6"), f.routes.OnLink, p.Random)
	return step("egress.ipv6", "the job network's IPv6 prefix could not be prepared", err)
}

// staleDaemonFiles are what a daemon that did not stop cleanly leaves in
// the container's writable layer for its next run: Docker's restart
// policy restarts the same container, and the daemon refuses to start while
// its pid file names a live process, which a restarted container's PIDs,
// counted from 1 again, often do (moby pkg/pidfile). /run/docker holds
// every other socket the daemon makes.
var staleDaemonFiles = []string{"/run/docker.pid", daemonSocket, "/run/docker"}

func (n *hostNet) startDaemon(ctx context.Context, p *seams) error {
	v4, _ := platform.BridgeNF(p.Root)
	n.NoBridgeNF = !v4
	for _, f := range staleDaemonFiles {
		if err := os.RemoveAll(p.Root.Path(f)); err != nil {
			return fmt.Errorf("removing %s, left by an earlier daemon: %w", f, err)
		}
	}
	d, err := p.StartDaemon(&daemonSpec{Kernel: n.Kernel, Storage: n.Storage.Driver, NoBridgeNF: n.NoBridgeNF})
	if err != nil {
		return err
	}
	n.Daemon = d
	fail := func(err error) error {
		return errors.Join(err, d.Stop())
	}
	wctx, cancel := context.WithTimeout(ctx, daemonStartTimeout)
	defer cancel()
	var c jobNetworks
	err = waitDaemon(wctx, d.Done(), func(ctx context.Context) error {
		var derr error
		c, derr = p.Dial(ctx)
		return derr
	})
	if err != nil {
		return fail(err)
	}
	err = c.EnsureNetwork(ctx, jobNetworkSpec(n.Subnet, n.Job6))
	c.Close()
	if err != nil {
		return fail(step("subnet", "the job network could not be prepared", err))
	}
	return nil
}

// hold holds the host's posture, its guard, an internet: false posture's
// domain list refresh and an ipv6 posture's /64 learner, applying each
// change sent through change in between, until ctx ends, answering nil, or
// until a part fails, the resolver stops or the daemon exits, answering
// why; on any failure but the daemon's exit it stops the daemon first,
// since jobs may no longer run under the host's policy. It waits for what
// it started.
func (n *hostNet) hold(ctx context.Context) error {
	hctx, cancel := context.WithCancelCause(ctx)
	var wg sync.WaitGroup
	defer wg.Wait()
	defer cancel(nil)
	wg.Go(func() {
		select {
		case <-n.Daemon.Done():
			cancel(nil)
		case <-hctx.Done():
		}
	})
	wg.Go(func() {
		select {
		case <-n.resolver.done:
			cancel(n.resolver.failure())
		case <-hctx.Done():
		}
	})
	err := n.holdPostures(hctx)
	select {
	case <-n.Daemon.Done():
		return fmt.Errorf("dockerd exited: %w", errors.Join(err, n.Daemon.Err()))
	default:
	}
	if err == nil && ctx.Err() == nil {
		err = context.Cause(hctx)
	}
	if err != nil {
		return errors.Join(err, n.Daemon.Stop())
	}
	return nil
}

// stop stops the daemon, which stops each runner, then the host's resolver,
// and waits for both.
func (n *hostNet) stop() error {
	return errors.Join(n.Daemon.Stop(), n.resolver.shutdown())
}
