package store

import (
	"context"
	"strconv"
	"time"

	"github.com/cplieger/bolttable"
)

// caKey is the pool CA's one row.
var caKey = []byte("pool")

// CA is the pool's certificate authority: its self-signed certificate,
// DER, and its key, sealed.
type CA struct {
	CreatedAt time.Time `json:"created_at"`
	SealedKey string    `json:"sealed_key"`
	Cert      []byte    `json:"cert"`
}

// Join is a join token's record, keyed by the SHA-256 of the token's random
// part. A used token is kept, so a retry with the key it pinned is answered
// again and any other is refused as spent.
type Join struct {
	CreatedAt time.Time `json:"created_at"`
	ExpiresAt time.Time `json:"expires_at"`
	UsedAt    time.Time `json:"used_at,omitzero"`
	Name      string    `json:"name"`
	// CopyFrom names the host whose settings the new host takes.
	CopyFrom string `json:"copy_from,omitempty"`
}

// Pin is an enrolled host's key pin, keyed by the host's name.
type Pin struct {
	EnrolledAt time.Time `json:"enrolled_at"`
	// LastPresented is the NotAfter of the certificate an admitted
	// handshake last presented for Key, zero before the first.
	LastPresented time.Time `json:"last_presented,omitzero"`
	Name          string    `json:"name"`
	// Key is the SHA-256 of the pinned key's SubjectPublicKeyInfo, empty
	// while the host waits to join again.
	Key []byte `json:"key,omitempty"`
}

// EnrolView is one read transaction over the enrolment's records.
type EnrolView struct{ r *bolttable.ReadTx }

// EnrolTx is one write transaction over the enrolment's records.
type EnrolTx struct {
	EnrolView
	tx *bolttable.Tx
}

// ViewEnrol runs fn in one read transaction.
func (s *Store) ViewEnrol(ctx context.Context, fn func(*EnrolView) error) error {
	return s.view(ctx, func(r *bolttable.ReadTx) error { return fn(&EnrolView{r: r}) })
}

// UpdateEnrol runs fn in one write transaction. An error fn returns is a
// failed write, so a refusal is decided in ViewEnrol first.
func (s *Store) UpdateEnrol(ctx context.Context, fn func(*EnrolTx) error) error {
	return s.update(ctx, func(tx *bolttable.Tx) error { return fn(&EnrolTx{EnrolView{r: tx.Read()}, tx}) })
}

// CA answers the pool CA.
func (e *EnrolView) CA() (CA, bool, error) { return poolCA.Get(e.r, caKey) }

// Join answers the join token keyed hash.
func (e *EnrolView) Join(hash []byte) (Join, bool, error) { return joins.Get(e.r, hash) }

// Joins visits every join token until fn answers false.
func (e *EnrolView) Joins(fn func(hash []byte, j *Join) (bool, error)) error {
	return joins.Scan(e.r, bolttable.Range{}, fn)
}

// Pin answers the pin of the host named name.
func (e *EnrolView) Pin(name string) (Pin, bool, error) { return pins.Get(e.r, []byte(name)) }

// Pins visits every enrolled host's pin until fn answers false.
func (e *EnrolView) Pins(fn func(p *Pin) (bool, error)) error {
	return pins.Scan(e.r, bolttable.Range{}, func(_ []byte, p *Pin) (bool, error) { return fn(p) })
}

// PutCA records c as the pool CA.
func (e *EnrolTx) PutCA(c *CA) error { return poolCA.Put(e.tx, caKey, c) }

// PutJoin records j under hash.
func (e *EnrolTx) PutJoin(hash []byte, j *Join) error { return joins.Put(e.tx, hash, j) }

// PutPin records p under its host's name.
func (e *EnrolTx) PutPin(p *Pin) error { return pins.Put(e.tx, []byte(p.Name), p) }

// DeletePin deletes the pin of the host named name.
func (e *EnrolTx) DeletePin(name string) error {
	_, err := pins.Delete(e.tx, []byte(name))
	return err
}

// CancelJoin deletes the join token keyed hash and journals it, by by for
// cause.
func (e *EnrolTx) CancelJoin(by Actor, hash []byte, j *Join, at time.Time, cause JoinCancelledBy) error {
	if _, err := joins.Delete(e.tx, hash); err != nil {
		return err
	}
	return write(e.tx, &entry{At: at, Actor: by, Action: actionJoinCancelled, Subject: j.Name, Outcome: outcomeDone, Facts: map[string]string{"cause": string(cause)}})
}

// JournalJoinAgain journals Join again on the host named name.
func (e *EnrolTx) JournalJoinAgain(by Actor, name string, at time.Time) error {
	return write(e.tx, &entry{At: at, Actor: by, Action: actionHostJoinAgain, Subject: name, Outcome: outcomeDone})
}

// JournalCAReset journals Reset the certificate authority, which put hosts
// hosts waiting to join again.
func (e *EnrolTx) JournalCAReset(by Actor, hosts int, at time.Time) error {
	return write(e.tx, &entry{At: at, Actor: by, Action: actionCAReset, Subject: "pool", Outcome: outcomeDone, Facts: map[string]string{"hosts": strconv.Itoa(hosts)}})
}

// JournalHostRemoved journals the removal of the enrolled host named name.
func (e *EnrolTx) JournalHostRemoved(by Actor, name string, at time.Time) error {
	return write(e.tx, &entry{At: at, Actor: by, Action: actionHostRemoved, Subject: name, Outcome: outcomeDone})
}

// JournalJoinTokenCreated journals j, made by by.
func (e *EnrolTx) JournalJoinTokenCreated(by Actor, j *Join) error {
	return write(e.tx, &entry{
		At: j.CreatedAt, Actor: by, Action: actionJoinTokenCreated, Subject: j.Name, Outcome: outcomeDone,
		Facts: copyFrom(map[string]string{"expires_at": j.ExpiresAt.UTC().Format(time.RFC3339)}, j.CopyFrom),
	})
}

// JournalEnrolled journals the /enrol that used j; rejoin is a host that
// was already enrolled.
func (e *EnrolTx) JournalEnrolled(j *Join, rejoin bool) error {
	return write(e.tx, &entry{
		At: j.UsedAt, Actor: Actor{Kind: actorHost, ID: j.Name}, Action: actionHostEnrolled, Subject: j.Name, Outcome: outcomeDone,
		Facts: copyFrom(map[string]string{"rejoin": strconv.FormatBool(rejoin)}, j.CopyFrom),
	})
}

func copyFrom(facts map[string]string, from string) map[string]string {
	if from != "" {
		facts["copy_from"] = from
	}
	return facts
}
