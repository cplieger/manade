// Package hostapi is the runner host's API: the only way the control plane
// reaches a host. The host serves it on the connection it opened to the
// control plane, whose Client calls it. Requests name a profile and a
// runner, never a container spec, a mount, a capability or an image: the host
// builds every container from the section it accepted. The API names no
// forge: a start carries the runner agent's kind and environment as the
// control plane built them, and the host sets them as given.
package hostapi

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json/jsontext"
	"net/netip"
	"time"

	"github.com/cplieger/go/httpwire"
	"github.com/cplieger/manade/internal/docker"
)

// WireVersion is the host API's version: the upgrade token a host asks for,
// the only one the control plane accepts, so a host and a control plane of
// different versions refuse at the upgrade, never at a start.
const WireVersion = "manade-host/2"

// The bounds of each request, shared by the server, which cuts a request at
// its bound, and the client, which waits a little longer for that answer.
const (
	// quickTimeout bounds a request the host answers from memory.
	quickTimeout = 30 * time.Second
	// callBound bounds a request that makes one daemon call.
	callBound = docker.CallTimeout + quickTimeout
	// DeleteStopGrace is the longest stop grace DeleteRunner gives a
	// runner before its kill: Docker's own default stop timeout.
	DeleteStopGrace = 10 * time.Second
	// deleteBound bounds a DELETE by Backend.DeleteRunner's waits, one
	// CallTimeout each: a refused start's own removal (its 2 s baseline
	// read inside quickTimeout), the inspect (a window when a cut create may
	// still commit), the diag copy, the stop past its grace, the removal's
	// inspect and removal, and the docker volume's read and removal.
	deleteBound = DeleteStopGrace + 8*docker.CallTimeout + quickTimeout
	// eventsBound ends an events stream, after which the client reconnects
	// and lists again.
	eventsBound = time.Hour
	// heartbeatEvery is how often an events stream writes a line when no runner
	// changes, so a client can tell an idle stream from a dead link.
	heartbeatEvery = 30 * time.Second
)

// clientSlack is how much longer the client waits than the server's bound,
// so the server's own answer to a cut request arrives; a test seam.
var clientSlack = 15 * time.Second

// The size bounds.
const (
	// requestLimit caps a request body.
	requestLimit = 64 << 10
	// SectionLimit caps a section, which holds every profile the host
	// serves.
	SectionLimit = 1 << 20
	// agentKindLimit, agentEnvMax, envNameLimit and envValueLimit bound a
	// start's agent; requestLimit still caps the request as a whole.
	agentKindLimit = 63
	agentEnvMax    = 16
	envNameLimit   = 128
	envValueLimit  = 48 << 10
	// logTailDefault and logTailMax bound a log tail's lines.
	logTailDefault = 50
	logTailMax     = 1000
	// logLimit caps a log tail's bytes; docker.LogKeep owns the value.
	logLimit = docker.LogKeep
	// DiagLimit caps a runner's _diag tar.
	DiagLimit = 8 << 20
	// answerLimit caps a JSON answer the client reads.
	answerLimit = 16 << 20
	// eventLimit caps one events line.
	eventLimit = 64 << 10
)

// Section is a PUT /v1/section body and the host's persisted section: the
// settings revision the control plane built it from, and the section in the
// settings document's vocabulary, which the host parses with the one parser.
type Section struct {
	Settings jsontext.Value `json:"settings"`
	Revision Revision       `json:"revision"`
}

// Hash answers the SHA-256 of the section's settings in their RFC 8785
// canonical form, so key order and spacing never change it, and neither
// does the revision: a new revision of the same settings is the section a
// host already holds.
func (s *Section) Hash() (string, error) {
	v := s.Settings.Clone()
	if err := v.Canonicalize(); err != nil {
		return "", err
	}
	sum := sha256.Sum256(v)
	return hex.EncodeToString(sum[:]), nil
}

// SectionApplies is how an accepted section applies.
type SectionApplies string

// The ways a section applies.
const (
	// SectionApplied is applied: the host runs it.
	SectionApplied SectionApplies = "applied"
	// SectionPendingDrain changes the host's open or internet key, which
	// applies once every runner on it has ended.
	SectionPendingDrain SectionApplies = "pending_drain"
	// SectionPendingRestart changes a key only a restart applies; the host
	// restarts once every runner on it has ended.
	SectionPendingRestart SectionApplies = "pending_restart"
	// SectionFailed failed to apply: the host runs its old section and
	// retries the new one on its own schedule.
	SectionFailed SectionApplies = "failed"
)

// SectionAnswer is a PUT /v1/section answer.
type SectionAnswer struct {
	Hash    string         `json:"hash"`
	Applies SectionApplies `json:"applies"`
	// Detail is why a failed section failed.
	Detail string `json:"detail,omitempty"`
	// Waiting names the runners a pending section waits for.
	Waiting []string `json:"waiting,omitempty"`
}

// The field codes of a refusal's fields: httpwire's names where a rule of
// its schema check would refuse the value, else the host's own.
const (
	// FieldMalformed is a value that does not parse.
	FieldMalformed = "malformed"
	// FieldInvalid is a settings value the one parser or the host's facts
	// refuse.
	FieldInvalid   = "invalid"
	fieldRequired  = "required"
	fieldRange     = "range"
	fieldPattern   = "pattern"
	fieldDuplicate = "duplicate"
)

// SectionState is where the host's section stands.
type SectionState string

// The section states. Every state but SectionRunning leaves the host
// running a section other than the one last delivered, or none.
const (
	// SectionWaiting is a first boot: no section yet, so no daemon and no
	// job.
	SectionWaiting SectionState = "waiting_for_section"
	// SectionRunning runs the section last accepted.
	SectionRunning SectionState = "applied"
	// SectionRefused is a last delivered section the host refused.
	SectionRefused SectionState = "section_refused"
	// SectionEgressPending waits for the runners to end before a change of
	// open or internet.
	SectionEgressPending SectionState = "egress_change_pending"
	// SectionRestartPending waits for the runners to end before a restart.
	SectionRestartPending SectionState = "restart_pending"
	// SectionEgressFailed is an accepted section whose rules failed to
	// apply; the old ones stay and the host retries.
	SectionEgressFailed SectionState = "egress_change_failed"
)

// SectionStatus is the host's section in its status.
type SectionStatus struct {
	// FailedAt and RetryAt are when the pending section last failed to
	// apply and when the host tries it again.
	FailedAt time.Time `json:"failed_at,omitzero"`
	RetryAt  time.Time `json:"retry_at,omitzero"`
	// Refused is the last section delivered, while the host refuses it.
	Refused *SectionRefusal `json:"refused,omitempty"`
	State   SectionState    `json:"state"`
	// Hash is the section the host runs, empty while it waits for its
	// first; PendingHash an accepted one it holds pending.
	Hash        string `json:"hash,omitempty"`
	PendingHash string `json:"pending_hash,omitempty"`
	// Failure is why the pending section failed to apply.
	Failure string `json:"failure,omitempty"`
	// Waiting names the runners the pending section waits for.
	Waiting         []string `json:"waiting,omitempty"`
	Revision        Revision `json:"revision,omitempty"`
	PendingRevision Revision `json:"pending_revision,omitempty"`
	// SaveFailures counts this run's failed saves of the host's state file,
	// whose next start boots the last state saved whole.
	SaveFailures Count `json:"save_failures,omitempty"`
}

// SectionRefusal is a section the host refused.
type SectionRefusal struct {
	At     time.Time             `json:"at"`
	Hash   string                `json:"hash"`
	Errors []httpwire.FieldError `json:"errors"`
}

// Ceiling is what the host's own environment lets a section set, each
// field the variable its comment names. The control plane checks each save
// against the one the host last reported.
type Ceiling struct {
	// AllowPrivate is MANADE_ALLOW_PRIVATE.
	AllowPrivate []netip.Prefix `json:"allow_private"`
	// Block6 is MANADE_BLOCK6.
	Block6 []netip.Prefix `json:"block6"`
	// Warnings name each variable the host read as its narrower meaning.
	Warnings []string `json:"warnings,omitempty"`
	// AllowOpen, AllowInternet and AllowIPv6 are MANADE_ALLOW_OPEN,
	// MANADE_ALLOW_INTERNET and MANADE_ALLOW_IPV6.
	AllowOpen     bool `json:"allow_open"`
	AllowInternet bool `json:"allow_internet"`
	AllowIPv6     bool `json:"allow_ipv6"`
}

// Status is the host's account of itself (GET /v1/status). The control
// plane gives a host work only while it runs the section last delivered
// and its proof holds, and exports each figure. A host waiting for its
// first section answers its version, Section and Ceiling alone.
type Status struct {
	// IPv6 is set only on a host with ipv6 and internet both true.
	IPv6 *IPv6Status `json:"ipv6,omitempty"`
	// GitHub is set only on an internet: false host.
	GitHub *GitHubStatus `json:"github,omitempty"`
	// ProbeRunningUntil is the deadline of a probe run in flight, zero while
	// none runs.
	ProbeRunningUntil time.Time `json:"probe_running_until,omitzero"`
	InstanceID        string    `json:"instance_id"`
	Version           string    `json:"version"`
	PolicyHash        string    `json:"policy_hash,omitempty"`
	// PolicyNarrowedFrom is the policy hash before the last dial-target
	// change when that change only removed targets: a proof that passed
	// under it holds for PolicyHash. Empty otherwise.
	PolicyNarrowedFrom string          `json:"policy_narrowed_from,omitempty"`
	Section            SectionStatus   `json:"section"`
	Link               LinkStatus      `json:"link"`
	Ceiling            Ceiling         `json:"ceiling"`
	Daemon             DaemonStatus    `json:"daemon"`
	Rules              RulesStatus     `json:"rules"`
	DNS                DNSStatus       `json:"dns"`
	Profiles           []ProfileStatus `json:"profiles"`
	// StartLatency holds one histogram per daemon call a runner start
	// makes (create, start), over LatencyBuckets.
	StartLatency []CallLatency `json:"start_latency"`
	Outward      Outward       `json:"outward"`
	OOM          OOMStatus     `json:"oom"`
	Limits       HostLimits    `json:"limits"`
	Memory       MemoryStatus  `json:"memory"`
	Data         DataStatus    `json:"data"`
	// ProbeDeadline bounds a POST /v1/probe: two runs of the host's
	// current probe plan, the one a request may wait out and its own.
	ProbeDeadline Millis `json:"probe_deadline_ms"`
}

// LinkStatus is the host's channel to its control plane as the host sees
// it.
type LinkStatus struct {
	// CertificateNotAfter is when the certificate the host's identity holds
	// expires; zero on a socket host.
	CertificateNotAfter time.Time `json:"certificate_not_after,omitzero"`
	// NewestFailure is the last failure of the address the host dials
	// first since an upgrade over it.
	NewestFailure *LinkFailure `json:"newest_failure,omitempty"`
	// RenewalFailure is the host's last failed renewal, nil once one is
	// written.
	RenewalFailure *LinkFailure `json:"renewal_failure,omitempty"`
	// Over is the address the host is connected over; Error is why it is
	// not, while it is not.
	Over  string `json:"over,omitempty"`
	Error string `json:"error,omitempty"`
	// Newest and LastGood are an enrolled host's two dial addresses.
	Newest   string `json:"newest,omitempty"`
	LastGood string `json:"last_good,omitempty"`
	// Problem says why the host does not enrol or connect as it was asked
	// to, empty when nothing stops it.
	Problem string `json:"problem,omitempty"`
}

// LinkFailure is one failure of the channel and when it happened.
type LinkFailure struct {
	At    time.Time `json:"at"`
	Error string    `json:"error"`
}

// Outward is the host container's own network: where its traffic leaves.
type Outward struct {
	Address  netip.Addr `json:"address"`
	Gateway  netip.Addr `json:"gateway"`
	Address6 netip.Addr `json:"address6,omitzero"`
	Gateway6 netip.Addr `json:"gateway6,omitzero"`
}

// CPUMode is how a host enforces a profile's cpus.
type CPUMode string

// The CPU modes.
const (
	// CPUQuota is a CFS quota per runner.
	CPUQuota CPUMode = "quota"
	// CPUPinning gives each runner whole CPUs of the host's cpuset, on a
	// kernel without CFS quota.
	CPUPinning CPUMode = "pinning"
)

// HostLimits are the limits the host's kernel enforces on all its jobs
// together, read from its cgroup.
type HostLimits struct {
	CPUMode CPUMode `json:"cpu_mode"`
	// CPUSet is the host's effective cpuset, as the kernel lists it.
	CPUSet    string   `json:"cpuset"`
	MilliCPUs Quantity `json:"milli_cpus"`
	Memory    Bytes    `json:"memory"`
	// PIDs is 0 where the kernel has no pids controller, so a profile's
	// pids is not enforced.
	PIDs Quantity `json:"pids"`
	// Disk is true only on overlay2 over XFS with pquota, the one place a
	// profile's disk is enforced.
	Disk bool `json:"disk"`
}

// MemoryStatus is what jobs may use of the host's memory limit.
type MemoryStatus struct {
	// Limit is the host cgroup's memory limit, 0 for none, which admits
	// nothing.
	Limit Bytes `json:"limit"`
	// Admissible is the cgroup limit less Reserve: the most a capacity's
	// memory may be.
	Admissible Bytes `json:"admissible"`
	Reserve    Bytes `json:"reserve"`
	// ReserveRunners is the runner count Reserve covers.
	ReserveRunners Quantity `json:"reserve_runners"`
	// Own is the host's own non-job memory: resident and file-mapped,
	// never unmapped page cache.
	Own Bytes `json:"own"`
}

// OOMStatus is the host cgroup's OOM kill count, its jobs' kills included.
type OOMStatus struct {
	// Kills is nil where the kernel's count is not hierarchical; Absent
	// then says why.
	Kills  *Count `json:"kills,omitempty"`
	Absent string `json:"absent,omitempty"`
	// SubtreeWide is true on cgroup v1, where one kill at the host's limit
	// sets every running job's OOM flag.
	SubtreeWide bool `json:"subtree_wide"`
}

// DaemonStatus is the host's own Docker daemon.
type DaemonStatus struct {
	Version       string `json:"version"`
	StorageDriver string `json:"storage_driver"`
}

// DataStatus is the data root's filesystem, the host's disk budget.
type DataStatus struct {
	Size Bytes `json:"size"`
	Free Bytes `json:"free"`
}

// RulesStatus is the host's egress rules.
type RulesStatus struct {
	// Backend is "nftables" or "iptables".
	Backend string `json:"backend"`
	// Restored counts the rule sets loaded again after the 5-second check
	// found them changed.
	Restored Count `json:"restored"`
	// RawOff is true where the kernel has no iptables raw table, so
	// Docker's raw rules are off.
	RawOff bool `json:"raw_off"`
}

// DNSStatus is the host's resolvers.
type DNSStatus struct {
	Configured []netip.Addr `json:"configured"`
	// Original are the resolvers the host's resolv.conf named before the
	// host wrote its own; OriginalUnknown when it named only Docker's
	// embedded resolver with no ExtServers comment.
	Original        []netip.Addr `json:"original"`
	OriginalUnknown bool         `json:"original_unknown"`
}

// Reason is why a profile is not ready on a host.
type Reason string

// The reasons.
const (
	// ReasonPulling is a profile whose image has not come into service.
	ReasonPulling Reason = "pulling"
	// ReasonImageMissing is an image the daemon no longer held at a create;
	// the host pulls it again.
	ReasonImageMissing Reason = "image_missing"
	// ReasonRefused is a profile whose registry resolved outside an
	// internet: false host's allow entries.
	ReasonRefused Reason = "refused"
	// ReasonDataFull is every profile while a start the daemon refused for
	// want of space holds the host's starts; Detail says when it lifts.
	ReasonDataFull Reason = "data_full"
	// ReasonEgressChangePending is every profile while the host applies a
	// change of its open or internet key: until each runner on it has
	// exited or been removed, then while it rebuilds its egress; Detail
	// names the runners.
	ReasonEgressChangePending Reason = "egress_change_pending"
	// ReasonEgressChangeFailed is every profile once a section's rules
	// failed to apply and the host kept its old egress; Detail is the
	// failure, which the host retries.
	ReasonEgressChangeFailed Reason = "egress_change_failed"
	// ReasonRestartPending is every profile while the host waits for its
	// runners to end before it restarts to apply a section; Detail names
	// the runners.
	ReasonRestartPending Reason = "restart_pending"
)

// ProfileStatus is one profile's readiness and image on a host.
type ProfileStatus struct {
	// CheckedAt is the last good check of the image in service.
	CheckedAt time.Time `json:"checked_at,omitzero"`
	// FailedAt is when Failure happened.
	FailedAt time.Time `json:"failed_at,omitzero"`
	Name     string    `json:"name"`
	Reason   Reason    `json:"reason,omitempty"`
	// Detail says what Reason means for this profile now: the failure, the
	// addresses refused and the ways out.
	Detail string `json:"detail,omitempty"`
	// Image is the reference the profile names; Digest and ImageID the
	// image in service.
	Image   string `json:"image"`
	Digest  string `json:"digest,omitempty"`
	ImageID string `json:"image_id,omitempty"`
	// AgentKind is the runner agent the image in service declares.
	AgentKind string `json:"agent_kind,omitempty"`
	// Failure is the last failed pull or check; Failures counts them since
	// the host started.
	Failure  string `json:"failure,omitempty"`
	Failures Count  `json:"failures"`
	Ready    bool   `json:"ready"`
}

// IPv6Status is the machine's /64 the host learned.
type IPv6Status struct {
	// Reason says why Prefix is unknown.
	Reason string       `json:"reason,omitempty"`
	Prefix netip.Prefix `json:"prefix,omitzero"`
}

// GitHubStatus is an internet: false host's GitHub names and addresses.
type GitHubStatus struct {
	DomainsAt time.Time `json:"domains_at"`
	// Source is "read" for a list read from GitHub, "saved" for the copy
	// on the data volume.
	Source string `json:"source"`
	// Addresses are the learned IPv4 addresses held, the only family an
	// internet: false host learns; Refused counts adds a full set refused.
	Addresses Quantity `json:"addresses"`
	Refused   Count    `json:"refused"`
}

// LatencyBuckets are the upper bounds, in seconds, of a CallLatency's
// buckets: from an idle daemon's tens of milliseconds to docker.CallTimeout.
var LatencyBuckets = []float64{0.05, 0.1, 0.25, 0.5, 1, 2.5, 5, 10, 30, 60, 180}

// CallLatency is a histogram of one daemon call's latency.
type CallLatency struct {
	Call string `json:"call"`
	// Buckets are cumulative counts, one per LatencyBuckets bound.
	Buckets []Count `json:"buckets"`
	Count   Count   `json:"count"`
	// Sum is in seconds.
	Sum float64 `json:"sum"`
}

// RunnerRequest is a POST /v1/runners body.
type RunnerRequest struct {
	Profile    string   `json:"profile"`
	RunnerName string   `json:"runner_name"`
	Scope      string   `json:"scope"`
	Agent      Agent    `json:"agent"`
	RunnerID   RunnerID `json:"runner_id"`
}

// Agent is the runner agent a start runs: its kind, which must be the one
// the profile's image declares, and its whole environment.
type Agent struct {
	Kind string   `json:"kind"`
	Env  []EnvVar `json:"env"`
}

// EnvVar is one variable of an agent's environment. A Secret value is a
// credential: the host never logs or lists it, and its record of the start
// never holds it.
type EnvVar struct {
	Name   string `json:"name"`
	Value  string `json:"value"`
	Secret bool   `json:"secret"`
}

// RunnerState is a runner's state in a list.
type RunnerState string

// The runner states.
const (
	StateCreating RunnerState = "creating"
	StateStarting RunnerState = "starting"
	StateRunning  RunnerState = "running"
	StateExited   RunnerState = "exited"
	StateFailed   RunnerState = "failed"
)

// Limits are what a runner's container was built with, or for a runner
// still creating, what it will be built with.
type Limits struct {
	// CPUSet is the pinned CPUs on a pinning host; MilliCPUs the quota
	// elsewhere.
	CPUSet    string   `json:"cpuset,omitempty"`
	MilliCPUs Quantity `json:"milli_cpus,omitempty"`
	Memory    Bytes    `json:"memory"`
	Disk      Bytes    `json:"disk,omitempty"`
}

// Runner is one runner the host has accepted, as a list shows it.
type Runner struct {
	StartedAt time.Time `json:"started_at,omitzero"`
	ExitedAt  time.Time `json:"exited_at,omitzero"`
	// ExitCode is set for an exited runner only.
	ExitCode *ExitCode   `json:"exit_code,omitempty"`
	Name     string      `json:"name"`
	Profile  string      `json:"profile"`
	Scope    string      `json:"scope"`
	State    RunnerState `json:"state"`
	// Reason says why a failed runner failed.
	Reason string `json:"reason,omitempty"`
	// RemovedBy names who removed the runner's container and why, so its
	// exit is never read as the runner's own error.
	RemovedBy string `json:"removed_by,omitempty"`
	// Orphans are containers of this runner's name that outlived its
	// failed entry; its DELETE removes them.
	Orphans []string `json:"orphans,omitempty"`
	// Usage is an exited runner's, read from its own cgroup; nil when the
	// host found none.
	Usage     *Usage   `json:"usage,omitempty"`
	Limits    Limits   `json:"limits"`
	RunnerID  RunnerID `json:"runner_id"`
	OOMKilled bool     `json:"oom_killed"`
}

// Usage is what a runner used over its container's life.
type Usage struct {
	// CPU is its processes' CPU time; Ran is its container's start to its
	// exit, the span CPU covers.
	CPU Millis `json:"cpu_ms"`
	Ran Millis `json:"ran_ms"`
	// PeakMemory is the highest working set sampled while it ran, or its
	// cgroup's watermark after an OOM kill or with no sample; 0 when
	// neither was read.
	PeakMemory Bytes `json:"peak_memory,omitempty"`
}

// RunnerAnswer is a POST /v1/runners answer.
type RunnerAnswer struct {
	InstanceID string `json:"instance_id"`
	Runner     Runner `json:"runner"`
}

// RunnerList is a GET /v1/runners answer: every runner the supervisor with
// InstanceID holds, from its POST's answer on.
type RunnerList struct {
	InstanceID string   `json:"instance_id"`
	Runners    []Runner `json:"runners"`
}

// EventType is what an events line carries.
type EventType string

// The event types.
const (
	EventRunner    EventType = "runner"
	eventHeartbeat EventType = "heartbeat"
	// EventRestarting is the stream's last line: the host restarts to apply
	// its section, and its connection ends.
	EventRestarting EventType = "restarting"
)

// Event is one line of GET /v1/events: a runner's new state, a heartbeat or
// the restart announcement, the last two with no runner.
type Event struct {
	Time       time.Time `json:"time"`
	Runner     *Runner   `json:"runner,omitempty"`
	Type       EventType `json:"type"`
	InstanceID string    `json:"instance_id"`
}

// ProbeReport is a POST /v1/probe answer.
type ProbeReport struct {
	StartedAt  time.Time `json:"started_at"`
	EndedAt    time.Time `json:"ended_at"`
	InstanceID string    `json:"instance_id"`
	// Unproven says why the run ended before its checks did: a daemon
	// call, an attach or an exchange that timed out.
	Unproven string       `json:"unproven,omitempty"`
	Checks   []ProbeCheck `json:"checks"`
	// Proven holds only when the run finished and every required check
	// passed.
	Proven bool `json:"proven"`
}

// ProbeCheck is one check of a probe run.
type ProbeCheck struct {
	Name string `json:"name"`
	// Leg is "job" or "output".
	Leg     string `json:"leg"`
	Target  string `json:"target"`
	Outcome string `json:"outcome"`
	// Reason says why the check failed; "" when it passed.
	Reason   string `json:"reason,omitempty"`
	Duration Millis `json:"duration_ms"`
	Pass     bool   `json:"pass"`
	Required bool   `json:"required"`
	// Unproven is a timeout no drop counted.
	Unproven bool `json:"unproven"`
}
