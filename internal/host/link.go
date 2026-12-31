package host

import (
	"cmp"
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/base64"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"net/http"
	"net/netip"
	"slices"
	"sync"
	"time"

	"github.com/cplieger/manade/internal/config"
	"github.com/cplieger/manade/internal/connerr"
	"github.com/cplieger/manade/internal/egress"
	"github.com/cplieger/manade/internal/hostapi"
	"github.com/cplieger/manade/internal/hostlink"
)

// renewBefore is how long before its certificate's NotAfter a host renews;
// renewRetry is the wait after a failed renewal.
const (
	renewBefore = 120 * 24 * time.Hour
	renewRetry  = 24 * time.Hour
)

// linkDialTimeout bounds a TCP dial and its TLS handshake.
const linkDialTimeout = 10 * time.Second

// joinMinWait is the first /enrol retry wait after an attempt that got no
// answer; a var so a test can shorten it.
var joinMinWait = time.Second

// joinMaxWait caps the /enrol retry wait as it doubles.
const joinMaxWait = 30 * time.Second

// decision is what a host's start makes of its environment and identity
// (the HOST_NAME naming rule).
type decision struct {
	// join is the token the host enrols with at this start, nil for none.
	join *hostlink.Token
	// name is the host's name for this run.
	name string
	// socket is the socket a socket host dials, empty on any other host.
	socket string
	// problem says why the host does not enrol or connect as asked.
	problem string
	// connect says the host connects over its identity.
	connect bool
}

// decide applies the HOST_NAME rule to self and id, nil for no identity.
func decide(self *config.Self, id *identity) decision {
	tok, problem := tokenOf(self)
	if tok != nil && id != nil && tok.Spent() == [32]byte(id.Token) {
		tok = nil
	}
	switch {
	case self.ControlPlane.Socket != "" && (id != nil || tok != nil):
		return decision{name: cmp.Or(nameOf(id), self.Name), problem: "CONTROL_PLANE names a socket, which only a host with no identity and no join code dials; unset it to dial the control plane over TLS"}
	case id == nil && tok == nil:
		return decideSocket(self, problem)
	case id == nil:
		if self.NameSet && self.Name != tok.Name {
			return decision{name: self.Name, problem: "the join code names another host than HOST_NAME; give it a code for HOST_NAME, or unset HOST_NAME"}
		}
		return decision{name: tok.Name, join: tok}
	}
	return decideEnrolled(self, id, tok, problem)
}

// decideSocket is rule 1: no identity and no usable token.
func decideSocket(self *config.Self, problem string) decision {
	if self.ControlPlane.Addr != "" {
		return decision{name: self.Name, problem: cmp.Or(problem, "CONTROL_PLANE names a TCP address, which a host reaches only once enrolled: give it a join code")}
	}
	if problem != "" {
		return decision{name: self.Name, problem: problem}
	}
	return decision{name: self.Name, socket: cmp.Or(self.ControlPlane.Socket, hostlink.SocketPath)}
}

// decideEnrolled is rules 3 and 4: a host holding identity id, with tok a
// token it has not spent, nil for none.
func decideEnrolled(self *config.Self, id *identity, tok *hostlink.Token, problem string) decision {
	switch {
	case !self.NameSet || self.Name == id.Name:
		if self.JoinTokenProblem != "" {
			problem = ""
		}
		d := decision{name: id.Name, connect: true, problem: problem}
		if tok != nil && tok.Name == id.Name {
			d.join = tok
		} else if tok != nil {
			d.problem = "the join code names another host than the one this host is enrolled as; it keeps connecting as its enrolled name"
		}
		return d
	case tok != nil && tok.Name == self.Name:
		return decision{name: self.Name, join: tok}
	case tok != nil:
		return decision{name: self.Name, problem: "HOST_NAME names another host than the one this host is enrolled as, and the join code names a third; give it a code for HOST_NAME"}
	}
	return decision{name: self.Name, problem: "HOST_NAME names another host than the one this host is enrolled as; give it a join code for HOST_NAME to move it, or set HOST_NAME back" + aside(problem)}
}

// aside is a further problem in brackets, "" for none.
func aside(problem string) string {
	if problem == "" {
		return ""
	}
	return " (" + problem + ")"
}

func nameOf(id *identity) string {
	if id == nil {
		return ""
	}
	return id.Name
}

// tokenOf parses self's join code, nil with the reason when it does not
// parse.
func tokenOf(self *config.Self) (tok *hostlink.Token, problem string) {
	raw := self.JoinToken.Reveal()
	if raw == "" {
		return nil, self.JoinTokenProblem
	}
	parsed, err := hostlink.ParseToken(raw)
	if err != nil {
		return nil, "JOIN_CODE: " + err.Error()
	}
	return &parsed, ""
}

// link is a host's identity and how it reaches its control plane: its
// enrolment, its renewal and the order it dials its addresses in.
type link struct {
	self *config.Self
	log  *slog.Logger
	now  func() time.Time
	// dial opens a TCP connection to addr, the supervisor's marked dialer
	// in production; read under mu.
	dial func(ctx context.Context, addr string) (net.Conn, error)
	// lookup finds the addresses of a control plane's name; set before run.
	lookup func(ctx context.Context, name string) ([]netip.Addr, error)
	up     *hostlink.Uplink
	// changed is told, outside mu, of each change of dials' answer, and reports whether
	// the rules took it; set before run, nil in tests.
	changed func() bool
	// rearm wakes the renewal timer once renewAt changes.
	rearm chan struct{}
	// id is the identity file's, nil for none.
	id *identity
	// renewFail is the last failed renewal, nil once one is written.
	renewFail *hostapi.LinkFailure
	path      string
	// joinProblem is an enrolment's refusal or failed answer, kept until a
	// later identity write succeeds; joinWait is its last unanswered try.
	joinProblem, joinWait string
	// names holds, by name:port, where the control plane is.
	names   map[string]named
	renewAt time.Time
	d       decision
	// mu guards every field below up and serialises the identity file's
	// writes.
	mu sync.Mutex
}

// newLink reads the identity at path and decides what self's host does at
// this start. An identity file that is not one whole identity is an error.
func newLink(ctx context.Context, self *config.Self, path string, log *slog.Logger) (*link, error) {
	id, found, err := readIdentity(ctx, path)
	if err != nil {
		return nil, err
	}
	l := &link{self: self, path: path, log: cmp.Or(log, slog.Default()), now: time.Now, rearm: make(chan struct{}, 1), names: map[string]named{}}
	l.dial = func(ctx context.Context, addr string) (net.Conn, error) {
		return controlPlaneDialer().DialContext(ctx, "tcp", addr)
	}
	if found {
		l.id = &id
		for addr, proven := range id.Addresses {
			l.names[addr] = named{proven: proven}
		}
		l.armFrom(&id)
	}
	l.d = decide(self, l.id)
	switch {
	case l.d.problem != "" && !l.d.connect:
		l.log.Error("host.link.not_configured", "detail", "the host does not connect until its environment is put right and it starts again", "problem", l.d.problem)
	case l.d.problem != "":
		l.log.Warn("host.link.other_way", "detail", "the host does not connect as its environment asks", "problem", l.d.problem)
	case self.JoinTokenProblem != "":
		l.log.Warn("host.join_code.unreadable", "detail", "this host has joined and connects without a code; take the setting out unless it shall join again", "problem", self.JoinTokenProblem)
	}
	return l, nil
}

// name answers the host's name for this run.
func (l *link) name() string {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.d.name
}

// armFrom arms the renewal at id's certificate's NotAfter less renewBefore;
// mu is held or l is not shared yet.
func (l *link) armFrom(id *identity) {
	if c, err := x509.ParseCertificate(id.Cert); err == nil {
		l.renewAt = c.NotAfter.Add(-renewBefore)
	}
}

// renewDue reports a renewal the next dial makes before its upgrade.
func (l *link) renewDue() bool {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.id != nil && !l.now().Before(l.renewAt)
}

func (l *link) wake() {
	select {
	case l.rearm <- struct{}{}:
	default:
	}
}

// targets answers what the next redial tries, in order: the socket, or
// CONTROL_PLANE alone, or the newest address then the last good one.
// A saved address that no host could dial is skipped, as the egress rules' dial sets skip
// it.
func (l *link) targets() []hostlink.Target {
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.d.socket != "" {
		return hostlink.One(l.d.socket, dialSocket(l.d.socket, hostlink.SocketUID))()
	}
	if !l.d.connect || l.id == nil {
		return nil
	}
	addrs := []string{l.id.Newest, l.id.LastGood}
	if a := l.self.ControlPlane.Addr; a != "" {
		addrs = []string{a}
	}
	var out []hostlink.Target
	for _, a := range addrs {
		if a == "" || config.CheckDialAddress(a) != nil || (len(out) > 0 && out[0].Addr == a) {
			continue
		}
		out = append(out, hostlink.Target{Addr: a, Dial: func(ctx context.Context) (net.Conn, error) { return l.dialTLS(ctx, a) }})
	}
	return out
}

// dials answers the dial targets that fill the exception sets and
// whether the host is enrolled, which a socket host is not:
// CONTROL_PLANE alone when set, otherwise the newest and last good
// addresses while the host connects over its identity and the join
// token's address while it may enrol with it.
func (l *link) dials() (egress.Dials, bool) {
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.d.socket != "" || (l.id == nil && l.d.join == nil) {
		return egress.Dials{}, false
	}
	var d egress.Dials
	switch {
	case l.self.ControlPlane.Addr != "":
		if l.d.connect || l.d.join != nil {
			d.Newest = l.withFound(l.self.ControlPlane.Addr)
		}
		return d, true
	case l.d.connect:
		d.Newest, d.LastGood = l.withFound(l.id.Newest), l.withFound(l.id.LastGood)
	}
	if l.d.join != nil {
		d.Join = l.withFound(l.d.join.Address)
	}
	return d, true
}

// withFound is addr as egress.Dials has it, a name with its addresses; mu is held.
func (l *link) withFound(addr string) string {
	n := l.names[addr]
	all := slices.Concat(n.addrs, n.proven)
	slices.SortFunc(all, netip.Addr.Compare)
	return egress.Dial(addr, slices.Compact(all))
}

// maxFound is how many addresses of a name in each family a host dials.
const maxFound = 8

// candidates answers what a dial of addr tries in turn, each ip:port. The addresses of a
// name are looked up first, and stand in the rules before the host dials them: jobs are
// kept away from each.
func (l *link) candidates(ctx context.Context, addr string) ([]string, error) {
	name, port, ok := config.DialName(addr)
	if !ok {
		return []string{addr}, nil
	}
	addrs, err := l.lookup(ctx, name)
	if err == nil && len(addrs) == 0 {
		err = connerr.Fixed("no address")
	}
	if err != nil {
		return nil, connerr.Wrap("looking up the control plane's name", err)
	}
	addrs = inTurn(addrs)
	if !l.found(ctx, addr, addrs, false) {
		return nil, errRules
	}
	out := make([]string, len(addrs))
	for i, a := range addrs {
		out[i] = netip.AddrPortFrom(a, port).String()
	}
	return out, nil
}

// errRules is a dial that the host does not make, since the rules did not take its address.
var errRules = connerr.Fixed("the egress rules could not be loaded for the control plane's address")

// inTurn answers addrs without repeats in the order in which they are tried.
func inTurn(addrs []netip.Addr) []netip.Addr {
	out := make([]netip.Addr, 0, 2*maxFound)
	for _, is4 := range []bool{true, false} {
		var family []netip.Addr
		for _, a := range addrs {
			if a = a.Unmap(); a.Is4() == is4 {
				family = append(family, a)
			}
		}
		slices.SortFunc(family, netip.Addr.Compare)
		family = slices.Compact(family)
		out = append(out, family[:min(len(family), maxFound)]...)
	}
	return out
}

// named is a control plane's name: the addresses that its last lookup found, and those
// where the control plane is as far as the host knows.
type named struct{ addrs, proven []netip.Addr }

// found has the rules hold addrs for the name addr, and reports whether they do. With
// proven the control plane has answered at one of them. Until then those where it answered
// last stay beside them, and those of a family that addrs lack also after that: a wrong
// answer or half of one opens no job a way to it. The proven ones are saved for the next
// start, whose rules stand before the first lookup.
func (l *link) found(ctx context.Context, addr string, addrs []netip.Addr, proven bool) bool {
	l.mu.Lock()
	n, before := l.names[addr], l.withFound(addr)
	if n.addrs = addrs; proven {
		n.proven = renewed(n.proven, addrs)
	}
	l.names[addr] = n
	changed := l.withFound(addr) != before
	if proven && l.id != nil && !slices.Equal(n.proven, l.id.Addresses[addr]) { // also after a write that failed
		next := *l.id
		next.Addresses = l.provenOf(next.Newest, next.LastGood, addr)
		l.writeLocked(ctx, &next, "addresses of the control plane's name")
	}
	l.mu.Unlock()
	return !changed || l.tell()
}

// renewed is addrs with those of old whose family addrs lack.
func renewed(old, addrs []netip.Addr) []netip.Addr {
	kept := slices.DeleteFunc(slices.Clone(old), func(o netip.Addr) bool {
		return slices.ContainsFunc(addrs, func(a netip.Addr) bool { return a.Is4() == o.Is4() })
	})
	return inTurn(slices.Concat(addrs, kept))
}

// provenOf is what an identity keeps of the names among dials; mu is held.
func (l *link) provenOf(dials ...string) map[string][]netip.Addr {
	out := map[string][]netip.Addr{}
	for _, addr := range dials {
		if n := l.names[addr]; len(n.proven) > 0 {
			out[addr] = n.proven
		}
	}
	return out
}

// share gives one of n tries its part of the time that ctx has left.
func share(ctx context.Context, n int) (context.Context, context.CancelFunc) {
	end, ok := ctx.Deadline()
	if !ok {
		return context.WithCancel(ctx)
	}
	return context.WithTimeout(ctx, time.Until(end)/time.Duration(n))
}

// tell reports whether the rules took the change.
func (l *link) tell() bool { return l.changed == nil || l.changed() }

// dialer answers the TCP dial function.
func (l *link) dialer() func(ctx context.Context, addr string) (net.Conn, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.dial
}

// dialTLS opens a connection to addr under the host's identity, renewing on
// it first when a renewal is due. A written renewal closes that connection
// and dials again at once with the new certificate.
func (l *link) dialTLS(ctx context.Context, addr string) (net.Conn, error) {
	l.mu.Lock()
	if l.id == nil {
		l.mu.Unlock()
		return nil, connerr.Fixed("the host holds no identity")
	}
	id := *l.id
	l.mu.Unlock()
	cert, key, ca, err := id.tlsParts()
	if err != nil {
		return nil, err
	}
	conn, err := l.handshake(ctx, addr, hostlink.IdentityTLS(&cert, ca, l.now))
	if err != nil || !l.renewDue() {
		return conn, err
	}
	written, err := l.renew(ctx, conn, &id, key, ca)
	switch {
	case err != nil:
		_ = conn.Close()
		return nil, err
	case written:
		_ = conn.Close()
		return l.dialTLS(ctx, addr)
	}
	return conn, nil
}

// handshake dials addr and completes a TLS handshake under cfg inside
// linkDialTimeout, at the first of its addresses where that succeeds.
func (l *link) handshake(ctx context.Context, addr string, cfg *tls.Config) (*tls.Conn, error) {
	dctx, cancel := context.WithTimeout(ctx, linkDialTimeout)
	defer cancel()
	tries, err := l.candidates(dctx, addr)
	if err != nil {
		return nil, err
	}
	var failed error
	for i, at := range tries {
		conn, answered, err := l.try(dctx, at, len(tries)-i, cfg)
		if err == nil {
			if at != addr && !l.found(ctx, addr, addrsOf(tries), true) {
				_ = conn.Close()
				return nil, errRules
			}
			return conn, nil
		}
		if failed == nil || answered { // what a control plane says tells more than silence
			failed = err
		}
	}
	return nil, failed
}

func addrsOf(tries []string) (out []netip.Addr) {
	for _, at := range tries {
		if ap, err := netip.ParseAddrPort(at); err == nil {
			out = append(out, ap.Addr())
		}
	}
	return out
}

// try is one handshake at an address, one of left that share ctx's time. answered reports
// a program that took the connection.
func (l *link) try(ctx context.Context, at string, left int, cfg *tls.Config) (_ *tls.Conn, answered bool, err error) {
	ctx, cancel := share(ctx, left)
	defer cancel()
	raw, err := l.dialer()(ctx, at)
	if err != nil {
		return nil, false, err
	}
	conn := tls.Client(raw, cfg)
	if err := conn.HandshakeContext(ctx); err != nil {
		_ = raw.Close()
		return nil, true, err
	}
	return conn, true, nil
}

// renew runs /renew on conn for id: written once the new certificate is in
// the identity file. An error is a connection that cannot be upgraded: an
// unanswered renewal, or the control plane's refusal of the certificate
// read in place of the answer. Any other failure leaves conn in order.
func (l *link) renew(ctx context.Context, conn net.Conn, id *identity, key *ecdsa.PublicKey, ca *x509.Certificate) (bool, error) {
	is, err := hostlink.Renew(ctx, conn)
	if err != nil {
		if _, ok := errors.AsType[*hostlink.RefusedError](err); ok {
			l.renewFailed(err)
			return false, nil
		}
		if hostlink.ClassifyDial(err) == hostlink.DialFailed {
			l.renewFailed(err)
		}
		return false, err
	}
	c, err := hostlink.CheckIssued(is.Certificate, ca, key, id.Name, l.now())
	if err != nil {
		l.renewFailed(err)
		return false, nil
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	next := *l.id
	next.Cert = c.Raw
	if err := writeIdentity(ctx, l.path, &next); err != nil && !errors.Is(err, errNotDurable) {
		l.renewFailedLocked(err)
		return false, nil
	}
	l.id, l.renewFail = &next, nil
	l.armFrom(&next)
	l.wake()
	l.log.Info("host.certificate.renewed", "not_after", c.NotAfter)
	return true, nil
}

func (l *link) renewFailed(err error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.renewFailedLocked(err)
}

func (l *link) renewFailedLocked(err error) {
	now := l.now()
	l.renewFail = &hostapi.LinkFailure{At: now, Error: err.Error()}
	l.renewAt = now.Add(renewRetry)
	l.wake()
	l.log.Warn("host.certificate.renew_failed", "detail", "it is tried again in a day", "error", err)
}

// upgraded records t, an address an upgrade went over, as the last good
// one.
func (l *link) upgraded(t hostlink.Target) {
	l.mu.Lock()
	if l.id == nil || l.d.socket != "" || t.Addr == l.id.LastGood {
		l.mu.Unlock()
		return
	}
	next := *l.id
	next.LastGood = t.Addr
	written := l.writeLocked(context.Background(), &next, "last good address")
	l.mu.Unlock()
	if written {
		l.tell()
	}
}

// sectionAddress saves addr, the host_address of a section the host
// accepted, as its newest address.
func (l *link) sectionAddress(ctx context.Context, addr string) {
	l.mu.Lock()
	if addr == "" || l.id == nil || addr == l.id.Newest {
		l.mu.Unlock()
		return
	}
	next := *l.id
	next.Newest = addr
	written := l.writeLocked(ctx, &next, "newest address")
	l.mu.Unlock()
	if written {
		l.tell()
	}
}

// writeLocked replaces the identity with next, answering whether it did; a
// failed write keeps the old one, which the host goes on using. mu is held.
func (l *link) writeLocked(ctx context.Context, next *identity, what string) bool {
	if err := writeIdentity(ctx, l.path, next); err != nil && !errors.Is(err, errNotDurable) {
		l.log.Error("host.identity.save_failed", "detail", "the host keeps its previous "+what, "error", err)
		return false
	}
	l.id = next
	return true
}

// run renews on the identity's timer and enrols with this start's join
// token until ctx ends.
func (l *link) run(ctx context.Context) {
	l.mu.Lock()
	tok := l.d.join
	l.mu.Unlock()
	var wg sync.WaitGroup
	if tok != nil {
		wg.Go(func() { l.enrol(ctx, tok) })
	}
	l.keepRenewing(ctx)
	wg.Wait()
}

// keepRenewing closes the open connection when the renewal timer fires, so
// the redial renews before its upgrade.
func (l *link) keepRenewing(ctx context.Context) {
	for {
		l.mu.Lock()
		at, has := l.renewAt, l.id != nil
		l.mu.Unlock()
		var fired <-chan time.Time
		t := time.NewTimer(max(0, at.Sub(l.now())))
		if has {
			fired = t.C
		}
		select {
		case <-ctx.Done():
			t.Stop()
			return
		case <-l.rearm:
			t.Stop()
			continue
		case <-fired:
		}
		if l.renewDue() && l.up != nil && l.up.State().Connected() {
			l.up.Reconnect()
		}
		select {
		case <-ctx.Done():
			return
		case <-l.rearm:
		}
	}
}

// enrol runs /enrol with tok until the control plane answers a certificate
// or refuses the token, retrying an attempt that got no answer on the
// 1-to-30-second schedule, or after a throttle's wait when longer, with the
// same key.
func (l *link) enrol(ctx context.Context, tok *hostlink.Token) {
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		l.joinRefused("the host could not make its key: " + err.Error())
		return
	}
	csr, err := x509.CreateCertificateRequest(rand.Reader, &x509.CertificateRequest{Subject: pkix.Name{CommonName: tok.Name}, DNSNames: []string{tok.Name}}, key)
	if err != nil {
		l.joinRefused("the host could not make its certificate request: " + err.Error())
		return
	}
	wait := joinMinWait
	for {
		done, asked := l.enrolOnce(ctx, tok, key, csr)
		if done {
			return
		}
		t := time.NewTimer(max(wait, asked))
		select {
		case <-ctx.Done():
			t.Stop()
			return
		case <-t.C:
		}
		wait = min(2*wait, joinMaxWait)
	}
}

// enrolOnce makes one /enrol attempt, answering whether it ended the
// enrolment (a certificate written, or a refusal no retry can change) and
// otherwise the wait the control plane asked for before the next one.
func (l *link) enrolOnce(ctx context.Context, tok *hostlink.Token, key *ecdsa.PrivateKey, csr []byte) (done bool, wait time.Duration) {
	addr := cmp.Or(l.self.ControlPlane.Addr, tok.Address)
	conn, err := l.handshake(ctx, addr, hostlink.JoinTLS(tok.CAKey, l.now))
	var is *hostlink.Issued
	if err == nil {
		is, err = hostlink.Enrol(ctx, conn, &hostlink.EnrolRequest{
			Token: base64.RawURLEncoding.EncodeToString(tok.Secret[:]), Name: tok.Name, CSR: csr,
		})
		_ = conn.Close()
	}
	if err != nil {
		return l.enrolFailed(ctx, err)
	}
	ca, err := hostlink.IssuedCA(is.CA, tok.CAKey)
	var cert *x509.Certificate
	if err == nil {
		cert, err = hostlink.CheckIssued(is.Certificate, ca, &key.PublicKey, tok.Name, l.now())
	}
	if err != nil {
		l.joinRefused(fmt.Sprintf("the control plane's enrolment answer failed this host's check (%s); give it a new join code", reasonOf(err)))
		return true, 0
	}
	der, err := x509.MarshalPKCS8PrivateKey(key)
	if err != nil {
		l.joinRefused("the host could not encode its key")
		return true, 0
	}
	spent := tok.Spent()
	next := &identity{Name: tok.Name, Key: der, Cert: cert.Raw, CA: ca.Raw, Token: spent[:], Newest: tok.Address, LastGood: addr}
	l.mu.Lock()
	next.Addresses = l.provenOf(tok.Address, addr)
	if err := writeIdentity(ctx, l.path, next); err != nil && !errors.Is(err, errNotDurable) {
		l.mu.Unlock()
		l.joinRefused("the certificate from the join could not be written to the data volume; fix the volume, then give it a new join code")
		return true, 0
	}
	l.id, l.joinProblem, l.joinWait, l.renewFail = next, "", "", nil
	l.armFrom(next)
	l.d = decide(l.self, l.id)
	l.mu.Unlock()
	l.wake()
	l.tell()
	l.log.Info("host.join.finished", "host", tok.Name, "not_after", cert.NotAfter)
	if l.up != nil {
		l.up.Reconnect()
	}
	return true, 0
}

// enrolFailed records an attempt that ended in err, answering whether it
// is a refusal (a 4xx but 429, or the control plane's certificate from
// another authority than the token's) and otherwise the wait a 429 asked.
func (l *link) enrolFailed(ctx context.Context, err error) (refused bool, wait time.Duration) {
	ref, isRef := errors.AsType[*hostlink.RefusedError](err)
	switch {
	case isRef && ref.Status == http.StatusTooManyRequests:
		l.mu.Lock()
		l.joinWait = "the control plane asks this host to wait before its next join attempt; the host tries again then"
		l.mu.Unlock()
		l.log.Warn("host.join.throttled", "detail", "it is tried again after the wait that the control plane asked for", "wait", ref.RetryAfter)
		return false, ref.RetryAfter
	case isRef && ref.Status >= 400 && ref.Status < 500:
		l.joinRefused(fmt.Sprintf("the control plane refused this host's join code (%s: %s); give it a new join code", ref.Code, ref.Message))
		return true, 0
	case hostlink.ClassifyDial(err) == hostlink.OtherAuthority:
		l.joinRefused("the control plane's certificate is not from this code's certificate authority; give it a new join code")
		l.log.Warn("host.join.wrong_authority", "detail", "the certificate at the join code's address is not from the authority that the code names")
		return true, 0
	}
	if ctx.Err() == nil {
		l.mu.Lock()
		l.joinWait = "the join got no answer from the code's address; the host tries again"
		l.mu.Unlock()
		l.log.Warn("host.join.no_answer", "detail", "it is tried again")
	}
	return false, 0
}

// joinRefused ends this start's enrolment with text in the host's status.
func (l *link) joinRefused(text string) {
	l.mu.Lock()
	l.d.join, l.joinProblem, l.joinWait = nil, text, ""
	l.mu.Unlock()
	l.tell()
	l.log.Warn("host.join.failed", "problem", text)
}

func reasonOf(err error) string {
	if ae, ok := errors.AsType[*hostlink.AnswerError](err); ok {
		return ae.Reason
	}
	return err.Error()
}

// status is the host's channel as its status reports it.
func (l *link) status() hostapi.LinkStatus {
	l.mu.Lock()
	defer l.mu.Unlock()
	ls := hostapi.LinkStatus{RenewalFailure: l.renewFail}
	var cert *x509.Certificate
	first := l.d.socket
	if l.id != nil {
		ls.Newest, ls.LastGood = l.id.Newest, l.id.LastGood
		first = cmp.Or(l.self.ControlPlane.Addr, l.id.Newest)
		if c, err := x509.ParseCertificate(l.id.Cert); err == nil {
			cert, ls.CertificateNotAfter = c, c.NotAfter
		}
	}
	var dial string
	if l.up != nil {
		st := l.up.State()
		ls.Over = st.Over
		if f, ok := st.Failures[first]; ok {
			ls.NewestFailure = &hostapi.LinkFailure{At: f.At, Error: f.Err.Error()}
		}
		if !st.Connected() && st.Err != nil {
			ls.Error = st.Err.Error()
			dial = dialText(st.Err, cert, l.now())
		}
	}
	ls.Problem = cmp.Or(l.d.problem, l.joinProblem, dial, l.joinWait)
	return ls
}

// dialText words the class of err, a failed dial over the host's identity
// whose certificate is cert (nil for none); empty for a failed dial.
func dialText(err error, cert *x509.Certificate, now time.Time) string {
	stamp := func(t time.Time) string { return t.UTC().Format(time.RFC3339) }
	switch hostlink.ClassifyDial(err) {
	case hostlink.CertificateExpired:
		if cert == nil {
			return ""
		}
		if !now.Before(cert.NotAfter) {
			return "this host's certificate expired on " + stamp(cert.NotAfter) + "; give it a new join code"
		}
		return fmt.Sprintf("the control plane reads this host's certificate as outside its validity (%s to %s), though this machine's clock (%s) does not, so one of the two clocks is wrong: correct it; if this machine's clock was behind and the certificate has expired, or the host still cannot connect once both are right, give it a new join code",
			stamp(cert.NotBefore), stamp(cert.NotAfter), stamp(now))
	case hostlink.CertificateRefused:
		return "the control plane refused this host's certificate: the host was taken away, another one has joined under its name, or the control plane was restored; give it a new join code to have it back"
	case hostlink.OtherAuthority:
		return "the control plane's certificate is not from this host's certificate authority; give it a new join code"
	case hostlink.ClockOutside:
		if ce, ok := errors.AsType[x509.CertificateInvalidError](err); ok && ce.Cert != nil {
			return fmt.Sprintf("this machine's clock (%s) or the control plane's is outside the control plane's certificate validity (%s to %s); correct whichever is wrong",
				stamp(now), stamp(ce.Cert.NotBefore), stamp(ce.Cert.NotAfter))
		}
		return "this machine's clock or the control plane's is outside the control plane's certificate validity; correct whichever is wrong"
	default:
		return ""
	}
}

// tlsParts parses id into its TLS parts. Each error is fixed text, since a
// parse error can quote the identity's bytes.
func (id *identity) tlsParts() (cert tls.Certificate, pub *ecdsa.PublicKey, ca *x509.Certificate, err error) {
	k, err := x509.ParsePKCS8PrivateKey(id.Key)
	if err != nil {
		return tls.Certificate{}, nil, nil, connerr.Fixed("the identity's key does not parse")
	}
	key, ok := k.(*ecdsa.PrivateKey)
	if !ok {
		return tls.Certificate{}, nil, nil, connerr.Fixed("the identity's key is not ECDSA")
	}
	leaf, err := x509.ParseCertificate(id.Cert)
	if err != nil {
		return tls.Certificate{}, nil, nil, connerr.Fixed("the identity's certificate does not parse")
	}
	if ca, err = x509.ParseCertificate(id.CA); err != nil {
		return tls.Certificate{}, nil, nil, connerr.Fixed("the identity's CA certificate does not parse")
	}
	return tls.Certificate{Certificate: [][]byte{id.Cert}, PrivateKey: key, Leaf: leaf}, &key.PublicKey, ca, nil
}
