package wire

import (
	"time"

	"github.com/cplieger/go/httpwire"
)

// JobParams names a job in a path.
type JobParams struct {
	ID RunID `json:"id"`
}

// JobsQuery is a page of the jobs that run or wait. What is left out narrows nothing.
type JobsQuery struct {
	Q httpwire.Search `json:"q,omitempty"`
	// Account is the person or the organization at GitHub whose repository it is, by name.
	Account    Texts     `json:"account,omitempty"`
	Repository Texts     `json:"repository,omitempty"`
	Profile    Texts     `json:"profile,omitempty"`
	Host       Texts     `json:"host,omitempty"`
	State      JobStates `json:"state,omitempty"`
	httpwire.Page
	httpwire.AskOffers
	httpwire.AskCounts
}

// JobStates are several, a job having one of them.
type JobStates []JobState

// Count bounds how many a filter takes.
func (JobStates) Count() (least, most int) { return 1, 3 }

// JobState is how far a job is.
type JobState string

// The states.
const (
	JobQueued  JobState = "queued"
	JobRunning JobState = "running"
	JobEnding  JobState = "ending"
)

// Values are waiting for a runner, running, and being ended by manade.
func (JobState) Values() []string {
	return []string{string(JobQueued), string(JobRunning), string(JobEnding)}
}

// Bytes bounds one.
func (JobState) Bytes() (least, most int) { return 1, 16 }

// JobView is a job that runs or waits.
type JobView struct {
	QueuedAt  time.Time `json:"queued_at,omitzero"`
	StartedAt time.Time `json:"started_at,omitzero"`
	State     JobState  `json:"state"`
	// Repository, Job and WorkflowRun are left out for a moment where GitHub has given
	// the job to manade and not yet said which one it is.
	Repository string `json:"repository,omitempty"`
	Job        string `json:"job,omitempty"`
	Workflow   string `json:"workflow,omitempty"`
	Event      string `json:"event,omitempty"`
	// Profile is its kind, left out beside no_profile.
	Profile string `json:"profile,omitempty"`
	Host    string `json:"host,omitempty"`
	Runner  string `json:"runner,omitempty"`
	// Waits is why it waits, left out for one that does not.
	Waits *JobWait `json:"waits,omitempty"`
	// ID is what the other calls name it by, left out until GitHub has given the job to
	// manade.
	ID RunID `json:"id,omitempty"`
	// WorkflowRun is the number in the address of its page at GitHub.
	WorkflowRun RunID                      `json:"workflow_run,omitempty"`
	Offers      httpwire.Offers[JobOffers] `json:"offers,omitzero"`
}

// JobOffers is what can be done with a job.
type JobOffers struct {
	Cancel httpwire.Offer[httpwire.None] `offer:"jobs.cancel"`
}

// JobWait is why a job waits.
type JobWait struct {
	Reason WaitReason `json:"reason"`
	// Detail is a code for the cause of a reason that has several.
	Detail string `json:"detail,omitempty"`
	// HeldBy is the other pool that has the place at GitHub, by the name GitHub gives it.
	HeldBy string `json:"held_by,omitempty"`
	// Labels are the words that it has after runs-on, beside no_profile. A job here has
	// one, the name of its kind.
	Labels []string `json:"labels,omitempty"`
	// Hosts are the machines of its kind, each with its own reason, where that is what
	// it waits for.
	Hosts []HostWait `json:"hosts,omitempty"`
	// Runners and Limit are how many of its kind there are and may be, beside
	// profile_limit.
	Runners int32 `json:"runners,omitempty"`
	Limit   int32 `json:"limit,omitempty"`
}

// HostWait is why one machine does not take a job that waits.
type HostWait struct {
	Host   string         `json:"host"`
	Reason HostWaitReason `json:"reason"`
	Detail string         `json:"detail,omitempty"`
	// Runners and Limit are how many it has and may have, beside full. Limit is left out
	// where only its room counts.
	Runners int32 `json:"runners,omitempty"`
	Limit   int32 `json:"limit,omitempty"`
}

// WaitReason is what a job waits for, a code.
type WaitReason string

// Values are the reasons, nearest to running first. The last two are of a job that no kind
// takes: the one it asks for may not serve its repository, or none has its words. A runner
// that is not manade's can still take such a job.
func (WaitReason) Values() []string {
	return []string{
		"starting", "awaiting_assignment", "unassignable", "scope_not_served", "profile_limit", "held_for_older",
		"waiting_for_slot", "image_pulling", waitsForCheck, "host_not_ready", "no_host_serving", "too_large", otherArchitecture, "profile_refuses", "no_profile",
	}
}

// otherArchitecture is the reason of a machine whose processor is not the one that the kind
// of job names, and of a job that has only such machines.
const otherArchitecture = "other_architecture"

// HostWaitReason is why a machine does not take a job, a code.
type HostWaitReason string

// Values are the reasons, the first that holds.
func (HostWaitReason) Values() []string {
	return []string{otherArchitecture, "too_small", "disconnected", "draining", "settings_not_applied", waitsForCheck, "unproved", "not_ready", "image_pulling", "held", "full"}
}
