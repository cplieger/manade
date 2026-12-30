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
	// Join asks for a join code, which another computer needs. A machine on the control
	// plane's own computer needs none.
	Join bool `json:"join"`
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
	Check      httpwire.Offer[httpwire.None] `offer:"hosts.check"`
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
	// ProvedAt is when the last check of what its jobs can reach passed, left out
	// where none holds, and CheckingUntil when one that runs ends at the latest.
	ProvedAt      time.Time `json:"proved_at,omitzero"`
	CheckingUntil time.Time `json:"checking_until,omitzero"`
	// CheckAskedAt is when somebody asked for a check last, and CheckEndedAt when that one
	// ended, left out while it goes on. is and detail say how.
	CheckAskedAt time.Time `json:"check_asked_at,omitzero"`
	CheckEndedAt time.Time `json:"check_ended_at,omitzero"`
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

// HostAdded is a new machine, with its join code where one was asked for.
type HostAdded struct {
	Join *JoinCode `json:"join,omitempty"`
	Host HostView  `json:"host"`
}

// JoinCode lets one machine join, once.
type JoinCode struct {
	EndsAt time.Time `json:"ends_at"`
	// Code is what the machine is started with, shown in this answer alone.
	Code string `json:"code"`
}
