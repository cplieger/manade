package host

import (
	"bufio"
	"bytes"
	"context"
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/netip"
	"strings"
	"time"

	"github.com/cplieger/go/httpclient/v2"
	"github.com/cplieger/manade/internal/hostapi"
)

const (
	// echoInterval is how often a host with internet asks its echo endpoint,
	// so a changed address or prefix is followed.
	echoInterval = 10 * time.Minute
	// echoTimeout bounds one ask, its retries included.
	echoTimeout = time.Minute
	// echoLimit caps the echo's body, a few hundred bytes.
	echoLimit = 64 << 10
)

// echoFunc answers the body of a GET of url made over network, tcp4 or
// tcp6, alone.
type echoFunc func(ctx context.Context, network, url string) ([]byte, error)

// echoDirect answers the echoFunc whose connections go direct: through a
// proxy the echo would show the proxy's address.
func echoDirect() echoFunc {
	var d net.Dialer
	clients := map[string]*http.Client{}
	for _, network := range []string{"tcp4", "tcp6"} {
		clients[network] = &http.Client{Transport: &http.Transport{
			DialContext: func(ctx context.Context, _, addr string) (net.Conn, error) {
				return d.DialContext(ctx, network, addr)
			},
			ForceAttemptHTTP2:   true,
			TLSHandshakeTimeout: 10 * time.Second,
			IdleConnTimeout:     90 * time.Second,
		}, Timeout: 2 * echoTimeout, CheckRedirect: httpclient.DefaultRedirectPolicy}
	}
	return func(ctx context.Context, network, url string) ([]byte, error) {
		return httpclient.GetBytes(ctx, clients[network], url, httpclient.WithMaxBodyBytes(echoLimit))
	}
}

// askEcho asks echo at url over network for the address it sees the host
// at, its `ip=` line. An error names the endpoint by its variable and never
// carries the URL, which may hold a credential, or the endpoint's own text.
func askEcho(ctx context.Context, echo echoFunc, network, url string) (netip.Addr, error) {
	ctx, cancel := context.WithTimeout(ctx, echoTimeout)
	defer cancel()
	body, err := echo(ctx, network, url)
	if err != nil {
		if errors.Is(err, context.DeadlineExceeded) {
			return netip.Addr{}, errors.New("MANADE_ADDRESS_ECHO did not answer in time")
		}
		return netip.Addr{}, fmt.Errorf("MANADE_ADDRESS_ECHO could not be reached over %s", map[string]string{"tcp4": "IPv4", "tcp6": "IPv6"}[network])
	}
	sc := bufio.NewScanner(bytes.NewReader(body))
	for sc.Scan() {
		v, ok := strings.CutPrefix(strings.TrimSpace(sc.Text()), "ip=")
		if !ok {
			continue
		}
		a, err := netip.ParseAddr(v)
		if err != nil {
			return netip.Addr{}, errors.New("MANADE_ADDRESS_ECHO answered an ip= line that is not an address")
		}
		return a.Unmap(), nil
	}
	return netip.Addr{}, errors.New("MANADE_ADDRESS_ECHO answered no ip= line")
}

// ask64 asks echo at url over IPv6 and answers the /64 of the address it
// sees, the machine's.
func ask64(ctx context.Context, echo echoFunc, url string) (netip.Prefix, error) {
	a, err := askEcho(ctx, echo, "tcp6", url)
	switch {
	case err != nil:
		return netip.Prefix{}, err
	case a.Is4():
		return netip.Prefix{}, errors.New("MANADE_ADDRESS_ECHO answered an IPv4 address, so the machine's /64 is unknown; give the host IPv6 egress or set a MANADE_ADDRESS_ECHO that answers over IPv6")
	case !globalUnicast6.Contains(a):
		return netip.Prefix{}, errors.New("MANADE_ADDRESS_ECHO answered an address that is not a global IPv6 address")
	}
	return netip.PrefixFrom(a, 64).Masked(), nil
}

var globalUnicast6 = netip.MustParsePrefix("2000::/3")

// learned64 is the machine's /64 as last learned, or why it is unknown.
type learned64 struct {
	err    error
	prefix netip.Prefix
}

// unasked64 is what a posture holds before it asks its echo endpoint.
func unasked64() *learned64 {
	return &learned64{err: errors.New("the host has not asked its echo endpoint yet")}
}

// learn64 asks the host's echo endpoint for posture p at once and every echoInterval until
// ctx ends, answering nil then. A changed /64 loads the rules again, and a
// failed load ends it with the failure. A failed ask forgets the /64 and
// loads the rules that drop job IPv6: the prefix may have rotated unseen,
// and the old /64's drop would let the new LAN prefix through.
func (n *hostNet) learn64(ctx context.Context, p *posture) error {
	t := time.NewTicker(echoInterval)
	defer t.Stop()
	for {
		if err := n.learnOnce(ctx, p); err != nil {
			return err
		}
		select {
		case <-ctx.Done():
			return nil
		case <-t.C:
		}
	}
}

func (n *hostNet) learnOnce(ctx context.Context, p *posture) error {
	got, err := ask64(ctx, n.echo, n.echoURL)
	if ctx.Err() != nil {
		return nil
	}
	old := p.self64.Load()
	next := &learned64{prefix: got}
	switch {
	case err != nil:
		n.log.Warn("host.ipv6_prefix.learn_failed", "detail", "the IPv6 of jobs stays dropped until the machine's /64 is known", "error", err)
		next = &learned64{err: err}
		if !old.prefix.IsValid() {
			p.self64.Store(next)
			return nil
		}
	case got == old.prefix:
		return nil
	default:
		n.log.Info("host.ipv6_prefix.learned", "prefix", got, "was", old.prefix)
	}
	err = p.guard.refresh(ctx, func() { p.self64.Store(next) })
	if ctx.Err() != nil {
		// A change or a stop ended the posture mid-load: a change loads the next posture's rules, a stop takes the daemon down.
		return nil
	}
	return err
}

// iPv6Status answers the learned /64 or why it is unknown, on a posture with
// ipv6 and internet; nil on any other. It waits on nothing a change does.
func (n *hostNet) iPv6Status() *hostapi.IPv6Status {
	p := n.posture.Load()
	if !p.learns64 {
		return nil
	}
	l := p.self64.Load()
	if l.prefix.IsValid() {
		return &hostapi.IPv6Status{Prefix: l.prefix}
	}
	return &hostapi.IPv6Status{Reason: l.err.Error()}
}
