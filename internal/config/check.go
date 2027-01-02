package config

import (
	"maps"
	"net/netip"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/cplieger/go/core/errcode"
	"github.com/cplieger/go/core/jsonx"
	"github.com/cplieger/go/core/pathinside"
	"github.com/cplieger/go/core/urlform"
)

// Codes are those a finding can have beside the ones every field knows.
func Codes() []errcode.Code {
	return []errcode.Code{
		codeAccessAllElevated, codeAddressNotPrivate, codeBesideOpen, codeHoldsControlPlane, codeHostForbids, codeHostBlocks, codeHostUnknown, codeHostInUse, codeImageNeeds, codeImageForbids, codeNeedsIPv6, codeNeedsOpenHost, codeNeedsSetuid, codeOverRoom, codeProfileRefuses, codeProfileUnknown, codeProfileInUse, codeProtectedPath, codeRegistryUnreachable, codeStarAlone, codeSubnetTaken, codeWritableAbove, codeRepositoryLeaving,
	}
}

// Finding is what a rule has against the settings. It holds facts and no words.
type Finding struct {
	// Stops names the profile that runs nowhere until this is repaired, set
	// where the rule protects something. A save that lets a finding pass is so
	// never the only guard.
	Stops string
	// RestsOn names every field the finding rests on, its own among them: one
	// that was there before and whose fields nobody has touched stops no save.
	RestsOn []string
	errcode.Field
}

// Unread is the finding against the stored field at path, which this version cannot
// read and which has its default now. Nobody chose that, so until somebody saves it
// its profile runs nowhere, and a host it is of takes no job ([Finding.OfHost]).
func Unread(path string, code errcode.Code) Finding {
	f := Finding{Path: path, Code: code, RestsOn: []string{path}}
	if name, _, ok := strings.Cut(strings.TrimPrefix(path, "profiles["), "]"); ok && strings.HasPrefix(path, "profiles[") {
		f.Stops = name
	}
	return f
}

// Against is f for a save that touched on, one of the fields f rests on. Where that
// is in another section than f's own, f is said there, which is what whoever saves
// is looking at.
func (f *Finding) Against(on string) errcode.Field {
	if section(on) == section(f.Path) {
		return f.Field
	}
	out := errcode.Field{Path: on, Code: f.Code, Range: f.Range}
	switch f.Code {
	case codeHostUnknown:
		out.Code = codeHostInUse
	case codeProfileUnknown, codeProfileRefuses:
		out.Code = codeProfileInUse
	}
	return out
}

func section(path string) string {
	if i := strings.IndexAny(path, ".["); i >= 0 {
		return path[:i]
	}
	return path
}

// StopsHost reports a finding every host it concerns refuses its part for: one
// in its network, or in the address all of them dial.
func (f *Finding) StopsHost() bool {
	return f.Path == hostAddress || strings.HasPrefix(f.Path, "hosts[") && strings.Contains(f.Path, "].network.")
}

// StopsHostNamed reports a finding for which the host name takes no job.
func (f *Finding) StopsHostNamed(name string) bool { return f.OfHost(name) && f.StopsHost() }

// OfHost reports a finding against a field of the host name, or against the address
// all of them dial.
func (f *Finding) OfHost(name string) bool {
	return f.Path == hostAddress || strings.HasPrefix(f.Path, HostPath(name))
}

// hostAddress is the path of Installation.HostAddress.
const hostAddress = "installation.host_address"

// The codes of the rules that are the settings' own.
const (
	// codeAccessAllElevated is a profile for every repository whose jobs get
	// or reach more than the usual.
	codeAccessAllElevated errcode.Code = "access_all_elevated"
	// codeAddressNotPrivate is an opened IPv4 address on the internet, which
	// egress.internet governs, or an IPv6 one that is neither global nor
	// unique local.
	codeAddressNotPrivate errcode.Code = "address_not_private"
	// codeBesideOpen is a rule set beside egress.open, which loads none.
	codeBesideOpen errcode.Code = "beside_open"
	// codeHoldsControlPlane is an opened address that holds the control
	// plane's own, which no job reaches.
	codeHoldsControlPlane errcode.Code = "holds_control_plane"
	// codeHostForbids is what the lines in the host's own start file do not
	// allow, and codeHostBlocks an address they drop.
	codeHostForbids errcode.Code = "host_forbids"
	codeHostBlocks  errcode.Code = "host_blocks"
	// codeHostUnknown is a host the settings do not have, and codeHostInUse
	// one that a save takes away while a profile lists it.
	codeHostUnknown errcode.Code = "host_unknown"
	codeHostInUse   errcode.Code = "host_in_use"
	// codeImageNeeds is what the shipped docker image cannot do without, and
	// codeImageForbids what it cannot have.
	codeImageNeeds   errcode.Code = "image_needs"
	codeImageForbids errcode.Code = "image_forbids"
	// codeNeedsIPv6 is an IPv6 address where egress.ipv6 is off.
	codeNeedsIPv6 errcode.Code = "needs_ipv6"
	// codeNeedsOpenHost is a right that takes down the job rules, on a host
	// that has them.
	codeNeedsOpenHost errcode.Code = "needs_open_host"
	// codeNeedsSetuid is privilege escalation without the capabilities sudo
	// changes its user with.
	codeNeedsSetuid errcode.Code = "needs_setuid"
	// codeOverRoom is a job larger than its host's budget.
	codeOverRoom errcode.Code = "over_room"
	// codeProfileRefuses is a repository's default profile that may not run its
	// jobs, codeProfileUnknown one the settings do not have, and
	// codeProfileInUse what a save takes away from such a repository.
	codeProfileRefuses errcode.Code = "profile_refuses"
	codeProfileUnknown errcode.Code = "profile_unknown"
	codeProfileInUse   errcode.Code = "profile_in_use"
	// codeProtectedPath is a folder that is, holds or lies in one of the
	// host's own.
	codeProtectedPath errcode.Code = "protected_path"
	// codeRegistryUnreachable is an image on a registry the host cannot reach
	// without the internet.
	codeRegistryUnreachable errcode.Code = "registry_unreachable"
	// codeStarAlone is a list of repositories or hosts that also names every one.
	codeStarAlone errcode.Code = "star_alone"
	// codeSubnetTaken is a job subnet that holds a resolver or an opened
	// address, which the jobs could then not reach.
	codeSubnetTaken errcode.Code = "subnet_taken"
	// codeWritableAbove is a folder jobs may write that holds one another
	// mount uses: a job could replace that one.
	codeWritableAbove errcode.Code = "writable_above"
)

var (
	// poolNameRe keeps a runner name, the pool name and a suffix, at most
	// 60 bytes.
	poolNameRe = regexp.MustCompile(`^[a-z][a-z0-9-]{0,13}$`)
	// variableRe is GitHub's rule for a variable name; the GITHUB_ prefix,
	// which GitHub reserves without case, is refused beside it
	// (https://docs.github.com/en/actions/reference/workflows-and-actions/variables#naming-conventions-for-configuration-variables).
	variableRe = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_]*$`)
	// hostNameRe is a lowercase DNS label: an enrolled host's name becomes its
	// certificate's DNS name, where an IP literal would make Go check IP SANs
	// instead.
	hostNameRe = regexp.MustCompile(`^[a-z0-9]([a-z0-9-]{0,61}[a-z0-9])?$`)
	// Profile names become scale set names, runs-on labels, Docker label
	// values and runner name prefixes: lowercase, because GitHub matches
	// labels without case, and short enough to leave a runner name room.
	profileNameRe = regexp.MustCompile(`^[a-z0-9][a-z0-9._-]{0,31}$`)
	repositoryRe  = regexp.MustCompile(`^github:[1-9]\d{0,17}$`)
	accountRe     = regexp.MustCompile(`^` + accountPrefix + `[1-9]\d{0,17}$`)
)

// IsPoolName reports whether name is spelled as a pool name, which is also
// the owner a pool opens its GitHub sessions under.
func IsPoolName(name string) bool { return poolNameRe.MatchString(name) }

// IsHostName reports whether name may be a host's.
func IsHostName(name string) bool { return hostNameRe.MatchString(name) }

// IsProfileName reports whether name may be a profile's.
func IsProfileName(name string) bool { return profileNameRe.MatchString(name) }

// findings collects what the rules find.
type findings struct{ all []Finding }

// refuse refuses the field at path, which the finding rests on as well as on
// also.
func (f *findings) refuse(path string, code errcode.Code, also ...string) {
	f.all = append(f.all, Finding{Path: path, Code: code, RestsOn: append([]string{path}, also...)})
}

// stop is refuse for a rule that protects: profile runs nowhere until then.
func (f *findings) stop(profile, path string, code errcode.Code, also ...string) {
	f.refuse(path, code, also...)
	f.all[len(f.all)-1].Stops = profile
}

// within refuses v outside lo to hi.
func (f *findings) within[T ~int | ~int64](path string, value T, lo, hi int64) {
	if v := int64(value); v < lo || v > hi {
		f.refuse(path, errcode.FieldRange)
		f.all[len(f.all)-1].Range = &errcode.Range{Min: &lo, Max: &hi, Of: errcode.RangeValue}
	}
}

// limit is within for a limit of profile's container, which a v below lo would
// lift, since Docker reads 0 and less as none, and one past every size could.
func (f *findings) limit(profile, path string, v Amount, lo, hi int64) {
	f.within(path, v, lo, hi)
	if v := int64(v); v < lo || v > maxBytes {
		f.all[len(f.all)-1].Stops = profile
	}
}

// entry is the path of the entry i of the list at path.
func entry(path string, i int) string { return path + "[" + strconv.Itoa(i) + "]" }

// HostPath is the path of the host named name.
func HostPath(name string) string { return "hosts[" + name + "]" }

// ProfilePath is the path of the profile named name.
func ProfilePath(name string) string { return "profiles[" + name + "]" }

// RepositoryPath is the path of the repository whose RepositoryKey is key.
func RepositoryPath(key string) string { return "repositories[" + key + "]" }

// AccountPath is the path of the account whose AccountKey is key.
func AccountPath(key string) string { return "accounts[" + key + "]" }

// The limits manade chose, which a later version may narrow.
const (
	maxBytes = jsonx.MaxSafeInteger
	// minMemory is the least Docker accepts at create (linuxMinMemory in
	// https://github.com/moby/moby/blob/docker-v29.0.0/daemon/daemon_unix.go).
	minMemory = 6 << 20
	// maxPIDs is the kernel's own (PID_MAX_LIMIT).
	maxPIDs    = 1 << 22
	maxCPUs    = 1_000_000
	maxRunners = 10_000
	// maxLifetime is GitHub's limit on a job on a self-hosted runner
	// (https://docs.github.com/en/actions/administering-github-actions/usage-limits-billing-and-administration),
	// so the run-duration buckets hold every run.
	maxLifetime = 5 * 24 * time.Hour
	minRefresh  = 10 * time.Minute
	maxRefresh  = 30 * 24 * time.Hour
	maxReserve  = 24 * time.Hour
)

// Check answers what every rule has against s. A name no host, profile or
// repository may have is refused at its table and quoted nowhere, since what a person typed or
// pasted there reaches a log; nothing below it is judged, and Config leaves it
// out. ceilings holds what each host
// last reported its start file allows, by name; one that never has is judged
// without.
func Check(s *Settings, ceilings map[string]*Ceiling) []Finding {
	var f findings
	f.pool(s)
	cp := controlPlaneAddrs(s.Installation.HostAddress)
	hosts := map[string]*placement{}
	for _, name := range slices.Sorted(maps.Keys(s.Hosts)) {
		h := s.Hosts[name]
		if !IsHostName(name) {
			f.refuse("hosts", errcode.FieldPattern)
			continue
		}
		at := HostPath(name)
		f.room(h.Room, at+".room")
		pl := &placement{net: &h.Network, at: at + ".network", room: h.Room, roomAt: at + ".room", protected: fixedProtected}
		f.network(pl, cp, ceilings[name])
		hosts[name] = pl
	}
	for _, name := range slices.Sorted(maps.Keys(s.Profiles)) {
		if !profileNameRe.MatchString(name) {
			f.refuse("profiles", errcode.FieldPattern)
			continue
		}
		p := s.Profiles[name]
		f.profile(name, &p, hosts)
	}
	for _, name := range slices.Sorted(maps.Keys(hosts)) {
		f.nesting(hosts[name])
	}
	for _, key := range slices.Sorted(maps.Keys(s.Repositories)) {
		// Whose the repository is stands nowhere in the settings, so a kind for a whole account
		// may be the right one.
		f.served("repositories", key, s.Repositories[key].DefaultProfile, s, func(id string) bool { return id == key || accountRe.MatchString(id) })
	}
	for _, key := range slices.Sorted(maps.Keys(s.Accounts)) {
		whole := accountPrefix + strings.TrimPrefix(key, "github:")
		f.served("accounts", key, s.Accounts[key].DefaultProfile, s, func(id string) bool { return id == whole })
	}
	return f.all
}

// served judges the entry key of section, whose usual profile name has to have an access
// that whom takes, or the one for all.
func (f *findings) served(section, key, name string, s *Settings, whom func(access string) bool) {
	if !repositoryRe.MatchString(key) {
		f.refuse(section, errcode.FieldPattern)
		return
	}
	at := section + "[" + key + "].default_profile"
	p, ok := s.Profiles[name]
	switch {
	case name == "":
		f.refuse(at, errcode.FieldRequired)
	case !ok:
		f.refuse(at, codeProfileUnknown, ProfilePath(name))
	case !slices.Contains(p.Access, every) && !slices.ContainsFunc(p.Access, whom):
		f.refuse(at, codeProfileRefuses, ProfilePath(name)+".access")
	}
}

// OfOthers is the finding that the usual profile name of repository id is for repositories
// and accounts that it is none of. Check cannot see it where the profile names an account,
// since whose a repository is stands nowhere in the settings.
func OfOthers(id int64, name string) Finding {
	at := RepositoryPath(RepositoryKey(id)) + ".default_profile"
	return Finding{Path: at, Code: codeProfileRefuses, RestsOn: []string{at, ProfilePath(name) + ".access"}}
}

func (f *findings) pool(s *Settings) {
	if !IsPoolName(s.Pool.Name) {
		f.refuse("pool.name", errcode.FieldPattern)
	}
	if v := s.Pool.RunnerVariable; !variableRe.MatchString(v) || strings.HasPrefix(urlform.FoldHostASCII(v), "github_") {
		f.refuse("pool.runner_variable", errcode.FieldPattern)
	}
	f.within("pool.head_reserve_ms", s.Pool.HeadReserve, 1, maxReserve.Milliseconds())
	f.within("pool.image_refresh_ms", s.Pool.ImageRefresh, minRefresh.Milliseconds(), maxRefresh.Milliseconds())
	if !slices.Contains(s.Log.Level.Values(), string(s.Log.Level)) {
		f.refuse("log.level", errcode.FieldEnum)
	}
	if !slices.Contains(s.Log.Format.Values(), string(s.Log.Format)) {
		f.refuse("log.format", errcode.FieldEnum)
	}
	f.within("history.runs_days", s.History.Runs, 7, 400)
	f.within("history.evidence_days", s.History.Evidence, 1, 400)
	// Whoever may shorten it cannot hide what they did lately.
	f.within("history.journal_days", s.History.Journal, 90, 3650)
	if a := s.Installation.HostAddress; a != "" && CheckDialAddress(a) != nil {
		f.refuse(hostAddress, errcode.FieldPattern)
	}
}

func (f *findings) room(r *Room, at string) {
	if r == nil {
		return
	}
	f.within(at+".milli_cpus", r.MilliCPUs, 1, maxCPUs)
	f.within(at+".memory_bytes", r.Memory, 1, maxBytes)
	f.within(at+".disk_bytes", r.Disk, 0, maxBytes)
	f.within(at+".max_runners", r.MaxRunners, 0, maxRunners)
}

// placement is a host as the rules place containers on it.
type placement struct {
	net  *Network
	room *Room
	// at and roomAt are the paths of net and room.
	at, roomAt string
	// protected are the folders in the host's container no job reaches.
	protected []string
	binds     []bindSource
}

func (f *findings) profile(name string, p *Profile, hosts map[string]*placement) {
	at := ProfilePath(name)
	f.within(at+".max_runners", p.MaxRunners, 0, maxRunners)
	in := at + ".container"
	f.container(name, &p.Container, in)
	f.access(name, p, hosts)
	if len(p.Hosts) == 0 {
		f.refuse(at+".hosts", errcode.FieldRequired)
	}
	if slices.Contains(p.Hosts, every) {
		f.onEvery(name, p, hosts)
		return
	}
	for i, hn := range p.Hosts {
		pl, ok := hosts[hn]
		switch {
		case slices.Index(p.Hosts, hn) < i:
			f.refuse(entry(at+".hosts", i), errcode.FieldDuplicate, at+".hosts")
		case !ok:
			f.refuse(entry(at+".hosts", i), codeHostUnknown, at+".hosts", HostPath(hn))
		default:
			f.fits(&p.Container, in, pl, at+".hosts")
			f.placed(name, &p.Container, in, pl, at+".hosts")
		}
	}
}

// onEvery judges a profile that every host may serve, those to come too. Its jobs stay
// off a host they are too large for, and wait where none is large enough, so its size is
// nobody's fault.
func (f *findings) onEvery(name string, p *Profile, hosts map[string]*placement) {
	at := ProfilePath(name)
	if i := slices.Index(p.Hosts, every); len(p.Hosts) > 1 {
		f.refuse(entry(at+".hosts", i), codeStarAlone, at+".hosts")
	}
	for _, hn := range slices.Sorted(maps.Keys(hosts)) {
		f.placed(name, &p.Container, at+".container", hosts[hn], at+".hosts")
	}
}

// access judges whom a profile serves. A job with a grant, or on a host that
// reaches more than the internet, reaches every other job there, so the
// operator names whose jobs those are.
func (f *findings) access(name string, p *Profile, hosts map[string]*placement) {
	at := ProfilePath(name) + ".access"
	for i, id := range p.Access {
		switch {
		case slices.Index(p.Access, id) < i:
			f.refuse(entry(at, i), errcode.FieldDuplicate, at)
		case id == every && len(p.Access) > 1:
			f.stop(name, entry(at, i), codeStarAlone, at)
		case id != every && !repositoryRe.MatchString(id) && !accountRe.MatchString(id):
			f.refuse(entry(at, i), errcode.FieldPattern, at)
		}
	}
	if !slices.Contains(p.Access, every) {
		return
	}
	var why []string
	for _, g := range p.Grants() {
		why = append(why, ProfilePath(name)+".container."+g)
	}
	for _, hn := range slices.Sorted(maps.Keys(hosts)) {
		if pl := hosts[hn]; p.On(hn) && pl.net.elevated() {
			why = append(why, ProfilePath(name)+".hosts", pl.at+".egress.open", pl.at+".egress.allow")
		}
	}
	if len(why) > 0 {
		f.stop(name, at, codeAccessAllElevated, why...)
	}
}

// elevated reports a network whose jobs reach more than the internet.
func (n *Network) elevated() bool { return n.Egress.Open || len(n.Egress.Allow) > 0 }

// fits refuses a container larger than its host's budget: its jobs could
// never be placed there.
func (f *findings) fits(c *Container, in string, pl *placement, hosts string) {
	r := pl.room
	if r == nil {
		return
	}
	for _, x := range []struct {
		field      string
		need, room Amount
	}{{"milli_cpus", c.MilliCPUs, r.MilliCPUs}, {"memory_bytes", c.Memory, r.Memory}, {"disk_bytes", c.Disk, r.Disk}} {
		if x.room > 0 && x.need > x.room {
			f.refuse(in+"."+x.field, codeOverRoom, hosts, pl.roomAt+"."+x.field)
		}
	}
}

// controlPlaneAddrs answers the IP addresses of the control plane's dial
// addresses, which jobs never reach.
func controlPlaneAddrs(dials ...string) []netip.Addr {
	var out []netip.Addr
	for _, d := range dials {
		if ap, err := netip.ParseAddrPort(d); err == nil {
			out = append(out, ap.Addr().Unmap())
		}
	}
	return out
}

// network judges a host's network, and against what its start file allows
// unless c is nil.
func (f *findings) network(pl *placement, controlPlane []netip.Addr, c *Ceiling) {
	n, at := pl.net, pl.at
	e := &n.Egress
	f.openAlone(e, at+".egress")
	for i, b := range e.Block6 {
		switch p := entry(at+".egress.block6", i); {
		case !b.IsValid() || !b.Addr().Is6() || b != b.Masked():
			f.refuse(p, errcode.FieldPattern, at+".egress.block6")
		case !e.IPv6 && !e.Open:
			f.refuse(p, codeNeedsIPv6, at+".egress.ipv6", at+".egress.open", at+".egress.block6")
		}
	}
	f.resolvers(n, at)
	for i := range e.Allow {
		f.allow(&e.Allow[i], entry(at+".egress.allow", i), e, at, controlPlane, c)
	}
	f.subnet(n, at)
	if c != nil {
		c.check(f, n, at)
	}
}

// openAlone refuses what is set beside e.Open: an open host loads no rule.
func (f *findings) openAlone(e *Egress, at string) {
	if !e.Open {
		return
	}
	for _, x := range []struct {
		field string
		set   bool
	}{{"internet", !e.Internet}, {"allow", len(e.Allow) > 0}, {"ipv6", e.IPv6}, {"block6", len(e.Block6) > 0}} {
		if x.set {
			f.refuse(at+"."+x.field, codeBesideOpen, at+".open")
		}
	}
}

func (f *findings) resolvers(n *Network, at string) {
	if len(n.DNS) == 0 {
		f.refuse(at+".dns", errcode.FieldRequired)
	}
	for i, r := range n.DNS {
		switch p := entry(at+".dns", i); {
		case r.Zone() != "" || r.Is4In6() || !r.IsGlobalUnicast():
			f.refuse(p, errcode.FieldPattern, at+".dns")
		case r.Is6() && !n.Egress.IPv6 && !n.Egress.Open:
			f.refuse(p, codeNeedsIPv6, at+".dns", at+".egress.ipv6", at+".egress.open")
		}
	}
}

func (f *findings) allow(a *Allow, p string, e *Egress, at string, controlPlane []netip.Addr, c *Ceiling) {
	list := at + ".egress.allow"
	if len(a.Ports) == 0 {
		f.refuse(p+".ports", errcode.FieldRequired, list)
	}
	for i, r := range a.Ports { // a null in the list is no port and reads as 0
		if r.First == 0 {
			f.refuse(entry(p+".ports", i), errcode.FieldPattern, list)
		}
	}
	if !slices.Contains(Protocol("").Values(), string(a.Protocol)) {
		f.refuse(p+".protocol", errcode.FieldEnum, list)
	}
	to := a.To.Prefix
	switch {
	case !to.IsValid():
		f.refuse(p+".to", errcode.FieldRequired, list)
	case to.Addr().Is4() && !within(to, PrivateRanges), to.Addr().Is6() && !within(to, ipv6AllowRanges):
		f.refuse(p+".to", codeAddressNotPrivate, list)
	case to.Addr().Is6() && !e.IPv6 && !e.Open:
		f.refuse(p+".to", codeNeedsIPv6, list, at+".egress.ipv6", at+".egress.open")
	case slices.ContainsFunc(controlPlane, to.Contains):
		f.refuse(p+".to", codeHoldsControlPlane, list, hostAddress)
	case c != nil:
		c.checkAllow(f, to, p+".to", list)
	}
}

// subnet judges the job subnet: a private one, that captures the host's own
// traffic to no resolver and to no opened address. Any public address in it
// would route real destinations into the job bridge.
func (f *findings) subnet(n *Network, at string) {
	s := n.Subnet
	p := at + ".subnet"
	switch {
	case s == netip.Prefix{}:
	case !s.IsValid() || !s.Addr().Is4() || s != s.Masked() || s.Bits() < 8 || s.Bits() > 28 || !within(s, PrivateRanges):
		f.refuse(p, errcode.FieldPattern)
	case slices.ContainsFunc(n.DNS, s.Contains):
		f.refuse(p, codeSubnetTaken, at+".dns")
	case slices.ContainsFunc(n.Egress.Allow, func(a Allow) bool { return a.To.IsValid() && s.Overlaps(a.To.Prefix) }):
		f.refuse(p, codeSubnetTaken, at+".egress.allow")
	}
}

// PrivateRanges are the IPv4 destinations a job reaches only through an
// allow entry: RFC 1918, shared address space and link-local, which hold
// every machine's Docker bridges and the cloud metadata address.
var PrivateRanges = []netip.Prefix{
	netip.MustParsePrefix("10.0.0.0/8"), netip.MustParsePrefix("100.64.0.0/10"),
	netip.MustParsePrefix("169.254.0.0/16"), netip.MustParsePrefix("172.16.0.0/12"),
	netip.MustParsePrefix("192.168.0.0/16"),
}

// ipv6AllowRanges are the IPv6 destinations an allow entry may name: unique
// local and global unicast.
var ipv6AllowRanges = []netip.Prefix{netip.MustParsePrefix("fc00::/7"), netip.MustParsePrefix("2000::/3")}

// within reports whether p lies wholly inside one of blocks.
func within(p netip.Prefix, blocks []netip.Prefix) bool {
	return slices.ContainsFunc(blocks, func(b netip.Prefix) bool { return b.Bits() <= p.Bits() && b.Contains(p.Addr()) })
}

// isHostPath reports an absolute path in its canonical form, the only form
// whose meaning cannot change between this check and Docker's.
func isHostPath(raw string) bool {
	return strings.HasPrefix(raw, "/") && pathinside.IsCanonical(raw) && !pathinside.HasDotDot(raw)
}
