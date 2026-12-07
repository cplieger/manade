// Package wirespec is the wiregen registry of manade's tables: the generator
// writes each table's OpenAPI document from it, and the freshness test checks
// the committed files against it. Build time only: no server imports it.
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
	return goOnly(hostapi.Table(), hostTypes, wiregen.OpenAPIInfo{
		Title: "manade host API", Version: "3",
		Description: "The API a runner host serves to the control plane over the link it opened.",
	})
}

// Admin answers the registry of the admin socket's derived table.
func Admin() (*wiregen.Registry, error) {
	return goOnly(admin.Table(), nil, wiregen.OpenAPIInfo{
		Title: "manade admin socket", Version: "1",
		Description: "The host-only verbs the control plane serves on its admin socket to `manade admin`.",
	})
}

// goOnly answers t's registry with every row DocumentOnly, since only
// manade's Go clients call it; the types the rows reach are still
// registered, as wiregen requires, so Generate also writes TypeScript
// types nothing reads.
func goOnly(t *httpwire.Table, types []wiregen.Type, info wiregen.OpenAPIInfo) (*wiregen.Registry, error) {
	d, err := httpwire.Derive(t, nil)
	if err != nil {
		return nil, err
	}
	only := make([]string, len(d.Endpoints))
	for i := range d.Endpoints {
		only[i] = d.Endpoints[i].Name
	}
	return &wiregen.Registry{Table: d, Types: types, DocumentOnly: only, OpenAPI: info}, nil
}

var hostTypes = []wiregen.Type{
	wiregen.TypeRef[hostapi.SectionStatus](),
	wiregen.TypeRef[hostapi.SectionRefusal](),
	wiregen.TypeRef[httpwire.FieldError](),
	wiregen.TypeRef[httpwire.FieldRange](),
	wiregen.TypeRef[hostapi.Ceiling](),
	wiregen.TypeRef[hostapi.LinkStatus](),
	wiregen.TypeRef[hostapi.LinkFailure](),
	wiregen.TypeRef[hostapi.Outward](),
	wiregen.TypeRef[hostapi.HostLimits](),
	wiregen.TypeRef[hostapi.MemoryStatus](),
	wiregen.TypeRef[hostapi.OOMStatus](),
	wiregen.TypeRef[hostapi.DaemonStatus](),
	wiregen.TypeRef[hostapi.DataStatus](),
	wiregen.TypeRef[hostapi.RulesStatus](),
	wiregen.TypeRef[hostapi.DNSStatus](),
	wiregen.TypeRef[hostapi.ProfileStatus](),
	wiregen.TypeRef[hostapi.IPv6Status](),
	wiregen.TypeRef[hostapi.GitHubStatus](),
	wiregen.TypeRef[hostapi.CallLatency](),
	wiregen.TypeRef[hostapi.Agent](),
	wiregen.TypeRef[hostapi.EnvVar](),
	wiregen.TypeRef[hostapi.Limits](),
	wiregen.TypeRef[hostapi.Runner](),
	wiregen.TypeRef[hostapi.Usage](),
	wiregen.TypeRef[hostapi.ProbeCheck](),
}
