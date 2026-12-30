// Package docs holds the descriptions of manade's two APIs, which cmd/wiregen writes from
// their tables.
package docs

import _ "embed"

var (
	// OpenAPI is the description of the API for people and programs, and Reference its page.
	//
	//go:embed openapi.json
	OpenAPI []byte
	//go:embed api-reference.html
	Reference []byte
	// HostOpenAPI is the description of the API that a runner host serves to the control
	// plane.
	//
	//go:embed host-openapi.json
	HostOpenAPI []byte
)
