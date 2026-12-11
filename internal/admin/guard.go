package admin

import (
	"net/http"

	"github.com/cplieger/go/errcode"
	"github.com/cplieger/go/httpwire"
	"github.com/cplieger/go/ownersock"
)

// codeNotRun is httpwire's code for a request that ran nothing.
const codeNotRun = "internal_not_run"

// peerGuard admits a request only on a connection ownersock's peer check
// marked, so the table mounted on any other listener runs nothing.
type peerGuard struct{}

var _ httpwire.Guard = peerGuard{}

func (peerGuard) Admit(r *http.Request, _ string, _ httpwire.Access, _ bool) httpwire.Admission {
	if _, ok := ownersock.Peer(r.Context()); !ok {
		return httpwire.Refuse(httpwire.Anonymous(), &httpwire.Error{Code: codeNotRun, Message: "the admin table answers only on the admin socket"}, "")
	}
	return httpwire.Admitted(r.Context(), httpwire.Anonymous(), "")
}

func (peerGuard) Codes(httpwire.Access) []errcode.Code {
	return []errcode.Code{codeNotRun}
}
