package config

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/netip"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/cplieger/go/errcode"
)

// fullDocument is a document naming every member, one mount and one allow
// entry included, with values unlike the first start's.
const fullDocument = `{
	"pool": {"name": "ci", "runner_variable": "CI_RUNNER"},
	"queue": {"head_reserve_after": "3m"},
	"history": {"runs": "30d", "evidence": "2d"},
	"images": {"refresh": "2h"},
	"repositories": {"github:501": {"default_profile": "p", "write_variable": false}},
	"hosts": {"default": {
		"accepting": false,
		"dns": ["9.9.9.9"],
		"capacity": {"cpus": 16, "memory": "64GiB"},
		"egress": {"internet": false, "open": false, "ipv6": false,
			"allow": [{"to": "10.0.0.5", "protocol": "udp", "ports": [53]}]}
	}},
	"profiles": {"p": {
		"runner_image": "build", "docker": "none", "runtime": "runc",
		"cpus": 1, "memory": "1GiB", "swap": 0, "pids": 512,
		"max_lifetime": "1h", "idle_timeout": "5m",
		"allow_privilege_escalation": false, "allow_root": false, "privileged": false,
		"hosts": ["default"], "access": ["github:501"],
		"mounts": [{"volume": "cache", "target": "/cache", "read_only": false}]
	}}
}`

// fullSection is a host section naming every member it carries.
const fullSection = `{
	"images": {"refresh": "2h"},
	"hosts": {"nas": {"dns": ["9.9.9.9"], "egress": {"internet": true, "open": false, "ipv6": false}}},
	"profiles": {"p": {
		"runner_image": "base", "docker": "none", "runtime": "runc",
		"cpus": 1, "memory": "1GiB", "swap": 0, "pids": 512,
		"max_lifetime": "1h", "idle_timeout": "5m",
		"allow_privilege_escalation": false, "allow_root": false, "privileged": false
	}}
}`

// edited answers JSON document d with the member at path, dot-separated
// with [i] for a list element, set to v, or removed when remove is true.
func edited(t *testing.T, d, path string, v any, remove bool) []byte {
	t.Helper()
	var root any
	if err := json.Unmarshal([]byte(d), &root); err != nil {
		t.Fatalf("fixture: %v", err)
	}
	keys := strings.Split(path, ".")
	at := root
	for i, k := range keys {
		name, index, isElem := strings.Cut(strings.TrimSuffix(k, "]"), "[")
		obj, ok := at.(map[string]any)
		if !ok {
			t.Fatalf("fixture: %s is not an object", strings.Join(keys[:i], "."))
		}
		last := i == len(keys)-1
		if !isElem {
			if last && remove {
				delete(obj, name)
			} else if last {
				obj[name] = v
			}
			at = obj[name]
			continue
		}
		n, err := strconv.Atoi(index)
		list, _ := obj[name].([]any)
		if err != nil || n >= len(list) {
			t.Fatalf("fixture: no element %s", k)
		}
		at = list[n]
	}
	b, err := json.Marshal(root)
	if err != nil {
		t.Fatalf("fixture: %v", err)
	}
	return b
}

// tableEntryRe matches a fixture path's map entry, "hosts.nas" in
// "hosts.nas.dns".
var tableEntryRe = regexp.MustCompile(`^(hosts|profiles|repositories)\.([^.]+)`)

// fieldPath is the field path of the fixture path jsonPath, whose map
// entries edited reads as dotted members.
func fieldPath(jsonPath string) string { return tableEntryRe.ReplaceAllString(jsonPath, "$1[$2]") }

// requiredAt reports whether err refuses the fixture path with the code
// required.
func requiredAt(err error, jsonPath string) bool {
	var fe FieldErrors
	return errors.As(err, &fe) && slices.ContainsFunc(fe, func(e FieldError) bool {
		return e.Path == fieldPath(jsonPath) && e.Code == errcode.FieldRequired
	})
}

// A save replaces its section whole, so a member whose absence would read
// as a value is refused when left out or sent as null, never filled with
// its first-start value.
func TestASaveSendsEveryMemberThatHasAValue(t *testing.T) {
	t.Parallel()
	if _, err := Parse([]byte(fullDocument), nil, Facts{}); err != nil {
		t.Fatalf("the full document: %v", err)
	}
	for _, path := range []string{
		"pool.name", "pool.runner_variable", "queue.head_reserve_after",
		"history.runs", "history.evidence", "images.refresh",
		"hosts.default.accepting", "hosts.default.dns",
		"hosts.default.egress.internet", "hosts.default.egress.open", "hosts.default.egress.ipv6",
		"hosts.default.egress.allow[0].protocol",
		"hosts.default.capacity.cpus", "hosts.default.capacity.memory",
		"profiles.p.runner_image", "profiles.p.docker", "profiles.p.runtime",
		"profiles.p.cpus", "profiles.p.memory", "profiles.p.swap", "profiles.p.pids",
		"profiles.p.max_lifetime", "profiles.p.idle_timeout",
		"profiles.p.allow_privilege_escalation", "profiles.p.allow_root", "profiles.p.privileged",
		"profiles.p.hosts", "profiles.p.access", "profiles.p.mounts[0].read_only",
		"repositories.github:501.default_profile", "repositories.github:501.write_variable",
	} {
		name := strings.NewReplacer(".", "_", "[", "_", "]", "", ":", "_").Replace(path)
		t.Run(name+"Omitted", func(t *testing.T) {
			_, err := Parse(edited(t, fullDocument, path, nil, true), nil, Facts{})
			if !requiredAt(err, path) {
				t.Errorf("err = %v, want %s refused required", err, path)
			}
		})
		t.Run(name+"Null", func(t *testing.T) {
			_, err := Parse(edited(t, fullDocument, path, nil, false), nil, Facts{})
			if !requiredAt(err, path) {
				t.Errorf("err = %v, want %s refused required", err, path)
			}
		})
	}
}

// A member whose absence is a state of its own stays optional, and reads
// back as unset.
func TestAMemberWithNoValueWhenUnsetMayBeLeftOut(t *testing.T) {
	t.Parallel()
	d := fullDocument
	for _, path := range []string{"hosts.default.capacity", "hosts.default.egress.allow", "profiles.p.mounts"} {
		d = string(edited(t, d, path, nil, true))
	}
	cfg, err := Parse([]byte(d), nil, Facts{})
	if err != nil {
		t.Fatal(err)
	}
	h, p := host(t, cfg, "default"), profile(t, cfg, "p")
	if h.Capacity != (Capacity{}) || h.Subnet.IsValid() || h.Egress.Allow != nil {
		t.Errorf("host = %+v, want no capacity, subnet or allow entry", h)
	}
	if p.Disk != 0 || p.ShmSize != 0 || p.MaxRunners != 0 || p.User != "" || p.Capabilities != nil || p.Mounts != nil {
		t.Errorf("profile = %+v, want no disk, shm size, runner cap, user, capabilities or mounts", p)
	}
}

// An explicit false, a zero and an empty list are stored as sent.
func TestAnExplicitFalseOrZeroIsKept(t *testing.T) {
	t.Parallel()
	cfg, err := Parse([]byte(fullDocument), nil, Facts{})
	if err != nil {
		t.Fatal(err)
	}
	h, p := host(t, cfg, "default"), profile(t, cfg, "p")
	t.Run("accepting", func(t *testing.T) {
		if h.Accepting {
			t.Error("accepting = true, want the false sent")
		}
	})
	t.Run("internet", func(t *testing.T) {
		if h.Egress.Internet {
			t.Error("internet = true, want the false sent")
		}
	})
	t.Run("swap", func(t *testing.T) {
		if p.Swap != 0 {
			t.Errorf("swap = %d, want 0", p.Swap)
		}
	})
	t.Run("readOnly", func(t *testing.T) {
		if len(p.Mounts) != 1 || p.Mounts[0].ReadOnly {
			t.Errorf("mounts = %+v, want one writable mount", p.Mounts)
		}
	})
	t.Run("writeVariable", func(t *testing.T) {
		if r, ok := cfg.Repository(id("github:501")); !ok || r.WriteVariable {
			t.Errorf("repository = %+v, %v; want write_variable false as sent", r, ok)
		}
	})
}

// The first start writes every required member, at the values the settings
// reference gives.
func TestTheFirstStartHoldsEveryMember(t *testing.T) {
	t.Parallel()
	cfg, err := Parse([]byte(FirstStart), nil, Facts{})
	if err != nil {
		t.Fatal(err)
	}
	h, p := host(t, cfg, "default"), profile(t, cfg, "default")
	checks := map[string]bool{
		"poolName":       cfg.PoolName == "manade",
		"runnerVariable": cfg.RunnerVariable == "MANADE_RUNNER",
		"headReserve":    cfg.HeadReserveAfter == 2*time.Minute,
		"history":        cfg.History == History{Runs: 90 * 24 * time.Hour, Evidence: 7 * 24 * time.Hour},
		"refresh":        h.ImageRefresh == time.Hour,
		"accepting":      h.Accepting,
		"dns":            slices.Equal(h.DNS, []netip.Addr{netip.MustParseAddr("1.1.1.1"), netip.MustParseAddr("8.8.8.8")}),
		"egress":         h.Egress.Internet && !h.Egress.Open && !h.Egress.IPv6 && h.Egress.Allow == nil,
		"capacity":       h.Capacity == Capacity{},
		"image":          p.RunnerImage == "base" && p.Image == "",
		"docker":         p.Docker == dockerNone && p.Runtime == runtimeRunc,
		"resources":      p.MilliCPUs == 2000 && p.Memory == 4<<30 && p.Swap == 0 && p.PIDs == 4096,
		"times":          p.MaxLifetime == 2*time.Hour && p.IdleTimeout == 10*time.Minute,
		"notElevated":    len(p.Grants()) == 0,
		"hosts":          slices.Equal(p.Hosts, []string{"default"}),
		"accessAll":      p.AccessAll && p.Access == nil,
		"noRepository":   len(cfg.Repositories) == 0,
	}
	for name, ok := range checks {
		t.Run(name, func(t *testing.T) {
			if !ok {
				t.Errorf("first start: %s not at its first value; host %+v, profile %+v", name, h, p)
			}
		})
	}
}

// A delivered section carries every required member of what it holds.
func TestASectionSendsEveryMemberThatHasAValue(t *testing.T) {
	t.Parallel()
	if _, err := ParseSection(nasSelf(), []byte(fullSection)); err != nil {
		t.Fatalf("the full section: %v", err)
	}
	for _, path := range []string{
		"images.refresh", "hosts.nas.dns", "hosts.nas.egress.internet", "hosts.nas.egress.open", "hosts.nas.egress.ipv6",
		"profiles.p.runner_image", "profiles.p.cpus", "profiles.p.memory", "profiles.p.swap", "profiles.p.pids",
		"profiles.p.max_lifetime", "profiles.p.idle_timeout", "profiles.p.docker", "profiles.p.runtime",
		"profiles.p.allow_privilege_escalation", "profiles.p.allow_root", "profiles.p.privileged",
	} {
		t.Run(strings.ReplaceAll(path, ".", "_"), func(t *testing.T) {
			_, err := ParseSection(nasSelf(), edited(t, fullSection, path, nil, true))
			if !requiredAt(err, path) {
				t.Errorf("err = %v, want %s refused required", err, path)
			}
		})
	}
	t.Run("theHostAccepts", func(t *testing.T) {
		cfg, err := ParseSection(nasSelf(), []byte(fullSection))
		if err != nil {
			t.Fatal(err)
		}
		if !cfg.Hosts[0].Accepting {
			t.Error("accepting = false: a section carries no drain, so its host reads as accepting")
		}
	})
}

// With open egress the host writes no rule, so internet and ipv6 must say
// what open means: internet on, IPv6 off.
func TestOpenEgressNeedsInternetOnAndIPv6Off(t *testing.T) {
	t.Parallel()
	open := string(edited(t, fullDocument, "hosts.default.egress", map[string]any{"internet": true, "open": true, "ipv6": false}, false))
	if _, err := Parse([]byte(open), nil, Facts{}); err != nil {
		t.Fatalf("open egress: %v", err)
	}
	tests := []struct {
		value any
		name  string
		path  string
	}{
		{false, "internetOff", "hosts.default.egress.internet"},
		{true, "ipv6On", "hosts.default.egress.ipv6"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			d := edited(t, open, tt.path, tt.value, false)
			if got := paths(t, parseInto(&Config{}, d, nil, Facts{})); !slices.Contains(got, fieldPath(tt.path)) {
				t.Errorf("refused %v, want %s", got, fieldPath(tt.path))
			}
		})
	}
}

// A profile name is a path argument, a scale set name and a label: a
// lowercase DNS label of at most 32, with no dot or underscore.
func TestAProfileNameIsADNSLabel(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name string
		ok   bool
	}{
		{"p", true},
		{"build-2", true},
		{"2x", true},
		{strings.Repeat("a", 32), true},
		{strings.Repeat("a", 33), false},
		{"a.b", false},
		{".", false},
		{"..", false},
		{"a_b", false},
		{"-a", false},
		{"a-", false},
		{"Build", false},
	}
	for _, tt := range tests {
		t.Run(strings.NewReplacer(".", "dot", "_", "underscore").Replace(tt.name), func(t *testing.T) {
			d := strings.ReplaceAll(fullDocument, `"p"`, strconv.Quote(tt.name))
			_, err := Parse([]byte(d), nil, Facts{})
			refused := slices.Contains(paths(t, err), profilesTable)
			if refused == tt.ok {
				t.Fatalf("profile %q: err = %v, want accepted %v", tt.name, err, tt.ok)
			}
			if !tt.ok && !strings.Contains(refusalText(err), profileNameRule) {
				t.Errorf("err = %v, want the rule %q", err, profileNameRule)
			}
		})
	}
}

// A boolean member is a JSON boolean: the same word as a JSON string, or
// any other kind, is refused at its path in a save and in a host section.
func TestABooleanMemberIsAJSONBoolean(t *testing.T) {
	t.Parallel()
	document := map[string]string{
		"hosts.default.accepting":                "hosts[default].accepting",
		"hosts.default.egress.internet":          "hosts[default].egress.internet",
		"hosts.default.egress.open":              "hosts[default].egress.open",
		"hosts.default.egress.ipv6":              "hosts[default].egress.ipv6",
		"profiles.p.allow_privilege_escalation":  "profiles[p].allow_privilege_escalation",
		"profiles.p.allow_root":                  "profiles[p].allow_root",
		"profiles.p.deleting":                    "profiles[p].deleting",
		"profiles.p.privileged":                  "profiles[p].privileged",
		"profiles.p.mounts[0].read_only":         "profiles[p].mounts[0].read_only",
		"repositories.github:501.write_variable": "repositories[github:501].write_variable",
	}
	section := map[string]string{
		"hosts.nas.egress.internet": "hosts[nas].egress.internet",
		"profiles.p.allow_root":     "profiles[p].allow_root",
	}
	for _, v := range []any{"true", "false", 1} {
		for edit, path := range document {
			t.Run(fmt.Sprintf("%s=%v", path, v), func(t *testing.T) {
				_, err := Parse(edited(t, fullDocument, edit, v, false), nil, Facts{})
				if fe := refusal(t, err, path); fe.Code != errcode.FieldMalformed || fe.Message != "want true or false" {
					t.Errorf("refusal = %+v, want malformed: want true or false", fe)
				}
			})
		}
		for edit, path := range section {
			t.Run(fmt.Sprintf("section %s=%v", path, v), func(t *testing.T) {
				_, err := ParseSection(nasSelf(), edited(t, fullSection, edit, v, false))
				if fe := refusal(t, err, path); fe.Code != errcode.FieldMalformed || fe.Message != "want true or false" {
					t.Errorf("refusal = %+v, want malformed: want true or false", fe)
				}
			})
		}
	}
}
