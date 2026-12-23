package config

import (
	"encoding/json/jsontext"
	"encoding/json/v2"
	"math"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/cplieger/go/errcode"
	"github.com/cplieger/go/urlform"
	"github.com/cplieger/manade/internal/forge"
)

type docProfile struct {
	Capabilities             any        `json:"capabilities"`
	Access                   any        `json:"access"`
	Scopes                   *[]string  `json:"scopes"`
	Hosts                    *[]string  `json:"hosts"`
	RunnerImage              string     `json:"runner_image"`
	Image                    string     `json:"image"`
	User                     string     `json:"user"`
	CPUs                     scalar     `json:"cpus"`
	Memory                   scalar     `json:"memory"`
	Swap                     scalar     `json:"swap"`
	PIDs                     scalar     `json:"pids"`
	Disk                     scalar     `json:"disk"`
	ShmSize                  scalar     `json:"shm_size"`
	MaxLifetime              scalar     `json:"max_lifetime"`
	IdleTimeout              scalar     `json:"idle_timeout"`
	MaxRunners               scalar     `json:"max_runners"`
	AllowPrivilegeEscalation boolean    `json:"allow_privilege_escalation"`
	AllowRoot                boolean    `json:"allow_root"`
	Docker                   string     `json:"docker"`
	Runtime                  string     `json:"runtime"`
	Privileged               boolean    `json:"privileged"`
	Deleting                 boolean    `json:"deleting"`
	Command                  []string   `json:"command"`
	Retiring                 []string   `json:"retiring"`
	Tmpfs                    []docTmpfs `json:"tmpfs"`
	Mounts                   []docMount `json:"mounts"`
}

type docTmpfs struct {
	Path string `json:"path"`
	Size scalar `json:"size"`
}

type docMount struct {
	Volume   string  `json:"volume"`
	Bind     string  `json:"bind"`
	Target   string  `json:"target"`
	ReadOnly boolean `json:"read_only"`
}

// The vocabularies. A value outside one refuses the config.
const (
	dockerNone       = "none"
	DockerHostSocket = "host-socket"

	runtimeRunc = "runc"

	// ShippedDocker is the shipped image whose wrapper starts a daemon.
	ShippedDocker = "docker"
	// DockerWrapper is the shipped docker image's runner command.
	DockerWrapper = "/usr/local/bin/manade-dockerd-run"
	// runnerCommand is GitHub's runner image's start script.
	runnerCommand = "/home/runner/run.sh"
)

var (
	shippedImages = []string{"base", "build", "browser", ShippedDocker}
	dockerModes   = []string{dockerNone, DockerHostSocket}
	// runtimes holds only runc: runsc and sysbox-runc would need the runtime
	// inside the host image, which does not ship them.
	runtimes = []string{runtimeRunc}
)

// linuxCapabilities is capabilities(7)'s list without the CAP_ prefix.
var linuxCapabilities = []string{
	"AUDIT_CONTROL", "AUDIT_READ", "AUDIT_WRITE", "BLOCK_SUSPEND", "BPF",
	"CHECKPOINT_RESTORE", "CHOWN", "DAC_OVERRIDE", "DAC_READ_SEARCH", "FOWNER",
	"FSETID", "IPC_LOCK", "IPC_OWNER", "KILL", "LEASE", "LINUX_IMMUTABLE",
	"MAC_ADMIN", "MAC_OVERRIDE", "MKNOD", "NET_ADMIN", "NET_BIND_SERVICE",
	"NET_BROADCAST", "NET_RAW", "PERFMON", "SETFCAP", "SETGID", "SETPCAP",
	"SETUID", "SYSLOG", "SYS_ADMIN", "SYS_BOOT", "SYS_CHROOT", "SYS_MODULE",
	"SYS_NICE", "SYS_PACCT", "SYS_PTRACE", "SYS_RAWIO", "SYS_RESOURCE",
	"SYS_TIME", "SYS_TTY_CONFIG", "WAKE_ALARM",
}

// dockerDefaultCapabilities is Docker's default set, sorted, from
// https://docs.docker.com/engine/containers/run/#runtime-privilege-and-linux-capabilities.
var dockerDefaultCapabilities = []string{
	"AUDIT_WRITE", "CHOWN", "DAC_OVERRIDE", "FOWNER", "FSETID", "KILL", "MKNOD",
	"NET_BIND_SERVICE", "NET_RAW", "SETFCAP", "SETGID", "SETPCAP", "SETUID", "SYS_CHROOT",
}

// parseMemory refuses a limit under 6 MiB, the least Docker accepts at create
// (linuxMinMemory in https://github.com/moby/moby/blob/docker-v29.0.0/daemon/daemon_unix.go).
func parseMemory(raw string) (int64, error) {
	n, err := parseSize(raw)
	if err == nil && n < 6<<20 {
		return 0, invalid("want at least 6MiB, the least Docker accepts")
	}
	return n, err
}

var (
	// A profile name is a path argument, scale set name, runs-on label,
	// Docker label value and runner name prefix: a DNS label is never a dot
	// segment, and 32 leaves a runner name room.
	profileNameRe = regexp.MustCompile(`^[a-z0-9]([a-z0-9-]{0,30}[a-z0-9])?$`)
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

// maxImageRef is the longest image reference a profile takes.
const maxImageRef = 512

const profileNameRule = "want a lowercase DNS label: letters, digits and dashes, at most 32, not starting or ending with a dash"

// checkProfileName refuses a name no profiles key may have.
func checkProfileName(name string) error {
	if !profileNameRe.MatchString(name) {
		return mismatch(profileNameRule)
	}
	return nil
}

// defaultProfile is a scope's default profile when it names none.
const defaultProfile = "default"

// Profile is one validated runner shape. Sizes are bytes; 0 means unset.
type Profile struct {
	Name string
	// Exactly one of RunnerImage (a shipped image's name) and Image (an
	// operator's reference) is set.
	RunnerImage string
	Image       string
	// User is a numeric non-root "uid:gid", or "" for the image's own user.
	User    string
	Docker  string
	Runtime string
	Command []string
	// Capabilities is sorted; DockerDefaultCaps reports it came from
	// docker-default.
	Capabilities []string
	// Scopes holds scope keys as written; nil means every scope. A key
	// that names no configured scope serves nothing.
	Scopes []string
	// Access lists the repositories the profile may serve beside AccessAll,
	// which marks one that may serve every served repository (access: all).
	// A profile with neither serves none, as a host's section holds, whose
	// access is the pool's.
	Access []forge.ID
	// Definition is the profile's document entry without its access: what a
	// document holding it as the entry reads back as this profile.
	Definition jsontext.Value
	// Hosts lists the hosts that may serve the profile, in order of
	// preference.
	Hosts []string
	// Retiring holds the scope keys the profile is leaving, and Deleting
	// marks a profile being deleted: the pool's state, which it clears as
	// each scope's scale set empties.
	Retiring                 []string
	Tmpfs                    []Tmpfs
	Mounts                   []Mount
	MilliCPUs                int64
	Memory                   int64
	Swap                     int64
	PIDs                     int64
	Disk                     int64
	ShmSize                  int64
	MaxLifetime              time.Duration
	IdleTimeout              time.Duration
	MaxRunners               int
	AllowPrivilegeEscalation bool
	AccessAll                bool
	DockerDefaultCaps        bool
	AllowRoot                bool
	Privileged               bool
	Deleting                 bool
}

// DefaultMaxLifetime is the first start's max_lifetime (FirstStart), and the
// lifetime the pool gives a runner of a profile the settings no longer hold.
const DefaultMaxLifetime = 2 * time.Hour

// maxLifetimeCap is GitHub's limit on a job on a self-hosted runner
// (https://docs.github.com/en/actions/administering-github-actions/usage-limits-billing-and-administration), so the run-duration
// buckets hold every run.
const maxLifetimeCap = 5 * 24 * time.Hour

// Tmpfs is an in-memory mount, counted against the profile's memory.
type Tmpfs struct {
	Path string
	Size int64
}

// Mount is a named volume, or a host path when Bind is true.
type Mount struct {
	Source   string
	Target   string
	Bind     bool
	ReadOnly bool
}

// Allowed reports whether the scope with key may use the profile. Keys match
// without case, as GitHub's owner and repository names do.
func (p *Profile) Allowed(key string) bool {
	return p.Scopes == nil || slices.ContainsFunc(p.Scopes, func(s string) bool { return urlform.EqualASCIIFold(s, key) })
}

// Usable reports whether new jobs of the scope with key may be routed to the
// profile: allowed, not leaving the scope and not being deleted.
func (p *Profile) Usable(key string) bool {
	return p.Allowed(key) && !p.Deleting && !p.leaving(key)
}

// leaving reports a retiring entry for the scope with key.
func (p *Profile) leaving(key string) bool {
	return slices.ContainsFunc(p.Retiring, func(s string) bool { return urlform.EqualASCIIFold(s, key) })
}

// Serves reports whether the scope with key keeps a scale set of the
// profile: one it may use, or one it is leaving, whose queued and assigned
// jobs still run. A profile being deleted serves only the scopes its
// retiring entries name.
func (p *Profile) Serves(key string) bool {
	return p.leaving(key) || p.Allowed(key) && !p.Deleting
}

// Grants names each elevated field the profile sets away from its default,
// in the order of the elevated-access table.
func (p *Profile) Grants() []string {
	grants := p.grants()
	names := make([]string, 0, len(grants))
	for _, g := range grants {
		names = append(names, g.name)
	}
	return names
}

// grant is one elevated field set away from its default, with its value
// where it has one beside being set.
type grant struct {
	name, value string
}

func (p *Profile) grants() []grant {
	var g []grant
	add := func(on bool, name, value string) {
		if on {
			g = append(g, grant{name, value})
		}
	}
	mounts := make([]string, 0, len(p.Mounts))
	for _, m := range p.Mounts {
		kind, mode := "volume", "rw"
		if m.Bind {
			kind = "bind"
		}
		if m.ReadOnly {
			mode = "ro"
		}
		// Paths may hold spaces and ";", so each is quoted: two mount
		// sets encode alike only when they are alike.
		mounts = append(mounts, kind+" "+strconv.Quote(m.Source)+" "+strconv.Quote(m.Target)+" "+mode)
	}
	add(p.AllowPrivilegeEscalation, "allow_privilege_escalation", "")
	add(len(p.Capabilities) > 0, "capabilities", strings.Join(p.Capabilities, ","))
	add(p.AllowRoot, "allow_root", "")
	add(p.Docker != dockerNone, "docker", p.Docker)
	add(p.Privileged, "privileged", "")
	add(len(p.Mounts) > 0, "mounts", strings.Join(mounts, ";"))
	return g
}

// profilePath is the field path of the profile named name, the name an
// element as in "profiles[build]".
func profilePath(name string) string { return profilesTable + "[" + name + "]" }

func (d *document) profiles(p *problems) []Profile {
	names := entries(p, documentKeys, profilesTable, d.Profiles)
	if len(names) == 0 {
		p.refuseRange("profiles", atLeastOne(errcode.RangeItems), "define at least one profile")
	}
	out := make([]Profile, 0, len(names))
	for _, name := range names {
		dp := d.Profiles[name]
		at := profilePath(name) + "."
		if dp.Hosts == nil {
			p.required(at + "hosts")
		}
		if dp.Access == nil {
			p.required(at + "access")
		}
		out = append(out, dp.parse(name, p))
	}
	return out
}

// parse parses the profile named name, a name its table takes.
func (fp *docProfile) parse(name string, p *problems) Profile {
	path := profilePath(name)
	at := func(key string) string { return path + "." + key }
	pr := Profile{Name: name}
	fp.image(&pr, at, p)
	pr.User = fp.User
	if fp.User != "" && !userRe.MatchString(fp.User) {
		p.add(at("user"), mismatch("want a numeric non-root uid:gid such as 1001:1001"))
	}
	fp.resources(&pr, at, p)
	pr.Docker = oneOf(p, at("docker"), fp.Docker, dockerModes)
	pr.Runtime = oneOf(p, at("runtime"), fp.Runtime, runtimes)
	pr.AllowPrivilegeEscalation = need(p, at("allow_privilege_escalation"), fp.AllowPrivilegeEscalation, parseBool)
	pr.AllowRoot = need(p, at("allow_root"), fp.AllowRoot, parseBool)
	pr.Privileged = need(p, at("privileged"), fp.Privileged, parseBool)
	pr.Capabilities, pr.DockerDefaultCaps = capabilities(p, at("capabilities"), fp.Capabilities)
	fp.mounts(&pr, at, p)
	if fp.Scopes != nil {
		pr.Scopes = append([]string{}, *fp.Scopes...)
	}
	pr.Access, pr.AccessAll = access(p, at("access"), fp.Access)
	if fp.Hosts != nil {
		pr.Hosts = fp.hosts(at("hosts"), p)
	}
	pr.Deleting = field(p, at("deleting"), fp.Deleting, parseBool)
	pr.Retiring = retiring(p, at("retiring"), fp.Retiring)
	pr.Definition = fp.definition()
	return pr
}

func (fp *docProfile) definition() jsontext.Value {
	entry := *fp
	entry.Access = nil
	b, err := json.Marshal(&entry, json.OmitZeroStructFields(true))
	if err != nil {
		panic("config: a decoded profile entry does not encode: " + err.Error())
	}
	return b
}

// retiring parses the scope keys a profile is leaving, none twice. A list
// holding a refused entry answers none, as hosts does.
func retiring(p *problems, path string, keys []string) []string {
	n := len(p.errs)
	var out []string
	seen := make(map[string]bool, len(keys))
	for i, k := range keys {
		switch lk := urlform.FoldHostASCII(k); {
		case k == "":
			p.addf(path+"["+strconv.Itoa(i)+"]", "want a scope key")
		case seen[lk]:
			p.refuse(path+"["+strconv.Itoa(i)+"]", errcode.FieldDuplicate, "repeats an earlier scope")
		default:
			out, seen[lk] = append(out, k), true
		}
	}
	if len(p.errs) > n {
		return nil
	}
	return out
}

func (fp *docProfile) image(pr *Profile, at func(string) string, p *problems) {
	switch {
	case fp.Image != "" && fp.RunnerImage != "":
		p.refuse(at("image"), errcode.FieldUnion, "set image or runner_image, not both")
	case fp.Image != "":
		switch _, port := Registry(fp.Image); {
		case len(fp.Image) > maxImageRef:
			p.refuseRange(at("image"), &errcode.Range{Max: new(int64(maxImageRef)), Of: errcode.RangeCharacters}, "want an image reference of at most %d characters", maxImageRef)
		case !imageRefRe.MatchString(fp.Image):
			p.add(at("image"), mismatch("want an image reference"))
		case port == 0:
			p.add(at("image"), outside("want a registry port from 1 to 65535", values(1, 65535)))
		}
		pr.Image = fp.Image
	default:
		pr.RunnerImage = oneOf(p, at("runner_image"), fp.RunnerImage, shippedImages)
	}
	pr.Command = fp.Command
	if fp.Command == nil {
		pr.Command = []string{runnerCommand}
		if pr.RunnerImage == ShippedDocker {
			pr.Command = []string{DockerWrapper}
		}
		return
	}
	// The argv reaches Docker as a JSON list and no shell, so only the
	// program's path has a shape to hold.
	if len(fp.Command) == 0 {
		p.refuseRange(at("command"), atLeastOne(errcode.RangeItems), "want the runner's path and its arguments")
	} else if _, err := parseHostPath(fp.Command[0]); err != nil {
		p.add(at("command[0]"), err)
	}
}

func (fp *docProfile) resources(pr *Profile, at func(string) string, p *problems) {
	pr.MilliCPUs = need(p, at("cpus"), fp.CPUs, parseCPUs)
	pr.Memory = need(p, at("memory"), fp.Memory, parseMemory)
	pr.Swap = need(p, at("swap"), fp.Swap, parseSize)
	pr.PIDs = need(p, at("pids"), fp.PIDs, positive(1<<22))
	pr.Disk = field(p, at("disk"), fp.Disk, parsePositiveSize)
	pr.ShmSize = field(p, at("shm_size"), fp.ShmSize, parsePositiveSize)
	pr.MaxLifetime = need(p, at("max_lifetime"), fp.MaxLifetime, parseDuration)
	if pr.MaxLifetime > maxLifetimeCap {
		p.refuse(at("max_lifetime"), errcode.FieldRange, "want at most 120h (5 days), GitHub's limit on a job on a self-hosted runner")
	}
	pr.IdleTimeout = need(p, at("idle_timeout"), fp.IdleTimeout, parseDuration)
	pr.MaxRunners = int(field(p, at("max_runners"), fp.MaxRunners, positive(10000)))
}

// oneOf answers raw, a required member, refusing a value outside vocab.
func oneOf(p *problems, path, raw string, vocab []string) string {
	if present(p, path, raw) && !slices.Contains(vocab, raw) {
		p.add(path, notOneOf("want one of "+strings.Join(vocab, ", ")))
	}
	return raw
}

func capabilities(p *problems, path string, raw any) (caps []string, dockerDefault bool) {
	switch v := raw.(type) {
	case nil:
		return nil, false
	case string:
		if v == "docker-default" {
			return slices.Clone(dockerDefaultCapabilities), true
		}
	case []any:
		for i, item := range v {
			name, ok := item.(string)
			if !ok || !slices.Contains(linuxCapabilities, name) {
				p.refuse(path+"["+strconv.Itoa(i)+"]", errcode.FieldEnum, "want a Linux capability name such as NET_ADMIN, without CAP_")
			}
			caps = append(caps, name)
		}
		slices.Sort(caps)
		return slices.Compact(caps), false
	}
	p.refuse(path, errcode.FieldUnion, "want docker-default or a list of capability names")
	return nil, false
}

// mounts parses the mounts and tmpfs. Docker refuses a repeated or root
// target at create.
func (fp *docProfile) mounts(pr *Profile, at func(string) string, p *problems) {
	absPath := func(path, raw string) string {
		v, err := parseHostPath(raw)
		p.add(path, err)
		return v
	}
	for i, fm := range fp.Mounts {
		mp := at("mounts[" + strconv.Itoa(i) + "]")
		m := Mount{Target: absPath(mp+".target", fm.Target), ReadOnly: need(p, mp+".read_only", fm.ReadOnly, parseBool)}
		switch {
		case (fm.Volume == "") == (fm.Bind == ""):
			p.refuse(mp, errcode.FieldUnion, "set exactly one of volume or bind")
		case fm.Volume != "":
			if !volumeRe.MatchString(fm.Volume) {
				p.add(mp+".volume", mismatch("want a volume name"))
			}
			m.Source = fm.Volume
		default:
			m.Source, m.Bind = absPath(mp+".bind", fm.Bind), true
		}
		pr.Mounts = append(pr.Mounts, m)
	}
	for i, ft := range fp.Tmpfs {
		tp := at("tmpfs[" + strconv.Itoa(i) + "]")
		t := Tmpfs{Path: absPath(tp+".path", ft.Path)}
		var err error
		t.Size, err = parsePositiveSize(string(ft.Size))
		p.add(tp+".size", err)
		pr.Tmpfs = append(pr.Tmpfs, t)
	}
}

// hosts parses the profile's host list, which names at least one host and
// none twice. A list holding a refused entry answers none, so a rule that
// words a host by its position counts the list as written.
func (fp *docProfile) hosts(path string, p *problems) []string {
	n := len(p.errs)
	if len(*fp.Hosts) == 0 {
		p.refuseRange(path, atLeastOne(errcode.RangeItems), "list at least one host")
	}
	var out []string
	seen := make(map[string]bool, len(*fp.Hosts))
	for i, name := range *fp.Hosts {
		at := path + "[" + strconv.Itoa(i) + "]"
		switch {
		case CheckHostName(name) != nil:
			p.add(at, CheckHostName(name))
		case seen[name]:
			p.refuse(at, errcode.FieldDuplicate, "repeats an earlier host")
		default:
			out, seen[name] = append(out, name), true
		}
	}
	if len(p.errs) > n {
		return nil
	}
	return out
}

// ownRules are the profile's own cross-field checks: memory plus swap,
// escalation and the shipped docker image.
func ownRules(pr *Profile, at func(string) string, p *problems) {
	// Docker's MemorySwap is memory plus swap; a wrapped sum sends no swap cap.
	if pr.Swap > 0 && pr.Memory > math.MaxInt64-pr.Swap {
		p.add(at("swap"), outside("memory plus swap is too large", nil))
	}
	// sudo cannot change its uid and gid with SETUID and SETGID dropped.
	if pr.AllowPrivilegeEscalation && !pr.Privileged &&
		(!slices.Contains(pr.Capabilities, "SETUID") || !slices.Contains(pr.Capabilities, "SETGID")) {
		p.addf(at("allow_privilege_escalation"), "needs capabilities holding SETUID and SETGID, or privileged: true")
	}
	if pr.RunnerImage != ShippedDocker {
		return
	}
	if !pr.AllowPrivilegeEscalation {
		p.addf(at("allow_privilege_escalation"), "runner_image: docker needs allow_privilege_escalation: true, because dockerd starts through sudo")
	}
	if !pr.Privileged {
		p.addf(at("privileged"), "runner_image: docker needs privileged: true, because a job's own daemon needs it, so it runs only on an open host")
	}
	if pr.Docker == DockerHostSocket {
		p.addf(at("docker"), "runner_image: docker cannot use host-socket: two daemons would claim one socket path")
	}
}
