// Package accountstest has what tests need of the keys for GitHub.
package accountstest

import (
	"context"
	"errors"
	"testing"

	"github.com/cplieger/forgeapi/v3/creds"
	"github.com/cplieger/go/core/masked"
	"github.com/cplieger/manade/internal/settings"
	"github.com/cplieger/manade/internal/store"
)

type keeps interface {
	Credential(ctx context.Context, key string) (c store.Credential, found bool, err error)
	SaveConnection(ctx context.Context, by *store.Actor, c *store.Credential, expected int64) (ok bool, err error)
}

// Save saves c with text sealed by secrets, in the place of any other of its key.
func Save(ctx context.Context, st keeps, secrets *settings.Secrets, c *store.Credential, text masked.Secret) (err error) {
	if c.Sealed, err = secrets.SealText(settings.PurposeGitHubKey, text); err != nil {
		return err
	}
	was, _, err := st.Credential(ctx, c.Key)
	if err != nil {
		return err
	}
	ok, err := st.SaveConnection(ctx, &store.Actor{}, c, was.Binding)
	if err == nil && !ok {
		err = errors.New("accountstest: another key came between")
	}
	return err
}

// Put saves rec as c, as if somebody had connected it.
func Put(tb testing.TB, st keeps, secrets *settings.Secrets, c *store.Credential, rec *creds.Record) {
	tb.Helper()
	stored, err := rec.Stored()
	if err == nil {
		c.Binding = stored.Binding
		err = Save(tb.Context(), st, secrets, c, stored.Text)
	}
	if err != nil {
		tb.Fatal(err)
	}
}
