package config

import "slices"

// ScopeKind is a scope's registration target.
type ScopeKind int

// The scope kinds; the zero ScopeKind is none of them.
const (
	ScopeRepo ScopeKind = iota + 1
	ScopeOrg
)

// Place is a repository, or an organization, as calls to GitHub name it.
type Place struct {
	// Key names the place in every record, by GitHub's own numbers:
	// repo/<account>/<repository>, or org/<account>/<profile>. A repository
	// that moves to another account is another place.
	Key string
	// Name is what a person calls it, owner/repo or the organization, and the
	// registration URL's path. GitHub may change it.
	Name string
	// Owner is the repository's owner or the organization.
	Owner string
	// Repository is set for a repository only.
	Repository, Account int64
	// InstallationID is the App's installation at Account, 0 under a token.
	InstallationID int64
	Kind           ScopeKind
}

// Scope is one place scale sets are registered at.
type Scope struct {
	// RunnerGroup is set for an organization's only.
	RunnerGroup string
	// Profiles are the ones that have a scale set here.
	Profiles []string
	// Repos are the keys of the repositories whose jobs run here.
	Repos []string
	Place
}

// Serves reports whether the scope keeps a scale set of profile.
func (s *Scope) Serves(profile string) bool { return slices.Contains(s.Profiles, profile) }

// Repo is a repository whose jobs the pool runs.
type Repo struct {
	// DefaultProfile is the profile its runner variable names.
	DefaultProfile string
	// Profiles are the ones new jobs may ask for, and Leaving the ones it
	// leaves, whose queued and assigned jobs still run.
	Profiles, Leaving []string
	Place
	// WriteVariable has manade keep the runner variable.
	WriteVariable bool
}

// Usable reports whether new jobs of the repository may be routed to profile.
func (r *Repo) Usable(profile string) bool { return slices.Contains(r.Profiles, profile) }

// Serves reports whether jobs of the repository may run in profile: new ones,
// or the last ones of a profile it leaves.
func (r *Repo) Serves(profile string) bool {
	return r.Usable(profile) || slices.Contains(r.Leaving, profile)
}
