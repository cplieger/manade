// Package serving works out whose jobs the pool runs, and where at GitHub its
// scale sets for them belong, from the settings and the last readings of the
// accounts.
package serving

import (
	"cmp"
	"maps"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/cplieger/manade/internal/config"
)

// Account is a person or an organization at GitHub.
type Account struct {
	Name         string
	ID           int64
	Installation int64
	Organization bool
}

// Repository is a repository as the last reading of its account saw it; Name is
// without its owner.
type Repository struct {
	Name        string
	ID, Account int64
	Private     bool
}

// Row is a repository whose jobs of one profile the pool runs. The account
// belongs to it: a repository that moves leaves the old one.
type Row struct {
	// Since is when the pool began, and Leaving when the repository began to
	// leave, zero while its new jobs may use the profile.
	Since, Leaving      time.Time
	Profile             string
	Repository, Account int64
}

type pair struct {
	profile             string
	repository, account int64
}

// Next answers the rows the settings and repos ask for now, before being the
// last ones. A pair nobody asks for any more leaves, and stays until its last
// job has run. It is gone at once where no job of it may run: its repository is
// public, elsewhere or not to be seen, or its profile is no more.
func Next(before []Row, set *config.Settings, repos []Repository, now time.Time) []Row {
	private := map[int64]int64{} // the account of each private repository
	for _, r := range repos {
		if r.Private {
			private[r.ID] = r.Account
		}
	}
	wanted := asked(set, private)
	out := make([]Row, 0, len(before)+len(wanted))
	for _, r := range before {
		p := pair{r.Profile, r.Repository, r.Account}
		_, kept := set.Profiles[r.Profile]
		account, seen := private[r.Repository]
		switch {
		case !kept || !seen || account != r.Account:
			continue
		case wanted[p]:
			r.Leaving = time.Time{}
			delete(wanted, p)
		case r.Leaving.IsZero():
			r.Leaving = now
		}
		out = append(out, r)
	}
	for p := range wanted {
		out = append(out, Row{Since: now, Profile: p.profile, Repository: p.repository, Account: p.account})
	}
	slices.SortFunc(out, compare)
	return out
}

// asked answers the pairs set asks for among the private repositories: one the
// settings serve, with a profile that may run its jobs.
func asked(set *config.Settings, private map[int64]int64) map[pair]bool {
	out := map[pair]bool{}
	for id, account := range private {
		if _, ticked := set.Repositories[config.RepositoryKey(id)]; !ticked {
			continue
		}
		for name, p := range set.Profiles {
			if p.Serves(id) {
				out[pair{name, id, account}] = true
			}
		}
	}
	return out
}

func compare(a, b Row) int {
	return cmp.Or(cmp.Compare(a.Account, b.Account), cmp.Compare(a.Repository, b.Repository), cmp.Compare(a.Profile, b.Profile))
}

// Places finds the scope a key names, also one the pool no longer serves.
type Places struct {
	accounts map[int64]Account
	repos    map[int64]Repository
	pool     string
}

// NewPlaces answers the places of accounts and repos for the pool named pool.
func NewPlaces(accounts []Account, repos []Repository, pool string) *Places {
	p := &Places{accounts: map[int64]Account{}, repos: map[int64]Repository{}, pool: pool}
	for _, a := range accounts {
		p.accounts[a.ID] = a
	}
	for _, r := range repos {
		p.repos[r.ID] = r
	}
	return p
}

func repoKey(account, id int64) string {
	return "repo/" + strconv.FormatInt(account, 10) + "/" + strconv.FormatInt(id, 10)
}

func orgKey(id int64, profile string) string {
	return "org/" + strconv.FormatInt(id, 10) + "/" + profile
}

// Scope answers the place key names, with no profile, and false for one the
// readings do not know.
func (p *Places) Scope(key string) (config.Scope, bool) {
	kind, rest, _ := strings.Cut(key, "/")
	number, last, _ := strings.Cut(rest, "/")
	account, err := strconv.ParseInt(number, 10, 64)
	a, ok := p.accounts[account]
	if err != nil || !ok {
		return config.Scope{}, false
	}
	sc := config.Scope{Key: key, Name: a.Name, Owner: a.Name, Account: a.ID, InstallationID: a.Installation}
	if kind == "org" {
		sc.Kind, sc.RunnerGroup = config.ScopeOrg, p.pool+"-"+last
		return sc, a.Organization
	}
	id, err := strconv.ParseInt(last, 10, 64)
	r, ok := p.repos[id]
	sc.Kind, sc.Name, sc.Repository = config.ScopeRepo, a.Name+"/"+r.Name, r.ID
	return sc, kind == "repo" && err == nil && ok && r.Account == a.ID
}

// Scopes answers where rows need scale sets, by key: a repository of a person
// is a place of its own, and an organization has one for each profile, since
// each has a runner group of its own.
func (p *Places) Scopes(rows []Row, set *config.Settings) []config.Scope {
	scopes := map[string]*config.Scope{}
	for _, r := range rows {
		sc := p.of(r, set)
		if had := scopes[sc.Key]; had != nil {
			sc = had
		} else if sc.Key != "" {
			scopes[sc.Key] = sc
		}
		switch {
		case r.Leaving.IsZero() && !sc.Usable(r.Profile):
			sc.Profiles = append(sc.Profiles, r.Profile)
		case !r.Leaving.IsZero() && !slices.Contains(sc.Leaving, r.Profile):
			sc.Leaving = append(sc.Leaving, r.Profile)
		}
	}
	out := make([]config.Scope, 0, len(scopes))
	for _, key := range slices.Sorted(maps.Keys(scopes)) {
		sc := scopes[key]
		// An organization's profile stays for one repository while another
		// leaves it.
		sc.Leaving = slices.DeleteFunc(sc.Leaving, sc.Usable)
		out = append(out, *sc)
	}
	return out
}

// of answers the scope of r with no profile, empty for one the readings do not
// know.
func (p *Places) of(r Row, set *config.Settings) *config.Scope {
	if p.accounts[r.Account].Organization {
		sc, _ := p.Scope(orgKey(r.Account, r.Profile))
		return &sc
	}
	sc, ok := p.Scope(repoKey(r.Account, r.Repository))
	if !ok {
		return &config.Scope{}
	}
	// The variable of a repository that leaves goes with it.
	sc.WriteVariable = true
	if s, ticked := set.Repositories[config.RepositoryKey(r.Repository)]; ticked {
		sc.DefaultProfile, sc.WriteVariable = s.DefaultProfile, s.WriteVariable
	}
	return &sc
}
