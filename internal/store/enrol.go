package store

import (
	"context"
	"crypto/rand"
	"database/sql"
	"strconv"
	"time"

	"github.com/cplieger/go/sqlitestore"
	"github.com/cplieger/manade/internal/config"
)

// CA is the pool's certificate authority: its self-signed certificate, DER,
// and its key, sealed. The key is empty in a store that came out of a backup.
type CA struct {
	CreatedAt time.Time
	SealedKey string
	Cert      []byte
}

// Join is a join token's record, keyed by the SHA-256 of the token's random
// part. A used token is kept, so a retry with the key it pinned is answered
// again and any other is refused as spent.
type Join struct {
	CreatedAt time.Time
	ExpiresAt time.Time
	UsedAt    time.Time
	Name      string
}

// Pin is an enrolled host's key pin, keyed by the host's name.
type Pin struct {
	EnrolledAt time.Time
	// LastPresented is the NotAfter of the certificate an admitted
	// handshake last presented for Key, zero before the first.
	LastPresented time.Time
	Name          string
	// Key is the SHA-256 of the pinned key's SubjectPublicKeyInfo, empty
	// while the host waits to join again.
	Key []byte
}

// EnrolView is one read over the enrolment's records.
type EnrolView struct{ t tx }

// EnrolTx is one save over the enrolment's records.
type EnrolTx struct{ EnrolView }

// ViewEnrol runs fn over one moment of the store.
func (s *Store) ViewEnrol(ctx context.Context, fn func(*EnrolView) error) error {
	return s.read(ctx, func(t tx) error { return fn(&EnrolView{t}) })
}

// UpdateEnrol runs fn in one save. An error fn returns is a failed save, so
// fn answers a refusal by writing nothing and returning nil.
func (s *Store) UpdateEnrol(ctx context.Context, fn func(*EnrolTx) error) error {
	return s.save(ctx, func(t tx) error { return fn(&EnrolTx{EnrolView{t}}) })
}

// CA answers the pool CA.
func (e *EnrolView) CA() (CA, bool, error) {
	return sqlitestore.One(e.t.ctx, e.t, func(rows *sql.Rows) (c CA, err error) {
		var at sql.NullInt64
		var key sql.NullString
		err = rows.Scan(&at, &c.Cert, &key)
		c.CreatedAt, c.SealedKey = timeOf(at), key.String
		return c, err
	}, `select created_at, certificate, sealed_key from ca`)
}

// Join answers the join token keyed hash.
func (e *EnrolView) Join(hash []byte) (Join, bool, error) {
	return sqlitestore.One(e.t.ctx, e.t, func(rows *sql.Rows) (j Join, err error) {
		var created, expires, used sql.NullInt64
		err = rows.Scan(&j.Name, &created, &expires, &used)
		j.CreatedAt, j.ExpiresAt, j.UsedAt = timeOf(created), timeOf(expires), timeOf(used)
		return j, err
	}, `select host, created_at, expires_at, used_at from joins where hash = ?`, hash)
}

// PendingJoin reports a join token for the host named name that is neither
// used nor expired at now.
func (e *EnrolView) PendingJoin(name string, now time.Time) (bool, error) {
	var held bool
	err := e.t.QueryRowContext(e.t.ctx, `select exists(select 1 from joins where host = ? and used_at is null and expires_at > ?)`, name, ms(now)).Scan(&held)
	return held, err
}

// Pin answers the pin of the host named name.
func (e *EnrolView) Pin(name string) (Pin, bool, error) {
	return sqlitestore.One(e.t.ctx, e.t, pin, `select name, key, enrolled_at, presented_at from hosts where name = ?`, name)
}

func pin(rows *sql.Rows) (p Pin, err error) {
	var enrolled, presented sql.NullInt64
	err = rows.Scan(&p.Name, &p.Key, &enrolled, &presented)
	p.EnrolledAt, p.LastPresented = timeOf(enrolled), timeOf(presented)
	return p, err
}

func pins(t tx) (map[string]Pin, error) {
	all, err := sqlitestore.All(t.ctx, t, pin, `select name, key, enrolled_at, presented_at from hosts`)
	out := make(map[string]Pin, len(all))
	for i := range all {
		out[all[i].Name] = all[i]
	}
	return out, err
}

// joins answers when the join token of each host ends that nobody has used at now.
func joins(t tx, now time.Time) (map[string]time.Time, error) {
	type row struct {
		host string
		ends sql.NullInt64
	}
	all, err := sqlitestore.All(t.ctx, t, func(rows *sql.Rows) (r row, err error) {
		err = rows.Scan(&r.host, &r.ends)
		return r, err
	}, `select host, expires_at from joins where used_at is null and expires_at > ?`, ms(now))
	out := make(map[string]time.Time, len(all))
	for _, r := range all {
		out[r.host] = timeOf(r.ends)
	}
	return out, err
}

// PutCA records c as the pool CA.
func (e *EnrolTx) PutCA(c *CA) error {
	return e.t.exec(`insert into ca(name, created_at, certificate, sealed_key) values('pool', ?, ?, ?)
		on conflict(name) do update set created_at = excluded.created_at, certificate = excluded.certificate, sealed_key = excluded.sealed_key`,
		ms(c.CreatedAt), c.Cert, c.SealedKey)
}

// PutJoin records j under hash.
func (e *EnrolTx) PutJoin(hash []byte, j *Join) error {
	return e.t.exec(`insert into joins(hash, host, created_at, expires_at, used_at) values(?, ?, ?, ?, ?)
		on conflict(hash) do update set host = excluded.host, created_at = excluded.created_at, expires_at = excluded.expires_at, used_at = excluded.used_at`,
		hash, j.Name, ms(j.CreatedAt), ms(j.ExpiresAt), ms(j.UsedAt))
}

// DropJoins ends the join tokens of the host named name that nobody has used.
func (e *EnrolTx) DropJoins(name string) error {
	return e.t.exec(`delete from joins where host = ? and used_at is null`, name)
}

// CancelJoins is DropJoins for by, who asked for it, and journals it.
func (e *EnrolTx) CancelJoins(by *Actor, name string) error {
	n, err := e.t.change(`delete from joins where host = ? and used_at is null`, name)
	if err != nil || n == 0 {
		return err
	}
	return write(e.t, &JournalEntry{At: now(), Actor: *by, Action: actionJoinTokenCancelled, Subject: name, Outcome: outcomeDone})
}

// NewHost gives the entry of the host named name another tag, since another host has the
// name now: what somebody saves who saw the one before does not reach it.
func (e *EnrolTx) NewHost(name string) error {
	return e.t.exec(`update entries set tag = ?, was = '', mark = '' where path = ?`, rand.Text(), config.HostPath(name))
}

// HasHost reports whether the settings have the host named name.
func (e *EnrolView) HasHost(name string) (bool, error) {
	_, found, err := sqlitestore.One(e.t.ctx, e.t, one, `select 1 from entries where path = ?`, config.HostPath(name))
	return found, err
}

// PutPin records p under its host's name.
func (e *EnrolTx) PutPin(p *Pin) error {
	return e.t.exec(`insert into hosts(name, key, enrolled_at, presented_at) values(?, ?, ?, ?)
		on conflict(name) do update set key = excluded.key, enrolled_at = excluded.enrolled_at, presented_at = excluded.presented_at`,
		p.Name, p.Key, ms(p.EnrolledAt), ms(p.LastPresented))
}

// JournalJoinTokenCreated journals j, made by by.
func (e *EnrolTx) JournalJoinTokenCreated(by Actor, j *Join) error {
	return write(e.t, &JournalEntry{
		At: j.CreatedAt, Actor: by, Action: actionJoinTokenCreated, Subject: j.Name, Outcome: outcomeDone,
		Facts: map[string]string{"expires_at": j.ExpiresAt.UTC().Format(time.RFC3339)},
	})
}

// JournalEnrolled journals the /enrol that used j; rejoin is a host that
// was already enrolled.
func (e *EnrolTx) JournalEnrolled(j *Join, rejoin bool) error {
	return write(e.t, &JournalEntry{
		At: j.UsedAt, Actor: Actor{Kind: actorHost, ID: j.Name}, Action: actionHostEnrolled, Subject: j.Name, Outcome: outcomeDone,
		Facts: map[string]string{"rejoin": strconv.FormatBool(rejoin)},
	})
}
