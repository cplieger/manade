package config

import (
	"slices"
	"strings"
	"testing"
	"time"
)

func TestRulesOfAContainer(t *testing.T) {
	t.Parallel()
	const c = "profiles[p].container"
	open := func(change func(p *Profile)) func(h *Host, p *Profile) {
		return func(h *Host, p *Profile) { h.Egress = Egress{Open: true, Internet: true}; change(p) }
	}
	online := func(image string) func(h *Host, p *Profile) {
		return func(h *Host, p *Profile) { h.Egress.Internet, p.Image = true, image }
	}
	runRules(t, map[string]ruleCase{
		"everything set": {func(h *Host, p *Profile) {
			h.Egress.Internet = true
			p.Container = Container{
				Image: "ghcr.io/acme/runner:2.330.0@sha256:" + hex64, User: "1001:1001", Command: []string{"/opt/runner/run.sh", "--once"},
				MilliCPUs: 500, Memory: 6 << 20, Swap: 1 << 30, PIDs: 1, Disk: 20 << 30, ShmSize: 256 << 20,
				MaxLifetime: MillisOf(30 * time.Minute), IdleTimeout: MillisOf(time.Minute),
				Tmpfs: []Tmpfs{{Path: "/scratch", Size: 1 << 30}}, Capabilities: []string{"NET_RAW", "NET_ADMIN"},
			}
			p.MaxRunners = 3
		}, ""},
		"an ARM machine":          {func(_ *Host, p *Profile) { p.Architecture = "arm64" }, ""},
		"another machine":         {func(_ *Host, p *Profile) { p.Architecture = "x86_64" }, c + ".architecture: enum"},
		"no processors":           {func(_ *Host, p *Profile) { p.MilliCPUs = 0 }, "p! " + c + ".milli_cpus: range"},
		"memory below Docker's":   {func(_ *Host, p *Profile) { p.Memory = 1 << 20 }, "p! " + c + ".memory_bytes: range"},
		"memory past every bound": {func(h *Host, p *Profile) { h.Room = nil; p.Memory = 1 << 62 }, "p! " + c + ".memory_bytes: range"},
		"swap past every bound":   {func(_ *Host, p *Profile) { p.Swap = 1 << 62 }, "p! " + c + ".swap_bytes: range"},
		"negative swap":           {func(_ *Host, p *Profile) { p.Swap = -1 }, "p! " + c + ".swap_bytes: range"},
		"no process":              {func(_ *Host, p *Profile) { p.PIDs = 0 }, "p! " + c + ".pids: range"},
		"too many processes":      {func(_ *Host, p *Profile) { p.PIDs = 4194305 }, c + ".pids: range"},
		"a negative disk":         {func(_ *Host, p *Profile) { p.Disk = -1 }, "p! " + c + ".disk_bytes: range"},
		"negative shm":            {func(_ *Host, p *Profile) { p.ShmSize = -1 }, "p! " + c + ".shm_bytes: range"},
		"no lifetime":             {func(_ *Host, p *Profile) { p.MaxLifetime = 0 }, "p! " + c + ".max_lifetime_ms: range"},
		"five days":               {func(_ *Host, p *Profile) { p.MaxLifetime = MillisOf(120 * time.Hour) }, ""},
		"more than five days":     {func(_ *Host, p *Profile) { p.MaxLifetime = MillisOf(120*time.Hour) + 1 }, c + ".max_lifetime_ms: range"},
		"no idle time":            {func(_ *Host, p *Profile) { p.IdleTimeout = -1 }, "p! " + c + ".idle_timeout_ms: range"},
		"too many runners":        {func(_ *Host, p *Profile) { p.MaxRunners = 10001 }, "profiles[p].max_runners: range"},
		"a user by name":          {func(_ *Host, p *Profile) { p.User = "runner" }, "p! " + c + ".user: pattern"},
		"a user without group":    {func(_ *Host, p *Profile) { p.User = "1001" }, "p! " + c + ".user: pattern"},
		"root":                    {func(_ *Host, p *Profile) { p.User = "0:1001" }, "p! " + c + ".user: pattern"},
		"root's group":            {func(_ *Host, p *Profile) { p.User = "1001:0" }, "p! " + c + ".user: pattern"},
		"a shipped image":         {func(_ *Host, p *Profile) { p.Image = "build" }, ""},
		"no image":                {func(_ *Host, p *Profile) { p.Image = "" }, c + ".image: enum"},
		"another word":            {func(_ *Host, p *Profile) { p.Image = "ubuntu" }, c + ".image: enum"},
		"Docker Hub's image":      {online("alpine:3.22"), ""},
		"a registry with a port":  {online("registry.local:5000/team/runner"), ""},
		"an IPv6 registry":        {online("[fd00::5]:5000/team/runner"), ""},
		"an image in upper case":  {online("Alpine:3"), c + ".image: pattern"},
		"a short digest":          {online("alpine@sha256:abc"), c + ".image: pattern"},
		"an IPv6 one, no bracket": {online("fd00::5:5000/runner"), c + ".image: pattern"},
		"an IPv6 one, half open":  {online("[fd00::5:5000/runner"), c + ".image: pattern"},
		"a port out of range":     {online("[fd00::5]:70000/runner"), c + ".image: pattern"},
		"an image too long":       {online("ghcr.io/" + strings.Repeat("a", 512)), c + ".image: pattern"},
		"a relative command":      {func(_ *Host, p *Profile) { p.Command = []string{"run.sh"} }, c + ".command[0]: pattern"},
		"a command with ..":       {func(_ *Host, p *Profile) { p.Command = []string{"/home/runner/../run.sh"} }, c + ".command[0]: pattern"},
		"an unknown capability":   {func(_ *Host, p *Profile) { p.Capabilities = []string{"NET_ADMIN", "CAP_SYS_ADMIN"} }, c + ".capabilities[1]: enum\np! " + c + ".capabilities: needs_open_host"},
		"a capability twice":      {func(_ *Host, p *Profile) { p.Capabilities = []string{"NET_ADMIN", "NET_ADMIN"} }, c + ".capabilities[1]: duplicate"},
		"a relative tmpfs":        {func(_ *Host, p *Profile) { p.Tmpfs = []Tmpfs{{Path: "scratch", Size: 1}} }, c + ".tmpfs[0].path: pattern"},
		"a tmpfs without size":    {func(_ *Host, p *Profile) { p.Tmpfs = []Tmpfs{{Path: "/scratch"}} }, "p! " + c + ".tmpfs[0].size_bytes: range"},
		"an unclean folder":       {func(_ *Host, p *Profile) { p.Mounts = []Mount{{Source: "/srv//data", Target: "/s"}} }, "p! " + c + ".mounts[0].source: pattern"},
		"no source":               {func(_ *Host, p *Profile) { p.Mounts = []Mount{{Target: "/s"}} }, "p! " + c + ".mounts[0].source: pattern"},
		"a relative folder":       {func(_ *Host, p *Profile) { p.Mounts = []Mount{{Source: "srv/data", Target: "/s"}} }, "p! " + c + ".mounts[0].source: pattern"},
		"a relative target":       {func(_ *Host, p *Profile) { p.Mounts = []Mount{{Source: "cache", Target: "cache"}} }, c + ".mounts[0].target: pattern"},
		"a volume and a folder": {func(_ *Host, p *Profile) {
			p.Mounts = []Mount{{Source: "cache", Target: "/cache"}, {Source: "/srv/data", Target: "/data", ReadOnly: true}}
		}, ""},
		"sudo without its rights": {open(func(p *Profile) { p.AllowPrivilegeEscalation = true }), c + ".allow_privilege_escalation: needs_setuid"},
		"sudo with half of them":  {open(func(p *Profile) { p.AllowPrivilegeEscalation, p.Capabilities = true, []string{"SETUID"} }), c + ".allow_privilege_escalation: needs_setuid"},
		"sudo with Docker's own":  {open(func(p *Profile) { p.AllowPrivilegeEscalation, p.Capabilities = true, []string{"docker-default"} }), ""},
		"sudo with both":          {open(func(p *Profile) { p.AllowPrivilegeEscalation, p.Capabilities = true, []string{"SETGID", "SETUID"} }), ""},
		"sudo, privileged":        {open(func(p *Profile) { p.AllowPrivilegeEscalation, p.Privileged = true, true }), ""},
		"the docker image":        {open(func(p *Profile) { p.Image, p.AllowPrivilegeEscalation, p.Privileged = "docker", true, true }), ""},
		"docker without sudo":     {open(func(p *Profile) { p.Image, p.Privileged = "docker", true }), c + ".allow_privilege_escalation: image_needs"},
		"docker, not privileged": {open(func(p *Profile) {
			p.Image, p.AllowPrivilegeEscalation, p.Capabilities = "docker", true, []string{"SETUID", "SETGID"}
		}), c + ".privileged: image_needs"},
		"docker with the socket": {open(func(p *Profile) {
			p.Image, p.AllowPrivilegeEscalation, p.Privileged, p.DockerSocket = "docker", true, true, true
		}), c + ".docker_socket: image_forbids"},
	})
}

func TestOnAHostWithJobRules(t *testing.T) {
	t.Parallel()
	const c = "p! profiles[p].container"
	runRules(t, map[string]ruleCase{
		"privileged":        {func(_ *Host, p *Profile) { p.Privileged = true }, c + ".privileged: needs_open_host"},
		"the socket":        {func(_ *Host, p *Profile) { p.DockerSocket = true }, c + ".docker_socket: needs_open_host"},
		"SYS_ADMIN":         {func(_ *Host, p *Profile) { p.Capabilities = []string{"NET_ADMIN", "SYS_ADMIN"} }, c + ".capabilities: needs_open_host"},
		"NET_BROADCAST":     {func(_ *Host, p *Profile) { p.Capabilities = []string{"NET_BROADCAST"} }, c + ".capabilities: needs_open_host"},
		"Docker's own":      {func(_ *Host, p *Profile) { p.Capabilities = []string{"docker-default", "NET_ADMIN"} }, ""},
		"NET_ADMIN and RAW": {func(_ *Host, p *Profile) { p.Capabilities = []string{"NET_ADMIN", "NET_RAW"} }, ""},
		"the docker image": {func(_ *Host, p *Profile) {
			p.Image, p.AllowPrivilegeEscalation, p.Privileged = "docker", true, true
		}, c + ".privileged: needs_open_host"},
		"all of it on an open host": {func(h *Host, p *Profile) {
			h.Egress = Egress{Open: true, Internet: true}
			p.Privileged, p.DockerSocket, p.Capabilities = true, true, []string{"SYS_ADMIN"}
			p.Mounts = []Mount{{Source: "/var/run/docker.sock", Target: "/var/run/docker.sock"}}
		}, ""},
	})
	t.Run("one open host of two is not enough", func(t *testing.T) {
		t.Parallel()
		s := changed(func(_ *Host, p *Profile) { p.Privileged, p.Hosts = true, []string{"dev", "h"} })
		dev := s.Hosts["h"]
		dev.Egress = Egress{Open: true, Internet: true}
		s.Hosts["dev"] = dev
		checkFindings(t, Check(s, nil), c+".privileged: needs_open_host")
	})
}

// On a host with job rules a job may hold what Docker gives every container
// (https://docs.docker.com/engine/containers/run/#runtime-privilege-and-linux-capabilities)
// and NET_ADMIN, and nothing else that Linux has.
func TestTheCapabilitiesOnAHostWithJobRules(t *testing.T) {
	t.Parallel()
	docker := []string{
		"AUDIT_WRITE", "CHOWN", "DAC_OVERRIDE", "FOWNER", "FSETID", "KILL", "MKNOD", "NET_BIND_SERVICE",
		"NET_RAW", "SETFCAP", "SETGID", "SETPCAP", "SETUID", "SYS_CHROOT",
	}
	// The others of capabilities(7), https://man7.org/linux/man-pages/man7/capabilities.7.html.
	others := []string{
		"AUDIT_CONTROL", "AUDIT_READ", "BLOCK_SUSPEND", "BPF", "CHECKPOINT_RESTORE", "DAC_READ_SEARCH", "IPC_LOCK", "IPC_OWNER",
		"LEASE", "LINUX_IMMUTABLE", "MAC_ADMIN", "MAC_OVERRIDE", "NET_BROADCAST", "PERFMON", "SYSLOG", "SYS_ADMIN", "SYS_BOOT",
		"SYS_MODULE", "SYS_NICE", "SYS_PACCT", "SYS_PTRACE", "SYS_RAWIO", "SYS_RESOURCE", "SYS_TIME", "SYS_TTY_CONFIG", "WAKE_ALARM",
	}
	all := changed(func(_ *Host, p *Profile) { p.Capabilities = append([]string{"NET_ADMIN"}, docker...) })
	checkFindings(t, Check(all, nil), "")
	for _, name := range slices.Concat(others, linuxCapabilities) {
		if name == "NET_ADMIN" || slices.Contains(docker, name) {
			continue
		}
		s := changed(func(_ *Host, p *Profile) { p.Capabilities = []string{name} })
		if got := lines(Check(s, nil)); got != "p! profiles[p].container.capabilities: needs_open_host" {
			t.Errorf("%s: findings %q, want one that stops the profile", name, got)
		}
	}
}

func TestAnImageWithoutTheInternet(t *testing.T) {
	t.Parallel()
	off := func(image string, allow ...Allow) func(h *Host, p *Profile) {
		return func(h *Host, p *Profile) { p.Image, h.Egress.Allow = image, allow }
	}
	off6 := func(image string, allow ...Allow) func(h *Host, p *Profile) {
		return func(h *Host, p *Profile) { p.Image, h.Egress = image, Egress{IPv6: true, Allow: allow} }
	}
	udp := open("10.0.0.0/24", 5000, 5000)
	udp.Protocol = ProtocolUDP
	both := open("10.0.0.5", 400, 500)
	both.Protocol = ProtocolBoth
	const no = "profiles[p].container.image: registry_unreachable"
	runRules(t, map[string]ruleCase{
		"Docker Hub's short name":   {off("alpine:3.22"), no},
		"an organisation there":     {off("acme/runner:1"), no},
		"docker.io":                 {off("docker.io/library/alpine"), no},
		"index.docker.io":           {off("index.docker.io/acme/runner"), no},
		"registry-1.docker.io":      {off("registry-1.docker.io/acme/runner"), no},
		"an address":                {off("10.0.0.5:5000/runner"), no},
		"an address, another port":  {off("10.0.0.5:5000/runner", open("10.0.0.0/24", 443, 443)), no},
		"an address, only UDP":      {off("10.0.0.5:5000/runner", udp), no},
		"an address, a higher port": {off("10.0.0.5:5000/runner", open("10.0.0.0/24", 6000, 7000)), no},
		"another address":           {off("10.0.0.5/runner", open("10.0.1.0/24", 443, 443)), no},
		"an IPv6 address":           {off6("[fd00::5]:5000/runner"), no},
		"a mapped address":          {off("[::ffff:a00:5]:5000/runner"), no},
		"ghcr.io":                   {off("ghcr.io/acme/runner:1"), ""},
		"a registry by name":        {off("registry.example/acme/runner:1"), ""},
		"localhost":                 {off("localhost:5000/runner"), ""},
		"an opened address":         {off("10.0.0.5:5000/runner", open("10.0.0.0/24", 5000, 5000)), ""},
		"an opened range":           {off("10.0.0.5/runner", both), ""},
		"an opened IPv6 address":    {off6("[fd00::5]:5000/runner", open("fd00::/64", 5000, 5000)), ""},
		"an opened mapped address":  {off("[::ffff:a00:5]:5000/runner", open("10.0.0.0/24", 5000, 5000)), ""},
		"a shipped image":           {off("build"), ""},
	})
}

// The cases follow distribution/reference's splitDockerDomain.
func TestRegistry(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		ref, name string
		port      uint16
	}{
		{"alpine", "", 443},
		{"alpine:3.22", "", 443},
		{"library/alpine", "", 443},
		{"docker.io/library/alpine", "", 443},
		{"Docker.IO/acme/x", "", 443},
		{"docker.\u0130o/acme/x", "docker.\u0130o", 443},
		{"ghcr.io/acme/runner", "ghcr.io", 443},
		{"localhost/runner", "localhost", 443},
		{"localhost:5000/runner", "localhost", 5000},
		{"registry:5000/runner", "registry", 5000},
		{"Registry/runner", "Registry", 443},
		{"10.0.0.5/runner@sha256:" + hex64, "10.0.0.5", 443},
		{"10.0.0.5:0/runner", "10.0.0.5", 0},
		{"[fd00::5]:5000/runner", "fd00::5", 5000},
		{"[fd00::5]/runner:1", "fd00::5", 443},
	} {
		if name, port := Registry(tc.ref); name != tc.name || port != tc.port {
			t.Errorf("Registry(%q) = %q, %d; want %q, %d", tc.ref, name, port, tc.name, tc.port)
		}
	}
}

func TestTheEntrypoint(t *testing.T) {
	t.Parallel()
	for name, tc := range map[string]struct {
		c    Container
		want string
	}{
		"a shipped image":  {Container{Image: "base"}, "/home/runner/run.sh"},
		"the docker image": {Container{Image: "docker"}, "/usr/local/bin/manade-dockerd-run"},
		"another image":    {Container{Image: "ghcr.io/acme/docker"}, "/home/runner/run.sh"},
		"a command":        {Container{Image: "docker", Command: []string{"/opt/run", "--once"}}, "/opt/run --once"},
	} {
		if got := strings.Join(tc.c.Entrypoint(), " "); got != tc.want {
			t.Errorf("%s: %q, want %q", name, got, tc.want)
		}
	}
}

func TestGrantsNameTheFields(t *testing.T) {
	t.Parallel()
	all := Container{AllowPrivilegeEscalation: true, Capabilities: []string{"NET_RAW"}, AllowRoot: true, DockerSocket: true, Privileged: true, Mounts: []Mount{{Source: "v1"}}}
	want := []string{"allow_privilege_escalation", "capabilities", "allow_root", "docker_socket", "privileged", "mounts"}
	if got := all.Grants(); !slices.Equal(got, want) {
		t.Errorf("Grants = %q, want %q", got, want)
	}
	if got := (&Container{Image: "base", User: "1:1"}).Grants(); got != nil {
		t.Errorf("Grants of a usual container = %q", got)
	}
}
