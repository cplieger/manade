// Package wirespec is the wiregen registry of manade's tables: the generator
// writes each table's OpenAPI document from it, and CI fails when a committed
// document differs from its output. Build time only: no server imports it.
package wirespec

import (
	"github.com/cplieger/go/httpwire"
	"github.com/cplieger/go/wiregen/v3"
	"github.com/cplieger/manade/internal/admin"
	"github.com/cplieger/manade/internal/hostapi"
)

// The tables' documents, relative to the module root.
const (
	HostDocument  = "internal/hostapi/openapi.json"
	AdminDocument = "internal/admin/openapi.json"
)

// Host answers the registry of the host API's derived table.
func Host() (*wiregen.Registry, error) {
	return goOnly(hostapi.Table(), wiregen.OpenAPIInfo{
		Title: "manade host API", Version: "3",
		Description: "The API a runner host serves to the control plane over the link it opened.",
	})
}

// Admin answers the registry of the admin socket's derived table.
func Admin() (*wiregen.Registry, error) {
	return goOnly(admin.Table(), wiregen.OpenAPIInfo{
		Title: "manade admin socket", Version: "1",
		Description: "The host-only verbs the control plane serves on its admin socket to `manade admin`.",
	})
}

// goOnly answers t's registry. Only manade's Go clients call these tables,
// so the generator writes the OpenAPI document and no TypeScript.
func goOnly(t *httpwire.Table, info wiregen.OpenAPIInfo) (*wiregen.Registry, error) {
	d, err := httpwire.Derive(t, nil)
	if err != nil {
		return nil, err
	}
	return &wiregen.Registry{Table: d, OpenAPI: info}, nil
}
