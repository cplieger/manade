package api

import (
	"fmt"

	"github.com/cplieger/go/core/sealed"
	"github.com/cplieger/go/httpserver/v3"
	"github.com/cplieger/go/httpwire"
	"github.com/cplieger/go/sqlitestore"
	"github.com/cplieger/manade/docs"
)

// New answers the calls, and the names of the credentials the gates of its ports look
// for.
func New(o *Options) (*API, httpserver.CredentialNames, error) {
	own := *o
	o = &own
	t, bindings, opts, _, err := Table(o)
	if err != nil {
		return nil, httpserver.CredentialNames{}, err
	}
	places := o.Secrets.Sealer() // of a page of a list
	if places.KeyIDs().Current == "" {
		places = sealed.NewEphemeral()
	}
	a, err := httpwire.New(t, bindings, append(opts, httpwire.WithSchema(docs.OpenAPI), httpwire.WithReference(docs.Reference), httpwire.WithAppVersion(o.Version), httpwire.WithSealer(places))...)
	if err != nil {
		return nil, httpserver.CredentialNames{}, fmt.Errorf("api: %w", err)
	}
	o.seen = &seen{was: map[string]any{}, moved: a.Moved}
	// The history says by itself what a save has changed. Its listener ends with the store.
	if db := o.Store.DB(); db != nil {
		db.OnSaved(func(saved []sqlitestore.Change) {
			for i := range saved {
				a.Moved(saved[i].Kind)
			}
		})
	}
	return &API{API: a, o: o}, t.CredentialNames(), nil
}
