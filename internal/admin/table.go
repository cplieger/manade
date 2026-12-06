// Package admin is the admin socket's table: the host-only verbs that need
// no principal, served on ownersock's peer-checked socket, and the client
// `manade admin` calls them with.
package admin

import (
	_ "embed"
	"net/http"
	"reflect"
	"time"

	"github.com/cplieger/go/httpserver/v2"
	"github.com/cplieger/go/httpwire"
	"github.com/cplieger/manade/internal/codes"
)

// SocketPath is the admin socket, in the directory the image makes for it.
const SocketPath = "/run/manade-admin/admin.sock"

// Document is the admin table's OpenAPI document, which cmd/wiregen writes
// from Table.
//
//go:embed openapi.json
var Document []byte

// bySocket admits every row: the socket's peer check admits the caller
// before any row runs.
var bySocket = httpwire.Access{Class: httpwire.Public}

const bySocketDoc = " The request is authenticated by the admin socket's peer check."

// HostTokenRequest asks for a host's join token.
type HostTokenRequest struct {
	Name string `json:"name"`
	// CopySettingsFrom names the host whose settings the new host takes.
	CopySettingsFrom string `json:"copy_settings_from,omitempty"`
}

// JoinToken is a join token as it is shown, once.
type JoinToken struct {
	ExpiresAt time.Time `json:"expires_at"`
	Name      string    `json:"name"`
	Token     string    `json:"token"`
}

// Table answers the admin socket's table.
func Table() *httpwire.Table {
	return &httpwire.Table{
		Catalog: codes.Catalog,
		Prefix:  "/v1",
		MaxBody: 4 << 10,
		Endpoints: []httpwire.Endpoint{
			{
				Name: "hosts.token", Method: http.MethodPost, Path: "/hosts/tokens", Access: bySocket,
				Summary:     "Create a host's join token",
				Description: "Answers a join token for the named host, shown only in this answer." + bySocketDoc,
				Request:     reflect.TypeFor[HostTokenRequest](), Response: reflect.TypeFor[JoinToken](),
				Codes: []httpserver.ErrorCode{codes.JoinTokenRefused},
			},
		},
	}
}
