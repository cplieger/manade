package config

import (
	"encoding/json"
	"errors"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/cplieger/go/errcode"
	"github.com/cplieger/manade/internal/config/configtest"
	"go.yaml.in/yaml/v4"
)

// scopes serves one repository on profile p, the profile every fixture
// defines.
const scopes = `scopes:
  - {repo: acme/app, default_profile: p}
`

// header is a document without profiles: one scope and one host, default.
const header = scopes + "hosts:\n  default: {capacity: {cpus: 16, memory: 64GiB}}\n"

// doc answers fixture y, written in YAML flow notation for brevity, as the
// JSON document the parser reads. The section rules' tables use it, since
// they test what a value means, not how it is spelt; the decode and the
// pool's state are tested on JSON literals. A fixture that is not YAML is a
// test bug.
func doc(y string) []byte {
	var v any
	if err := yaml.Unmarshal([]byte(y), &v); err != nil {
		panic("fixture: " + err.Error())
	}
	b, err := json.Marshal(v)
	if err != nil {
		panic("fixture: " + err.Error())
	}
	return b
}

// buildDoc parses fixture y into cfg with no previous model.
func buildDoc(cfg *Config, y string) error { return buildFixture(cfg, doc(y), nil, Facts{}) }

// complete answers fixture d completed with FirstStart's members, so a
// fixture names only what it tests; members_test.go tests the refusals on
// documents it does not complete.
func complete(d []byte, section bool) []byte {
	if section {
		return configtest.Section(FirstStart, d)
	}
	return configtest.Document(FirstStart, d)
}

// buildFixture parses fixture d, completed, into cfg as parseInto does.
func buildFixture(cfg *Config, d []byte, prev *Config, facts Facts) error {
	return parseInto(cfg, complete(d, false), prev, facts)
}

// parseInto parses document d through Parse into cfg, a zero Config, and
// answers its refusal. A refusal that answers a model beside it panics.
func parseInto(cfg *Config, d []byte, prev *Config, facts Facts) error {
	got, err := Parse(d, prev, facts)
	if err != nil {
		if got != nil {
			panic("Parse answered a model beside its refusal")
		}
		return err
	}
	*cfg = *got
	return nil
}

func parseFixture(d []byte, prev *Config, facts Facts) (*Config, error) {
	return Parse(complete(d, false), prev, facts)
}

func committedFixture(d []byte) (*Config, error) { return Committed(complete(d, false)) }

func sectionFixture(self *Self, d []byte) (*Config, error) {
	cfg, err := ParseSection(self, complete(d, true))
	if err != nil && cfg != nil {
		panic("ParseSection answered a model beside its refusal")
	}
	return cfg, err
}

// withProfile builds header plus one profile "p" whose body is the flow
// mapping's contents.
func withProfile(body string) string {
	return header + "profiles:\n  p: {" + body + "}\n"
}

// withOpenProfile is withProfile with the one host, default, open.
func withOpenProfile(body string) string {
	return scopes + "hosts:\n  default:\n    capacity: {cpus: 16, memory: 64GiB}\n    egress: {open: true}\n" +
		"profiles:\n  p: {" + body + "}\n"
}

// object joins top-level members into one JSON document.
func object(members ...string) string { return "{" + strings.Join(members, ", ") + "}" }

// jsonScopes serves acme/app on profile p.
const jsonScopes = `"scopes": [{"repo": "acme/app", "default_profile": "p"}]`

// jsonHost is the one host, default.
const jsonHost = `"hosts": {"default": {"capacity": {"cpus": 16, "memory": "64GiB"}}}`

// jsonProfile is profile p holding body's members.
func jsonProfile(body string) string { return `"profiles": {"p": {` + body + `}}` }

// mustBuildJSON builds JSON document d into cfg with no previous model.
func mustBuildJSON(t *testing.T, cfg *Config, d string) *Config {
	t.Helper()
	if err := buildFixture(cfg, []byte(d), nil, Facts{}); err != nil {
		t.Fatalf("build: %v", err)
	}
	return cfg
}

func mustBuild(t *testing.T, cfg *Config, y string) *Config {
	t.Helper()
	if err := buildDoc(cfg, y); err != nil {
		t.Fatalf("build: %v", err)
	}
	return cfg
}

// wantErr asserts err's refusals, as refusalText words them, hold every
// substring.
func wantErr(t *testing.T, err error, subs ...string) {
	t.Helper()
	checkFields(t, err)
	if err == nil {
		t.Fatalf("err = nil, want %q", subs)
	}
	text := refusalText(err)
	for _, s := range subs {
		if !strings.Contains(text, s) {
			t.Errorf("refusals = %q, want them to contain %q", text, s)
		}
	}
}

type fieldRefusal struct {
	path    string
	code    errcode.Code
	message string
	rng     *errcode.Range
}

func (f fieldRefusal) String() string {
	s := f.path + " " + string(f.code) + " " + strconv.Quote(f.message)
	if f.rng != nil {
		s += " " + rangeText(*f.rng)
	}
	return s
}

// wantRefusals asserts err refuses exactly want, in the order found, each
// range compared by its bounds.
func wantRefusals(t *testing.T, err error, want ...fieldRefusal) {
	t.Helper()
	checkFields(t, err)
	fe, _ := errors.AsType[FieldErrors](err)
	got := make([]fieldRefusal, len(fe))
	for i, e := range fe {
		got[i] = fieldRefusal{e.Path, e.Code, e.Message, e.Range}
	}
	same := func(a, b fieldRefusal) bool {
		return a.path == b.path && a.code == b.code && a.message == b.message &&
			(a.rng == nil) == (b.rng == nil) && (a.rng == nil || sameRange(*a.rng, *b.rng))
	}
	if !slices.EqualFunc(got, want, same) {
		t.Errorf("refusals = %v (err %v), want %v", got, err, want)
	}
}

// refusalText answers err's refusals as the operator reads them, one
// "path: wording" line each, or err's text when it holds none: the error's
// own text is a count.
func refusalText(err error) string {
	fe, ok := errors.AsType[FieldErrors](err)
	if !ok {
		return err.Error()
	}
	lines := make([]string, len(fe))
	for i, e := range fe {
		lines[i] = e.Path + ": " + e.Message
	}
	return strings.Join(lines, "\n")
}

// paths answers the field paths err refuses, in order, or nil for none.
func paths(t *testing.T, err error) []string {
	t.Helper()
	checkFields(t, err)
	if err == nil {
		return nil
	}
	var fe FieldErrors
	if !errors.As(err, &fe) {
		t.Fatalf("err = %v, want field errors", err)
	}
	out := make([]string, len(fe))
	for i, e := range fe {
		out[i] = e.Path
	}
	return out
}

func profile(t *testing.T, cfg *Config, name string) *Profile {
	t.Helper()
	p, ok := cfg.Profile(name)
	if !ok {
		t.Fatalf("no profile %q", name)
	}
	return p
}

func host(t *testing.T, cfg *Config, name string) *Host {
	t.Helper()
	h, ok := cfg.Host(name)
	if !ok {
		t.Fatalf("no host %q", name)
	}
	return h
}
