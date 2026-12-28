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
	"cmp"
	"errors"
	"strings"
	"time"

	"github.com/cplieger/go/jsonx/v2"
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
	RunnerVariable   string
	Scopes           []Scope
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
type FieldError struct {
	Path    string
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

// Parse validates settings document data into the model, answering
// FieldErrors on a refusal. prev and reported are build's.
func Parse(data []byte, prev *Config, reported map[string]*Ceiling) (*Config, error) {
	cfg := &Config{}
	if err := build(cfg, data, prev, reported); err != nil {
		return nil, err
	}
	return cfg, nil
}

// build validates settings document data into cfg, which holds the
// environment's settings. prev is the model data replaces, or nil for a
// first document; the rule on a profile being deleted reads it. reported
// holds the ceiling each host last reported, by name; a host with none is
// checked by the model alone.
func build(cfg *Config, data []byte, prev *Config, reported map[string]*Ceiling) error {
	var d document
	if err := decode(data, &d); err != nil {
		return err
	}
	var p problems
	cfg.ceilings = reported
	d.apply(cfg, &p)
	if prev != nil {
		cfg.checkDeleting(prev, &p)
	}
	return p.err()
}

// decode reads the settings document data into v, or answers its first
// mistake as the one refusal: a decode stops there. No text of the document is
// in it but the valid name of a host or a profile, the document's only maps.
func decode(data []byte, v any) error {
	err := jsonx.Unmarshal(data, v, jsonx.Limits{RefuseUnknownFields: true})
	if err == nil {
		return nil
	}
	e, ok := errors.AsType[*jsonx.Error](err)
	if !ok {
		return err
	}
	valid := profileNameRe
	if strings.HasPrefix(e.Path(nil), hostsTable) {
		valid = hostNameRe
	}
	path := e.Path(func(name string) (string, bool) {
		if !valid.MatchString(name) {
			name = "*"
		}
		return name, true
	})
	fe := FieldError{Path: path, Message: "want one JSON object: the document is not valid JSON"}
	switch e.Kind {
	case jsonx.UnknownField:
		fe.Message = "holds an unknown key"
		if fe.Path == "" {
			fe.Message = "the document holds an unknown key"
		}
	case jsonx.WrongType:
		fe.Message = cmp.Or(kinds[e.Want], "want another kind of value")
		if own, ok := errors.AsType[problemError](err); ok {
			fe.Message = own.Error()
		}
	case jsonx.TooLong, jsonx.TooManyElements, jsonx.TooDeep:
		fe.Message = "the document is too large or nested too deep"
	}
	return FieldErrors{fe}
}

// kinds words the JSON kind a value should have had.
var kinds = map[string]string{"object": "want an object", "array": "want a list", "string": "want a string"}
