package wire

import (
	"time"

	"github.com/cplieger/go/httpwire"
	"github.com/cplieger/manade/internal/config"
)

// Text is a word that a list is narrowed to.
type Text string

// Bytes bounds it.
func (Text) Bytes() (least, most int) { return 1, 256 }

// Texts are the words of a filter that takes several: a row has one of them.
type Texts []Text

// Count bounds how many a filter takes.
func (Texts) Count() (least, most int) { return 1, 100 }

// Flags are the values of a filter that is yes or no.
type Flags []bool

// Count bounds how many a filter takes.
func (Flags) Count() (least, most int) { return 1, 2 }

// Rows is a list with the numbers behind its filters.
type Rows[T any] struct {
	httpwire.List[T]
	httpwire.Counted
}

// Moment is a time as RFC 3339 writes it.
type Moment = time.Time

// RunsQuery is a page of the finished jobs, newest first. What is left out narrows
// nothing.
type RunsQuery struct {
	// EndedFrom and EndedTo are the times that a job has ended between.
	EndedFrom Moment          `json:"ended_from,omitzero"`
	EndedTo   Moment          `json:"ended_to,omitzero"`
	Q         httpwire.Search `json:"q,omitempty"`
	// Account is the person or the organization at GitHub whose repository it is, by name.
	Account    Texts      `json:"account,omitempty"`
	Repository Texts      `json:"repository,omitempty"`
	Profile    Texts      `json:"profile,omitempty"`
	Host       Texts      `json:"host,omitempty"`
	Result     RunResults `json:"result,omitempty"`
	httpwire.Page
	httpwire.AskCounts
}

// RunResults are several, a job having one of them.
type RunResults []RunResult

// Count bounds how many a filter takes.
func (RunResults) Count() (least, most int) { return 1, 5 }

// RunResult is GitHub's verdict on a job.
type RunResult string

// Values are GitHub's three, any other word of it, and none: the job's runner ended
// before GitHub said a word.
func (RunResult) Values() []string {
	return []string{"succeeded", "failed", "cancelled", "other", "unknown"}
}

// Bytes bounds one.
func (RunResult) Bytes() (least, most int) { return 1, 16 }

// RunID is manade's own number of a job, or GitHub's of a workflow run.
type RunID int64

// Range is what a page can hold exactly.
func (RunID) Range() (least, most int64) { return 1, 1<<53 - 1 }

// RunParams names a finished job in a path.
type RunParams struct {
	ID RunID `json:"id"`
}

// RunView is one job that has ended, one attempt of it.
type RunView struct {
	QueuedAt   time.Time `json:"queued_at,omitzero"`
	StartedAt  time.Time `json:"started_at,omitzero"`
	EndedAt    time.Time `json:"ended_at"`
	Repository string    `json:"repository"`
	// Workflow is the workflow's file as GitHub names it, and Event what started it.
	Workflow string `json:"workflow,omitempty"`
	Event    string `json:"event,omitempty"`
	Job      string `json:"job"`
	// Profile is its kind, and Host and Runner where it ran, left out where it never
	// did.
	Profile string `json:"profile"`
	Host    string `json:"host,omitempty"`
	Runner  string `json:"runner,omitempty"`
	// Image is the digest of the image it ran in, as profiles.get has that of today, or the
	// image's own ID where no registry has it. It is left out where its machine did not say.
	Image  string    `json:"image,omitempty"`
	Result RunResult `json:"result"`
	// ResultText is GitHub's own word where result is other.
	ResultText string `json:"result_text,omitempty"`
	// Exit is a code for how its runner ended, such as oom, left out while nobody knows.
	Exit     string `json:"exit,omitempty"`
	ExitCode *int32 `json:"exit_code,omitempty"`
	// WaitReason is a code for what it waited for longest.
	WaitReason string `json:"wait_reason,omitempty"`
	// Used is left out where its machine did not say.
	Used *RunUsage `json:"used,omitempty"`
	// Left is what it left, left out where there is nothing any more.
	Left *RunLeft `json:"left,omitempty"`
	ID   RunID    `json:"id"`
	// WorkflowRun is the number in the address of its page at GitHub.
	WorkflowRun RunID         `json:"workflow_run,omitempty"`
	Waited      config.Millis `json:"waited_ms"`
	Ran         config.Millis `json:"ran_ms"`
}

// RunUsage is what a job used of its machine.
type RunUsage struct {
	Processor config.Amount `json:"processor_ms"`
	// Memory is the most at any moment, 0 where nobody read it.
	Memory config.Amount `json:"memory_bytes"`
}

// RunLeft is the sizes of what a job left: the end of its runner's log, and what GitHub's
// runner wrote about itself, of one whose runner ended badly or ran too long, or of each by
// history.evidence_of_all, which runs.log and runs.diagnostics answer. Blocked
// is how many names its machine refused, which runs.blocked answers.
type RunLeft struct {
	Log         config.Amount `json:"log_bytes"`
	Diagnostics config.Amount `json:"diagnostics_bytes"`
	Blocked     int32         `json:"blocked"`
}

// BlockedNames are names that a machine refused while a job ran there.
type BlockedNames struct {
	// Names are the last twenty, the newest last. Another job of the machine can have
	// asked for one of them. A name with other characters than a host's shows as
	// "(unreadable name)".
	Names []string `json:"names"`
}

// ClearRuns is which finished jobs to delete.
type ClearRuns struct {
	// Before deletes those that ended before it.
	Before Moment `json:"before"`
}

// RunsCleared is how many were deleted.
type RunsCleared struct {
	Runs config.Amount `json:"runs"`
}

// JournalQuery is a page of the journal, newest first.
type JournalQuery struct {
	Q       httpwire.Search `json:"q,omitempty"`
	Action  Texts           `json:"action,omitempty"`
	Subject Texts           `json:"subject,omitempty"`
	By      DoerKinds       `json:"by,omitempty"`
	httpwire.Page
	httpwire.AskCounts
}

// DoerKinds are several, an act being by one of them.
type DoerKinds []DoerKind

// Count bounds how many a filter takes.
func (DoerKinds) Count() (least, most int) { return 1, 10 }

// JournalLine is one act: who did what to what.
type JournalLine struct {
	At    time.Time         `json:"at"`
	Facts map[string]string `json:"facts"`
	By    Doer              `json:"by"`
	// Action is a code, such as settings_saved, and Subject what it was done to.
	Action  string `json:"action"`
	Subject string `json:"subject"`
	// Outcome is done, or asked for an act that could still be refused or fail then, such as
	// those on the backups: backups.state and the lists say what came of it.
	Outcome string `json:"outcome"`
	ID      RunID  `json:"id"`
}

// Doer is who did something.
type Doer struct {
	Kind DoerKind `json:"kind"`
	// Name is what people call them, left out for manade itself.
	Name string `json:"name,omitempty"`
}

// DoerKind is what somebody is who did something.
type DoerKind string

// Values are a person, a program with a key, a machine, and manade itself.
func (DoerKind) Values() []string {
	return []string{"person", "api_key", "host", "pool"}
}

// Bytes bounds one.
func (DoerKind) Bytes() (least, most int) { return 1, 16 }
