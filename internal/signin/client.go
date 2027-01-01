package signin

import (
	"net/http"
	"net/netip"

	"github.com/cplieger/access"
	"github.com/cplieger/go/httpserver/v3"
)

// client answers how a request came past the reverse proxies of now, so that the wrong
// passwords of one person behind a proxy hold up nobody else there.
func client(proxies func() []netip.Prefix) func(*http.Request) access.ClientAddr {
	return func(r *http.Request) access.ClientAddr {
		var trusted []netip.Prefix
		if proxies != nil {
			trusted = proxies()
		}
		by := httpserver.ResolveClient(r, trusted...)
		c := access.ClientAddr{Peer: by.Peer, Secure: r.TLS != nil}
		switch {
		case by.Forwarded:
			c.Forwarded, c.Secure = by.IP, by.ForwardedHTTPS
		case by.PeerTrusted && by.ForwardingSeen:
			c.Secure = by.ForwardedHTTPS
		case by.PeerTrusted: // a neighbour of the proxy, calling for itself
		default:
			c.Direct = !by.UntrustedForwarding && !by.ForwardingSeen
		}
		return c
	}
}
