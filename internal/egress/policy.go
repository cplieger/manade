// Package egress generates a runner host's nftables egress rules and
// compares what the kernel holds with them. It does no I/O: the
// host loads the payloads and reads the kernel back.
package egress

import (
	"errors"
	"fmt"
	"net/netip"
	"slices"
	"time"

	"github.com/cplieger/manade/internal/config"
)

// The named sets.
const (
	setProbe4  = "manade-probe4"
	setTarget4 = "manade-target4"
	setProbe6  = "manade-probe6"
	setTarget6 = "manade-target6"
	setGitHub4 = "manade-gh4"
	setCP4     = "manade-cp4"
	setCP6     = "manade-cp6"
	setLast4   = "manade-cplast4"
	setLast6   = "manade-cplast6"
	setJoin4   = "manade-cpjoin4"
	setJoin6   = "manade-cpjoin6"
)

// Mark is the socket mark of the supervisor's control-plane dials, which
// the output chain's exception accepts match: ASCII "MN", clear of every
// mark a process in the host container's namespace sets (moby's swarm load
// balancer and encrypted overlay marks and bridge-accept-fwmark, none of
// which the host's daemon runs).
const Mark = 0x4d4e

// dialTarget is one of an enrolled host's dial targets, each with its own
// pair of exception sets.
type dialTarget int

// The dial targets; the zero dialTarget is none of them.
const (
	// targetNewest is the newest address, or CONTROL_PLANE.
	targetNewest dialTarget = iota + 1
	// targetLastGood is the address the last successful upgrade went over.
	targetLastGood
	// targetJoin is an unspent join code's address.
	targetJoin
)

var dialTargets = []dialTarget{targetNewest, targetLastGood, targetJoin}

// sets answers the target's IPv4 and IPv6 exception sets.
func (d dialTarget) sets() (v4, v6 string) {
	switch d {
	case targetNewest:
		return setCP4, setCP6
	case targetLastGood:
		return setLast4, setLast6
	case targetJoin:
		return setJoin4, setJoin6
	}
	return "", ""
}

// Target is one dial target as the rules hold it: its TCP port, or 0 for a
// target the host does not hold at this start, whose sets stay empty and
// get no accept, and the addresses its name resolved to.
type Target struct {
	Addrs []netip.Addr
	Port  uint16
}

// ControlPlane is an enrolled host's dial targets. Two targets may hold
// the same addresses.
type ControlPlane struct {
	// Resolvers are whom the host asks for the name of a target, nil where none has one.
	Resolvers              []netip.Addr
	Newest, LastGood, Join Target
}

func (cp *ControlPlane) target(d dialTarget) *Target {
	switch d {
	case targetNewest:
		return &cp.Newest
	case targetLastGood:
		return &cp.LastGood
	default:
		return &cp.Join
	}
}

// LearnedMax bounds the learned set, in the kernel and in the host's own
// record.
const LearnedMax = 65536

// globalUnicast6 is the only IPv6 jobs reach under internet.
var globalUnicast6 = netip.MustParsePrefix("2000::/3")

// blocked6 are the IPv6 ranges jobs never reach: the IPv6 forms of private,
// link-local, multicast, translated, tunnelled and documentation space.
var blocked6 = []netip.Prefix{
	netip.MustParsePrefix("fc00::/7"), netip.MustParsePrefix("fe80::/10"),
	netip.MustParsePrefix("ff00::/8"), netip.MustParsePrefix("64:ff9b::/96"),
	netip.MustParsePrefix("64:ff9b:1::/48"), netip.MustParsePrefix("2002::/16"),
	netip.MustParsePrefix("2001::/32"), netip.MustParsePrefix("2001:db8::/32"),
	netip.MustParsePrefix("100::/64"), netip.MustParsePrefix("::ffff:0:0/96"),
}

var ula = netip.MustParsePrefix("fc00::/7")

// linkScope6 are the IPv6 sources neighbour discovery and multicast reports
// carry beside a job's own address; neither leaves its link.
var linkScope6 = []netip.Prefix{netip.MustParsePrefix("::/128"), netip.MustParsePrefix("fe80::/10")}

// Input is what a host's rule set is generated from.
type Input struct {
	// Host is the host's validated section; its DNS are the resolvers the
	// output chain opens port 53 to.
	Host *config.Host
	// Job4 is the job network's IPv4 subnet; required unless the host is
	// open.
	Job4 netip.Prefix
	// Job6 is the job network's IPv6 /64, inside fc00::/7; required when
	// the host's egress has IPv6, ignored otherwise.
	Job6 netip.Prefix
	// Block is the host's BLOCK: prefixes dropped ahead of every
	// accept the section controls, so no allow entry or resolver reopens
	// them.
	Block []netip.Prefix
	// ControlPlane is an enrolled host's dial targets, nil on a socket host,
	// which has no exception.
	ControlPlane *ControlPlane
	State        State
	// OwnNamed says the machine's owner has named its public addresses in
	// Block and the host learns none, so nothing waits for State.Self64.
	OwnNamed bool
	// KeepIPv6 says a host with ipv6 off keeps IPv6 in its namespace for a
	// dial target, so its output chain accepts neighbour discovery ahead of
	// the IPv6 drop; it needs ControlPlane.
	KeepIPv6 bool
}

// State is what the host learns while it runs.
type State struct {
	// Self64 is the machine's /64 as the echo endpoint showed it, or the zero
	// Prefix: until it is learned, job IPv6 to the internet stays dropped.
	Self64 netip.Prefix
	// Own64 is the /64 of the host container's own IPv6 address when that
	// address is global, or the zero Prefix.
	Own64 netip.Prefix
	// Own4 are the public IPv4 addresses the machine was seen behind. A
	// router sends a job's connection to one back into the network at home,
	// where it passes for a neighbour's.
	Own4 []netip.Addr
	// GitHub holds the addresses learned for GitHub's names; they are
	// loaded only on an internet: false host, and only those Learnable
	// passes.
	GitHub []Learned
}

// Learned is one address learned for a GitHub name and how long it has left.
type Learned struct {
	Addr netip.Addr
	Left time.Duration
}

// Ruleset is a generated rule set: the payloads to load and what Compare
// expects to read back. An open host's payloads only remove manade's rules.
type Ruleset struct {
	nat *rule
	// NFT is an `nft -f` payload that replaces manade's tables in one
	// transaction.
	NFT    string
	chains []chain
	sets   []set
	open   bool
	ipv6   bool
}

// family is the address family a rule matches; anyFamily matches both.
type family uint8

const (
	anyFamily family = iota
	ipv4
	ipv6
)

// iface matches an interface name; the zero iface matches any interface.
type iface struct {
	name string
	// glob matches every name starting with name.
	glob bool
	not  bool
}

// jobBridges matches every job bridge, manade0 among them.
var jobBridges = iface{name: "manade", glob: true}

var loopback = iface{name: "lo"}

type action uint8

const (
	accept action = iota + 1
	drop
	// reject drops and tells the sender, whose connection then ends at once.
	reject
	// count only counts, for the probe.
	count
	masquerade
)

// blocks reports whether a packet the rule matches goes no further.
func (a action) blocks() bool { return a == drop || a == reject }

const (
	ctEstablished = "established,related"
	ctRelated     = "related"
	// ctOwn is ctEstablished without related. The kernel sends an ICMP error,
	// a reject's among them, to the address a job's packet claims to come
	// from, quotes the packet in it and calls it related to it.
	ctOwn = "established"
	ctNew = "new"
)

// rule is one rule before rendering. A rule whose daddr holds several
// prefixes matches any of them.
type rule struct {
	daddrSet string
	ct       string
	iif, oif iface
	saddr    []netip.Prefix
	daddr    []netip.Prefix
	dports   []config.PortRange
	proto    config.Protocol
	family   family
	action   action
	// probe is the family of a counting rule's probe sets, matched after
	// the rule's own matches; anyFamily for a rule that is no counter.
	probe    family
	notSaddr bool
	notDaddr bool
	// mark matches the sockets carrying Mark.
	mark bool
	// counted adds a counter statement ahead of the verdict.
	counted bool
	// icmp6 are the ICMPv6 types the rule matches.
	icmp6 []string
	// after marks a counting rule that follows the chain's drops, which a
	// probe packet reaches only when no drop took it.
	after bool
}

// The ICMPv6 types the rules match, as nft names them.
var (
	neighbours   = []string{"nd-neighbor-solicit", "nd-neighbor-advert"}
	optionErrors = []string{"parameter-problem"}
)

// chain is one of the filter chains, named by its hook.
type chain struct {
	hook  string
	rules []rule
}

type set struct {
	name  string
	elems []Learned
	// addrs are an exception set's elements, which have no timeout and are
	// replaced whole.
	addrs   []netip.Addr
	family  family
	timeout bool
}

const (
	hookPrerouting = "prerouting"
	hookForward    = "forward"
	hookOutput     = "output"
	hookInput      = "input"
	// hookPostrouting is also the masquerade chain's name.
	hookPostrouting = "postrouting"
)

// Generate builds in's rule set.
func Generate(in *Input) (*Ruleset, error) {
	if in == nil || in.Host == nil {
		return nil, errors.New("egress: no host section")
	}
	e := &in.Host.Egress
	rs := &Ruleset{open: e.Open, ipv6: e.IPv6}
	if !e.Open {
		if err := in.check(); err != nil {
			return nil, err
		}
		rs.build(in)
	}
	rs.NFT = rs.renderNFT()
	return rs, nil
}

func (in *Input) check() error {
	var errs []error
	sixty4 := func(name string, p netip.Prefix) {
		if p.IsValid() && (!p.Addr().Is6() || p.Addr().Is4In6() || p.Bits() != 64 || p != p.Masked()) {
			errs = append(errs, fmt.Errorf("egress: %s %s is not an IPv6 /64", name, p))
		}
	}
	errs = append(errs, in.checkControlPlane()...)
	if !in.Job4.IsValid() || !in.Job4.Addr().Is4() {
		errs = append(errs, fmt.Errorf("egress: the job network's IPv4 subnet %s is none", in.Job4))
	}
	if in.Host.Egress.IPv6 {
		if !in.Job6.IsValid() || !ula.Contains(in.Job6.Addr()) {
			errs = append(errs, fmt.Errorf("egress: the job network's IPv6 prefix %s is not a /64 inside %s", in.Job6, ula))
		}
		sixty4("job network", in.Job6)
		sixty4("learned prefix", in.State.Self64)
		sixty4("own prefix", in.State.Own64)
	}
	return errors.Join(errs...)
}

func (in *Input) checkControlPlane() []error {
	if in.ControlPlane == nil {
		if in.KeepIPv6 {
			return []error{errors.New("egress: IPv6 kept for a dial target on a host with none")}
		}
		return nil
	}
	var errs []error
	for _, d := range dialTargets {
		if t := in.ControlPlane.target(d); t.Port == 0 && len(t.Addrs) > 0 {
			errs = append(errs, fmt.Errorf("egress: dial target %d has addresses and no port", d))
		}
	}
	return errs
}

func (rs *Ruleset) build(in *Input) {
	e := &in.Host.Egress
	v6 := rs.ipv6
	// Job IPv6 to the internet waits for the machine's /64, unless its owner
	// has named it; the host's own
	// does not, since the learner asks the echo endpoint over it.
	jobs := slices.Concat(destinations(in, v6, e.Internet && (in.OwnNamed || in.State.Self64.IsValid())), jobDNS(in.Host.DNS, v6))
	own := destinations(in, v6, e.Internet)
	var block []rule
	block4, block6 := splitPrefixes(in.Block)
	if len(block4) > 0 {
		block = append(block, rule{daddr: outermost(block4), action: drop})
	}
	if v6 && len(block6) > 0 {
		block = append(block, rule{daddr: outermost(block6), action: drop})
	}
	cp := in.exceptions(v6)
	rs.chains = []chain{
		{hook: hookPrerouting, rules: prerouting(in, v6)},
		{hook: hookForward, rules: counted(forward(in.State.own4(), slices.Concat(cp.drops, block, jobs), v6), v6)},
		{hook: hookOutput, rules: counted(output(&outputIn{dns: in.Host.DNS, marked: cp.accepts, block: block, dest: own, v6: v6, nd: v6 || in.KeepIPv6}), v6)},
		{hook: hookInput, rules: counted(input(v6), v6)},
	}
	rs.sets = []set{{name: setProbe4, family: ipv4}, {name: setTarget4, family: ipv4}}
	if v6 {
		rs.sets = append(rs.sets, set{name: setProbe6, family: ipv6}, set{name: setTarget6, family: ipv6})
		rs.nat = &rule{family: ipv6, oif: iface{name: jobBridges.name, glob: true, not: true}, saddr: []netip.Prefix{in.Job6}, action: masquerade}
	}
	if !e.Internet {
		rs.sets = append(rs.sets, set{name: setGitHub4, family: ipv4, timeout: true, elems: in.learned()})
	}
	rs.sets = append(rs.sets, cp.sets...)
}

// exceptionRules are an enrolled host's exception sets and the rules that
// use them; a socket host has none.
type exceptionRules struct {
	sets    []set
	accepts []rule
	drops   []rule
}

// exceptions answers the six exception sets, each target's marked output
// accepts on its port, those of the lookups of its name, and the forward drops of every set of a family the
// host's jobs have: without ipv6 the forward chain already drops all IPv6.
func (in *Input) exceptions(v6 bool) exceptionRules {
	var ex exceptionRules
	if in.ControlPlane == nil {
		return ex
	}
	for _, d := range dialTargets {
		t := in.ControlPlane.target(d)
		set4, set6 := d.sets()
		v4s, v6s := splitFamilies(t.Addrs)
		ex.sets = append(ex.sets, set{name: set4, family: ipv4, addrs: v4s}, set{name: set6, family: ipv6, addrs: v6s})
		for _, name := range []string{set4, set6} {
			if t.Port != 0 {
				port := []config.PortRange{{First: t.Port, Last: t.Port}}
				ex.accepts = append(ex.accepts, rule{mark: true, counted: true, daddrSet: name, proto: config.ProtocolTCP, dports: port, action: accept})
			}
		}
		ex.drops = append(ex.drops, rule{daddrSet: set4, action: drop})
		if v6 {
			ex.drops = append(ex.drops, rule{daddrSet: set6, action: drop})
		}
	}
	v4s, v6s := splitFamilies(in.ControlPlane.Resolvers)
	for _, servers := range [][]netip.Addr{v4s, v6s} {
		if len(servers) == 0 {
			continue
		}
		to := make([]netip.Prefix, len(servers))
		for i, a := range servers {
			to[i] = netip.PrefixFrom(a, a.BitLen())
		}
		ex.accepts = append(ex.accepts, rule{mark: true, counted: true, daddr: to, proto: config.ProtocolBoth, dports: []config.PortRange{{First: 53, Last: 53}}, action: accept})
	}
	return ex
}

// splitFamilies answers addrs unmapped, sorted and without repeats, split
// by family.
func splitFamilies(addrs []netip.Addr) (v4, v6 []netip.Addr) {
	for _, a := range addrs {
		if a = a.Unmap(); a.Is4() {
			v4 = append(v4, a)
		} else if a.IsValid() {
			v6 = append(v6, a)
		}
	}
	for _, s := range []*[]netip.Addr{&v4, &v6} {
		slices.SortFunc(*s, netip.Addr.Compare)
		*s = slices.Compact(*s)
	}
	return v4, v6
}

// learned answers the learned addresses that still have time left and pass
// Learnable, at most LearnedMax of them.
func (in *Input) learned() []Learned {
	var out []Learned
	for _, l := range in.State.GitHub {
		a := l.Addr.Unmap()
		if l.Left > 0 && Learnable(a) && len(out) < LearnedMax {
			out = append(out, Learned{Addr: a, Left: l.Left})
		}
	}
	return out
}

// Learnable reports whether an address learned for a GitHub name may enter
// the learned set, whose accept precedes the private and IPv6 drops: a
// global unicast IPv4 address outside the private ranges, never an IPv6
// one, since an internet: false host cannot learn the machine's /64 and so
// cannot keep a LAN answer under it out of the set.
func Learnable(a netip.Addr) bool {
	a = a.Unmap()
	return a.Is4() && a.IsGlobalUnicast() && !slices.ContainsFunc(config.PrivateRanges, func(p netip.Prefix) bool { return p.Contains(a) })
}

// block6 answers the IPv6 prefixes jobs never reach on this host.
func (in *Input) block6() []netip.Prefix {
	block := slices.Concat(blocked6, in.Host.Egress.Block6)
	for _, p := range []netip.Prefix{in.State.Self64, in.State.Own64} {
		if p.IsValid() {
			block = append(block, p)
		}
	}
	return outermost(block)
}

// destinations are the rules forward and output share, with no interface
// match: the allow entries, the learned GitHub addresses, the private and
// IPv6 drops and the internet drop. With global6 IPv6 global unicast
// passes.
func destinations(in *Input, v6, global6 bool) []rule {
	e := &in.Host.Egress
	var rs []rule
	for _, a := range e.Allow {
		rs = append(rs, rule{daddr: []netip.Prefix{a.To.Prefix}, proto: a.Protocol, dports: a.Ports, action: accept})
	}
	if !e.Internet {
		rs = append(rs, rule{daddrSet: setGitHub4, action: accept})
	}
	rs = append(rs, rule{daddr: config.PrivateRanges, action: drop})
	if v6 {
		rs = append(rs, rule{daddr: in.block6(), action: drop})
		if global6 {
			rs = append(rs, rule{daddr: []netip.Prefix{globalUnicast6}, notDaddr: true, action: drop})
		} else {
			rs = append(rs, rule{family: ipv6, action: drop})
		}
	}
	if !e.Internet {
		rs = append(rs, rule{family: ipv4, action: drop})
	}
	return rs
}

// jobDNS drops job port 53 to every address of each family but the host's
// configured resolvers (D2): a job's lookups go through the daemon's resolver
// to them, and a direct query elsewhere would bypass the host's choice.
// They follow the allow accepts, so an allow entry naming port 53 stands.
func jobDNS(dns []netip.Addr, v6 bool) []rule {
	dns53 := []config.PortRange{{First: 53, Last: 53}}
	var rs []rule
	for _, f := range []family{ipv4, ipv6} {
		if f == ipv6 && !v6 {
			break
		}
		var own []netip.Prefix
		for _, a := range dns {
			if familyOf(a) == f {
				own = append(own, netip.PrefixFrom(a, a.BitLen()))
			}
		}
		r := rule{proto: config.ProtocolBoth, dports: dns53, action: drop}
		if len(own) > 0 {
			r.daddr, r.notDaddr = outermost(own), true
		} else {
			r.family = f
		}
		rs = append(rs, r)
	}
	return rs
}

// prerouting drops what a job sends under an address outside the job
// network, before the kernel tracks or answers it. With a forged address a
// job opens a connection between two others, whose second half the forward
// chain passes as established, and has the kernel's ICMP errors, which quote
// its packet, go wherever it likes.
func prerouting(in *Input, v6 bool) []rule {
	rs := []rule{{iif: jobBridges, saddr: []netip.Prefix{in.Job4}, notSaddr: true, action: drop}}
	if !v6 {
		return append(rs, rule{iif: jobBridges, family: ipv6, action: drop})
	}
	return append(rs, rule{iif: jobBridges, saddr: outermost(append([]netip.Prefix{in.Job6}, linkScope6...)), notSaddr: true, action: drop})
}

// own4 is Own4 as single addresses, sorted.
func (st *State) own4() []netip.Prefix {
	own := make([]netip.Prefix, 0, len(st.Own4))
	for _, a := range st.Own4 {
		own = append(own, netip.PrefixFrom(a, a.BitLen()))
	}
	return outermost(own)
}

// splitPrefixes splits ps by family.
func splitPrefixes(ps []netip.Prefix) (v4, v6 []netip.Prefix) {
	for _, p := range ps {
		if p.Addr().Is4() {
			v4 = append(v4, p)
		} else {
			v6 = append(v6, p)
		}
	}
	return v4, v6
}

// forward is the forward chain. The refusal of own, the machine's public
// addresses, comes ahead of the established accept, so one learned while a
// job runs ends what the job already has open there. Then come dest: the
// exception sets' drops and the BLOCK drops, ahead of the allow
// accepts and the rest of what jobs share with the host.
// What a job may not reach outside is rejected, so its connection ends at
// once and not when the job's patience does.
func forward(own []netip.Prefix, dest []rule, v6 bool) []rule {
	rs := []rule{{iif: jobBridges, oif: jobBridges, action: drop}}
	if !v6 {
		rs = append(rs, rule{family: ipv6, action: drop})
	}
	if len(own) > 0 {
		rs = append(rs, rule{iif: jobBridges, daddr: own, action: reject})
	}
	// A job's own ICMP errors pass only where any packet of a job does: which
	// addresses one of them is related to differs between kernels.
	rs = append(rs, rule{ct: ctOwn, action: accept}, rule{iif: iface{name: jobBridges.name, glob: true, not: true}, ct: ctRelated, action: accept})
	for i := range dest {
		r := dest[i]
		r.iif = jobBridges
		if r.action == drop {
			r.action = reject
		}
		rs = append(rs, r)
	}
	return append(rs, rule{oif: jobBridges, ct: ctNew, action: drop})
}

// outputIn is what the output chain is built from.
type outputIn struct {
	dns []netip.Addr
	// marked are the exception sets' marked accepts, ahead of the IPv6 drop
	// so an IPv6 dial target stays reachable on a host without ipv6.
	marked []rule
	// block are the BLOCK drops, ahead of the resolver accepts and
	// dest's allow accepts.
	block, dest []rule
	v6          bool
	// nd is the neighbour discovery accept: the kernel sends it unmarked
	// and untracked from its own socket, so only this accept passes it.
	nd bool
}

// output is the output chain.
func output(o *outputIn) []rule {
	rs := slices.Concat([]rule{{oif: loopback, action: accept}, {ct: ctOwn, action: accept}}, o.marked)
	if o.nd {
		rs = append(rs, rule{icmp6: neighbours, action: accept})
	}
	if o.v6 {
		// The kernel reads an IPv6 packet's hop-by-hop options, and answers
		// one it does not know, before the prerouting chain has seen whom the
		// packet claims to come from.
		rs = append(rs, rule{oif: iface{name: jobBridges.name, glob: true, not: true}, icmp6: optionErrors, action: drop})
	} else {
		rs = append(rs, rule{family: ipv6, action: drop})
	}
	for i := range o.block {
		r := o.block[i]
		r.oif = iface{name: jobBridges.name, glob: true, not: true}
		rs = append(rs, r)
	}
	var r4, r6 []netip.Prefix
	for _, a := range o.dns {
		p := netip.PrefixFrom(a, a.BitLen())
		if a.Is4() {
			r4 = append(r4, p)
		} else if o.v6 {
			r6 = append(r6, p)
		}
	}
	dns53 := []config.PortRange{{First: 53, Last: 53}}
	for _, rr := range [][]netip.Prefix{outermost(r4), outermost(r6)} {
		if len(rr) > 0 {
			rs = append(rs, rule{daddr: rr, proto: config.ProtocolBoth, dports: dns53, action: accept})
		}
	}
	for i := range o.dest {
		r := o.dest[i]
		if r.action == drop {
			r.oif = iface{name: jobBridges.name, glob: true, not: true}
		}
		rs = append(rs, r)
	}
	return rs
}

func input(v6 bool) []rule {
	rs := []rule{{iif: loopback, action: accept}, {ct: ctEstablished, action: accept}}
	if v6 {
		rs = append(rs, rule{iif: jobBridges, icmp6: neighbours, action: accept})
	}
	return append(rs, rule{iif: jobBridges, action: drop})
}

// counted puts the probe's counting rules into a chain: before each drop or
// reject one per family the probe checks, with the rule's own match, and after
// the last of them one per family with no other match. A drop of IPv6 on a host
// without IPv6 has no probe set to count with.
func counted(rules []rule, v6 bool) []rule {
	out := make([]rule, 0, 2*len(rules))
	for i := range rules {
		r := &rules[i]
		if r.action.blocks() {
			for _, f := range r.families(v6) {
				out = append(out, r.counter(f))
			}
		}
		out = append(out, *r)
	}
	after := &rule{after: true}
	out = append(out, after.counter(ipv4))
	if v6 {
		out = append(out, after.counter(ipv6))
	}
	return out
}

func (r *rule) families(v6 bool) []family {
	switch r.matchFamily() {
	case anyFamily:
		if v6 {
			return []family{ipv4, ipv6}
		}
		return []family{ipv4}
	case ipv6:
		if v6 {
			return []family{ipv6}
		}
		return nil
	default:
		return []family{ipv4}
	}
}

// counter answers a counting rule with r's matches for family f.
func (r *rule) counter(f family) rule {
	c := *r
	c.family, c.action, c.probe = f, count, f
	return c
}

// matchFamily is the family the rule's matches confine it to.
func (r *rule) matchFamily() family {
	switch {
	case r.family != anyFamily:
		return r.family
	case len(r.icmp6) > 0:
		return ipv6
	case len(r.saddr) > 0:
		return familyOf(r.saddr[0].Addr())
	case len(r.daddr) > 0:
		return familyOf(r.daddr[0].Addr())
	case r.daddrSet != "":
		return setFamily[r.daddrSet]
	}
	return anyFamily
}

// setFamily is the family of each set a rule matches as its own.
var setFamily = map[string]family{
	setGitHub4: ipv4, setCP4: ipv4, setLast4: ipv4, setJoin4: ipv4,
	setCP6: ipv6, setLast6: ipv6, setJoin6: ipv6,
}

func familyOf(a netip.Addr) family {
	if a.Is4() {
		return ipv4
	}
	return ipv6
}

// outermost sorts ps and drops every prefix another one holds, so a list
// never carries an element that overlaps another.
func outermost(ps []netip.Prefix) []netip.Prefix {
	s := make([]netip.Prefix, 0, len(ps))
	for _, p := range ps {
		s = append(s, p.Masked())
	}
	slices.SortFunc(s, func(a, b netip.Prefix) int {
		if c := a.Addr().Compare(b.Addr()); c != 0 {
			return c
		}
		return a.Bits() - b.Bits()
	})
	out := s[:0]
	for _, p := range s {
		if n := len(out); n > 0 && out[n-1].Bits() <= p.Bits() && out[n-1].Contains(p.Addr()) {
			continue
		}
		out = append(out, p)
	}
	return out
}
