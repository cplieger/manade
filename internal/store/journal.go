package store

import (
	"context"
	"time"
)

// JournalEntry is one journal row: a change to this file's state, an
// operator's or the pool's own, written in that change's transaction.
// Action and Outcome are codes and Facts their values, which the client
// words; a row holds no sentence.
type JournalEntry struct {
	// ID is 0 until it is saved.
	ID      int64
	At      time.Time
	Facts   map[string]string
	Actor   Actor
	Action  string
	Subject string
	Outcome string
}

// Actor is who made a change: the pool, a host, or a session or key by its
// ID, with the name that people know them by.
type Actor struct{ Kind, ID, Name string }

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
	// actionJoinTokenCancelled is one that somebody ended before its use: subject the
	// host's name.
	actionJoinTokenCancelled = "join_token_cancelled" //nolint:gosec // G101: as above
	// actionHostEnrolled is an /enrol answered: subject the host's name,
	// fact rejoin.
	actionHostEnrolled = "host_enrolled"
	// actionRunsCleared is finished runs somebody deleted: facts before and runs.
	actionRunsCleared = "runs_cleared"
	// actionSettingsSaved is a save of the settings: subject the section or the entry,
	// fact change the number of its line in the history of the settings.
	actionSettingsSaved = "settings_saved"
	// The acts on a key for GitHub: subject its key, facts name and account.
	actionConnectionSaved   = "connection_saved"
	actionConnectionRemoved = "connection_removed"
	actionAccountTaken      = "account_taken"
	// actionRestored is a backup brought back in place of what was there, and
	// actionWentBack a state that a change had replaced: subject the file.
	actionRestored = "store_restored"
	actionWentBack = "store_went_back"
)

// The acts that a call asks the pool for.
const (
	// ActJobStopped is a job somebody has ended: subject its repository, facts job, id,
	// profile and host.
	ActJobStopped = "job_stopped"
	// ActJobsStopped is all jobs that a machine's change waited for, or those of a
	// repository on the profiles that it leaves: subject the entry of the settings.
	ActJobsStopped = "jobs_stopped"
	// actionTakenOver is a scale set or a runner group at GitHub that manade did not make
	// and works with from then on: subject the repository or organization, facts profile
	// and number.
	actionTakenOver = "name_taken_over"
)

// The journal's outcomes.
const (
	outcomeDone = "done"
	// outcomeAsked is an act that can still be refused or fail.
	outcomeAsked = "asked"
)

// Note journals act, which by has asked the pool for: such an act changes no row.
func (s *Store) Note(ctx context.Context, by *Actor, act, subject string, facts map[string]string) error {
	return s.save(ctx, func(t tx) error {
		return write(t, &JournalEntry{At: now(), Actor: *by, Action: act, Subject: subject, Outcome: outcomeDone, Facts: facts})
	})
}

// NoteAsked journals that by has asked for act on subject, before anybody knows how it ends.
func (s *Store) NoteAsked(ctx context.Context, by *Actor, act, subject string) error {
	return s.save(ctx, func(t tx) error {
		return write(t, &JournalEntry{At: now(), Actor: *by, Action: act, Subject: subject, Outcome: outcomeAsked, Facts: map[string]string{}})
	})
}

// write appends e to the journal in t's save, and gives it its ID.
func write(t tx, e *JournalEntry) error {
	facts, err := text(e.Facts)
	if err != nil {
		return err
	}
	if err := t.exec(`insert into journal(done_at, actor_kind, actor_id, actor_name, action, subject, outcome, facts) values(?, ?, ?, ?, ?, ?, ?, ?)`,
		ms(e.At), e.Actor.Kind, e.Actor.ID, e.Actor.Name, e.Action, e.Subject, e.Outcome, facts); err != nil {
		return err
	}
	if err := t.QueryRowContext(t.ctx, `select last_insert_rowid()`).Scan(&e.ID); err != nil {
		return err
	}
	return t.moved(ListJournal)
}

// rewrite gives the line of an act that goes on the facts of e.
func rewrite(t tx, e *JournalEntry) error {
	facts, err := text(e.Facts)
	if err != nil {
		return err
	}
	if err := t.exec(`update journal set facts = ? where id = ?`, facts, e.ID); err != nil {
		return err
	}
	return t.moved(ListJournal)
}
