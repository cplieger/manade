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
	// Groups is whether an organization is served by runner groups, "" for a person.
	Groups GroupUse
}

// GroupUse is whether manade serves an organization by a runner group for each profile, which
// needs a paid plan and a key that manages runners alone. Without one of them each
// repository is a place of its own, as those of a person are.
type GroupUse string

// The answers.
const (
	// GroupsUsed is served by groups.
	GroupsUsed GroupUse = "used"
	// GroupsNoRight is a paid plan with a key that may not manage the organization's
	// runners.
	GroupsNoRight GroupUse = "key_lacks_right"
	// GroupsNotInPlan is a free plan: GitHub gives its groups no jobs.
	GroupsNotInPlan GroupUse = "not_in_plan"
	// GroupsUnknown is a key that may not read the plan.
	GroupsUnknown GroupUse = "plan_unknown"
)

// Repository is a repository as the last reading of its account saw it; Name is
// without its owner.
type Repository struct {
	Name        string
	ID, Account int64
	Private     bool
	// Archived is one that GitHub lets nobody change, and that starts no jobs.
	Archived bool
}

// Row is a repository whose jobs of one profile the pool runs. The account
// belongs to it: a repository that moves leaves the old one.
type Row struct {
	// Leaving is when the repository began to leave, zero while its new jobs
	// may use the profile. Out is since when none of its jobs runs any more and
	// GitHub has to take it out, zero before.
	Leaving, Out        time.Time
	Profile             string
	Repository, Account int64
}

type pair struct {
	profile             string
	repository, account int64
}

// Next answers the rows the settings and repos ask for now, before being the
// last ones. A pair nobody asks for any more leaves, and is out once its last job
// has run. It is out at once where no job of it may run: its repository is public,
// archived, elsewhere or not to be seen, or its profile is no more. The pool says when a row
// can go.
func Next(before []Row, set *config.Settings, repos []Repository, now time.Time) []Row {
	private := map[int64]int64{} // the account of each private repository in use
	for _, r := range repos {
		if r.Private && !r.Archived {
			private[r.ID] = r.Account
		}
	}
	wanted := asked(set, private)
	out := make([]Row, 0, len(before)+len(wanted))
	for _, r := range before {
		p := pair{r.Profile, r.Repository, r.Account}
		_, kept := set.Profiles[r.Profile]
		account, seen := private[r.Repository]
		if wanted[p] {
			r.Leaving, r.Out = time.Time{}, time.Time{}
			delete(wanted, p)
			out = append(out, r)
			continue
		}
		if r.Leaving.IsZero() {
			r.Leaving = now
		}
		if r.Out.IsZero() && (!kept || !seen || account != r.Account) {
			r.Out = now
		}
		out = append(out, r)
	}
	for p := range wanted {
		out = append(out, Row{Profile: p.profile, Repository: p.repository, Account: p.account})
	}
	slices.SortFunc(out, compare)
	return out
}

// asked answers the pairs set asks for among the private repositories in use: one the
// settings serve, with a profile that may run its jobs.
func asked(set *config.Settings, private map[int64]int64) map[pair]bool {
	out := map[pair]bool{}
	for id, account := range private {
		if _, ticked := set.Serving(id, account); !ticked {
			continue
		}
		for name, p := range set.Profiles {
			if p.Serves(id, account) {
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
		if !r.Archived { // GitHub lets nobody take anything away there, and nothing runs
			p.repos[r.ID] = r
		}
	}
	return p
}

// RepoKey is the key of repository id of account.
func RepoKey(account, id int64) string {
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
	if err != nil {
		return config.Scope{}, false
	}
	if kind == "org" {
		a, ok := p.accounts[account]
		sc := config.Scope{Place: place(key, &a), RunnerGroup: p.pool + "-" + last}
		sc.Kind = config.ScopeOrg
		return sc, ok && a.Organization // also of one that groups served before
	}
	id, err := strconv.ParseInt(last, 10, 64)
	repo, ok := p.repo(account, id)
	return config.Scope{Place: repo}, kind == "repo" && err == nil && ok
}

func place(key string, a *Account) config.Place {
	return config.Place{Key: key, Name: a.Name, Owner: a.Name, Account: a.ID, InstallationID: a.Installation}
}

// repo answers repository id of account, and false for one the readings do not
// know there.
func (p *Places) repo(account, id int64) (config.Place, bool) {
	a, known := p.accounts[account]
	r, ok := p.repos[id]
	at := place(RepoKey(account, id), &a)
	at.Kind, at.Name, at.Repository = config.ScopeRepo, a.Name+"/"+r.Name, id
	return at, known && ok && r.Account == account
}

// Serve answers rows as the pool reads them, those that are out left out, each by
// key: the repositories, and
// the scopes their jobs run at. A repository is a scope of its own, and an organization
// that is served by groups has one for each profile, since each has a runner group.
func (p *Places) Serve(rows []Row, set *config.Settings) ([]config.Scope, []config.Repo) {
	scopes, repos := map[string]*config.Scope{}, map[string]*config.Repo{}
	for _, r := range rows {
		at, ok := p.repo(r.Account, r.Repository)
		if !ok || !r.Out.IsZero() {
			continue
		}
		repo := repos[at.Key]
		if repo == nil {
			repo = repoOf(&at, set)
			repos[at.Key] = repo
		}
		if r.Leaving.IsZero() {
			repo.Profiles = append(repo.Profiles, r.Profile)
		} else {
			repo.Leaving = append(repo.Leaving, r.Profile)
		}
		key := at.Key
		if p.accounts[r.Account].Groups == GroupsUsed {
			key = orgKey(r.Account, r.Profile)
		}
		scope := scopes[key]
		if scope == nil {
			sc, _ := p.Scope(key)
			scope = &sc
			scopes[key] = scope
		}
		scope.Profiles, scope.Repos = with(scope.Profiles, r.Profile), with(scope.Repos, at.Key)
	}
	return sorted(scopes), sorted(repos)
}

// Out is a repository that GitHub has to take out of a profile, with the key of the
// scope its jobs of that ran at.
type Out struct {
	Profile, Scope      string
	Repository, Account int64
}

// Out answers the rows that are out.
func (p *Places) Out(rows []Row) []Out {
	var out []Out
	for _, r := range rows {
		if r.Out.IsZero() {
			continue
		}
		o := Out{Profile: r.Profile, Scope: RepoKey(r.Account, r.Repository), Repository: r.Repository, Account: r.Account}
		if p.accounts[r.Account].Groups == GroupsUsed {
			o.Scope = orgKey(r.Account, r.Profile)
		}
		out = append(out, o)
	}
	return out
}

// repoOf is the repository at at with what the settings say of its variable,
// which goes with a repository that leaves.
func repoOf(at *config.Place, set *config.Settings) *config.Repo {
	s, ticked := set.Serving(at.Repository, at.Account)
	return &config.Repo{Place: *at, DefaultProfile: s.DefaultProfile, WriteVariable: s.WriteVariable || !ticked}
}

func with(list []string, one string) []string {
	if slices.Contains(list, one) {
		return list
	}
	return append(list, one)
}

func sorted[T any](m map[string]*T) []T {
	out := make([]T, 0, len(m))
	for _, key := range slices.Sorted(maps.Keys(m)) {
		out = append(out, *m[key])
	}
	return out
}
