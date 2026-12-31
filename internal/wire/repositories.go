package wire

import (
	"time"

	"github.com/cplieger/go/httpwire"
)

// RepositoryParams names a repository in a path.
type RepositoryParams struct {
	ID GitHubID `json:"id"`
}

// RepositoriesQuery is a page of the repositories.
type RepositoriesQuery struct {
	Q httpwire.Search `json:"q,omitempty"`
	// Account is the person or the organization at GitHub whose it is, by name.
	Account Texts `json:"account,omitempty"`
	// Served are those that the settings have manade serve, by themselves or by their
	// account, or those that they do not. One of the first that is public, archived or out
	// of reach is among them too, though its jobs do not run here.
	Served Flags `json:"served,omitempty"`
	httpwire.Page
	httpwire.AskOffers
	httpwire.AskCounts
}

// RepositorySettings are what a person sets of a repository.
type RepositorySettings struct {
	// DefaultProfile is the kind of job that its runner variable names, for the jobs
	// that name none themselves. It is empty for one that is not served.
	DefaultProfile string `json:"default_profile"`
	// Served has manade run its jobs.
	Served bool `json:"served"`
	// WriteVariable has manade keep that variable at GitHub.
	WriteVariable bool `json:"write_variable"`
}

// SaveRepository is a repository's settings as somebody saves them.
type SaveRepository struct {
	Value RepositorySettings `json:"value"`
}

// SaveRepositories are the settings of several repositories, saved together or not at all.
type SaveRepositories struct {
	Items RepositoryItems `json:"items"`
}

// SaveManyQuery asks for what can be done with each row of the answer too.
type SaveManyQuery struct{ httpwire.AskOffers }

// RepositoryItems are they, each repository once.
type RepositoryItems []RepositoryItem

// Count bounds how many one save takes.
func (RepositoryItems) Count() (least, most int) { return 1, 500 }

// RepositoryItem is one of them.
type RepositoryItem struct {
	ID GitHubID `json:"id"`
	// Tag is the one it was read with.
	Tag   string             `json:"tag"`
	Value RepositorySettings `json:"value"`
}

// SavedRepositories are they as they are after the save, in the order they were sent.
type SavedRepositories struct {
	Items []RepositoryView `json:"items"`
}

// RepositoryView is a repository: its settings, and how it is.
type RepositoryView struct {
	State RepositoryState `json:"state"`
	// Name is "owner/name", left out where no key reaches it any more.
	Name string `json:"name,omitempty"`
	// Account is the person or the organization at GitHub whose it is, by the first half of
	// that name, and AccountID its number, both left out with it.
	Account   string   `json:"account,omitempty"`
	AccountID GitHubID `json:"account_id,omitempty"`
	// Tag is for the next save.
	Tag   string             `json:"tag"`
	Value RepositorySettings `json:"value"`
	// Invalid are the fields of value that this version cannot read.
	Invalid []string `json:"invalid,omitempty"`
	ID      GitHubID `json:"id"`
	// ByAccount says that manade serves this one because it serves every private repository
	// of the account (accounts.save), whatever served says.
	ByAccount bool `json:"by_account"`
	// Reached says that a key for GitHub reaches it. Private is false for one that is
	// not, whose jobs never run here.
	Reached bool `json:"reached"`
	Private bool `json:"private"`
	// Archived is one at GitHub that starts no jobs, so it is not served either.
	Archived bool `json:"archived"`
	// Running says that the pool works by these settings already.
	Running bool                              `json:"running"`
	Offers  httpwire.Offers[RepositoryOffers] `json:"offers,omitzero"`
}

// RepositoryOffers is what can be done with a repository.
type RepositoryOffers struct {
	StopNow httpwire.Offer[httpwire.None] `offer:"repositories.stop_now"`
}

// RepositoryState is how a repository is now.
type RepositoryState struct {
	// ReadAt is when its waiting jobs were last read, left out before that.
	ReadAt time.Time `json:"read_at,omitzero"`
	// Variable is its runner variable at GitHub, left out where manade does not keep it.
	Variable *Variable `json:"variable,omitempty"`
	// Profiles are the kinds of job that its jobs may use, and Leaving those whose last
	// jobs of it still run.
	Profiles []string  `json:"profiles"`
	Leaving  []Leaving `json:"leaving"`
}

// Leaving is a kind of job that a repository leaves.
type Leaving struct {
	Since   time.Time `json:"since"`
	Profile string    `json:"profile"`
	// Jobs are those of it that wait or run, and Running those that repositories.stop_now
	// ends.
	Jobs    int32 `json:"jobs"`
	Running int32 `json:"running"`
	// Ended says that they are all through, and GitHub takes the repository out.
	Ended bool `json:"ended"`
}

// Variable is a repository's runner variable at GitHub.
type Variable struct {
	Name string `json:"name"`
	// Value is what GitHub had at the last look, left out where it has none.
	Value string        `json:"value,omitempty"`
	State VariableState `json:"state"`
}

// VariableState is whether a runner variable is as it should be.
type VariableState string

// Values are not looked at yet, as it should be, set by hand, set by hand to a kind of
// job that the repository may not use, not allowed to the key, and failed.
func (VariableState) Values() []string {
	return []string{"pending", "set", "hand_set", "names_no_profile", "forbidden", "failed"}
}
