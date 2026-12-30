package api

import (
	_ "embed"
	"fmt"

	"github.com/cplieger/go/httpserver/v3"
	"github.com/cplieger/go/httpwire"
)

// document is the table's OpenAPI document, and reference its page for people, both
// written by cmd/wiregen.
var (
	//go:embed openapi.gen.json
	document []byte
	//go:embed api-reference.gen.html
	reference []byte
)

// New answers the calls, and the names of the credentials the gates of its ports look
// for.
func New(o *Options) (*API, httpserver.CredentialNames, error) {
	t, bindings, opts, _, err := Table(o)
	if err != nil {
		return nil, httpserver.CredentialNames{}, err
	}
	a, err := httpwire.New(t, bindings, append(opts, httpwire.WithSchema(document), httpwire.WithReference(reference), httpwire.WithAppVersion(o.Version), httpwire.WithSealer(o.Secrets.Sealer()))...)
	if err != nil {
		return nil, httpserver.CredentialNames{}, fmt.Errorf("api: %w", err)
	}
	return &API{API: a, o: o}, t.CredentialNames(), nil
}
