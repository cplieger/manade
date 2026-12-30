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
	HostEventRestart = "restart"
	// HostEventRulesRestored is the host loading its egress rules again,
	// Count times since the last event.
	HostEventRulesRestored = "rules_restored"
	// HostEventPostureRebuilt is a new policy hash.
	HostEventPostureRebuilt = "posture_rebuilt"
	// HostEventImagePulled is a new image in service for Profile.
	HostEventImagePulled = "image_pulled"
	// HostEventProof is a change of the proof's verdict, Outcome.
	HostEventProof = "proof"
)

// The proof outcomes a probe and a proof event record.
const (
	ProofPassed = "passed"
	ProofFailed = "failed"
)

// HostEvent is one host transition. Detail is a state's detail, a failed
// proof's check or a gap's cause.
type HostEvent struct {
	At       time.Time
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

// Probe is one completed proof of a host: At is when it ended, Failure the
// verdict's reason, empty when it passed, and Dropped the checks past the
// ones kept.
type Probe struct {
	At       time.Time
	Host     string
	Instance string
	Unproven string
	Failure  string
	Checks   []ProbeCheck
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
	return h.t.exec(`insert into host_events(host, happened_at, kind, state, detail, outcome, instance, profile, image, digest, count) values(?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		e.Host, ms(e.At), e.Kind, e.State, e.Detail, e.Outcome, e.Instance, e.Profile, e.Image, e.Digest, e.Count)
}

// HostEvents answers the first limit of host's events at or after from,
// oldest first.
func (h *HistoryTx) HostEvents(host string, from time.Time, limit int) ([]HostEvent, error) {
	return sqlitestore.All(h.t.ctx, h.t, func(rows *sql.Rows) (e HostEvent, err error) {
		var at sql.NullInt64
		err = rows.Scan(&e.Host, &at, &e.Kind, &e.State, &e.Detail, &e.Outcome, &e.Instance, &e.Profile, &e.Image, &e.Digest, &e.Count)
		e.At = timeOf(at)
		return e, err
	}, `select host, happened_at, kind, state, detail, outcome, instance, profile, image, digest, count from host_events
		where host = ? and happened_at >= ? order by happened_at, id limit ?`, host, from.UnixMilli(), limit)
}

// PutProbe appends p to the probes.
func (h *HistoryTx) PutProbe(p *Probe) error {
	checks, err := text(p.Checks)
	if err != nil {
		return err
	}
	return h.t.exec(`insert into probes(host, ended_at, instance, proven, unproven, failure, checks, dropped) values(?, ?, ?, ?, ?, ?, ?, ?)`,
		p.Host, ms(p.At), p.Instance, p.Proven, p.Unproven, p.Failure, checks, p.Dropped)
}

// Probes answers host's newest limit probes, newest first.
func (h *HistoryTx) Probes(host string, limit int) ([]Probe, error) {
	return sqlitestore.All(h.t.ctx, h.t, func(rows *sql.Rows) (p Probe, err error) {
		var at sql.NullInt64
		var checks string
		err = rows.Scan(&p.Host, &at, &p.Instance, &p.Proven, &p.Unproven, &p.Failure, &checks, &p.Dropped)
		if err == nil {
			err = json.Unmarshal([]byte(checks), &p.Checks)
		}
		p.At = timeOf(at)
		return p, err
	}, `select host, ended_at, instance, proven, unproven, failure, checks, dropped from probes where host = ? order by ended_at desc, id desc limit ?`, host, limit)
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
