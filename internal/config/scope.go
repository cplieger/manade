package config

import "slices"

// ScopeKind is a scope's registration target.
type ScopeKind int

// The scope kinds; the zero ScopeKind is none of them.
const (
	ScopeRepo ScopeKind = iota + 1
	ScopeOrg
)

// Scope is one place at GitHub scale sets are registered at, with the profiles
// they are of.
type Scope struct {
	// Key names the scope in every record, by GitHub's own numbers:
	// repo/<account>/<repository>, or org/<account>/<profile>. A repository
	// that moves to another account is another place.
	Key string
	// Name is what a person calls it, owner/repo or the organization, and the
	// registration URL's path. GitHub may change it.
	Name string
	// Owner is the repository's owner or the organization.
	Owner string
	// RunnerGroup is set for an organization scope only.
	RunnerGroup string
	// DefaultProfile is the profile the scope's runner variable names.
	DefaultProfile string
	// Profiles are the ones new jobs may ask for, and Leaving the ones that
	// leave the scope, whose queued and assigned jobs still run.
	Profiles, Leaving []string
	// Repository is set for a repo scope only.
	Repository, Account int64
	// InstallationID is 0 when boot resolves it.
	InstallationID int64
	Kind           ScopeKind
	// WriteVariable has manade keep the runner variable.
	WriteVariable bool
}

// Usable reports whether new jobs of the scope may be routed to profile.
func (s *Scope) Usable(profile string) bool { return slices.Contains(s.Profiles, profile) }

// Serves reports whether the scope keeps a scale set of profile: one its new
// jobs may use, or one that is leaving it.
func (s *Scope) Serves(profile string) bool {
	return s.Usable(profile) || slices.Contains(s.Leaving, profile)
}
