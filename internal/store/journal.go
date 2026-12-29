package store

import "time"

// entry is one journal row: a change to this file's state, an
// operator's or the pool's own, written in that change's transaction.
// Action and Outcome are codes and Facts their values, which the client
// words; a row holds no sentence.
type entry struct {
	At      time.Time
	Facts   map[string]string
	Actor   Actor
	Action  string
	Subject string
	Outcome string
}

// Actor is who made a change: the pool, a host, or a session or key by its
// ID.
type Actor struct {
	Kind string
	ID   string
}

// ActorAdminSocket is a change asked for on the admin socket, which names
// no principal.
const ActorAdminSocket = "admin_socket"

// The actors who have signed in, each by the number of the person: with a session, or
// with an API key.
const (
	ActorPerson = "person"
	ActorKey    = "api_key"
)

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
	// name, fact expires_at.
	actionJoinTokenCreated = "join_token_created" //nolint:gosec // G101: an action code, not a credential
	// actionHostEnrolled is an /enrol answered: subject the host's name,
	// fact rejoin.
	actionHostEnrolled = "host_enrolled"
)

// The journal's outcomes.
const (
	outcomeDone = "done"
)

// write appends e to the journal in t's save.
func write(t tx, e *entry) error {
	facts, err := text(e.Facts)
	if err != nil {
		return err
	}
	return t.exec(`insert into journal(done_at, actor_kind, actor_id, action, subject, outcome, facts) values(?, ?, ?, ?, ?, ?, ?)`,
		ms(e.At), e.Actor.Kind, e.Actor.ID, e.Action, e.Subject, e.Outcome, facts)
}
