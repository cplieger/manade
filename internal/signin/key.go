package signin

import (
	"context"
	"crypto/hkdf"
	"crypto/rand"
	"crypto/sha256"
	"database/sql"
	"encoding/base64"
	"errors"
	"fmt"
	"slices"

	"github.com/cplieger/access"
	"github.com/cplieger/go/core/masked"
	"github.com/cplieger/go/core/sealed"
	"github.com/cplieger/go/sqlitestore"
	"github.com/cplieger/manade/internal/settings"
)

// Part is what manade itself keeps beside the people, in their file: the keys of the
// sign-in, sealed with the key file, the newest last.
var Part = sqlitestore.Part{
	Name:     "manade_signin",
	Steps:    []sqlitestore.Step{{SQL: `create table manade_signin(id integer primary key autoincrement, sealed_key text not null) strict`}},
	NoBackup: []string{"manade_signin"},
	Sealed:   []string{"manade_signin.sealed_key"},
	Restored: keysOfToday,
	WentBack: keysOfToday,
}

// keysOfToday takes the keys of today along, as access takes the people of today: their
// authenticator apps are sealed with these.
func keysOfToday(ctx context.Context, today, tx *sqlitestore.Tx) error {
	if today == nil {
		return nil
	}
	kept, err := keysIn(ctx, today)
	if err != nil {
		return err
	}
	for _, key := range slices.Backward(kept) {
		if _, err := tx.ExecContext(ctx, `insert into manade_signin(sealed_key) select ?1 where not exists(select 1 from manade_signin where sealed_key = ?1)`, key); err != nil {
			return err
		}
	}
	return nil
}

// keys are what the sign-in seals and counts with. codes is nil while the key file is
// away.
type keys struct {
	codes    *access.Sealer
	failures []byte
}

const (
	keyLen = 32
	// keysHeld is how many keys an access.Sealer opens with.
	keysHeld = 4
)

// keysOf answers the keys of the sign-in, made of those that db keeps. The first start makes
// one, and so does one after which the newest does not open: the owner has given the key file
// up that it was sealed with. The older ones stay, for the day on which that turns up. Without
// the right key file nothing is made.
func keysOf(ctx context.Context, db *sqlitestore.DB, secrets *settings.Secrets) (*keys, error) {
	k := &keys{failures: make([]byte, keyLen)}
	if secrets.Sealer().KeyIDs().Current == "" {
		_, _ = rand.Read(k.failures) // it never fails
		return k, nil
	}
	held, wants, err := heldKeys(ctx, db, secrets)
	if err == nil && wants {
		var made []byte
		made, err = newKey(ctx, db, secrets)
		held = slices.Insert(held, 0, made)
	}
	if err != nil {
		return nil, err
	}
	if len(held) == 0 { // nobody can tell whether the key file is the right one
		_, _ = rand.Read(k.failures)
		return k, nil
	}
	if k.failures, err = derived(held[0], "manade failures"); err != nil {
		return nil, err
	}
	held = held[:min(len(held), keysHeld)]
	for i := range held {
		if held[i], err = derived(held[i], "manade codes"); err != nil {
			return nil, err
		}
	}
	k.codes, err = access.NewSealer(held...)
	return k, err
}

// heldKeys are the keys in db that open, the newest first, and whether a new one is wanted:
// at the first start, and where the owner has given up what the newest was sealed with.
func heldKeys(ctx context.Context, db *sqlitestore.DB, secrets *settings.Secrets) (held [][]byte, wants bool, err error) {
	kept, err := keptKeys(ctx, db)
	if err != nil {
		return nil, false, err
	}
	wants = len(kept) == 0
	for i, one := range kept {
		text, err := secrets.OpenText(settings.PurposeSignInKey, one)
		if errors.Is(err, sealed.ErrInvalid) {
			wants = wants || i == 0 && secrets.GivenUp(err)
			continue
		}
		key, fault := base64.StdEncoding.DecodeString(text.Reveal())
		if err = errors.Join(err, fault); err != nil {
			return nil, false, fmt.Errorf("signin: a key of the sign-in: %w", err)
		}
		held = append(held, key)
	}
	return held, wants, nil
}

func keptKeys(ctx context.Context, db *sqlitestore.DB) (kept []string, err error) {
	err = db.Read(ctx, func(ctx context.Context, t *sqlitestore.Tx) error {
		kept, err = keysIn(ctx, t)
		return err
	})
	return kept, err
}

// keysIn answers the keys in q as they are kept, the newest first.
func keysIn(ctx context.Context, q *sqlitestore.Tx) ([]string, error) {
	return sqlitestore.All(ctx, q, func(r *sql.Rows) (k string, err error) {
		err = r.Scan(&k)
		return k, err
	}, `select sealed_key from manade_signin order by id desc`)
}

func derived(from []byte, info string) ([]byte, error) {
	key, err := hkdf.Expand(sha256.New, from, info, keyLen)
	if err != nil {
		return nil, fmt.Errorf("signin: %w", err)
	}
	return key, nil
}

func newKey(ctx context.Context, db *sqlitestore.DB, secrets *settings.Secrets) ([]byte, error) {
	key := make([]byte, keyLen)
	_, _ = rand.Read(key) // it never fails
	text, err := secrets.SealText(settings.PurposeSignInKey, masked.NewSecret(base64.StdEncoding.EncodeToString(key)))
	if err != nil {
		return nil, err
	}
	return key, db.Save(ctx, func(ctx context.Context, t *sqlitestore.Tx) error {
		_, err := t.ExecContext(ctx, `insert into manade_signin(sealed_key) values(?)`, text)
		return err
	})
}
