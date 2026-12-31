package wire

import "github.com/cplieger/go/httpwire"

// GitHubAccountParams names an account at GitHub in a path.
type GitHubAccountParams struct {
	ID GitHubID `json:"id"`
}

// GitHubAccountsQuery is a page of the accounts.
type GitHubAccountsQuery struct {
	Q httpwire.Search `json:"q,omitempty"`
	httpwire.Page
}

// GitHubAccountSettings are what a person sets of an account.
type GitHubAccountSettings struct {
	// DefaultProfile is the kind of job that the runner variable of each repository names,
	// for the jobs that name none themselves. It is empty where all_repositories is false.
	DefaultProfile string `json:"default_profile"`
	// AllRepositories has manade run the jobs of every private repository of the account,
	// those to come too. Where it is false, repositories.save says which ones.
	AllRepositories bool `json:"all_repositories"`
	// WriteVariable has manade keep that variable at GitHub.
	WriteVariable bool `json:"write_variable"`
}

// SaveGitHubAccount is an account's settings as somebody saves them.
type SaveGitHubAccount struct {
	Value GitHubAccountSettings `json:"value"`
}

// GitHubAccountView is a person or an organization at GitHub: its settings, and how it is.
type GitHubAccountView struct {
	// Name is left out where no key has ever reached it.
	Name string `json:"name,omitempty"`
	// Tag is for the next save.
	Tag string `json:"tag"`
	// Connection is the key for GitHub that serves it, left out where none does.
	Connection ConnectionKey `json:"connection,omitempty"`
	// RunnerGroups says how manade serves an organization, left out for a person and
	// before the first reading.
	RunnerGroups RunnerGroups          `json:"runner_groups,omitempty"`
	Value        GitHubAccountSettings `json:"value"`
	// Invalid are the fields of value that this version cannot read.
	Invalid      []string `json:"invalid,omitempty"`
	ID           GitHubID `json:"id"`
	Organization bool     `json:"organization"`
	// Private is how many private repositories of it the key reaches, without the archived
	// ones, and Served how many of those manade serves.
	Private int32 `json:"private"`
	Served  int32 `json:"served"`
	// Running says that the pool works by these settings already.
	Running bool `json:"running"`
}

// RunnerGroups is whether runner groups at GitHub serve an organization.
type RunnerGroups string

// Values are a group for each kind of job, with a key that needs no right to the
// repositories' administration; a paid plan whose key lacks the right
// organization_self_hosted_runners:write for that; a free plan, whose groups get no jobs; and
// a key that may not read the plan. In all but the first each repository is served by itself.
func (RunnerGroups) Values() []string {
	return []string{"used", "key_lacks_right", "not_in_plan", "plan_unknown"}
}
