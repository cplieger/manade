// Package wire holds what the product API's own calls take and answer.
package wire

import (
	"fmt"
	"io"
	"log/slog"
	"time"

	"github.com/cplieger/go/httpwire"
	"github.com/cplieger/manade/internal/config"
)

// Connection is what somebody gives a key for GitHub beside the key itself.
type Connection struct {
	// Name is what people call it.
	Name ConnectionName `json:"name"`
	// Keep keeps the saved key: only the name changes.
	Keep bool `json:"keep"`
}

// ConnectionName is what people call a key for GitHub.
type ConnectionName string

// Bytes bounds a name.
func (ConnectionName) Bytes() (least, most int) { return 1, 128 }

// ConnectionKey names a key for GitHub for good. Whoever connects it chooses it.
type ConnectionKey string

// Bytes is forgewire's bound for a key.
func (ConnectionKey) Bytes() (least, most int) { return 1, 256 }

// ConnectionKind is what a key for GitHub is.
type ConnectionKind string

// Values are a GitHub App and a personal access token.
func (ConnectionKind) Values() []string { return []string{"app", "token"} }

// GitHubID is GitHub's number of an account or a repository.
type GitHubID int64

// Range is what a page can hold exactly.
func (GitHubID) Range() (least, most int64) { return 1, 1<<53 - 1 }

// ConnectionParams names a key for GitHub in a path.
type ConnectionParams struct {
	Key ConnectionKey `json:"key"`
}

// ConnectionsQuery is a page of the keys for GitHub.
type ConnectionsQuery struct {
	Q httpwire.Search `json:"q,omitempty"`
	httpwire.Page
}

// ConnectionView is a key for GitHub as everybody may see it: never its text.
type ConnectionView struct {
	Key  ConnectionKey  `json:"key"`
	Name string         `json:"name"`
	Kind ConnectionKind `json:"kind"`
	// Version changes with each new text. Removing the key takes it.
	Version string `json:"version"`
	// Problem is a code for what is wrong with the key, or for what kept the last look at
	// what it reaches, left out for one that works. While only a look has failed its
	// accounts are served on.
	Problem string `json:"problem,omitempty"`
	// Accounts are those it serves, and AlsoReaches those it reaches too, which
	// another key serves.
	Accounts    []ConnectionAccount `json:"accounts"`
	AlsoReaches []ReachedAccount    `json:"also_reaches"`
	// Reading is the last time somebody asked for what it reaches, left out where
	// nobody has since manade started.
	Reading *Reading `json:"reading,omitempty"`
}

// ConnectionAccount is a person or an organization at GitHub that a key serves.
type ConnectionAccount struct {
	// ReadAt is when its repositories were last read whole, left out before that.
	ReadAt time.Time `json:"read_at,omitzero"`
	Name   string    `json:"name"`
	// Problem is a code that says why it could not be read last, left out where it could.
	Problem string `json:"problem,omitempty"`
	// Missing are the rights that the App lacks there, as GitHub writes them, such as
	// administration:write, left out where it has all and for a token. Without
	// actions_variables:write no repository there can have its variable kept.
	Missing      []string `json:"missing,omitempty"`
	ID           GitHubID `json:"id"`
	Organization bool     `json:"organization"`
}

// ReachedAccount is a person or an organization that a key reaches and another serves.
type ReachedAccount struct {
	Name string `json:"name"`
	// Problem is a code that says why the key cannot read it now, left out where it can.
	Problem string `json:"problem,omitempty"`
	// Missing are the rights that the App lacks there, as for an account it serves.
	Missing []string `json:"missing,omitempty"`
	// Connection is the key that serves it, left out where that one was removed and the
	// accounts are not read again yet.
	Connection   ConnectionKey `json:"connection,omitempty"`
	ID           GitHubID      `json:"id"`
	Organization bool          `json:"organization"`
}

// Reading is an act that goes on after its answer.
type Reading struct {
	AskedAt time.Time `json:"asked_at"`
	// EndedAt is left out while it runs.
	EndedAt time.Time `json:"ended_at,omitzero"`
}

// TakeAccount names an account for a key to serve.
type TakeAccount struct {
	Account GitHubID `json:"account"`
}

// NewApp asks for GitHub's form that makes an App.
type NewApp struct {
	// Organization is the one at GitHub that is to own the App and that it then serves,
	// left out for the account that the browser is signed in to there.
	Organization GitHubLogin `json:"organization,omitempty"`
	// RunnerGroups asks for the rights to serve an organization with a paid plan by runner
	// groups: the App then manages its runners, and nothing in the repositories themselves.
	RunnerGroups bool `json:"runner_groups,omitempty"`
	// Name is what the App is called at GitHub, where no two Apps have the same name, left
	// out for one that manade makes up. It can be changed in GitHub's form.
	Name AppName `json:"name,omitempty"`
	// ReturnTo is the address that GitHub sends the browser to, with the code and the
	// state behind it: a page over HTTPS at the name or address that manade was called at.
	ReturnTo string `json:"return_to"`
}

// GitHubLogin is an account's name at GitHub.
type GitHubLogin string

// Bytes is GitHub's bound for a login.
func (GitHubLogin) Bytes() (least, most int) { return 1, 39 }

// AppName is the name of an App at GitHub.
type AppName string

// Bytes is GitHub's bound for an App's name.
func (AppName) Bytes() (least, most int) { return 1, 34 }

// AppForm is what a browser sends to GitHub: a POST of a form to url, with manifest in its
// field "manifest".
type AppForm struct {
	// EndsAt is when neither the form nor the code from it counts any more.
	EndsAt   time.Time `json:"ends_at"`
	URL      string    `json:"url"`
	Manifest string    `json:"manifest"`
	// State comes back beside the code.
	State string `json:"state"`
}

// FinishApp is what GitHub has put behind return_to.
type FinishApp struct {
	State AppState `json:"state"`
	Code  AppCode  `json:"code"`
}

// AppState is the state of an open form.
type AppState string

// Bytes bounds a state.
func (AppState) Bytes() (least, most int) { return 1, 128 }

// AppCode stands for an App's key until it is turned in.
type AppCode string

// Bytes bounds a code.
func (AppCode) Bytes() (least, most int) { return 1, 256 }

// LogValue keeps a code out of the log.
func (AppCode) LogValue() slog.Value { return slog.StringValue("[redacted]") }

// Format keeps a code out of every text.
func (AppCode) Format(f fmt.State, _ rune) { _, _ = io.WriteString(f, "[redacted]") }

// AppMade is a new App whose key manade has.
type AppMade struct {
	Connection ConnectionView `json:"connection"`
	// InstallURL is GitHub's page on which its owner says what the App may reach. Until
	// somebody has done that it serves nobody.
	InstallURL string `json:"install_url"`
}

// PlaceName is a repository or an organization at GitHub, by its number:
// repository:<number> or organization:<number>.
type PlaceName string

// Bytes bounds one.
func (PlaceName) Bytes() (least, most int) { return 12, 64 }

// TakenKind is what has a name at GitHub.
type TakenKind string

// Values are a scale set, and an organization's runner group.
func (TakenKind) Values() []string { return []string{"scale_set", "runner_group"} }

// TakenOver is how many scale sets and runner groups manade works with from now on.
type TakenOver struct {
	Count config.Amount `json:"count"`
}

// TakeOver names a scale set or a runner group at GitHub that manade did not make, as the
// condition name_taken of status.get does.
type TakeOver struct {
	Place   PlaceName   `json:"place"`
	Profile ProfileName `json:"profile"`
	// Kind and Number are together the thing: scale sets and runner groups are numbered
	// apart.
	Kind   TakenKind `json:"kind"`
	Number GitHubID  `json:"number"`
}
