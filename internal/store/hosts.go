package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"time"

	"github.com/cplieger/go/sqlitestore"
	"github.com/cplieger/manade/internal/config"
)

// The host events' kinds.
const (
	// HostEventState is a change of the host's state as the pool serves
	// it; a gap when State is empty.
	HostEventState = "state"
	// HostEventRestart is a new instance of the host's supervisor.
	HostEventRestart = "restarted"
	// HostEventRulesRestored is the host loading its egress rules again,
	// Count times since the last event.
	HostEventRulesRestored = "network_restored"
	// HostEventPostureRebuilt is a new policy hash.
	HostEventPostureRebuilt = "network_changed"
	// HostEventImagePulled is a new image in service for Profile.
	HostEventImagePulled = "image_changed"
	// HostEventProof is a change of the proof's verdict, Outcome.
	HostEventProof = "tested"
)

// The proof outcomes a probe and a proof event record.
const (
	ProofPassed = "passed"
	ProofFailed = "failed"
)

// HostEvent is one host transition. Detail is a state's detail, the code of
// a failed proof or a gap's cause.
type HostEvent struct {
	At       time.Time
	ID       int64
	Host     string
	Kind     string
	State    string
	Detail   string
	Outcome  string
	Instance string
	Profile  string
	Image    string
	Digest   string
	Count    uint64
}

// Probe is one completed proof of a host: At is when it ended, Code and
// Failure the verdict's reason as a code and in words, empty when it passed,
// and Dropped the checks past the ones kept. A list has Made, the number of its checks,
// in place of them.
type Probe struct {
	At       time.Time
	ID       int64
	Host     string
	Instance string
	Unproven string
	Code     string
	Failure  string
	Checks   []ProbeCheck
	Made     int
	Dropped  int
	Proven   bool
}

// ProbeCheck is one check of a probe.
type ProbeCheck struct {
	Name       string `json:"name"`
	Leg        string `json:"leg"`
	Target     string `json:"target"`
	Outcome    string `json:"outcome"`
	Reason     string `json:"reason,omitempty"`
	DurationMS int64  `json:"duration_ms"`
	Pass       bool   `json:"pass"`
	Required   bool   `json:"required"`
	Unproven   bool   `json:"unproven,omitempty"`
}

// HostSeen is what the history last recorded of a host, which each new
// observation is compared with. Instance is empty until a status was
// recorded; Digests holds the digest in service by profile; Proof is the
// last verdict, empty before the first.
type HostSeen struct {
	Digests      map[string]string `json:"digests,omitempty"`
	Instance     string            `json:"instance,omitempty"`
	Policy       string            `json:"policy,omitempty"`
	State        string            `json:"state,omitempty"`
	Detail       string            `json:"detail,omitempty"`
	Proof        string            `json:"proof,omitempty"`
	ProofFailure string            `json:"proof_failure,omitempty"`
	Restored     uint64            `json:"restored,omitempty"`
	// Ceiling is what its start file lets the settings give its jobs.
	Ceiling *config.Ceiling `json:"ceiling,omitempty"`
}

// PutHostEvent appends e to the host events.
func (h *HistoryTx) PutHostEvent(e *HostEvent) error {
	if err := h.t.moved(ListHostEvents); err != nil {
		return err
	}
	return h.t.exec(`insert into host_events(host, happened_at, kind, state, detail, outcome, instance, profile, image, digest, count) values(?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		e.Host, ms(e.At), e.Kind, e.State, e.Detail, e.Outcome, e.Instance, e.Profile, e.Image, e.Digest, e.Count)
}

// PutProbe appends p to the probes.
func (h *HistoryTx) PutProbe(p *Probe) error {
	checks, err := text(p.Checks)
	if err != nil {
		return err
	}
	if err := h.t.moved(ListHostTests); err != nil {
		return err
	}
	return h.t.exec(`insert into probes(host, ended_at, instance, proven, unproven, code, failure, checks, dropped) values(?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		p.Host, ms(p.At), p.Instance, p.Proven, p.Unproven, p.Code, p.Failure, checks, p.Dropped)
}

// HostSeen answers what the history last recorded of host.
func (h *HistoryTx) HostSeen(host string) (HostSeen, bool, error) {
	return sqlitestore.One(h.t.ctx, h.t, func(rows *sql.Rows) (s HostSeen, err error) {
		var seen string
		err = rows.Scan(&seen)
		if err == nil {
			err = json.Unmarshal([]byte(seen), &s)
		}
		return s, err
	}, `select seen from host_seen where host = ?`, host)
}

// ceilings answers what each host that has ever said so lets the settings give its jobs.
// Under a name with an open join code another computer is about to come, so what the one
// before had said counts no more.
func ceilings(ctx context.Context, q sqlitestore.Queryer, now time.Time) (map[string]*config.Ceiling, error) {
	type row struct {
		host    string
		ceiling config.Ceiling
	}
	all, err := sqlitestore.All(ctx, q, func(rows *sql.Rows) (r row, err error) {
		var text string
		if err = rows.Scan(&r.host, &text); err == nil {
			err = json.Unmarshal([]byte(text), &r.ceiling)
		}
		return r, err
	}, `select host, seen -> '$.ceiling' from host_seen
		where seen -> '$.ceiling' is not null and host not in (select host from joins where used_at is null and expires_at > ?)`, ms(now))
	out := make(map[string]*config.Ceiling, len(all))
	for i := range all {
		out[all[i].host] = &all[i].ceiling
	}
	return out, err
}

// PutHostSeen records s as what the history last recorded of host.
func (h *HistoryTx) PutHostSeen(host string, s *HostSeen) error {
	seen, err := text(s)
	if err != nil {
		return err
	}
	return h.t.exec(`insert into host_seen(host, seen) values(?, ?) on conflict(host) do update set seen = excluded.seen`, host, seen)
}
