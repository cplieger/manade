// Package config is manade's settings: their one set of types, from the page
// that edits them to the host that applies its part, the rules that judge
// them, and each role's environment. Every environment read happens here.
package config

import (
	"errors"
	"log/slog"
	"maps"
	"math"
	"net/netip"
	"slices"
	"strconv"
	"time"

	"github.com/cplieger/go/core/slogx"
)

// Settings are every setting, one member per section: what a person saves with
// one button.
type Settings struct {
	// Hosts and Profiles are by name.
	Hosts    map[string]Host    `json:"hosts"`
	Profiles map[string]Profile `json:"profiles"`
	// Repositories are the ones manade serves, each by its RepositoryKey.
	Repositories map[string]Repository `json:"repositories"`
	// Accounts are the people and organizations at GitHub of whom manade serves every
	// private repository, those to come too, each by its AccountKey.
	Accounts     map[string]Repository `json:"accounts"`
	General      General               `json:"general"`
	Pool         Pool                  `json:"pool"`
	Installation Installation          `json:"installation"`
	History      History               `json:"history"`
	Log          Log                   `json:"log"`
}

// General is what every part of manade goes by.
type General struct {
	// TimeZone is where a day begins at midnight, for the statistics, and where the hour
	// of the nightly backup is.
	TimeZone TimeZone `json:"time_zone"`
}

// TimeZone is a time zone by its IANA name, such as Europe/Paris.
type TimeZone string

// Bytes bounds a TimeZone.
func (TimeZone) Bytes() (least, most int) { return 1, 64 }

// Location answers z. The machine's own zone, "Local", is none: nobody sees from here
// which one that is.
func (z TimeZone) Location() (*time.Location, error) {
	if z == "" || z == "Local" {
		return nil, errNoZone
	}
	return time.LoadLocation(string(z))
}

var errNoZone = errors.New("config: no name of a time zone")

// Log is how much the control plane writes; each host has a level of its own in its
// environment.
type Log struct {
	Level LogLevel `json:"level"`
}

// LogLevel is the least level that is written.
type LogLevel string

// The log levels.
const (
	logDebug LogLevel = "debug"
	logInfo  LogLevel = "info"
	logWarn  LogLevel = "warn"
	logError LogLevel = "error"
)

// Values are the log levels.
func (LogLevel) Values() []string {
	return []string{string(logDebug), string(logInfo), string(logWarn), string(logError)}
}

// Slog is l for slog, info for one that is none.
func (l LogLevel) Slog() slog.Level {
	level, _ := slogx.ParseLevel(string(l), slog.LevelInfo)
	return level
}

// Repository is one repository manade serves, or each one of an account.
type Repository struct {
	// DefaultProfile is the profile its runner variable names, for the jobs
	// that name none themselves.
	DefaultProfile string `json:"default_profile"`
	// WriteVariable has manade keep that variable.
	WriteVariable bool `json:"write_variable"`
}

// RepositoryKey names the repository GitHub knows by id.
func RepositoryKey(id int64) string { return "github:" + strconv.FormatInt(id, 10) }

// AccountKey names the person or organization GitHub knows by id.
func AccountKey(id int64) string { return RepositoryKey(id) }

// WholeAccount names every repository of the person or organization GitHub knows by id, those
// to come too, in the Access of a profile.
func WholeAccount(id int64) string { return accountPrefix + strconv.FormatInt(id, 10) }

const accountPrefix = "github-account:"

// Serving answers what holds for the repository of account, and false where manade does not
// serve it. What somebody set for the repository itself comes before what they set for the
// account.
func (s *Settings) Serving(repository, account int64) (Repository, bool) {
	if r, ok := s.Repositories[RepositoryKey(repository)]; ok {
		return r, true
	}
	r, ok := s.Accounts[AccountKey(account)]
	return r, ok
}

// Pool is what holds for the whole pool.
type Pool struct {
	// Name is the GitHub session owner and the runner names' prefix.
	Name string `json:"name"`
	// RunnerVariable names the repository variable that routes a repository's
	// jobs to its default profile.
	RunnerVariable string `json:"runner_variable"`
	HeadReserve    Millis `json:"head_reserve_ms"`
	// ImageRefresh is how often a host looks for newer images.
	ImageRefresh Millis `json:"image_refresh_ms"`
}

// Installation is what belongs to this installation alone and stays here when a
// backup of another is restored.
type Installation struct {
	// HostAddress is where hosts on other machines dial, as ip:port or name:port, "" for
	// none.
	HostAddress string `json:"host_address"`
}

// History is how long the run history keeps its rows: Runs for run rows,
// Evidence for the end of a run's log and what GitHub's runner wrote about itself, and
// Journal for who did what.
type History struct {
	Runs     Days `json:"runs_days"`
	Evidence Days `json:"evidence_days"`
	// EvidenceOfAll keeps these of every job, and not of those alone whose runner ended
	// badly or ran too long.
	EvidenceOfAll bool `json:"evidence_of_all"`
	Journal       Days `json:"journal_days"`
}

// Host is one runner host.
type Host struct {
	// Name is the host's key in Settings.
	Name string `json:"-"`
	// Room is the budget the pool places jobs in, nil for all the host reports.
	Room *Room `json:"room"`
	// Network is the part of these settings the host applies.
	Network `json:"network"`
	// Accepting is false while the operator drains the host: it takes no
	// new job and its running jobs finish.
	Accepting bool `json:"accepting"`
}

// Budget answers the room set for h, all zero for none.
func (h *Host) Budget() Room {
	if h.Room == nil {
		return Room{}
	}
	return *h.Room
}

// Room is a host's budget. Disk and MaxRunners are 0 for no limit.
type Room struct {
	MilliCPUs  Amount `json:"milli_cpus"`
	Memory     Amount `json:"memory_bytes"`
	Disk       Amount `json:"disk_bytes"`
	MaxRunners Count  `json:"max_runners"`
}

// Network is a host's job network.
type Network struct {
	// Subnet is the job network's IPv4 subnet; the zero Prefix lets the host
	// pick one.
	Subnet netip.Prefix `json:"subnet"`
	DNS    []netip.Addr `json:"dns"`
	Egress Egress       `json:"egress"`
}

// Profile is one kind of job.
type Profile struct {
	// Name is the profile's key in Settings: the scale set's name and the
	// label a job asks for.
	Name string `json:"-"`
	// Access lists whose jobs the profile may run: a repository as github:<number>, every
	// one of a person or an organization, those to come too, as github-account:<number>, or
	// * alone for all that manade serves.
	Access []string `json:"access"`
	// Hosts lists the hosts that may serve the profile, in order of
	// preference, or holds every alone.
	Hosts []string `json:"hosts"`
	// Container is what one job gets, and the part of a profile a host applies.
	Container `json:"container"`
	// MaxRunners is 0 for no limit.
	MaxRunners Count `json:"max_runners"`
}

// Serves reports whether p may run the jobs of repository, which is one of account.
func (p *Profile) Serves(repository, account int64) bool {
	return slices.Contains(p.Access, every) || slices.Contains(p.Access, RepositoryKey(repository)) || slices.Contains(p.Access, WholeAccount(account))
}

// ForAccounts reports that p names an account in its Access.
func (p *Profile) ForAccounts() bool { return slices.ContainsFunc(p.Access, accountRe.MatchString) }

// On reports whether the host name may run the jobs of p.
func (p *Profile) On(name string) bool {
	return slices.Contains(p.Hosts, every) || slices.Contains(p.Hosts, name)
}

// every stands in a list for all there are, and for those to come.
const every = "*"

// Container is what one job runs in.
type Container struct {
	// Image is the name of a shipped image, or a reference as docker pull
	// takes it.
	Image string `json:"image"`
	// User is a numeric non-root "uid:gid", or "" for the image's own user.
	User string `json:"user"`
	// Command starts the runner, empty for the image's own way.
	Command []string `json:"command"`
	// Capabilities are the Linux capabilities a job holds, without CAP_.
	Capabilities []string `json:"capabilities"`
	Tmpfs        []Tmpfs  `json:"tmpfs"`
	Mounts       []Mount  `json:"mounts"`
	// Architecture is the processor that a machine needs to run the jobs, left out for any:
	// so a machine whose version does not know the field is sent it only where it counts.
	Architecture Architecture `json:"architecture,omitzero"`
	MilliCPUs    Amount       `json:"milli_cpus"`
	Memory       Amount       `json:"memory_bytes"`
	Swap         Amount       `json:"swap_bytes"`
	PIDs         Amount       `json:"pids"`
	// Disk and ShmSize are 0 for no limit and for Docker's default.
	Disk                     Amount `json:"disk_bytes"`
	ShmSize                  Amount `json:"shm_bytes"`
	MaxLifetime              Millis `json:"max_lifetime_ms"`
	IdleTimeout              Millis `json:"idle_timeout_ms"`
	AllowPrivilegeEscalation bool   `json:"allow_privilege_escalation"`
	AllowRoot                bool   `json:"allow_root"`
	Privileged               bool   `json:"privileged"`
	// DockerSocket hands the job the host's Docker daemon.
	DockerSocket bool `json:"docker_socket"`
}

// Architecture is a kind of processor, as Go and Docker name it, "" for any.
type Architecture string

// Values are those that manade's images are built for.
func (Architecture) Values() []string { return []string{"amd64", "arm64"} }

// Fits reports whether a machine with the processor machine runs jobs of a, or can as far
// as anybody knows, where it has not said which one it has.
func (a Architecture) Fits(machine string) bool {
	return a == "" || machine == "" || string(a) == machine
}

// Tmpfs is an in-memory mount, counted against the container's memory.
type Tmpfs struct {
	Path string `json:"path"`
	Size Amount `json:"size_bytes"`
}

// Mount is a folder of the host where Source is a path, else a named volume.
type Mount struct {
	Source   string `json:"source"`
	Target   string `json:"target"`
	ReadOnly bool   `json:"read_only"`
}

// Bind reports whether m is a folder of the host.
func (m *Mount) Bind() bool { return m.Source != "" && m.Source[0] == '/' }

// Amount is so many of something, such as bytes.
type Amount int64

// Range is what a page can hold exactly. Each field has a narrower rule of its own.
func (Amount) Range() (least, most int64) { return 0, maxBytes }

// Count is a number of runners.
type Count int

// Range is what a page can hold exactly. Each field has a narrower rule of its own.
func (Count) Range() (least, most int64) { return 0, 1<<31 - 1 }

// Millis is a duration in milliseconds.
type Millis int64

// Duration answers m, at most the longest a time.Duration holds.
func (m Millis) Duration() time.Duration {
	return time.Duration(min(int64(m), math.MaxInt64/int64(time.Millisecond))) * time.Millisecond
}

// Range is what a call may carry at all: up to a year. Each field has a narrower rule
// of its own.
func (Millis) Range() (least, most int64) { return 0, 365 * 24 * 60 * 60 * 1000 }

// MillisOf answers d in whole milliseconds.
func MillisOf(d time.Duration) Millis { return Millis(d.Milliseconds()) }

// Days is a duration in whole days.
type Days int64

// Range is what a call may carry at all: up to ten years. Each field has a narrower rule
// of its own.
func (Days) Range() (least, most int64) { return 0, 3650 }

// Duration answers d, at most the longest a time.Duration holds.
func (d Days) Duration() time.Duration {
	const day = 24 * time.Hour
	return time.Duration(min(int64(d), math.MaxInt64/int64(day))) * day
}

// DefaultDNS are a host's resolvers before anybody has set any.
var DefaultDNS = []netip.Addr{netip.MustParseAddr("1.1.1.1"), netip.MustParseAddr("8.8.8.8")}

// DefaultMaxLifetime is how long a job may run before anybody has set it.
const DefaultMaxLifetime = 2 * time.Hour

// NewHost is a host as it is added, with the usual settings: its jobs have no internet.
func NewHost() Host { return Host{Accepting: true, DNS: slices.Clone(DefaultDNS)} }

// NewProfile is a profile as it is added, with the usual settings: for every repository,
// on every host, with no right beyond the usual.
func NewProfile() Profile {
	return Profile{
		Access: []string{every}, Hosts: []string{every},
		Image: "base", MilliCPUs: 2000, Memory: 4 << 30, PIDs: 4096,
		MaxLifetime: MillisOf(DefaultMaxLifetime), IdleTimeout: MillisOf(10 * time.Minute),
	}
}

// Defaults answers the settings before anybody has saved any: one host and one
// profile, whose jobs have no internet.
func Defaults() *Settings {
	const name = "default"
	return &Settings{
		General:  General{TimeZone: "UTC"},
		Pool:     Pool{Name: "manade", RunnerVariable: "MANADE_RUNNER", HeadReserve: MillisOf(2 * time.Minute), ImageRefresh: MillisOf(time.Hour)},
		History:  History{Runs: 90, Evidence: 7, Journal: 400},
		Log:      Log{Level: logInfo},
		Hosts:    map[string]Host{name: NewHost()},
		Profiles: map[string]Profile{name: NewProfile()},
	}
}

// Config is what a role works by. Hosts and Profiles are sorted by name.
type Config struct {
	// Self is set on a runner host only.
	Self *Self
	// Findings is what the rules have against the profiles of a host's part.
	// One a finding stops is not among Profiles.
	Findings []Finding
	// Repos are the repositories the pool serves, and Scopes where at GitHub
	// their scale sets are; a host has none.
	Repos        []Repo
	Scopes       []Scope
	Hosts        []Host
	Profiles     []Profile
	Pool         Pool
	Installation Installation
	History      History
}

// Config answers s for a pool that serves repos at scopes, without the hosts
// and profiles whose names none may have. A profile lists hosts there are, each
// once, every one by name.
func (s *Settings) Config(scopes []Scope, repos []Repo) *Config {
	c := &Config{Scopes: scopes, Repos: repos, Pool: s.Pool, Installation: s.Installation, History: s.History}
	for _, name := range slices.Sorted(maps.Keys(s.Hosts)) {
		if !IsHostName(name) {
			continue
		}
		h := s.Hosts[name]
		h.Name = name
		c.Hosts = append(c.Hosts, h)
	}
	for _, name := range slices.Sorted(maps.Keys(s.Profiles)) {
		if !profileNameRe.MatchString(name) {
			continue
		}
		p := s.Profiles[name]
		p.Name = name
		listed := p.Hosts
		if slices.Contains(listed, every) {
			listed = slices.Sorted(maps.Keys(s.Hosts))
		}
		p.Hosts = nil
		for _, h := range listed {
			if _, ok := c.Host(h); ok && !slices.Contains(p.Hosts, h) {
				p.Hosts = append(p.Hosts, h)
			}
		}
		c.Profiles = append(c.Profiles, p)
	}
	return c
}

// Host answers the host named name.
func (c *Config) Host(name string) (*Host, bool) {
	for i := range c.Hosts {
		if c.Hosts[i].Name == name {
			return &c.Hosts[i], true
		}
	}
	return nil, false
}

// Profile answers the profile named name.
func (c *Config) Profile(name string) (*Profile, bool) {
	for i := range c.Profiles {
		if c.Profiles[i].Name == name {
			return &c.Profiles[i], true
		}
	}
	return nil, false
}
