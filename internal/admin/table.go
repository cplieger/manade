// Package admin is the admin socket's table: the host-only verbs that need
// no principal, served on ownersock's peer-checked socket, and the client
// `manade admin` calls them with.
package admin

import (
	_ "embed"
	"net/http"
	"reflect"
	"time"

	"github.com/cplieger/go/errcode"
	"github.com/cplieger/go/httpwire"
	"github.com/cplieger/manade/internal/codes"
)

// SocketPath is the admin socket, in the directory the image makes for it.
const SocketPath = "/run/manade-admin/admin.sock"

// document is the admin table's OpenAPI document, which cmd/wiregen writes
// from Table.
//
//go:embed openapi.gen.json
var document []byte

// bySocket admits every row: the socket's peer check admits the caller
// before any row runs.
var bySocket = httpwire.Access{Class: httpwire.Public}

const bySocketDoc = " The request is authenticated by the admin socket's peer check."

// HostTokenRequest asks for a host's join token.
type HostTokenRequest struct {
	Name string `json:"name"`
}

// JoinToken is a join token as it is shown, once.
type JoinToken struct {
	ExpiresAt time.Time `json:"expires_at"`
	Name      string    `json:"name"`
	Token     string    `json:"token"`
}

// Table answers the admin socket's table. It has no prefix because the
// socket serves this table alone.
func Table() *httpwire.Table {
	return &httpwire.Table{
		Catalog: codes.Catalog,
		MaxBody: 4 << 10,
		Areas: []httpwire.Area{
			{Name: "hosts", Description: "The runner hosts the control plane enrols, and the join tokens they enrol with."},
		},
		Endpoints: []httpwire.Endpoint{
			{
				Name: "hosts.issue_token", Method: http.MethodPost, Path: "/hosts/issue-token", Access: bySocket,
				Summary:     "Issue a host's join token",
				Description: "Answers a join token for the named host, shown only in this answer. While an earlier token for the name is neither used, cancelled nor expired, a new one is refused with host_name_in_use." + bySocketDoc,
				Request:     reflect.TypeFor[HostTokenRequest](), Response: reflect.TypeFor[JoinToken](),
				Codes:     []errcode.Code{codes.JoinTokenRefused, codes.HostAddressUnusable, codes.HostNameInUse, codes.HostListenerDown},
				ShownOnce: true,
			},
		},
	}
}
