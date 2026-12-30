package hostapi

import (
	"context"
	"net"
	"net/http"

	"github.com/cplieger/go/core/errcode"
	"github.com/cplieger/go/httpwire"
)

type linkKey struct{}

// OverLink is the http.Server ConnContext of the one server that answers
// the host table on the connection the host opened to its control plane.
// The table answers internal_not_run on a connection it did not mark.
func OverLink(ctx context.Context, _ net.Conn) context.Context {
	return context.WithValue(ctx, linkKey{}, true)
}

// linkGuard admits a request only on a connection OverLink marked, so the
// table mounted on any other server runs nothing. Every row is Public: the
// link admitted its control plane before any request arrived. Codes
// declares no refusal, so the binder answers an off-link one as 500
// internal_not_run, logged at Error naming the row: a table mounted on the
// wrong server is a wiring fault.
type linkGuard struct{}

var _ httpwire.Guard = linkGuard{}

func (linkGuard) Admit(r *http.Request, _ string, _ httpwire.Access, _ bool) httpwire.Admission {
	if r.Context().Value(linkKey{}) == nil {
		return httpwire.Refuse(httpwire.Anonymous(), &httpwire.Error{Code: httpwire.CodeInternalNotRun}, "")
	}
	return httpwire.Admitted(r.Context(), httpwire.Anonymous(), "")
}

func (linkGuard) Codes(httpwire.Access) []errcode.Code {
	return nil
}
