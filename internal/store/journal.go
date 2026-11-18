package store

import (
	"time"

	"github.com/cplieger/bolttable"
)

// entry is one journal row: a change to this file's state, an
// operator's or the pool's own, written in that change's transaction.
// Action and Outcome are codes and Facts their values, which the client
// words; a row holds no sentence.
type entry struct {
	At      time.Time         `json:"at"`
	Facts   map[string]string `json:"facts,omitempty"`
	Actor   Actor             `json:"actor"`
	Action  string            `json:"action"`
	Subject string            `json:"subject"`
	Outcome string            `json:"outcome"`
}

// Actor is who made a change: the pool, a host, or a session or key by its
// ID.
type Actor struct {
	Kind string `json:"kind"`
	ID   string `json:"id,omitempty"`
}

// The actors the store names itself.
const (
	actorPool = "pool"
	// actorHost is a host enrolling, by its name.
	actorHost = "host"
)

// The journal's actions.
const (
	// actionScaleSetRecordDropped is a scale set GitHub no longer has,
	// whose record the pool dropped: subject the scope, facts profile and
	// scale_set_id.
	actionScaleSetRecordDropped = "scale_set_record_dropped"
	// actionJoinTokenCreated is a join token made: subject the host's
	// name, facts expires_at and copy_from.
	actionJoinTokenCreated = "join_token_created" //nolint:gosec // G101: an action code, not a credential
	// actionHostEnrolled is an /enrol answered: subject the host's name,
	// facts rejoin and copy_from.
	actionHostEnrolled = "host_enrolled"
	// actionJoinCancelled is a pending join deleted: subject the host's
	// name, fact cause (JoinCancelledBy).
	actionJoinCancelled = "join_cancelled"
	// actionHostJoinAgain is Join again: subject the host's name.
	actionHostJoinAgain = "host_join_again"
	// actionCAReset is Reset the certificate authority: facts hosts, the
	// number of hosts put waiting to join again.
	actionCAReset = "ca_reset"
	// actionHostRemoved is an enrolled host removed: subject its name.
	actionHostRemoved = "host_removed"
)

// JoinCancelledBy is what deleted a pending join, its journal row's cause.
type JoinCancelledBy string

// The causes of a cancelled join.
const (
	ByCancelJoin  JoinCancelledBy = "cancel_join"
	ByCAReset     JoinCancelledBy = "ca_reset"
	ByHostRemoved JoinCancelledBy = "host_removed"
)

// The journal's outcomes.
const (
	outcomeDone = "done"
)

// write appends e to the journal in tx.
func write(tx *bolttable.Tx, e *entry) error {
	id, err := journal.NextID(tx)
	if err != nil {
		return err
	}
	return journal.Put(tx, id, e)
}
