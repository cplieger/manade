package hostapi

import (
	"context"
	"net"
	"net/http"

	"github.com/cplieger/go/httpserver/v3"
	"github.com/cplieger/go/httpwire"
	"github.com/cplieger/manade/internal/codes"
)

// codeNotRun is httpwire's code for a request that ran nothing.
const codeNotRun = "internal_not_run"

type linkKey struct{}

// OverLink is the http.Server ConnContext of the one server that answers
// the host table on the connection the host opened to its control plane.
// The table answers internal_not_run on a connection it did not mark.
func OverLink(ctx context.Context, _ net.Conn) context.Context {
	return context.WithValue(ctx, linkKey{}, true)
}

// linkGuard admits a request only on a connection OverLink marked, so the
// table mounted on any other server runs nothing. Every row is Public: the
// link admitted its control plane before any request arrived.
type linkGuard struct{}

var _ httpwire.Guard = linkGuard{}

var anonymous = httpwire.Shape{Principal: httpwire.ShapeAnonymous}

func (linkGuard) Wrap(_ *httpwire.Endpoint, next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Context().Value(linkKey{}) == nil {
			codes.Catalog.WriteError(w, r, &httpwire.Error{Code: codeNotRun, Message: "the host API answers only on its link to the control plane"})
			return
		}
		next.ServeHTTP(w, r)
	})
}

func (linkGuard) Codes(httpwire.Access) []httpserver.ErrorCode {
	return []httpserver.ErrorCode{codeNotRun}
}
func (linkGuard) Shape(*http.Request) httpwire.Shape                    { return anonymous }
func (linkGuard) AccountHint(*http.Request) (hint string, session bool) { return "", false }
func (linkGuard) Scheme(*http.Request) string                           { return "" }
func (linkGuard) Shapes() []httpwire.Shape                              { return []httpwire.Shape{anonymous} }
func (linkGuard) Admits(httpwire.Shape, httpwire.Access) bool           { return true }

// Person is never asked: no host row needs a person.
func (linkGuard) Person(context.Context) error {
	return &httpwire.Error{Code: codeNotRun, Message: "the host API has no person"}
}
