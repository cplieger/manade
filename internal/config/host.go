package config

import (
	"encoding/json/jsontext"
	"net/netip"
	"regexp"
	"strconv"
	"time"

	"github.com/cplieger/go/errcode"
)

// defaultHost is the one host a config without hosts means.
const defaultHost = "default"

// hostNameRe is a lowercase DNS label: an enrolled host's name becomes its
// certificate's DNS name, where an IP literal would make Go check IP SANs
// instead.
var hostNameRe = regexp.MustCompile(`^[a-z0-9]([a-z0-9-]{0,61}[a-z0-9])?$`)

// PublicResolvers are the only public resolvers a host reaches under
// MANADE_ALLOW_INTERNET=false, and the first start's dns.
var PublicResolvers = []netip.Addr{netip.MustParseAddr("1.1.1.1"), netip.MustParseAddr("8.8.8.8")}

const hostNameRule = "want a lowercase DNS label: letters, digits and dashes, at most 63, not starting or ending with a dash"

// CheckHostName refuses a name no hosts key may have.
func CheckHostName(name string) error {
	if !hostNameRe.MatchString(name) {
		return mismatch(hostNameRule)
	}
	return nil
}

// hostsTable, profilesTable and repositoriesTable are the document's maps,
// the roots of their entries' error paths.
const (
	hostsTable        = "hosts"
	profilesTable     = "profiles"
	repositoriesTable = "repositories"
)

// HostPath is the field path of the host named name, the name an element
// as in "hosts[nas]"; a name that is not a valid one is not repeated, so the
// path names the table alone.
func HostPath(name string) string {
	if !hostNameRe.MatchString(name) {
		return hostsTable
	}
	return hostsTable + "[" + name + "]"
}

const schemeHTTPS = "https"

// Host is one validated hosts entry.
type Host struct {
	// Subnet is the job network's IPv4 subnet; the zero Prefix lets the host
	// pick one.
	Subnet netip.Prefix
	Name   string
	// DNS is never empty in an accepted model.
	DNS          []netip.Addr
	Egress       Egress
	Capacity     Capacity
	ImageRefresh time.Duration
	// Accepting is false while the operator drains the host: it takes no
	// new job and its running jobs finish.
	Accepting bool
}

// Capacity is a host's budget, all zero when its section sets none; Disk
// and MaxRunners are 0 when unset.
type Capacity struct {
	MilliCPUs  int64
	Memory     int64
	Disk       int64
	MaxRunners int
}

type docHost struct {
	Capacity *docCapacity `json:"capacity"`
	DNS      *[]string    `json:"dns"`
	Images   docImages    `json:"images"`
	Network  struct {
		Subnet scalar `json:"subnet"`
	} `json:"network"`
	Egress    docEgress `json:"egress"`
	Accepting boolean   `json:"accepting"`
	// Refused by name, so each refusal says what replaces the key or why it is gone.
	Address      jsontext.Value `json:"address"`
	RegistryAuth jsontext.Value `json:"registry_auth"`
}

type docCapacity struct {
	CPUs       scalar `json:"cpus"`
	Memory     scalar `json:"memory"`
	Disk       scalar `json:"disk"`
	MaxRunners scalar `json:"max_runners"`
}

type docImages struct {
	Refresh scalar `json:"refresh"`
}

// parse parses the section at path.
func (dh *docHost) parse(name, path string, refresh time.Duration, p *problems) Host {
	at := func(key string) string { return path + "." + key }
	h := Host{Name: name, ImageRefresh: refresh}
	if dh.Address != nil {
		p.refuse(at("address"), errcode.FieldUnknown, "refused: hosts dial the control plane, so a host has no address to set")
	}
	if dh.RegistryAuth != nil {
		p.refuse(at("registry_auth"), errcode.FieldUnknown, "refused: set MANADE_REGISTRY_AUTH or MANADE_REGISTRY_AUTH_FILE on the host's machine instead")
	}
	h.Capacity = dh.Capacity.parse(at("capacity"), p)
	h.Accepting = field(p, at("accepting"), dh.Accepting, parseBool)
	if dh.Images.Refresh != "" {
		h.ImageRefresh = parseRefresh(p, at("images.refresh"), string(dh.Images.Refresh))
	}
	h.Subnet = field(p, at("network.subnet"), dh.Network.Subnet, parseSubnet)
	h.Egress = dh.Egress.parse(at("egress"), p)
	if dh.DNS == nil {
		p.required(at("dns"))
	} else {
		h.DNS = parseDNS(p, at("dns"), *dh.DNS)
	}
	return h
}

func (dc *docCapacity) parse(path string, p *problems) Capacity {
	if dc == nil {
		return Capacity{}
	}
	return Capacity{
		MilliCPUs:  need(p, path+".cpus", dc.CPUs, parseCPUs),
		Memory:     need(p, path+".memory", dc.Memory, parsePositiveSize),
		Disk:       field(p, path+".disk", dc.Disk, parsePositiveSize),
		MaxRunners: int(field(p, path+".max_runners", dc.MaxRunners, positive(10000))),
	}
}

// parseRefresh parses an idle image check interval, at least 10 minutes.
func parseRefresh(p *problems, path, raw string) time.Duration {
	d := field(p, path, scalar(raw), parseDuration)
	if d > 0 && d < 10*time.Minute {
		p.add(path, outside("want at least 10m", nil))
	}
	return d
}

// parseDNS parses a host's resolvers, at least one. A list holding a
// refused entry answers none, as a profile's hosts does.
func parseDNS(p *problems, path string, raws []string) []netip.Addr {
	n := len(p.errs)
	if len(raws) == 0 {
		p.refuseRange(path, atLeastOne(errcode.RangeItems), "list at least one resolver")
	}
	out := make([]netip.Addr, 0, len(raws))
	for i, raw := range raws {
		a, err := netip.ParseAddr(raw)
		if err != nil || a.Zone() != "" || !a.IsGlobalUnicast() {
			p.add(path+"["+strconv.Itoa(i)+"]", invalid("want a unicast resolver address outside loopback and link-local"))
			continue
		}
		out = append(out, a.Unmap())
	}
	if len(p.errs) > n {
		return nil
	}
	return out
}
