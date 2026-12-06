package admin

import (
	"context"
	"net/http"

	"github.com/cplieger/go/httpserver/v2"
	"github.com/cplieger/go/httpwire"
	"github.com/cplieger/go/ownersock"
	"github.com/cplieger/manade/internal/codes"
)

// codeNotRun is httpwire's code for a request that ran nothing.
const codeNotRun = "internal_not_run"

// peerGuard admits a request only on a connection ownersock's peer check
// marked, so the table mounted on any other listener runs nothing.
type peerGuard struct{}

var _ httpwire.Guard = peerGuard{}

var anonymous = httpwire.Shape{Principal: httpwire.ShapeAnonymous}

func (peerGuard) Wrap(_ *httpwire.Endpoint, next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if _, ok := ownersock.Peer(r.Context()); !ok {
			codes.Catalog.WriteError(w, r, &httpwire.Error{Code: codeNotRun, Message: "the admin table answers only on the admin socket"})
			return
		}
		next.ServeHTTP(w, r)
	})
}

func (peerGuard) Codes(httpwire.Access) []httpserver.ErrorCode {
	return []httpserver.ErrorCode{codeNotRun}
}
func (peerGuard) Shape(*http.Request) httpwire.Shape                    { return anonymous }
func (peerGuard) AccountHint(*http.Request) (hint string, session bool) { return "", false }
func (peerGuard) Scheme(*http.Request) string                           { return "" }
func (peerGuard) Shapes() []httpwire.Shape                              { return []httpwire.Shape{anonymous} }
func (peerGuard) Admits(httpwire.Shape, httpwire.Access) bool           { return true }

// Person is never asked: no admin row needs a person.
func (peerGuard) Person(context.Context) error {
	return &httpwire.Error{Code: codeNotRun, Message: "the admin socket has no person"}
}
