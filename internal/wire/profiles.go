package wire

import (
	"time"

	"github.com/cplieger/go/httpwire"
	"github.com/cplieger/manade/internal/config"
)

// ProfileName names a kind of job, the word that a job has after runs-on.
type ProfileName string

// Bytes keeps a runner's name, which begins with it, within GitHub's limit.
func (ProfileName) Bytes() (least, most int) { return 1, 32 }

// ProfileParams names a kind of job in a path.
type ProfileParams struct {
	Name ProfileName `json:"name"`
}

// ProfilesQuery is a page of the kinds of job.
type ProfilesQuery struct {
	Q httpwire.Search `json:"q,omitempty"`
	httpwire.Page
	httpwire.AskOffers
}

// NewProfile is a kind of job to add.
type NewProfile struct {
	// Value is left out for the usual settings.
	Value *config.Profile `json:"value,omitempty"`
	Name  ProfileName     `json:"name"`
}

// SaveProfile is the settings of a kind of job as somebody saves them.
type SaveProfile struct {
	Value config.Profile `json:"value"`
}

// ProfileView is a kind of job: its settings, and how it is.
type ProfileView struct {
	State ProfileState `json:"state"`
	Name  ProfileName  `json:"name"`
	// Tag is for the next save, or for taking it away.
	Tag   string         `json:"tag"`
	Value config.Profile `json:"value"`
	// Invalid are the fields of value that this version cannot read. They have their
	// usual value here, and the kind runs nowhere until somebody saves it.
	Invalid []string `json:"invalid,omitempty"`
	// Running says that the pool works by these settings already.
	Running bool                           `json:"running"`
	Offers  httpwire.Offers[ProfileOffers] `json:"offers,omitzero"`
}

// ProfileOffers is what can be done with a kind of job.
type ProfileOffers struct {
	Pull   httpwire.Offer[httpwire.None] `offer:"profiles.pull"`
	Delete httpwire.Offer[httpwire.None] `offer:"profiles.delete"`
}

// ProfileState is how a kind of job is now.
type ProfileState struct {
	// ReadyOn are the machines that can start a job of it, those that are full too.
	ReadyOn []string `json:"ready_on"`
	// Serves are the repositories whose jobs may use it, and Leaving those whose last
	// jobs still do.
	Serves  []RepositoryName `json:"serves"`
	Leaving []RepositoryName `json:"leaving"`
	// Images is its image on each machine that it runs on and that is connected.
	Images []ProfileImage `json:"images"`
	// PullAskedAt is when somebody asked for a newer image last. That has ended on a
	// machine whose checked_at or failed_at is later.
	PullAskedAt time.Time `json:"pull_asked_at,omitzero"`
	// Stopped is why it runs nowhere until its settings are repaired.
	Stopped []ProfileFault `json:"stopped,omitempty"`
}

// ProfileImage is the image of a kind of job on one machine.
type ProfileImage struct {
	// CheckedAt is when the machine last found it to be the newest, and FailedAt when a
	// look for a newer one last failed, with a code for why in Failure.
	CheckedAt time.Time `json:"checked_at,omitzero"`
	FailedAt  time.Time `json:"failed_at,omitzero"`
	Failure   string    `json:"failure,omitempty"`
	Host      string    `json:"host"`
	Image     string    `json:"image"`
	// Digest is of the one that jobs get now, left out while there is none.
	Digest string `json:"digest,omitempty"`
	// Runner is the version of GitHub's runner in that image, left out where the image does
	// not say it.
	Runner string `json:"runner,omitempty"`
	// Reason is a code for why the machine can start no job of the kind now, and Detail
	// says it in the machine's own words, both left out where it can.
	Reason string `json:"reason,omitempty"`
	Detail string `json:"detail,omitempty"`
	Ready  bool   `json:"ready"`
}

// RepositoryName is a repository by GitHub's number and by its name, which is left out
// where no key reaches it any more.
type RepositoryName struct {
	Name string   `json:"name,omitempty"`
	ID   GitHubID `json:"id"`
}

// ProfileFault is what a rule has against a field of the settings.
type ProfileFault struct {
	Path string `json:"path"`
	Code string `json:"code"`
}
