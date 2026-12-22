// Package connerr renders a connection's failure as its class: the text Go
// gives a dial, a TLS handshake or a read names addresses, socket paths,
// URLs and certificate names, which are settings or the peer's.
package connerr

import (
	"errors"
	"io"
	"net"
	"net/url"

	"github.com/cplieger/go/httpclient/v2"
	"github.com/cplieger/go/slogx"
)

// Wrap answers err rendered as prefix and its class, or nil for nil. It
// unwraps to err, so errors.Is and errors.As still read it.
func Wrap(prefix string, err error) error {
	if err == nil {
		return nil
	}
	return &classed{prefix: prefix, err: err}
}

// Fixed is a failure manade words itself, in fixed text that carries no
// setting or peer value, which Wrap renders as it is.
type Fixed string

func (f Fixed) Error() string { return string(f) }

type classed struct {
	err    error
	prefix string
}

func (e *classed) Error() string { return e.prefix + ": " + class(e.err) }

func (e *classed) Unwrap() error { return e.err }

// causeTexts word httpclient's causes.
var causeTexts = map[httpclient.Cause]string{
	httpclient.CauseDNS:      "the name did not resolve",
	httpclient.CauseRefused:  "the connection was refused",
	httpclient.CauseReset:    "the connection was reset",
	httpclient.CauseTimeout:  "the connection timed out",
	httpclient.CauseTLS:      "the TLS handshake failed",
	httpclient.CauseTooLarge: "an answer was too large",
}

// class names err: manade's own Fixed words, a peer's TLS alert, a cause
// httpclient knows, a system error's own text, a closed connection, or what
// httpclient.LogSafeError renders from the error's types alone.
func class(err error) string {
	if f, ok := errors.AsType[Fixed](err); ok {
		return string(f)
	}
	// A peer's TLS alert is one of crypto/tls's fixed alert names, which
	// tells a refused certificate from any other handshake failure.
	if oe, ok := errors.AsType[*net.OpError](err); ok && oe.Op == "remote error" && oe.Err != nil {
		return "remote error: " + oe.Err.Error()
	}
	if text, ok := causeTexts[httpclient.CauseOf(err)]; ok {
		return text
	}
	if r := slogx.Reason(err); r != "" {
		return r
	}
	if errors.Is(err, io.EOF) || errors.Is(err, io.ErrUnexpectedEOF) || errors.Is(err, net.ErrClosed) {
		return "the connection closed"
	}
	if ue, ok := errors.AsType[*url.Error](err); ok {
		if ue.Err == nil {
			return "the connection failed"
		}
		return class(ue.Err)
	}
	if _, ok := errors.AsType[*net.OpError](err); ok {
		return "the connection failed"
	}
	return httpclient.LogSafeError(err).Error()
}
