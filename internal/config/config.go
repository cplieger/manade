// Package config is manade's settings model: the one parser that turns a
// settings document (JSON) into the validated model or field errors by
// path, for every write path and for a host's own check, and each role's
// environment. Every environment read happens here.
//
// The parser validates everything a document states on its own and reports every
// failure at its field path. Checks that need a host's own facts (its cgroup
// limits, its filesystems, its routes) belong to the host.
package config

import (
	"encoding/json/jsontext"
	"encoding/json/v2"
	"errors"
	"reflect"
	"strconv"
	"strings"
	"time"
)

// Config is the validated configuration. Hosts and Profiles are sorted by
// name.
type Config struct {
	// Self is set on a runner host only.
	Self *Self
	// ceilings are the hosts' ceilings the rules check against, by name.
	ceilings map[string]*Ceiling
	// HostAddress is pool.host_address, the address hosts on other
	// machines dial; a section carries it as an enrolled host's newest.
	HostAddress string
	// PoolName is the GitHub session owner and the runner names' prefix.
	PoolName string
	// RunnerVariable names the repository or organization variable that
	// routes a scope's jobs to its default profile.
	RunnerVariable string
	Scopes         []Scope
	// Repositories are the served repositories, sorted by identity.
	Repositories     []Repository
	Hosts            []Host
	Profiles         []Profile
	History          History
	HeadReserveAfter time.Duration
}

// History is how long the run history keeps its rows: Runs for run rows,
// Evidence for a failed run's log tail and diagnostics archive.
type History struct {
	Runs, Evidence time.Duration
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

// FieldError is one refusal at a field path in errcode.Field's grammar, such
// as "hosts[nas].egress.allow[0].to", or at the empty path, the document
// itself.
// Code names the rule for a refusal the API answers by name, and is empty
// for a value its field does not take.
type FieldError struct {
	Path    string
	Code    string
	Message string
}

// FieldErrors is every refusal of one document, in the order found.
type FieldErrors []FieldError

func (fe FieldErrors) Error() string {
	lines := make([]string, len(fe))
	for i, e := range fe {
		lines[i] = e.Path + ": " + e.Message
		if e.Path == "" {
			lines[i] = e.Message
		}
	}
	return "config: " + strings.Join(lines, "\n")
}

// Facts is the product state a document is checked against.
type Facts struct {
	// Ceilings holds the ceiling each host last reported, by name; a host
	// with none is checked by the model alone.
	Ceilings map[string]*Ceiling
	// Inventory holds what the accounts' passes read of each repository.
	Inventory Inventory
}

// Parse validates settings document data into the model, answering
// FieldErrors on a refusal. prev and facts are build's.
func Parse(data []byte, prev *Config, facts Facts) (*Config, error) {
	cfg := &Config{}
	if err := build(cfg, data, prev, facts); err != nil {
		return nil, err
	}
	return cfg, nil
}

// Committed answers the model of a settings document the store committed,
// for a derive. It applies the document's own rules and none that reads the
// document it replaced or the product state, so a fact read after the
// commit (a repository turned public, a host's narrower ceiling) never
// refuses it, and a catch-up derives what the save's own derive did.
func Committed(data []byte) (*Config, error) {
	return Parse(data, nil, Facts{})
}

// build validates settings document data into cfg, which holds the
// environment's settings. prev is the model data replaces, or nil for a
// first document; the rules on a profile being deleted and on a retiring
// default profile read it.
func build(cfg *Config, data []byte, prev *Config, facts Facts) error {
	var d document
	if err := json.Unmarshal(data, &d, json.RejectUnknownMembers(true)); err != nil {
		return FieldErrors{decodeError(err)}
	}
	var p problems
	cfg.ceilings = facts.Ceilings
	d.apply(cfg, &p)
	cfg.checkAccess(&p)
	cfg.checkServed(prev, facts.Inventory, &p)
	if prev != nil {
		cfg.checkDeleting(prev, &p)
	}
	return p.err()
}

// decodeError answers a document that did not decode as its one refusal: a
// decode stops at the first value it cannot read. The decoder's own text
// quotes the input, so only its class is kept, and an unknown key is
// reported at the object holding it.
func decodeError(err error) FieldError {
	var se *json.SemanticError
	var sy *jsontext.SyntacticError
	switch {
	case errors.As(err, &sy):
		return FieldError{Path: pointerPath(sy.JSONPointer), Message: "want one JSON object: the document is not valid JSON"}
	case !errors.As(err, &se):
		return FieldError{Message: "want one JSON object"}
	}
	path := pointerPath(se.JSONPointer)
	var pe problemError
	switch {
	case errors.Is(se.Err, json.ErrUnknownName):
		if parent := pointerPath(se.JSONPointer.Parent()); parent != "" {
			return FieldError{Path: parent, Message: "holds an unknown key"}
		}
		return FieldError{Message: "the document holds an unknown key"}
	case errors.As(se.Err, &pe):
		return FieldError{Path: path, Message: pe.Error()}
	case se.Err != nil:
		return FieldError{Path: path, Message: "want another kind of value"}
	case se.GoType == nil:
		return FieldError{Path: path, Message: "want another kind of value"}
	}
	t := se.GoType
	if t.Kind() == reflect.Pointer {
		t = t.Elem()
	}
	switch t.Kind() {
	case reflect.Struct, reflect.Map:
		return FieldError{Path: path, Message: "want an object"}
	case reflect.Slice:
		return FieldError{Path: path, Message: "want a list"}
	default:
		return FieldError{Path: path, Message: "want a string"}
	}
}

// pointerPath answers a JSON pointer as a field path. A number is a list
// index everywhere but as a host's, a profile's or a repository's name, the
// document's only maps.
func pointerPath(ptr jsontext.Pointer) string {
	var b strings.Builder
	prev := ""
	depth := 0
	for tok := range ptr.Tokens() {
		_, err := strconv.Atoi(tok)
		entry, isTable := entryPaths[prev]
		switch {
		case depth == 1 && isTable:
			at := entry(tok)
			if at == prev {
				return b.String()
			}
			b.WriteString(strings.TrimPrefix(at, prev))
		case err == nil:
			b.WriteString("[" + tok + "]")
		case depth == 0:
			b.WriteString(tok)
		default:
			b.WriteString("." + tok)
		}
		prev = tok
		depth++
	}
	return b.String()
}

// entryPaths gives each of the document's maps the field path of its entry
// by key; a path that is the table alone ends the pointer's path there.
var entryPaths = map[string]func(string) string{
	hostsTable: HostPath, profilesTable: profilePath, repositoriesTable: repositoryPath,
}
