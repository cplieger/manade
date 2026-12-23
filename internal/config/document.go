package config

import (
	"cmp"
	"maps"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/cplieger/go/errcode"
	"github.com/cplieger/go/urlform"
)

// document is the settings document's shape, JSON with the field names the
// YAML settings file used. A number, a size or a duration decodes as a
// scalar and a boolean member as a boolean, so the section parsers read each
// with its own path in the error.
type document struct {
	Hosts    map[string]docHost    `json:"hosts"`
	Profiles map[string]docProfile `json:"profiles"`
	Queue    struct {
		HeadReserveAfter scalar `json:"head_reserve_after"`
	} `json:"queue"`
	Pool struct {
		Name           string `json:"name"`
		RunnerVariable string `json:"runner_variable"`
		HostAddress    string `json:"host_address"`
	} `json:"pool"`
	History struct {
		Runs     scalar `json:"runs"`
		Evidence scalar `json:"evidence"`
	} `json:"history"`
	Repositories map[string]docRepository `json:"repositories"`
	Images       docImages                `json:"images"`
	Scopes       []docScope               `json:"scopes"`
}

type docScope struct {
	Repo           string `json:"repo"`
	Org            string `json:"org"`
	Enterprise     string `json:"enterprise"`
	RunnerGroup    string `json:"runner_group"`
	DefaultProfile string `json:"default_profile"`
	State          string `json:"state"`
	InstallationID scalar `json:"installation_id"`
}

// ScopeKind is a scope's registration target.
type ScopeKind int

// The scope kinds; the zero ScopeKind is none of them.
const (
	ScopeRepo ScopeKind = iota + 1
	ScopeOrg
	ScopeEnterprise
)

// Scope is one registration target.
type Scope struct {
	// Key names the scope everywhere (labels, metrics, profile scopes):
	// owner/repo, the organization, or enterprises/<name>, which is also
	// the registration URL's path.
	Key string
	// Owner is the repo's owner, the organization or the enterprise.
	Owner string
	// Repo is set for a repo scope only.
	Repo string
	// RunnerGroup is set for an organization or enterprise scope only.
	RunnerGroup string
	// DefaultProfile is the profile the scope's runner variable names.
	DefaultProfile string
	// path is the scope's error path.
	path string
	// InstallationID is 0 when boot resolves it.
	InstallationID int64
	Kind           ScopeKind
	// Stopping is the pool's state for a scope the user turned off while
	// its scale sets still hold jobs; it is served until they reach 0.
	Stopping bool
}

// The scope states.
const (
	scopeServed   = "served"
	scopeStopping = "stopping"
)

var (
	ownerRe = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9-]{0,38}$`)
	// poolNameRe keeps a runner name, the pool name and a suffix, at most
	// 60 bytes.
	poolNameRe = regexp.MustCompile(`^[a-z][a-z0-9-]{0,13}$`)
	repoRe     = regexp.MustCompile(`^[A-Za-z0-9._-]{1,100}$`)
	// variableRe is GitHub's rule for a variable name; the GITHUB_ prefix,
	// which GitHub reserves without case, is refused beside it
	// (https://docs.github.com/en/actions/reference/workflows-and-actions/variables#naming-conventions-for-configuration-variables).
	variableRe = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_]*$`)
)

// FirstStart is the document a first start saves: every member a save must
// send, at the values the settings reference gives, the local host and the
// default profile serving every served repository.
const FirstStart = `{
	"pool": {"name": "manade", "runner_variable": "MANADE_RUNNER"},
	"queue": {"head_reserve_after": "2m"},
	"history": {"runs": "90d", "evidence": "7d"},
	"images": {"refresh": "1h"},
	"hosts": {"default": {"accepting": true, "dns": ["1.1.1.1", "8.8.8.8"],
		"egress": {"internet": true, "open": false, "ipv6": false}}},
	"profiles": {"default": {"runner_image": "base", "docker": "none", "runtime": "runc",
		"cpus": 2, "memory": "4GiB", "swap": 0, "pids": 4096, "max_lifetime": "2h", "idle_timeout": "10m",
		"allow_privilege_escalation": false, "allow_root": false, "privileged": false,
		"hosts": ["default"], "access": "all"}}
}`

// IsPoolName reports whether name is spelled as a pool name, which is also
// the owner a pool opens its GitHub sessions under.
func IsPoolName(name string) bool { return poolNameRe.MatchString(name) }

func (d *document) apply(cfg *Config, p *problems) {
	cfg.HeadReserveAfter = need(p, "queue.head_reserve_after", d.Queue.HeadReserveAfter, parseDuration)
	cfg.PoolName = d.Pool.Name
	if present(p, "pool.name", cfg.PoolName) && !IsPoolName(cfg.PoolName) {
		p.add("pool.name", mismatch("want 1 to 14 lowercase letters, digits or dashes, starting with a letter"))
	}
	variable := d.Pool.RunnerVariable
	if present(p, "pool.runner_variable", variable) &&
		(!variableRe.MatchString(variable) || strings.HasPrefix(strings.ToUpper(variable), "GITHUB_")) {
		p.add("pool.runner_variable", mismatch("want letters, digits or underscores, not starting with a digit or GITHUB_"))
	}
	cfg.RunnerVariable = strings.ToUpper(variable)
	if a := d.Pool.HostAddress; a != "" {
		p.add("pool.host_address", CheckDialAddress(a))
		cfg.HostAddress = a
	}
	cfg.History.Runs = need(p, "history.runs", d.History.Runs, days(7, 400))
	cfg.History.Evidence = need(p, "history.evidence", d.History.Evidence, days(1, 30))
	present(p, "images.refresh", string(d.Images.Refresh))
	refresh := parseRefresh(p, "images.refresh", string(d.Images.Refresh))
	cfg.Scopes = d.scopes(p)
	cfg.Repositories = d.repositories(p)
	cfg.Hosts = d.hosts(refresh, p)
	cfg.Profiles = d.profiles(p)
	cfg.check(p)
}

// hosts parses the hosts map, sorted by name.
func (d *document) hosts(refresh time.Duration, p *problems) []Host {
	out := make([]Host, 0, len(d.Hosts))
	for _, name := range slices.Sorted(maps.Keys(d.Hosts)) {
		path := HostPath(name)
		if err := CheckHostName(name); err != nil {
			p.add(path, err)
		}
		dh := d.Hosts[name]
		present(p, path+".accepting", string(dh.Accepting))
		out = append(out, dh.parse(name, path, refresh, p))
	}
	return out
}

func (d *document) scopes(p *problems) []Scope {
	seen := map[string]bool{}
	var out []Scope
	for i := range d.Scopes {
		path := "scopes[" + strconv.Itoa(i) + "]"
		s, ok := d.Scopes[i].parse(path, p)
		if !ok {
			continue
		}
		if lk := urlform.FoldHostASCII(s.Key); seen[lk] {
			p.refuse(path, errcode.FieldDuplicate, "repeats an earlier scope")
		} else {
			seen[lk] = true
			out = append(out, s)
		}
	}
	return out
}

// parse answers the scope and whether it holds no problem. The runner group
// reaches GitHub only as a query value and logs only through textsafe, so it
// takes any name.
func (ds *docScope) parse(path string, p *problems) (Scope, bool) {
	before := len(p.errs)
	s := ds.target(path, p)
	s.path = path
	if s.Kind != ScopeRepo {
		s.RunnerGroup = cmp.Or(ds.RunnerGroup, "Default")
	}
	s.InstallationID = field(p, path+".installation_id", ds.InstallationID, positive(1<<53-1))
	s.DefaultProfile = cmp.Or(ds.DefaultProfile, defaultProfile)
	if !profileNameRe.MatchString(s.DefaultProfile) {
		p.add(path+".default_profile", mismatch(profileNameRule))
	}
	s.Stopping = oneOf(p, path+".state", cmp.Or(ds.State, scopeServed), []string{scopeServed, scopeStopping}) == scopeStopping
	return s, len(p.errs) == before
}

// target parses the one registration target a scope names.
func (ds *docScope) target(path string, p *problems) Scope {
	named := slices.DeleteFunc([]string{ds.Repo, ds.Org, ds.Enterprise}, func(v string) bool { return v == "" })
	switch {
	case len(named) != 1:
		p.refuse(path, errcode.FieldUnion, "set exactly one of repo, org or enterprise")
		return Scope{}
	case ds.Repo != "":
		owner, repo, _ := strings.Cut(ds.Repo, "/")
		if !ownerRe.MatchString(owner) || !repoRe.MatchString(repo) || repo == "." || repo == ".." {
			p.add(path+".repo", invalid("want owner/name"))
		}
		return Scope{Kind: ScopeRepo, Owner: owner, Repo: repo, Key: ds.Repo}
	case ds.Org != "":
		if !ownerRe.MatchString(ds.Org) {
			p.add(path+".org", invalid("want an organization name"))
		}
		return Scope{Kind: ScopeOrg, Owner: ds.Org, Key: ds.Org}
	}
	if !ownerRe.MatchString(ds.Enterprise) {
		p.add(path+".enterprise", invalid("want an enterprise slug"))
	}
	return Scope{Kind: ScopeEnterprise, Owner: ds.Enterprise, Key: "enterprises/" + ds.Enterprise}
}

// ScopeOf answers the scope key names, as its settings entry parses with
// nothing but its target set: what reaches a scope the settings no longer
// hold.
func ScopeOf(key string) Scope {
	ds := docScope{Org: key}
	if name, ok := strings.CutPrefix(key, "enterprises/"); ok {
		ds = docScope{Enterprise: name}
	} else if strings.Contains(key, "/") {
		ds = docScope{Repo: key}
	}
	s, _ := ds.parse("", &problems{})
	return s
}
