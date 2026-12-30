package admin

import (
	"net/http"

	"github.com/cplieger/go/core/errcode"
	"github.com/cplieger/go/httpwire"
	"github.com/cplieger/go/ownersock"
)

// peerGuard admits a request only on a connection ownersock's peer check
// marked, so the table mounted on any other listener runs nothing. Codes
// declares no refusal, so the binder answers an unmarked one as 500
// internal_not_run, logged at Error naming the row: a table mounted on the
// wrong listener is a wiring fault.
type peerGuard struct{}

var _ httpwire.Guard = peerGuard{}

func (peerGuard) Admit(r *http.Request, _ string, _ httpwire.Access, _ bool) httpwire.Admission {
	if _, ok := ownersock.Peer(r.Context()); !ok {
		return httpwire.Refuse(httpwire.Anonymous(), &httpwire.Error{Code: httpwire.CodeInternalNotRun}, "")
	}
	return httpwire.Admitted(r.Context(), httpwire.Anonymous(), "")
}

func (peerGuard) Codes(httpwire.Access) []errcode.Code {
	return nil
}
