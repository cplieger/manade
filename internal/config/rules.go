package config

import (
	"net/netip"
	"slices"
	"strconv"
	"strings"

	"github.com/cplieger/go/errcode"
	"github.com/cplieger/go/urlform"
)

// ipv6AllowRanges are the IPv6 destinations an allow entry may name: unique
// local and global unicast.
var ipv6AllowRanges = []netip.Prefix{netip.MustParsePrefix("fc00::/7"), netip.MustParsePrefix("2000::/3")}

// dockerHubNames are the registry names Docker reads as Docker Hub.
var dockerHubNames = []string{"docker.io", "index.docker.io", "registry-1.docker.io"}

// registryPort is a registry's port when an image reference names none.
const registryPort = 443

// check runs the rules that join a host's section to the profiles it
// serves, each profile's own cross-field rules, and each host's ceiling
// where one is known. It runs on a model every setting of which passed its
// own rule.
func (c *Config) check(p *problems) {
	cp := c.controlPlaneAddrs()
	for i := range c.Hosts {
		h := &c.Hosts[i]
		checkHost(h, c.ceilings[h.Name], p)
		checkAllowsMissControlPlane(h, cp, p)
	}
	for i := range c.Profiles {
		c.checkProfile(&c.Profiles[i], p)
	}
	for i := range c.Scopes {
		c.checkDefault(&c.Scopes[i], p)
	}
	c.checkNesting(p)
}

// checkDefault refuses a served scope whose default profile its new jobs
// could not be routed to: the runner variable would name a dead label.
func (c *Config) checkDefault(s *Scope, p *problems) {
	if s.Stopping {
		return
	}
	at := s.path + ".default_profile"
	pr, ok := c.Profile(s.DefaultProfile)
	switch {
	case !ok:
		p.refuse(at, errcode.FieldEnum, "names no profile; define it or choose another")
		return
	case pr.Usable(s.Key):
		return
	case pr.Deleting:
		p.addf(at, "names a profile that is being deleted; choose another default profile")
		return
	}
	if slices.ContainsFunc(c.Profiles, func(o Profile) bool { return o.Usable(s.Key) }) {
		p.addf(at, "names a profile that takes no new jobs of this scope; choose another")
		return
	}
	p.addf(s.path, "no profile takes new jobs of this scope, its default profile included: turn the scope off, or let a profile take them")
}

// checkDeleting refuses a profile prev holds as being deleted that c holds
// as an ordinary one, or as serving a scope prev's did not: only the pool
// ends a deletion, by removing the profile once its queue is empty.
func (c *Config) checkDeleting(prev *Config, p *problems) {
	for i := range prev.Profiles {
		old := &prev.Profiles[i]
		pr, ok := c.Profile(old.Name)
		switch {
		case !ok || !old.Deleting:
		case !pr.Deleting:
			p.addf(profilePath(old.Name), "still being deleted; choose another name, or wait until it is gone")
		default:
			for j, key := range pr.Retiring {
				if !old.leaving(key) {
					p.addf(profilePath(old.Name)+".retiring["+strconv.Itoa(j)+"]", "the profile is being deleted, so no scope may start using it")
				}
			}
		}
	}
}

// controlPlaneAddrs answers the control plane's addresses jobs never reach:
// pool.host_address and, on a host, its MANADE_CONTROL_PLANE address.
func (c *Config) controlPlaneAddrs() []netip.Addr {
	var out []netip.Addr
	raw := []string{c.HostAddress}
	if c.Self != nil {
		raw = append(raw, c.Self.ControlPlane.Addr)
	}
	for _, r := range raw {
		if ap, err := netip.ParseAddrPort(r); err == nil {
			out = append(out, ap.Addr().Unmap())
		}
	}
	return out
}

// checkAllowsMissControlPlane refuses an allow entry of h holding one of
// addrs: the job rules drop the control plane's address ahead of every
// allow entry, so the entry could never open it.
func checkAllowsMissControlPlane(h *Host, addrs []netip.Addr, p *problems) {
	if h.Egress.Open {
		return
	}
	for i, a := range h.Egress.Allow {
		if slices.ContainsFunc(addrs, a.To.Contains) {
			p.addf(HostPath(h.Name)+".egress.allow["+strconv.Itoa(i)+"].to", "holds the control plane's address, which jobs never reach; narrow the entry to leave it out")
		}
	}
}

// checkHost checks host h, and against its ceiling c unless c is nil: a
// host that has never reported one is checked by the model alone.
func checkHost(h *Host, c *Ceiling, p *problems) {
	at := func(key string) string { return HostPath(h.Name) + "." + key }
	checkEgress(h, c, at, p)
	if c != nil {
		checkCeiling(h, c, at, p)
	}
	checkSubnet(h, at, p)
	if !h.Egress.IPv6 && !h.Egress.Open {
		for i, r := range h.DNS {
			if r.Is6() {
				p.addf(at("dns["+strconv.Itoa(i)+"]"), "is IPv6, which needs egress.ipv6: true: without it the host turns IPv6 off in its own network")
			}
		}
	}
}

func checkEgress(h *Host, c *Ceiling, at func(string) string, p *problems) {
	e := &h.Egress
	if e.Open {
		beside := []struct {
			key string
			set bool
		}{{"internet", !e.Internet}, {"allow", len(e.Allow) > 0}, {"ipv6", e.IPv6}, {"block6", len(e.Block6) > 0}}
		for _, b := range beside {
			if b.set {
				p.addf(at("egress."+b.key), "refused beside egress.open: true, which writes no egress rule at all: internet true, ipv6 false, no allow or block6 entry")
			}
		}
	}
	if !e.IPv6 && len(e.Block6) > 0 {
		p.addf(at("egress.block6"), "needs egress.ipv6: true")
	}
	for i, a := range e.Allow {
		checkAllow(h, a.To, c, at("egress.allow["+strconv.Itoa(i)+"].to"), p)
	}
}

// checkSubnet refuses a configured job subnet that would capture the host's
// own traffic to a resolver or an allowed destination.
func checkSubnet(h *Host, at func(string) string, p *problems) {
	s := h.Subnet
	if !s.IsValid() {
		return
	}
	for _, r := range h.DNS {
		if s.Contains(r) {
			p.addf(at("network.subnet"), "contains one of this host's dns resolvers: the job network would capture the host's own lookups")
		}
	}
	for i, a := range h.Egress.Allow {
		if a.To.IsValid() && s.Overlaps(a.To) {
			p.addf(at("network.subnet"), "overlaps this host's egress.allow[%d]: jobs could not reach that destination", i)
		}
	}
}

// checkAllow checks allow entry to of host h, and against its ceiling c
// unless c is nil.
func checkAllow(h *Host, to netip.Prefix, c *Ceiling, at string, p *problems) {
	switch {
	case !to.IsValid():
	case to.Addr().Is4() && !within(to, PrivateRanges) && c != nil && c.NoInternet:
		p.addf(at, "is public, and MANADE_ALLOW_INTERNET=false on this host's machine refuses every public allow entry")
	case to.Addr().Is4() && !within(to, PrivateRanges):
		p.addf(at, "is not private: allow names destinations inside %s, and egress.internet governs public ones", prefixList(PrivateRanges))
	case to.Addr().Is6() && !h.Egress.IPv6:
		p.addf(at, "is IPv6, which needs egress.ipv6: true")
	case to.Addr().Is6() && !within(to, ipv6AllowRanges):
		p.addf(at, "lies outside %s", prefixList(ipv6AllowRanges))
	case c != nil:
		c.checkAllow(to, at, p)
	}
}

func (c *Config) checkProfile(pr *Profile, p *problems) {
	at := func(key string) string { return profilePath(pr.Name) + "." + key }
	ownRules(pr, at, p)
	for i, name := range pr.Hosts {
		h, ok := c.Host(name)
		if !ok {
			p.refuse(at("hosts["+strconv.Itoa(i)+"]"), errcode.FieldEnum, "names no host; define it under hosts or list another")
			continue
		}
		on := c.listedHost(i)
		checkFits(pr, h, on, at, p)
		if h.Egress.Open {
			continue
		}
		checkConfined(pr, on, at, p)
		checkMounts(c.Self, pr, on, c.Protected(h), at, p)
		if !h.Egress.Internet {
			checkRegistry(pr, h, on, at, p)
		}
	}
}

// listedHost words the host a profile lists at position i of its hosts, as
// a refusal of that profile names it: by position, never by its name. A
// host's section lists that host alone and no host list, so it is this host.
func (c *Config) listedHost(i int) string {
	if c.Self != nil {
		return "this host"
	}
	return "the host it lists at hosts[" + strconv.Itoa(i) + "]"
}

// checkFits refuses a profile one runner of which is larger than host h's
// budget: its jobs could never be placed there. A host with no budget set
// refuses nothing. on is how a refusal names h.
func checkFits(pr *Profile, h *Host, on string, at func(string) string, p *problems) {
	c := h.Capacity
	refuse := func(key string) {
		p.refuse(at(key), errcode.FieldRange, "never fits the capacity.%s of %s; raise that capacity or list another host", key, on)
	}
	if c.MilliCPUs > 0 && pr.MilliCPUs > c.MilliCPUs {
		refuse("cpus")
	}
	if c.Memory > 0 && pr.Memory > c.Memory {
		refuse("memory")
	}
	if c.Disk > 0 && pr.Disk > c.Disk {
		refuse("disk")
	}
}

// elevated answers why jobs on h reach more than the internet, or "".
func (h *Host) elevated() string {
	switch posture := h.Egress.Posture(); {
	case !posture.elevated():
		return ""
	case h.Egress.Open:
		return "is open"
	}
	return "has allow entries"
}

// checkConfined refuses what lets a job change the host's network stack or
// leave its container, on a host that is not open; on is how a refusal names
// that host.
func checkConfined(pr *Profile, on string, at func(string) string, p *problems) {
	refuse := func(key, what, instead string) {
		p.addf(at(key), "%s is refused on %s, whose egress is not open; %s, or give the profile an open host", what, on, instead)
	}
	if pr.Privileged {
		instead := "set privileged: false"
		if pr.RunnerImage == ShippedDocker {
			instead = "choose another runner image, since runner_image: docker needs it"
		}
		refuse("privileged", "privileged: true", instead)
	}
	if pr.Docker == DockerHostSocket {
		refuse("docker", "docker: host-socket", "set docker: none")
	}
	extra := slices.DeleteFunc(slices.Clone(pr.Capabilities), func(c string) bool {
		return c == "NET_ADMIN" || slices.Contains(dockerDefaultCapabilities, c)
	})
	if len(extra) > 0 {
		refuse("capabilities", "a capability outside Docker's default set and NET_ADMIN", "take it out")
	}
}

// checkRegistry refuses an image an internet: false host h could not pull:
// one on Docker Hub, or on an IP address no allow entry covers. A registry
// given by name is the host's to resolve and check. on is how a refusal
// names h.
func checkRegistry(pr *Profile, h *Host, on string, at func(string) string, p *problems) {
	if pr.Image == "" {
		return
	}
	name, port := Registry(pr.Image)
	addr, err := netip.ParseAddr(name)
	addr = addr.Unmap()
	switch {
	case name == "":
		p.addf(at("image"), "is on Docker Hub, which %s cannot reach with egress.internet: false; use an image on ghcr.io or on a registry its allow entries cover", on)
	case err == nil && !h.Egress.AllowsTCP(addr, port):
		p.addf(at("image"), "is on a registry no allow entry of %s covers on its TCP port, and that host has egress.internet: false", on)
	}
}

// Registry answers an image reference's registry name and port, with ""
// for Docker Hub, an IPv6 host without its brackets and port 0 for one out
// of range. The first component is a registry only when it holds a dot, a
// colon or an ASCII upper-case letter (A-Z), or is localhost: the test of
// splitDockerDomain in
// https://github.com/distribution/reference/blob/main/normalize.go, with
// its not-lower-case check read in ASCII.
func Registry(ref string) (name string, port uint16) {
	first, _, ok := strings.Cut(ref, "/")
	if !ok || (!strings.ContainsAny(first, ".:") && first != "localhost" && urlform.FoldHostASCII(first) == first) {
		return "", registryPort
	}
	name, rawPort, hasPort := strings.Cut(first, ":")
	if rest, ok := strings.CutPrefix(first, "["); ok {
		name, rest, _ = strings.Cut(rest, "]")
		rawPort, hasPort = strings.CutPrefix(rest, ":")
	}
	port = registryPort
	if hasPort {
		n, err := strconv.ParseUint(rawPort, 10, 16)
		if err != nil {
			return name, 0
		}
		port = uint16(n)
	}
	if slices.Contains(dockerHubNames, urlform.FoldHostASCII(name)) {
		return "", registryPort
	}
	return name, port
}

func prefixList(ps []netip.Prefix) string {
	s := make([]string, len(ps))
	for i, pfx := range ps {
		s[i] = pfx.String()
	}
	return strings.Join(s[:len(s)-1], ", ") + " or " + s[len(s)-1]
}
