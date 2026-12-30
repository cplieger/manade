// Package connerr renders a connection's failure as one plain sentence: the text Go
// gives a dial, a TLS handshake or a read names addresses, socket paths,
// URLs and certificate names, which are settings or the peer's.
package connerr

import (
	"cmp"
	"errors"

	"github.com/cplieger/go/core/slogx"
	"github.com/cplieger/go/httpclient/v2"
)

// Wrap answers err rendered as prefix and its class, or nil for nil. It
// unwraps to err, so errors.Is and errors.As still read it.
func Wrap(prefix string, err error) error {
	if err == nil {
		return nil
	}
	return &classed{prefix: prefix, err: err}
}

// Fixed answers manade's own failure text as an error Wrap renders as
// written, so text must name no setting or peer value.
func Fixed(text string) error { return fixedError(text) }

type fixedError string

func (f fixedError) Error() string { return string(f) }

// Text answers the words Wrap or Fixed made in err's tree, else its
// errno's text, else "": never another error's own text, which can name a
// setting or a peer value.
func Text(err error) string {
	if c, ok := errors.AsType[*classed](err); ok {
		return c.Error()
	}
	if f, ok := errors.AsType[fixedError](err); ok {
		return string(f)
	}
	return slogx.Reason(err)
}

type classed struct {
	err    error
	prefix string
}

func (e *classed) Error() string { return e.prefix + ": " + class(e.err) }

func (e *classed) Unwrap() error { return e.err }

func class(err error) string {
	// An error Wrap already classed keeps its prefix, so a dial that failed
	// inside a renewal still names the renewal's step.
	if c, ok := errors.AsType[*classed](err); ok {
		return c.Error()
	}
	if httpclient.CauseOf(err) == httpclient.CauseUnknown {
		if f, ok := errors.AsType[fixedError](err); ok {
			return string(f)
		}
	}
	words := httpclient.Describe(err)
	if words == httpclient.CauseUnknown.Describe() { // such as a socket that is not there
		return cmp.Or(slogx.Reason(err), words)
	}
	return words
}
