package signin

import (
	"context"
	"crypto/tls"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"testing"

	"github.com/cplieger/access"
	"github.com/cplieger/access/account"
)

// Who comes past a proxy is never a person at home, whose first setup needs no code: not even
// where the proxy does not say for whom it asks.
func TestWhoComesPastAProxy(t *testing.T) {
	proxy, home, away := netip.MustParseAddr("192.168.1.9"), netip.MustParseAddr("192.168.1.20"), netip.MustParseAddr("203.0.113.7")
	of := client(func() []netip.Prefix { return []netip.Prefix{netip.PrefixFrom(proxy, 32)} })
	needed := codeNeeded(func(context.Context) bool { return false })
	for _, tc := range []struct {
		name   string
		peer   netip.Addr
		header map[string]string
		want   access.ClientAddr
		tls    bool
		code   bool
	}{
		{"at home", home, nil, access.ClientAddr{Peer: home, Direct: true, Secure: true}, true, false},
		{"at home over http", home, nil, access.ClientAddr{Peer: home, Direct: true}, false, false},
		{"from the internet", away, nil, access.ClientAddr{Peer: away, Direct: true, Secure: true}, true, true},
		{"a proxy that nobody has named", home, map[string]string{"X-Forwarded-For": "203.0.113.7", "X-Forwarded-Proto": "https"}, access.ClientAddr{Peer: home}, false, true},
		{"the proxy, for somebody at home", proxy, map[string]string{"X-Forwarded-For": "192.168.1.20", "X-Forwarded-Proto": "https"}, access.ClientAddr{Peer: proxy, Forwarded: home, Secure: true}, false, true},
		{"the proxy, for http", proxy, map[string]string{"X-Forwarded-For": "203.0.113.7", "X-Forwarded-Proto": "http"}, access.ClientAddr{Peer: proxy, Forwarded: away}, true, true},
		{"the proxy, for nobody it names", proxy, map[string]string{"X-Forwarded-Proto": "https"}, access.ClientAddr{Peer: proxy, Secure: true}, false, true},
		{"beside the proxy, for itself", proxy, nil, access.ClientAddr{Peer: proxy, Secure: true}, true, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			r := httptest.NewRequestWithContext(t.Context(), http.MethodPost, "/api/auth/setup/password", http.NoBody)
			r.RemoteAddr = netip.AddrPortFrom(tc.peer, 40000).String()
			if tc.tls {
				r.TLS = &tls.ConnectionState{}
			}
			for k, v := range tc.header {
				r.Header.Set(k, v)
			}
			got := of(r)
			if got != tc.want {
				t.Errorf("the client is %+v, want %+v", got, tc.want)
			}
			who := account.Client{Host: "192.168.1.5:29260", Secure: got.Secure, Direct: got.Direct, Peer: got.Peer, Forwarded: got.Forwarded}
			if code := needed(t.Context(), who); code != tc.code {
				t.Errorf("a code is needed: %v, want %v", code, tc.code)
			}
		})
	}
}
