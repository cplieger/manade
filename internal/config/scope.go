package config

import (
	"slices"
	"strings"
)

// ScopeKind is a scope's registration target.
type ScopeKind int

// The scope kinds; the zero ScopeKind is none of them.
const (
	ScopeRepo ScopeKind = iota + 1
	ScopeOrg
	ScopeEnterprise
)

// Scope is one registration target the pool serves, with the profiles it
// serves there.
type Scope struct {
	// Key names the scope everywhere (labels, metrics): owner/repo, the
	// organization, or enterprises/<name>, which is also the registration
	// URL's path.
	Key string
	// Owner is the repo's owner, the organization or the enterprise.
	Owner string
	// Repo is set for a repo scope only.
	Repo string
	// RunnerGroup is set for an organization or enterprise scope only.
	RunnerGroup string
	// DefaultProfile is the profile the scope's runner variable names.
	DefaultProfile string
	// Profiles are the ones new jobs may ask for, and Leaving the ones that
	// leave the scope, whose queued and assigned jobs still run.
	Profiles, Leaving []string
	// InstallationID is 0 when boot resolves it.
	InstallationID int64
	Kind           ScopeKind
	// Stopping is the pool's state for a scope the user turned off while
	// its scale sets still hold jobs; it is served until they reach 0.
	Stopping bool
}

// Usable reports whether new jobs of the scope may be routed to profile.
func (s *Scope) Usable(profile string) bool { return slices.Contains(s.Profiles, profile) }

// Serves reports whether the scope keeps a scale set of profile: one its new
// jobs may use, or one that is leaving it.
func (s *Scope) Serves(profile string) bool {
	return s.Usable(profile) || slices.Contains(s.Leaving, profile)
}

// ScopeOf answers the scope key names, with nothing but its target set: what
// reaches a scope the pool no longer serves.
func ScopeOf(key string) Scope {
	if name, ok := strings.CutPrefix(key, "enterprises/"); ok {
		return Scope{Kind: ScopeEnterprise, Owner: name, Key: key, RunnerGroup: defaultGroup}
	}
	if owner, repo, ok := strings.Cut(key, "/"); ok {
		return Scope{Kind: ScopeRepo, Owner: owner, Repo: repo, Key: key}
	}
	return Scope{Kind: ScopeOrg, Owner: key, Key: key, RunnerGroup: defaultGroup}
}

// defaultGroup is the runner group every organization has.
const defaultGroup = "Default"
