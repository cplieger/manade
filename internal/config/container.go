package config

import (
	"net/netip"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"github.com/cplieger/go/core/errcode"
	"github.com/cplieger/go/core/pathinside"
	"github.com/cplieger/go/core/urlform"
)

const (
	// ShippedDocker is the shipped image whose wrapper starts a daemon.
	ShippedDocker = "docker"
	// dockerWrapper is the shipped docker image's runner command.
	dockerWrapper = "/usr/local/bin/manade-dockerd-run"
	// runnerCommand is GitHub's runner image's start script.
	runnerCommand = "/home/runner/run.sh"
)

var shippedImages = []string{"base", "build", "browser", ShippedDocker}

// What sudo needs.
const (
	setUID = "SETUID"
	setGID = "SETGID"
)

// linuxCapabilities is capabilities(7)'s list without the CAP_ prefix.
var linuxCapabilities = []string{
	"AUDIT_CONTROL", "AUDIT_READ", "AUDIT_WRITE", "BLOCK_SUSPEND", "BPF",
	"CHECKPOINT_RESTORE", "CHOWN", "DAC_OVERRIDE", "DAC_READ_SEARCH", "FOWNER",
	"FSETID", "IPC_LOCK", "IPC_OWNER", "KILL", "LEASE", "LINUX_IMMUTABLE",
	"MAC_ADMIN", "MAC_OVERRIDE", "MKNOD", "NET_ADMIN", "NET_BIND_SERVICE",
	"NET_BROADCAST", "NET_RAW", "PERFMON", "SETFCAP", setGID, "SETPCAP",
	setUID, "SYSLOG", "SYS_ADMIN", "SYS_BOOT", "SYS_CHROOT", "SYS_MODULE",
	"SYS_NICE", "SYS_PACCT", "SYS_PTRACE", "SYS_RAWIO", "SYS_RESOURCE",
	"SYS_TIME", "SYS_TTY_CONFIG", "WAKE_ALARM",
}

// dockerDefault stands in a list of capabilities for the ones that Docker gives a
// container by itself, dockerCapabilities, from
// https://docs.docker.com/engine/containers/run/#runtime-privilege-and-linux-capabilities.
const dockerDefault = "docker-default"

var dockerCapabilities = []string{
	"AUDIT_WRITE", "CHOWN", "DAC_OVERRIDE", "FOWNER", "FSETID", "KILL", "MKNOD",
	"NET_BIND_SERVICE", "NET_RAW", "SETFCAP", setGID, "SETPCAP", setUID, "SYS_CHROOT",
}

// confinedCapabilities are the ones a job may hold on a host with job rules: Docker's, and
// NET_ADMIN, which reaches the job's own network alone.
var confinedCapabilities = append(slices.Clone(dockerCapabilities), "NET_ADMIN")

var (
	// imageRefRe is the Docker reference grammar (distribution/reference),
	// with sha256 the one digest algorithm.
	imageRefRe = regexp.MustCompile(`^(?:(?:(?:[a-zA-Z0-9]|[a-zA-Z0-9][a-zA-Z0-9-]*[a-zA-Z0-9])(?:\.(?:[a-zA-Z0-9]|[a-zA-Z0-9][a-zA-Z0-9-]*[a-zA-Z0-9]))*|\[[a-fA-F0-9:]+\])(?::[0-9]+)?/)?` +
		`[a-z0-9]+(?:(?:[._]|__|-+)[a-z0-9]+)*(?:/[a-z0-9]+(?:(?:[._]|__|-+)[a-z0-9]+)*)*` +
		`(?::[\w][\w.-]{0,127})?(?:@sha256:[a-f0-9]{64})?$`)
	// userRe admits uid:gid with neither 0; nine digits stay under the
	// kernel's 2^31-1 bound.
	userRe   = regexp.MustCompile(`^[1-9]\d{0,8}:[1-9]\d{0,8}$`)
	volumeRe = regexp.MustCompile(`^[a-zA-Z0-9][a-zA-Z0-9_.-]{1,254}$`)
)

// maxImage bounds an image reference in bytes.
const maxImage = 512

// Shipped reports whether c runs one of the images manade ships, which one
// word names. Docker Hub's image of one word is written docker.io/library/x.
func (c *Container) Shipped() bool { return !strings.ContainsAny(c.Image, "/:@") }

// Entrypoint is what starts the runner: Command, or the image's own way.
func (c *Container) Entrypoint() []string {
	switch {
	case len(c.Command) > 0:
		return c.Command
	case c.Image == ShippedDocker:
		return []string{dockerWrapper}
	}
	return []string{runnerCommand}
}

// GrantFields are the fields that Grants can name.
var GrantFields = func() (names []string) {
	for _, r := range new(Container).rights(new(Container)) {
		names = append(names, r.name)
	}
	return names
}()

// Grants names each field that gives a job more than the usual, in the order
// of the elevated-access table.
func (c *Container) Grants() []string { return c.beyond(&Container{}) }

// AsMachine reports a container whose jobs are as good as the machine they run on: with
// all of its rights, its Docker, a folder of it, or a capability that a host with job
// rules refuses.
func (c *Container) AsMachine() bool {
	return c.Privileged || c.DockerSocket || c.unconfined() || slices.ContainsFunc(c.Mounts, func(m Mount) bool { return m.Bind() })
}

func (c *Container) unconfined() bool { return !subset(c.Held(), confinedCapabilities) }

// Held are the capabilities a job of c holds, each by its name and once.
func (c *Container) Held() []string {
	held := slices.Clone(c.Capabilities)
	if i := slices.Index(held, dockerDefault); i >= 0 {
		held = append(slices.Delete(held, i, i+1), dockerCapabilities...)
	}
	slices.Sort(held)
	return slices.Compact(held)
}

// container judges what holds for profile's container c at path at wherever it
// runs.
func (f *findings) container(profile string, c *Container, at string) {
	f.image(c, at)
	if c.User != "" && !userRe.MatchString(c.User) {
		f.stop(profile, at+".user", errcode.FieldPattern)
	}
	if a := c.Architecture; a != "" && !slices.Contains(a.Values(), string(a)) {
		f.refuse(at+".architecture", errcode.FieldEnum)
	}
	// The argv reaches Docker as a JSON list and no shell, so only the
	// program's path has a shape to hold.
	if len(c.Command) > 0 && !isHostPath(c.Command[0]) {
		f.refuse(entry(at+".command", 0), errcode.FieldPattern, at+".command")
	}
	f.limit(profile, at+".milli_cpus", c.MilliCPUs, 1, maxCPUs)
	f.limit(profile, at+".memory_bytes", c.Memory, minMemory, maxBytes)
	// Docker's MemorySwap is memory plus swap. limit stops a number that would
	// wrap the sum, which would send no swap cap.
	f.limit(profile, at+".swap_bytes", c.Swap, 0, maxBytes)
	f.limit(profile, at+".pids", c.PIDs, 1, maxPIDs)
	f.limit(profile, at+".disk_bytes", c.Disk, 0, maxBytes)
	f.limit(profile, at+".shm_bytes", c.ShmSize, 0, maxBytes)
	f.limit(profile, at+".max_lifetime_ms", Amount(c.MaxLifetime), 1, maxLifetime.Milliseconds())
	f.limit(profile, at+".idle_timeout_ms", Amount(c.IdleTimeout), 1, maxLifetime.Milliseconds())
	for i, name := range c.Capabilities {
		switch p := entry(at+".capabilities", i); {
		case name != dockerDefault && !slices.Contains(linuxCapabilities, name):
			f.refuse(p, errcode.FieldEnum, at+".capabilities")
		case slices.Index(c.Capabilities, name) < i:
			f.refuse(p, errcode.FieldDuplicate, at+".capabilities")
		}
	}
	f.mounts(profile, c, at)
	f.rights(c, at)
}

func (f *findings) mounts(profile string, c *Container, at string) {
	for i, t := range c.Tmpfs {
		p := entry(at+".tmpfs", i)
		if !isHostPath(t.Path) {
			f.refuse(p+".path", errcode.FieldPattern, at+".tmpfs")
		}
		f.limit(profile, p+".size_bytes", t.Size, 1, maxBytes)
	}
	for i := range c.Mounts {
		m, p := &c.Mounts[i], entry(at+".mounts", i)
		if m.Bind() && !isHostPath(m.Source) || !m.Bind() && !volumeRe.MatchString(m.Source) {
			f.stop(profile, p+".source", errcode.FieldPattern, at+".mounts")
		}
		if !isHostPath(m.Target) {
			f.refuse(p+".target", errcode.FieldPattern, at+".mounts")
		}
	}
}

func (f *findings) image(c *Container, at string) {
	switch p := at + ".image"; {
	case c.Shipped():
		if !slices.Contains(shippedImages, c.Image) {
			f.refuse(p, errcode.FieldEnum)
		}
	case len(c.Image) > maxImage || !imageRefRe.MatchString(c.Image):
		f.refuse(p, errcode.FieldPattern)
	default:
		if _, port := Registry(c.Image); port == 0 {
			f.refuse(p, errcode.FieldPattern)
		}
	}
}

// rights judges a container's rights beside each other. sudo cannot change its
// uid and gid with SETUID and SETGID dropped, and the shipped docker image
// starts its daemon through sudo and takes the socket's path for its own.
func (f *findings) rights(c *Container, at string) {
	escalation, privileged := at+".allow_privilege_escalation", at+".privileged"
	if c.AllowPrivilegeEscalation && !c.Privileged && !subset([]string{setUID, setGID}, c.Held()) {
		f.refuse(escalation, codeNeedsSetuid, privileged, at+".capabilities")
	}
	if c.Image != ShippedDocker {
		return
	}
	if !c.AllowPrivilegeEscalation {
		f.refuse(escalation, codeImageNeeds, at+".image")
	}
	if !c.Privileged {
		f.refuse(privileged, codeImageNeeds, at+".image")
	}
	if c.DockerSocket {
		f.refuse(at+".docker_socket", codeImageForbids, at+".image")
	}
}

// placed judges profile's container c, at path in, on the host pl, which hosts
// names in the profile's list: what a job could take down the job rules with,
// the host's own folders, and an image the host cannot pull. A host that is
// open has no rules to take down.
func (f *findings) placed(profile string, c *Container, in string, pl *placement, hosts string) {
	open := pl.at + ".egress.open"
	if pl.net.Egress.Open {
		return
	}
	for _, x := range []struct {
		field string
		on    bool
	}{{"privileged", c.Privileged}, {"docker_socket", c.DockerSocket}, {"capabilities", c.unconfined()}} {
		if x.on {
			f.stop(profile, in+"."+x.field, codeNeedsOpenHost, hosts, open)
		}
	}
	for i, m := range c.Mounts {
		if !m.Bind() {
			continue
		}
		p := entry(in+".mounts", i) + ".source"
		pl.binds = append(pl.binds, bindSource{profile: profile, at: p, list: in + ".mounts", source: m.Source, readOnly: m.ReadOnly})
		if slices.ContainsFunc(pl.protected, func(own string) bool {
			return pathinside.Root(own).Contains(m.Source) || pathinside.Root(m.Source).Contains(own)
		}) {
			f.stop(profile, p, codeProtectedPath, in+".mounts", hosts, open)
		}
	}
	if e := &pl.net.Egress; !e.Internet && !c.Shipped() && !e.pulls(c.Image) {
		f.refuse(in+".image", codeRegistryUnreachable, hosts, pl.at+".egress")
	}
}

// pulls reports whether a host without the internet can pull ref: never from
// Docker Hub, and from an IP address only through an allow entry. A registry
// given by name is the host's to resolve and check.
func (e *Egress) pulls(ref string) bool {
	name, port := Registry(ref)
	addr, err := netip.ParseAddr(name)
	return name != "" && (err != nil || e.AllowsTCP(addr.Unmap(), port))
}

// dockerHubNames are the registry names Docker reads as Docker Hub.
var dockerHubNames = []string{"docker.io", "index.docker.io", "registry-1.docker.io"}

// registryPort is a registry's port when an image reference names none.
const registryPort = 443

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
