// Package docs holds the descriptions of manade's two APIs, which cmd/wiregen writes from
// their tables.
package docs

import _ "embed"

var (
	// OpenAPI is the description of the API for people and programs.
	//
	//go:embed openapi.json
	OpenAPI []byte
	// Reference is the page of OpenAPI for people.
	//
	//go:embed api-reference.html
	Reference []byte
	// HostOpenAPI is the description of the API that a runner host serves to the control
	// plane.
	//
	//go:embed host-openapi.json
	HostOpenAPI []byte
)
