package host

import (
	"bufio"
	"bytes"
	"context"
	"errors"
	"net"
	"net/http"
	"net/netip"
	"strings"
	"time"

	"github.com/cplieger/go/httpclient/v2"
	"github.com/cplieger/manade/internal/hostapi"
)

const (
	// echoInterval is how often a host with ipv6 and internet asks its
	// echo endpoint, so a rotated prefix is followed.
	echoInterval = 10 * time.Minute
	// echoTimeout bounds one ask, its retries included.
	echoTimeout = time.Minute
	// echoLimit caps the echo's body, a few hundred bytes.
	echoLimit = 64 << 10
)

// echoFunc answers the body of a GET of url made over IPv6 only.
type echoFunc func(ctx context.Context, url string) ([]byte, error)

// echoOverIPv6 answers the echoFunc whose connections are IPv6 only and go
// direct: through a proxy the echo would show the proxy's address.
func echoOverIPv6() echoFunc {
	var d net.Dialer
	tr := &http.Transport{
		DialContext: func(ctx context.Context, _, addr string) (net.Conn, error) {
			return d.DialContext(ctx, "tcp6", addr)
		},
		ForceAttemptHTTP2:   true,
		TLSHandshakeTimeout: 10 * time.Second,
		IdleConnTimeout:     90 * time.Second,
	}
	client := &http.Client{Transport: tr, Timeout: 2 * echoTimeout, CheckRedirect: httpclient.DefaultRedirectPolicy}
	return func(ctx context.Context, url string) ([]byte, error) {
		return httpclient.GetBytes(ctx, client, url, httpclient.WithMaxBodyBytes(echoLimit))
	}
}

// ask64 asks echo at url for the host's IPv6 egress address, its `ip=`
// line, and answers that address's /64, the machine's. An error names the
// endpoint by its variable and never carries the URL, which may hold a
// credential, or the endpoint's own text.
func ask64(ctx context.Context, echo echoFunc, url string) (netip.Prefix, error) {
	ctx, cancel := context.WithTimeout(ctx, echoTimeout)
	defer cancel()
	body, err := echo(ctx, url)
	if err != nil {
		if errors.Is(err, context.DeadlineExceeded) {
			return netip.Prefix{}, errors.New("MANADE_IPV6_ECHO did not answer in time")
		}
		return netip.Prefix{}, errors.New("MANADE_IPV6_ECHO could not be reached over IPv6")
	}
	sc := bufio.NewScanner(bytes.NewReader(body))
	for sc.Scan() {
		v, ok := strings.CutPrefix(strings.TrimSpace(sc.Text()), "ip=")
		if !ok {
			continue
		}
		a, err := netip.ParseAddr(v)
		switch {
		case err != nil:
			return netip.Prefix{}, errors.New("MANADE_IPV6_ECHO answered an ip= line that is not an address")
		case a.Is4() || a.Is4In6():
			return netip.Prefix{}, errors.New("MANADE_IPV6_ECHO answered an IPv4 address, so the machine's /64 is unknown; give the host IPv6 egress or set a MANADE_IPV6_ECHO that answers over IPv6")
		case !globalUnicast6.Contains(a):
			return netip.Prefix{}, errors.New("MANADE_IPV6_ECHO answered an address that is not a global IPv6 address")
		}
		return netip.PrefixFrom(a, 64).Masked(), nil
	}
	return netip.Prefix{}, errors.New("MANADE_IPV6_ECHO answered no ip= line")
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
		n.log.Warn("The machine's IPv6 /64 was not learned; job IPv6 stays dropped until it is", "cause", err)
		next = &learned64{err: err}
		if !old.prefix.IsValid() {
			p.self64.Store(next)
			return nil
		}
	case got == old.prefix:
		return nil
	default:
		n.log.Info("Learned the machine's IPv6 /64", "prefix", got, "was", old.prefix)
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
