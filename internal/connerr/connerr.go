// Package connerr renders a connection's failure as its class: the text Go
// gives a dial, a TLS handshake or a read names addresses, socket paths,
// URLs and certificate names, which are settings or the peer's.
package connerr

import (
	"crypto/tls"
	"errors"
	"io"
	"net"
	"net/url"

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

// causeTexts word httpclient's causes.
var causeTexts = map[httpclient.Cause]string{
	httpclient.CauseDNS:      "the name did not resolve",
	httpclient.CauseRefused:  "the connection was refused",
	httpclient.CauseReset:    "the connection was reset",
	httpclient.CauseTimeout:  "the connection timed out",
	httpclient.CauseTLS:      "the TLS handshake failed",
	httpclient.CauseTooLarge: "an answer was too large",
}

// alerts holds the text crypto/tls gives each alert number: a TCP
// connection's alert is a private type that formats as tls.AlertError does.
var alerts = func() map[string]bool {
	m := make(map[string]bool, 256)
	for n := range 256 {
		m[tls.AlertError(n).Error()] = true
	}
	return m
}()

func class(err error) string {
	// An error Wrap already classed keeps its prefix, so a dial that failed
	// inside a renewal still names the renewal's step.
	if c, ok := errors.AsType[*classed](err); ok {
		return c.Error()
	}
	// A peer's TLS alert tells a refused certificate from any other
	// handshake failure.
	if oe, ok := errors.AsType[*net.OpError](err); ok && oe.Op == "remote error" && oe.Err != nil {
		if text := oe.Err.Error(); alerts[text] {
			return "remote error: " + text
		}
	}
	if text, ok := causeTexts[httpclient.CauseOf(err)]; ok {
		return text
	}
	if r := slogx.Reason(err); r != "" {
		return r
	}
	if f, ok := errors.AsType[fixedError](err); ok {
		return string(f)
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
