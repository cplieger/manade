package github

import (
	"fmt"
	"strconv"
	"sync"

	"github.com/cplieger/forgeapi/v3"
	"github.com/cplieger/forgeapi/v3/creds"
	"github.com/cplieger/manade/internal/config"
)

// Key is one key for GitHub, an App's or else a token's, and the way there. Each
// reads the app's store at every use, so a key taken away ends at once.
type Key struct {
	// Connection holds no credential.
	Connection forgeapi.Connection
	App        *creds.AppKey
	Token      forgeapi.CredentialSource
	Options    []forgeapi.Option
}

// The REST grants per scope kind. Administration is a repository
// permission; an organization's runner groups answer to Self-hosted runners, and an App
// that serves it by them needs no Administration.
const (
	read           = "read"
	write          = "write"
	metadata       = "metadata"
	actionsRight   = "actions"
	administration = "administration"
	variablesRight = "actions_variables"
	orgRunners     = "organization_self_hosted_runners"
)

var (
	repoGrant  = map[string]string{metadata: read, administration: read}
	orgGrant   = map[string]string{metadata: read, orgRunners: write}
	queueGrant = map[string]string{metadata: read, actionsRight: read}
	// The routing variable's grants: their own, so the scope's grant stays
	// read-only. Reading asks for no more than reading, since GitHub refuses a token
	// for a right the App does not have.
	variableGrants = map[use]map[string]string{
		readVariable:  {metadata: read, variablesRight: read},
		writeVariable: {metadata: read, variablesRight: write},
	}
)

// Missing are the rights that an App whose installation holds held lacks to serve an
// account, by runner groups or not, each as GitHub writes it with its level.
func Missing(groups bool, held map[string]string) (out []string) {
	for _, need := range needs(groups) {
		if !Holds(held, need[0], need[1]) {
			out = append(out, need[0]+":"+need[1])
		}
	}
	return out
}

// Holds reports whether held has right at level or above it.
func Holds(held map[string]string, right, level string) bool {
	has := held[right]
	return has != "" && (has == level || has == write || has == "admin")
}

// The rights at an organization: PlanRight reads its plan, and RunnersRight manages its
// runner groups.
const (
	PlanRight    = "organization_plan"
	RunnersRight = orgRunners
)

// Rights are what an App asks for, by GitHub's names: to serve a person, or an organization
// by runner groups or without them.
func Rights(organization, groups bool) map[string]string {
	out := map[string]string{metadata: read}
	for _, need := range needs(groups) {
		out[need[0]] = need[1]
	}
	if organization {
		out[PlanRight] = read
	}
	return out
}

func needs(groups bool) [][2]string {
	runners := administration // which adds a repository's runners
	if groups {
		runners = orgRunners
	}
	return [][2]string{{runners, write}, {actionsRight, read}, {variablesRight, write}}
}

// use is what a token is for.
type use int

const (
	useScope use = iota
	readQueue
	readVariable
	writeVariable
)

// sourceKey names a scope's token source: its key, its installation, since one
// installed anew has another, and what its tokens are for.
type sourceKey struct {
	key          string
	installation int64
	use          use
}

// auth is one credential's token sources. Under a token every scope shares its
// one source. Under an App, each repo scope
// has its own, whose grant names only its repository: GitHub refuses a
// whole mint with a 422, which forgeapi holds as terminal, when one named
// repository is gone from the installation. An organization scope's grant
// names no repository. An App source is made on a scope's first use.
type auth struct {
	gh      *Key
	byScope map[sourceKey]forgeapi.CredentialSource
	// clients are forgeapi's clients, one for each source.
	clients map[forgeapi.CredentialSource]*forgeapi.Client
	mu      sync.Mutex
}

func newAuth(gh *Key) *auth {
	return &auth{gh: gh, byScope: map[sourceKey]forgeapi.CredentialSource{}, clients: map[forgeapi.CredentialSource]*forgeapi.Client{}}
}

// app reports whether the credential is a GitHub App.
func (a *auth) app() bool { return a.gh.App != nil }

// source answers s's token source, made on first use.
func (a *auth) source(s *config.Place) (forgeapi.CredentialSource, error) {
	return a.sourceFor(s, useScope)
}

// sourceFor answers s's token source for use.
func (a *auth) sourceFor(s *config.Place, use use) (forgeapi.CredentialSource, error) {
	if !a.app() {
		return a.gh.Token, nil
	}
	k := sourceKey{s.Key, s.InstallationID, use}
	a.mu.Lock()
	defer a.mu.Unlock()
	if src, ok := a.byScope[k]; ok {
		return src, nil
	}
	src, err := creds.NewAppSource(a.gh.Connection, a.gh.App, creds.AppSourceConfig{Installation: creds.InstallationByID(s.InstallationID), Grant: grant(s, use)}, a.gh.Options...)
	if err != nil {
		return nil, fmt.Errorf("github: token source for %s: %w", s.Name, err)
	}
	a.byScope[k] = src
	return src, nil
}

// limit names the rate limit s's reads count against: the PAT's, or the
// account's one installation's, which all its sources share.
func (a *auth) limit(s *config.Place) string {
	if !a.app() {
		return ""
	}
	return strconv.FormatInt(s.Account, 10)
}

// grant is s's REST grant for use: a repo scope's names its one repository, an
// organization scope's none.
func grant(s *config.Place, use use) creds.AppGrant {
	if s.Kind == config.ScopeOrg {
		return creds.AppGrant{Permissions: orgGrant}
	}
	g := creds.AppGrant{Permissions: repoGrant, RepositoryIDs: []int64{s.Repository}}
	switch use {
	case readQueue:
		g.Permissions = queueGrant
	case readVariable, writeVariable:
		g.Permissions = variableGrants[use]
	}
	return g
}
