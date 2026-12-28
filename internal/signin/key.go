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

	"github.com/cplieger/go/masked"
	"github.com/cplieger/go/sqlitestore"
	"github.com/cplieger/manade/internal/settings"
)

// Part is what manade itself keeps beside the people, in their file.
var Part = sqlitestore.Part{
	Name:     "manade_signin",
	Steps:    []sqlitestore.Step{{SQL: `create table manade_signin(name text not null primary key check(name = 'key'), sealed_key text) strict`}},
	NoBackup: []string{"manade_signin"},
	Secret:   []string{"manade_signin.sealed_key"},
}

// SealedKey answers the key of the sign-in as db keeps it, "" before the first start.
func SealedKey(ctx context.Context, db *sqlitestore.DB) (key string, err error) {
	err = db.Read(ctx, func(ctx context.Context, t *sqlitestore.Tx) error {
		key, _, err = sqlitestore.One(ctx, t, func(r *sql.Rows) (k string, err error) {
			err = r.Scan(&k)
			return k, err
		}, `select coalesce(sealed_key, '') from manade_signin`)
		return err
	})
	return key, err
}

func setSealedKey(ctx context.Context, db *sqlitestore.DB, key string) error {
	return db.Save(ctx, func(ctx context.Context, t *sqlitestore.Tx) error {
		_, err := t.ExecContext(ctx, `insert into manade_signin(name, sealed_key) values('key', ?)`, key)
		return err
	})
}

// keys are what the sign-in seals and counts with.
type keys struct{ failures, devices, codes []byte }

const keyLen = 32

// keysOf answers the keys made of the one db keeps sealed, which the first start
// makes. One that does not open is no reason for a new one: the second factors of the
// people were sealed with it.
func keysOf(ctx context.Context, db *sqlitestore.DB, secrets *settings.Secrets) (*keys, error) {
	from, err := firstKey(ctx, db, secrets)
	if err != nil {
		return nil, err
	}
	k := &keys{}
	for info, into := range map[string]*[]byte{"manade failures": &k.failures, "manade devices": &k.devices, "manade codes": &k.codes} {
		if *into, err = hkdf.Expand(sha256.New, from, info, keyLen); err != nil {
			return nil, fmt.Errorf("signin: %w", err)
		}
	}
	return k, nil
}

func firstKey(ctx context.Context, db *sqlitestore.DB, secrets *settings.Secrets) ([]byte, error) {
	kept, err := SealedKey(ctx, db)
	if err != nil {
		return nil, err
	}
	if kept != "" {
		text, fault := secrets.OpenText(settings.PurposeSignInKey, kept)
		if fault != nil {
			return nil, fault
		}
		key, fault := base64.StdEncoding.DecodeString(text.Reveal())
		if fault != nil {
			return nil, errors.New("signin: the sealed key of the sign-in is no key")
		}
		return key, nil
	}
	key := make([]byte, keyLen)
	_, _ = rand.Read(key) // it never fails
	kept, err = secrets.SealText(settings.PurposeSignInKey, masked.NewSecret(base64.StdEncoding.EncodeToString(key)))
	if err != nil {
		return nil, err
	}
	return key, setSealedKey(ctx, db, kept)
}
