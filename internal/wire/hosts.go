package wire

import (
	"net/netip"
	"time"

	"github.com/cplieger/go/httpwire"
	"github.com/cplieger/manade/internal/config"
)

// HostName names a machine: small letters, digits and "-".
type HostName string

// Bytes is a DNS label's.
func (HostName) Bytes() (least, most int) { return 1, 63 }

// HostParams names a machine in a path.
type HostParams struct {
	Name HostName `json:"name"`
}

// HostsQuery is a page of the machines.
type HostsQuery struct {
	Q httpwire.Search `json:"q,omitempty"`
	httpwire.Page
	httpwire.AskOffers
}

// HostSettings are what a person sets of a machine.
type HostSettings struct {
	// Room is the most that all jobs on it get together, left out for all that it
	// reports.
	Room *config.Room `json:"room,omitempty"`
	// Network is what its jobs reach.
	Network config.Network `json:"network"`
}

// NewHost is a machine to add.
type NewHost struct {
	// Value is left out for the usual settings.
	Value *HostSettings `json:"value,omitempty"`
	Name  HostName      `json:"name"`
}

// SaveHost is a machine's settings as somebody saves them.
type SaveHost struct {
	Value HostSettings `json:"value"`
}

// HostView is a machine: its settings, and how it is.
type HostView struct {
	State HostState `json:"state"`
	Name  HostName  `json:"name"`
	// Tag is for the next save, or for taking it away.
	Tag   string       `json:"tag"`
	Value HostSettings `json:"value"`
	// Invalid are the fields of value that this version cannot read. They have their
	// usual value here, and the machine takes no job until somebody saves it.
	Invalid []string `json:"invalid,omitempty"`
	// Accepting is false while it is paused.
	Accepting bool `json:"accepting"`
	// Running says that the pool works by these settings already.
	Running bool `json:"running"`
	// Limits are what its own start file lets its settings give the jobs, left out until
	// it has said so. A save beyond them is refused.
	Limits *HostLimits                 `json:"limits,omitempty"`
	Offers httpwire.Offers[HostOffers] `json:"offers,omitzero"`
}

// HostLimits are the lines in a machine's start file that no setting goes beyond.
type HostLimits struct {
	// Private are the private addresses, and the IPv6 ones, that jobs may be let to, and
	// Blocked those that no job reaches.
	Private []netip.Prefix `json:"private"`
	Blocked []netip.Prefix `json:"blocked"`
	// Internet and IPv6 may be given to jobs, and Open is a network without rules.
	Internet bool `json:"internet"`
	IPv6     bool `json:"ipv6"`
	Open     bool `json:"open"`
}

// HostOffers is what can be done with a machine.
type HostOffers struct {
	Pause      httpwire.Offer[httpwire.None] `offer:"hosts.pause"`
	Resume     httpwire.Offer[httpwire.None] `offer:"hosts.resume"`
	Test       httpwire.Offer[httpwire.None] `offer:"hosts.test"`
	ApplyNow   httpwire.Offer[httpwire.None] `offer:"hosts.apply_now"`
	CancelJoin httpwire.Offer[httpwire.None] `offer:"hosts.cancel_join"`
	Delete     httpwire.Offer[httpwire.None] `offer:"hosts.delete"`
}

// waitsForCheck is the reason of a machine whose check runs, and of a job that waits for
// it.
const waitsForCheck = "proving"

// HostCondition is whether a machine takes jobs.
type HostCondition string

// Values are ready, and the reasons why it takes none, the first that holds.
func (HostCondition) Values() []string {
	return []string{"ready", "disconnected", "draining", "settings_not_applied", waitsForCheck, "unproved", "not_ready"}
}

// HostState is how a machine is now.
type HostState struct {
	// JoinedAt is when it joined with a code, left out for one on the control plane's
	// own computer, and JoinEndsAt when a code ends that waits for it.
	JoinedAt   time.Time `json:"joined_at,omitzero"`
	JoinEndsAt time.Time `json:"join_ends_at,omitzero"`
	// ProvedAt is when the last test of what its jobs can reach passed, left out
	// where none holds, and TestingUntil when one that runs ends at the latest.
	ProvedAt     time.Time `json:"proved_at,omitzero"`
	TestingUntil time.Time `json:"testing_until,omitzero"`
	// TestAskedAt is when somebody asked for a test last, and TestEndedAt when that one
	// ended, left out while it goes on. is and detail say how.
	TestAskedAt time.Time `json:"test_asked_at,omitzero"`
	TestEndedAt time.Time `json:"test_ended_at,omitzero"`
	// Since is when it came to be so.
	Since time.Time `json:"since,omitzero"`
	// Capacity is what its jobs can have together, left out until it has said so, and
	// Reserved what those that are there have.
	Capacity *Resources    `json:"capacity,omitempty"`
	Reserved Resources     `json:"reserved"`
	Is       HostCondition `json:"is"`
	// Detail is a code for the cause of a reason that has several.
	Detail  string `json:"detail,omitempty"`
	Version string `json:"version,omitempty"`
	// Architecture is its processor, such as amd64, left out until it has said so.
	Architecture string `json:"architecture,omitempty"`
	// Profiles are the kinds of job that name it.
	Profiles []string `json:"profiles"`
	// NotPassed are the checks that did not pass, beside check_not_passed.
	NotPassed []HostCheck `json:"not_passed,omitempty"`
	// Refused is what it has against its settings, in its own words.
	Refused []HostRefusal `json:"refused,omitempty"`
	// Jobs are those that run, and Waiting the runners that wait for one.
	Jobs    int32 `json:"jobs"`
	Waiting int32 `json:"waiting"`
	// WaitedFor are the jobs whose end a change of its settings waits for.
	WaitedFor int32 `json:"waited_for"`
	Connected bool  `json:"connected"`
}

// HostCheck is a check of what a machine's jobs can reach, by its name.
type HostCheck struct {
	Name   string `json:"name"`
	Target string `json:"target"`
	// Leg is where it looks from: job, a job itself, or output, the machine.
	Leg string `json:"leg"`
	// Reason is what happened instead, in the machine's own words.
	Reason string `json:"reason"`
}

// HostRefusal is one thing a machine has against its settings.
type HostRefusal struct {
	Path string `json:"path"`
	// Reason is the code of a rule, or a sentence about what the machine lacks.
	Reason string `json:"reason"`
}

// Resources are a share of a machine. Disk is 0 where nobody counts it.
type Resources struct {
	MilliCPUs config.Amount `json:"milli_cpus"`
	Memory    config.Amount `json:"memory_bytes"`
	Disk      config.Amount `json:"disk_bytes"`
}

// JoinCode lets one machine join, once.
type JoinCode struct {
	EndsAt time.Time `json:"ends_at"`
	// Code is what the machine is started with, shown in this answer alone.
	Code string `json:"code"`
}

// HostEventsQuery is a page of what happened to a machine, newest first.
type HostEventsQuery struct {
	Kind HostEventKinds `json:"kind,omitempty"`
	httpwire.Page
	httpwire.AskCounts
}

// HostEventKinds are several, an event being of one of them.
type HostEventKinds []HostEventKind

// Count bounds how many a filter takes.
func (HostEventKinds) Count() (least, most int) { return 1, 10 }

// HostEventKind is what can happen to a machine.
type HostEventKind string

// Values are: it takes jobs or not from then on; its container has started anew; it loaded
// the rules of its network again, or other ones; it has another image for a kind of job; its
// test of what jobs can reach has another result than the one before.
func (HostEventKind) Values() []string {
	return []string{"state", "restarted", "network_restored", "network_changed", "image_changed", "tested"}
}

// Bytes bounds one.
func (HostEventKind) Bytes() (least, most int) { return 1, 32 }

// HostEvent is something that happened to a machine.
type HostEvent struct {
	At time.Time `json:"at"`
	// Passed is there for the kind tested alone.
	Passed *bool         `json:"passed,omitempty"`
	Kind   HostEventKind `json:"kind"`
	// Is is how the machine was from then on, for the kind state. It is left out where
	// nobody looked, as while manade was stopped.
	Is HostCondition `json:"is,omitempty"`
	// Detail is a code for the cause.
	Detail string `json:"detail,omitempty"`
	// Profile, Image and Digest are those of the kind image_changed.
	Profile string `json:"profile,omitempty"`
	Image   string `json:"image,omitempty"`
	Digest  string `json:"digest,omitempty"`
	ID      RunID  `json:"id"`
	// Times is how often it loaded the rules again, for the kind network_restored.
	Times config.Amount `json:"times,omitempty"`
}

// HostTestsQuery is a page of the tests of a machine, newest first.
type HostTestsQuery struct{ httpwire.Page }

// HostTest is one test of what the jobs of a machine can reach.
type HostTest struct {
	// EndedAt is when it ended.
	EndedAt time.Time `json:"ended_at"`
	// Reason is the code of why it did not pass, one of the reasons of host_test_failed, and
	// Said the same in words.
	Reason string `json:"reason,omitempty"`
	Said   string `json:"said,omitempty"`
	ID     RunID  `json:"id"`
	// Checks is how many there were.
	Checks int32 `json:"checks"`
	Passed bool  `json:"passed"`
}

// BrokenRunner is a runner of a machine that ended badly before GitHub gave it a job, so
// no job has it. It is what to look at when jobs wait although runners start.
type BrokenRunner struct {
	EndedAt time.Time `json:"ended_at"`
	// Runner is the name that it had at GitHub and has in manade's log.
	Runner string `json:"runner"`
	// Exit is a code for how it ended, as a job has it.
	Exit     string `json:"exit"`
	ExitCode *int32 `json:"exit_code,omitempty"`
	// Image is as a job has it.
	Image string `json:"image,omitempty"`
	ID    RunID  `json:"id"`
	// Log and Diagnostics are the sizes of what hosts.broken.log and
	// hosts.broken.diagnostics answer, 0 for none.
	Log         config.Amount `json:"log_bytes"`
	Diagnostics config.Amount `json:"diagnostics_bytes"`
}

// BrokenRunnersQuery is a page of them.
type BrokenRunnersQuery struct {
	httpwire.Page
}

// BrokenRunnerParams names one of them in a path.
type BrokenRunnerParams struct {
	Name HostName `json:"name"`
	ID   RunID    `json:"id"`
}

// HostTestParams names a test of a machine in a path.
type HostTestParams struct {
	Name HostName `json:"name"`
	ID   RunID    `json:"id"`
}

// HostTestView is a test with its checks, at most 256 of them.
type HostTestView struct {
	HostTest
	Made []HostTestCheck `json:"made"`
}

// HostTestCheck is one check of a test. Reason says what happened instead where it did not
// pass.
type HostTestCheck struct {
	HostCheck
	// Outcome is what the check found, in the machine's own words.
	Outcome  string        `json:"outcome"`
	Duration config.Amount `json:"duration_ms"`
	Passed   bool          `json:"passed"`
	// Required says that the test passes only with it.
	Required bool `json:"required"`
}
