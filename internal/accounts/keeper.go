// Package accounts keeps manade's keys for GitHub and reads what each reaches:
// the people and organizations, and their repositories.
package accounts

import (
	"context"

	"github.com/cplieger/forgeapi/v3/creds"
	"github.com/cplieger/go/masked"
	"github.com/cplieger/manade/internal/settings"
	"github.com/cplieger/manade/internal/store"
)

// rows is the store's keys for GitHub.
type rows interface {
	Credential(ctx context.Context, key string) (c store.Credential, found bool, err error)
	PutCredential(ctx context.Context, c *store.Credential) error
	ResealCredential(ctx context.Context, key string, binding int64, text string) (found bool, err error)
}

var _ rows = (*store.Store)(nil)

// Keeper keeps the library's credentials in the store, their texts sealed.
type Keeper struct {
	Store   rows
	Secrets *settings.Secrets
}

var _ creds.Keeper = Keeper{}

// Load answers the credential at key. One whose text a backup left out, or the
// key file does not open, is there with an empty text: it is connected again.
func (k Keeper) Load(ctx context.Context, key string) (creds.Stored, bool, error) {
	c, found, err := k.Store.Credential(ctx, key)
	if err != nil || !found {
		return creds.Stored{}, false, err
	}
	out := creds.Stored{Binding: c.Binding}
	if c.Sealed != "" {
		if text, err := k.Secrets.OpenText(settings.PurposeCredential, c.Sealed); err == nil {
			out.Text = text
		}
	}
	return out, true, nil
}

// Update writes next's text at key where the credential there still has its
// binding.
func (k Keeper) Update(ctx context.Context, key string, next creds.Stored) (bool, error) {
	text, err := k.Secrets.SealText(settings.PurposeCredential, next.Text)
	if err != nil {
		return false, err
	}
	return k.Store.ResealCredential(ctx, key, next.Binding, text)
}

// Put saves rec as the credential named key, called name, in the place of any
// other there.
func (k Keeper) Put(ctx context.Context, key, name, kind string, rec *creds.Record) error {
	stored, err := rec.Stored()
	if err != nil {
		return err
	}
	return k.save(ctx, &store.Credential{Key: key, Name: name, Kind: kind, Binding: stored.Binding}, stored.Text)
}

func (k Keeper) save(ctx context.Context, c *store.Credential, text masked.Secret) (err error) {
	if c.Sealed, err = k.Secrets.SealText(settings.PurposeCredential, text); err != nil {
		return err
	}
	return k.Store.PutCredential(ctx, c)
}
