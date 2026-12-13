package admin

import (
	"context"
	"errors"
	"log/slog"
	"net/http"

	"github.com/cplieger/go/errcode"
	"github.com/cplieger/go/httpwire"
	"github.com/cplieger/go/textsafe"
	"github.com/cplieger/manade/internal/codes"
	"github.com/cplieger/manade/internal/enrol"
	"github.com/cplieger/manade/internal/store"
)

// Options are what the admin table acts on.
type Options struct {
	// CreateToken makes a join token, the enrolment's.
	CreateToken func(context.Context, *enrol.TokenRequest) (enrol.JoinToken, error)
	// HostAddress answers pool.host_address, which a token's host dials
	// first.
	HostAddress func() string
	// Log is nil for slog.Default().
	Log *slog.Logger
}

type server struct {
	o   *Options
	log *slog.Logger
}

type none = httpwire.None

// Handler answers the admin table. Serve it only on ownersock's listener
// with ownersock.ConnContext: on any other connection every row answers
// internal_not_run.
func Handler(o *Options) http.Handler {
	s := &server{o: o, log: o.Log}
	if s.log == nil {
		s.log = slog.Default()
	}
	h, err := httpwire.New(Table(), []httpwire.Binding{httpwire.Bind("hosts.token", s.hostToken)},
		httpwire.WithSchema(document), httpwire.WithGuard(peerGuard{}), httpwire.WithLogger(s.log))
	if err != nil {
		panic("admin: the admin table does not bind: " + err.Error())
	}
	return h
}

func (s *server) hostToken(ctx context.Context, c httpwire.Call[none, none, HostTokenRequest, none]) (JoinToken, error) {
	q := &enrol.TokenRequest{
		By: store.Actor{Kind: store.ActorAdminSocket}, Name: c.Body.Name, Address: s.o.HostAddress(),
	}
	t, err := s.o.CreateToken(ctx, q)
	if fe, ok := errors.AsType[errcode.FieldErrors](err); ok {
		return JoinToken{}, &httpwire.Error{Code: codes.JoinTokenRefused, Message: "the join token is refused", Fields: fe}
	}
	if he, ok := errors.AsType[*httpwire.Error](err); ok {
		return JoinToken{}, he
	}
	if err != nil {
		s.log.WarnContext(ctx, "A join token could not be made", "error", textsafe.NewUntrusted(err.Error()))
		return JoinToken{}, &httpwire.Error{Code: codeInternal}
	}
	return JoinToken{ExpiresAt: t.ExpiresAt, Name: c.Body.Name, Token: t.Token}, nil
}

// codeInternal is httpwire's built-in code, which it exports no constant for.
const codeInternal errcode.Code = "internal_error"
