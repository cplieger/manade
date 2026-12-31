package host

import (
	"context"
	"crypto/tls"
	"crypto/x509"
	"errors"
	"log/slog"
	"net"
	"net/http"
	"net/netip"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/cplieger/go/core/filesafe"
	"github.com/cplieger/go/core/keylock"
	"github.com/cplieger/go/core/sealed"
	"github.com/cplieger/manade/internal/egress"
	"github.com/cplieger/manade/internal/enrol"
	"github.com/cplieger/manade/internal/hostlink"
	"github.com/cplieger/manade/internal/settings"
	"github.com/cplieger/manade/internal/store"
)

// fakeClock is a settable clock both sides of a test read.
type fakeClock struct {
	t  time.Time
	mu sync.Mutex
}

func (c *fakeClock) Now() time.Time {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.t
}

func (c *fakeClock) Add(d time.Duration) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.t = c.t.Add(d)
}

type nopRecorder struct{}

func (nopRecorder) EnrolmentRefused(enrol.Reason) {}

// controlPlane is a control plane's TLS host listener on loopback.
type controlPlane struct {
	e     *enrol.Enrol
	srv   *hostlink.Server
	clock *fakeClock
	addr  string
}

func newControlPlane(t *testing.T) *controlPlane {
	t.Helper()
	log := slog.New(slog.DiscardHandler)
	st, err := store.Open(t.Context(), t.TempDir(), store.Options{Build: "test", Log: log})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = st.Close() })
	secrets := settings.NewSecrets(sealed.NewEphemeral())
	ctx, cancel := context.WithCancel(context.Background())
	cp := &controlPlane{clock: &fakeClock{t: time.Now()}}
	cp.srv = hostlink.NewServer(&hostlink.ServerOptions{Log: log, Now: cp.clock.Now})
	cp.e, err = enrol.New(&enrol.Options{
		Store: st, Secrets: secrets, Locks: keylock.New(strings.Compare), Record: nopRecorder{},
		CloseHost: cp.srv.CloseHost, TLSServing: func() bool { return true }, Now: cp.clock.Now, Log: log,
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := cp.e.Start(ctx); err != nil {
		t.Fatal(err)
	}
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	cp.addr = ln.Addr().String()
	done := make(chan error, 1)
	go func() { done <- cp.srv.ServeTLS(ctx, ln, cp.e) }()
	t.Cleanup(func() {
		cancel()
		<-done
	})
	return cp
}

// token makes a join code for name whose address is address.
func (cp *controlPlane) token(t *testing.T, name, address string) string {
	t.Helper()
	s, err := cp.e.CreateToken(t.Context(), &enrol.TokenRequest{By: store.Actor{Kind: "test"}, Name: name, Address: address})
	if err != nil {
		t.Fatalf("CreateToken: %v", err)
	}
	return s.Token
}

// plainDial dials with no socket mark, which an unprivileged test cannot
// set.
func plainDial(ctx context.Context, addr string) (net.Conn, error) {
	var d net.Dialer
	return d.DialContext(ctx, "tcp", addr)
}

// runLink runs l dialing plainly with an uplink until the test ends,
// answering the uplink.
func runLink(t *testing.T, l *link) *hostlink.Uplink {
	t.Helper()
	return runLinkWith(t, l, plainDial)
}

func runLinkWith(t *testing.T, l *link, dial func(ctx context.Context, addr string) (net.Conn, error)) *hostlink.Uplink {
	t.Helper()
	l.dial = dial
	up := hostlink.NewUplink(&hostlink.UplinkOptions{
		Targets: l.targets, Upgraded: l.upgraded,
		Hello:   func() hostlink.Hello { return hostlink.Hello{Name: l.name(), Build: "test", Instance: "i1"} },
		Handler: http.NotFoundHandler(), Log: slog.New(slog.DiscardHandler),
	})
	l.up = up
	ctx, cancel := context.WithCancel(context.Background())
	var wg sync.WaitGroup
	wg.Go(func() { up.Run(ctx) })
	wg.Go(func() { l.run(ctx) })
	t.Cleanup(func() { cancel(); wg.Wait() })
	return up
}

func identityAt(t *testing.T, path string) (identity, bool) {
	t.Helper()
	id, found, err := readIdentity(t.Context(), path)
	if err != nil {
		t.Fatal(err)
	}
	return id, found
}

func TestAFirstJoinEnrolsAndConnects(t *testing.T) {
	cp := newControlPlane(t)
	tok := cp.token(t, "nas", cp.addr)
	l := linkOf(t, selfWith(t, "", tok, ""), nil)
	up := runLink(t, l)
	// The host reads the 101 before the control plane registers the link.
	waitFor(t, "the host to connect as nas", func() bool {
		_, ok := cp.srv.Link("nas")
		return up.State().Connected() && ok
	})
	id, found := identityAt(t, l.path)
	if !found || id.Name != "nas" || id.Newest != cp.addr || id.LastGood != cp.addr {
		t.Errorf("identity = %+v, want nas with the token's address as both", id)
	}
	parsed, err := hostlink.ParseToken(tok)
	if err != nil {
		t.Fatal(err)
	}
	if spent := parsed.Spent(); string(id.Token) != string(spent[:]) {
		t.Error("the identity does not hold the spent token's hash")
	}
	if st := l.status(); st.Problem != "" || st.Over != cp.addr || st.CertificateNotAfter.IsZero() {
		t.Errorf("status = %+v", st)
	}
}

// A join dials CONTROL_PLANE when it is set: the last good address is
// then that variable's and the newest the token's.
func TestAJoinDialsTheOverride(t *testing.T) {
	cp := newControlPlane(t)
	tok := cp.token(t, "nas", "127.0.0.1:1")
	l := linkOf(t, selfWith(t, "", tok, cp.addr), nil)
	up := runLink(t, l)
	waitFor(t, "the host to connect", func() bool { return up.State().Connected() })
	id, _ := identityAt(t, l.path)
	if id.LastGood != cp.addr || id.Newest != "127.0.0.1:1" {
		t.Errorf("addresses = newest %s, last good %s; want the token's and the override's", id.Newest, id.LastGood)
	}
}

// A first join whose first attempt gets no answer retries on its schedule
// and enrols, with no restart.
func TestAFirstJoinRetriesUntilTheControlPlaneAnswers(t *testing.T) {
	was := joinMinWait
	joinMinWait = 10 * time.Millisecond
	t.Cleanup(func() { joinMinWait = was })
	cp := newControlPlane(t)
	l := linkOf(t, selfWith(t, "", cp.token(t, "nas", cp.addr), ""), nil)
	var tries sync.Mutex
	n := 0
	up := runLinkWith(t, l, func(ctx context.Context, addr string) (net.Conn, error) {
		tries.Lock()
		n++
		first := n == 1
		tries.Unlock()
		if first {
			return nil, errors.New("connection refused")
		}
		return plainDial(ctx, addr)
	})
	waitFor(t, "the host to connect", func() bool { return up.State().Connected() })
	tries.Lock()
	defer tries.Unlock()
	if n < 2 {
		t.Errorf("dialed %d times, want the refused try and a retry", n)
	}
}

// A refused /enrol leaves an enrolled host's identity as it was and names
// the refusal.
func TestARefusedRejoinKeepsTheIdentity(t *testing.T) {
	cp := newControlPlane(t)
	tok := cp.token(t, "nas", cp.addr)
	first := linkOf(t, selfWith(t, "", tok, ""), nil)
	up := runLink(t, first)
	waitFor(t, "the host to connect", func() bool { return up.State().Connected() })
	before, _ := identityAt(t, first.path)
	unknown, err := hostlink.ParseToken(tok)
	if err != nil {
		t.Fatal(err)
	}
	unknown.Secret[0] ^= 1
	l, err := newLink(t.Context(), selfWith(t, "", unknown.String(), ""), first.path, nil)
	if err != nil {
		t.Fatal(err)
	}
	runLink(t, l)
	waitFor(t, "the refusal", func() bool { return strings.Contains(l.status().Problem, "token_unknown") })
	after, _ := identityAt(t, l.path)
	if string(after.Key) != string(before.Key) || string(after.Cert) != string(before.Cert) {
		t.Error("a refused re-join replaced the identity")
	}
}

// A certificate the data volume refuses to hold is discarded: no identity is
// written, the token is not sent again at this start, and the health names
// the volume.
func TestAJoinWhoseWriteFailsNamesTheVolume(t *testing.T) {
	cp := newControlPlane(t)
	l := linkOf(t, selfWith(t, "", cp.token(t, "nas", cp.addr), ""), nil)
	was := writeFile
	writeFile = func(context.Context, string, []byte, ...filesafe.WriteOption) (filesafe.Result, error) {
		return filesafe.Result{}, errors.New("read-only file system")
	}
	t.Cleanup(func() { writeFile = was })
	up := runLink(t, l)
	waitFor(t, "the write's failure", func() bool { return strings.Contains(l.status().Problem, "data volume") })
	if _, found := identityAt(t, l.path); found {
		t.Error("an identity was written")
	}
	if up.State().Connected() {
		t.Error("the host connected with no identity")
	}
}

// A host whose certificate has fewer than 120 days left renews at its first
// dial, before the upgrade, writes the new certificate and connects on it.
func TestARenewalAtTheFirstDial(t *testing.T) {
	cp := newControlPlane(t)
	first := linkOf(t, selfWith(t, "", cp.token(t, "nas", cp.addr), ""), nil)
	up := runLink(t, first)
	waitFor(t, "the host to connect", func() bool { return up.State().Connected() })
	before, _ := identityAt(t, first.path)
	old, err := x509.ParseCertificate(before.Cert)
	if err != nil {
		t.Fatal(err)
	}
	cp.clock.Add(250 * 24 * time.Hour)
	l, err := newLink(t.Context(), selfWith(t, "", "", ""), first.path, nil)
	if err != nil {
		t.Fatal(err)
	}
	l.now = cp.clock.Now
	if !l.renewDue() {
		t.Fatal("no renewal due with 115 days left")
	}
	up2 := runLink(t, l)
	waitFor(t, "the renewed host to connect", func() bool { return up2.State().Connected() })
	after, _ := identityAt(t, l.path)
	renewed, err := x509.ParseCertificate(after.Cert)
	if err != nil {
		t.Fatal(err)
	}
	if !renewed.NotAfter.After(old.NotAfter) || string(after.Key) != string(before.Key) {
		t.Errorf("certificate until %v (was %v), key kept %v; want a later certificate for the same key", renewed.NotAfter, old.NotAfter, string(after.Key) == string(before.Key))
	}
	if l.renewDue() {
		t.Error("a renewal is still due after one was written")
	}
	if st := l.status(); st.RenewalFailure != nil || !st.CertificateNotAfter.Equal(renewed.NotAfter) {
		t.Errorf("status = %+v", st)
	}
}

// A throttled join waits as long as the control plane asks, and says so.
func TestAThrottledJoinWaitsAsAsked(t *testing.T) {
	l := linkOf(t, selfWith(t, "", "", ""), nil)
	done, wait := l.enrolFailed(t.Context(), &hostlink.RefusedError{Status: http.StatusTooManyRequests, Code: "rate_limited", RetryAfter: 40 * time.Second})
	if done || wait != 40*time.Second {
		t.Errorf("enrolFailed on a 429 = %v, %v; want a retry after 40s", done, wait)
	}
	if p := l.status().Problem; !strings.Contains(p, "asks this host to wait") {
		t.Errorf("problem = %q, want the wait the control plane asked for", p)
	}
}

// A machine joins by the control plane's name. It dials no address of it that its rules do
// not hold yet, tries the next one where one does not answer, keeps the name and not the
// number, and follows it to another number.
func TestAMachineFollowsTheControlPlanesName(t *testing.T) {
	cp := newControlPlane(t)
	_, port, _ := net.SplitHostPort(cp.addr)
	name := "cp.example:" + port
	l := linkOf(t, selfWith(t, "", cp.token(t, "nas", name), ""), nil)
	var mu sync.Mutex
	answer, dialled := []string{"127.0.0.9", "127.0.0.2"}, map[string]bool{}
	l.lookup = func(_ context.Context, asked string) (found []netip.Addr, err error) {
		mu.Lock()
		defer mu.Unlock()
		if asked != "cp.example" {
			t.Errorf("asked for %q", asked)
		}
		for _, a := range answer {
			found = append(found, netip.MustParseAddr(a))
		}
		return found, nil
	}
	var held egress.Dials
	l.changed = func() bool {
		d, _ := l.dials()
		mu.Lock()
		defer mu.Unlock()
		held = d
		return true
	}
	up := runLinkWith(t, l, func(ctx context.Context, addr string) (net.Conn, error) {
		ap := netip.MustParseAddrPort(addr)
		mu.Lock()
		dialled[ap.Addr().String()] = true
		text := held.Newest + " " + held.LastGood + " " + held.Join
		mu.Unlock()
		if !strings.Contains(text+" ", " "+ap.Addr().String()+" ") {
			t.Errorf("%s is dialled while the rules hold %+v", addr, text)
		}
		if ap.Addr().String() == "127.0.0.2" {
			return nil, errors.New("nobody there")
		}
		return plainDial(ctx, netip.AddrPortFrom(netip.MustParseAddr("127.0.0.1"), ap.Port()).String())
	})
	waitFor(t, "the machine to connect", func() bool { return up.State().Connected() })
	id, _ := identityAt(t, l.path)
	if id.Newest != name || id.LastGood != name {
		t.Errorf("it keeps %s and %s, want the name", id.Newest, id.LastGood)
	}
	mu.Lock()
	if !dialled["127.0.0.2"] {
		t.Error("the address where nobody answers was not tried first")
	}
	answer = []string{"127.0.0.5"}
	mu.Unlock()
	cp.srv.CloseHost("nas")
	waitFor(t, "the machine to connect at the other number", func() bool {
		mu.Lock()
		defer mu.Unlock()
		return dialled["127.0.0.5"] && up.State().Connected()
	})
}

func TestAControlPlanesNameThatNobodyKnows(t *testing.T) {
	l := linkOf(t, selfWith(t, "", "", ""), nil)
	l.dial = func(context.Context, string) (net.Conn, error) {
		t.Error("it dials")
		return nil, errors.New("no")
	}
	l.lookup = func(context.Context, string) ([]netip.Addr, error) { return nil, nil }
	if _, err := l.handshake(t.Context(), "cp.example:7464", nil); err == nil || !strings.Contains(err.Error(), "looking up the control plane's name") {
		t.Errorf("%v, want the lookup named", err)
	}
}

// Whoever answers a lookup wrongly opens no job a way to the control plane: the address
// where it answered last stays in the rules until it has answered at another one. Another
// program at the first address is no reason to give the others up, and an address that the
// rules did not take is not dialled.
func TestAWrongAnswerForTheControlPlanesName(t *testing.T) {
	cp := newControlPlane(t)
	_, port, _ := net.SplitHostPort(cp.addr)
	name := "cp.example:" + port
	l := linkOf(t, selfWith(t, "", cp.token(t, "nas", name), ""), nil)
	stranger, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = stranger.Close() })
	go func() {
		for {
			c, err := stranger.Accept()
			if err != nil {
				return
			}
			_, _ = c.Write([]byte("HTTP/1.1 400 Bad Request\r\n\r\n"))
			_ = c.Close()
		}
	}()
	var answer atomic.Pointer[[]netip.Addr]
	says := func(all ...string) {
		var found []netip.Addr
		for _, a := range all {
			found = append(found, netip.MustParseAddr(a))
		}
		answer.Store(&found)
	}
	l.lookup = func(context.Context, string) ([]netip.Addr, error) { return *answer.Load(), nil }
	var refuse atomic.Bool
	var dials atomic.Int32
	l.changed = func() bool { return !refuse.Load() }
	l.dial = func(ctx context.Context, addr string) (net.Conn, error) {
		dials.Add(1)
		if strings.HasPrefix(addr, "127.0.0.2:") {
			return plainDial(ctx, stranger.Addr().String())
		}
		return plainDial(ctx, cp.addr)
	}
	held := func() string { d, _ := l.dials(); return d.Newest + "|" + d.Join }

	says("127.0.0.3", "127.0.0.2")
	runLinkWith(t, l, l.dial)
	waitFor(t, "the machine to join past the stranger", func() bool { _, ok := cp.srv.Link("nas"); return ok })
	ca := func() *tls.Config {
		id, _ := identityAt(t, l.path)
		cert, _, root, err := id.tlsParts()
		if err != nil {
			t.Fatal(err)
		}
		return hostlink.IdentityTLS(&cert, root, l.now)
	}()

	says("127.0.0.2")
	if _, err := l.handshake(t.Context(), name, ca); err == nil {
		t.Error("the stranger passed for the control plane")
	}
	if h := held(); !strings.Contains(h, "127.0.0.3") || !strings.Contains(h, "127.0.0.2") {
		t.Errorf("after a wrong answer the rules hold %q, want the address where the control plane is beside it", h)
	}
	says("127.0.0.4")
	c, err := l.handshake(t.Context(), name, ca)
	if err != nil {
		t.Fatal(err)
	}
	_ = c.Close()
	if h := held(); !strings.Contains(h, "127.0.0.4") || strings.Contains(h, "127.0.0.3") || strings.Contains(h, "127.0.0.2") {
		t.Errorf("once it has answered elsewhere the rules hold %q, want that address alone", h)
	}
	refuse.Store(true)
	says("127.0.0.5")
	before := dials.Load()
	if _, err := l.handshake(t.Context(), name, ca); !errors.Is(err, errRules) || dials.Load() != before {
		t.Errorf("%v after %d dials, want none of an address that the rules did not take", err, dials.Load()-before)
	}
}

// The rules of a start stand before its first lookup, and hold the addresses where the
// control plane was last.
func TestAStartKnowsWhereTheControlPlaneWas(t *testing.T) {
	id, _ := testIdentity(t, "nas", time.Now().AddDate(1, 0, 0))
	id.Newest, id.LastGood = "cp.example:7464", "10.0.0.2:7464"
	l := linkOf(t, selfWith(t, "", "", ""), id)
	v4, v6, next := netip.MustParseAddr("10.0.0.8"), netip.MustParseAddr("fd00::8"), netip.MustParseAddr("10.0.0.9")
	l.found(t.Context(), "cp.example:7464", []netip.Addr{v4, v6}, true)
	l.found(t.Context(), "cp.example:7464", []netip.Addr{next}, false)
	l.mu.Lock() // as after a write that failed
	l.id.Addresses = nil
	if err := writeIdentity(t.Context(), l.path, l.id); err != nil {
		t.Fatal(err)
	}
	l.mu.Unlock()
	l.found(t.Context(), "cp.example:7464", []netip.Addr{v4, v6}, true)
	l.found(t.Context(), "cp.example:7464", []netip.Addr{next}, false)
	again, err := newLink(t.Context(), l.self, l.path, nil)
	if err != nil {
		t.Fatal(err)
	}
	if d, _ := again.dials(); d.Newest != "cp.example:7464 10.0.0.8 fd00::8" || d.LastGood != "10.0.0.2:7464" {
		t.Errorf("a new start holds %+v, want both addresses where the control plane was, and not the one where it never answered", d)
	}
	again.found(t.Context(), "cp.example:7464", []netip.Addr{next}, true)
	if d, _ := again.dials(); d.Newest != "cp.example:7464 10.0.0.9 fd00::8" {
		t.Errorf("it holds %q, want the new IPv4 address and the IPv6 one, of which the answer said nothing", d.Newest)
	}
}

func TestTheAddressesOfANameInTurn(t *testing.T) {
	t.Parallel()
	var all []netip.Addr
	for i := range 20 {
		all = append(all, netip.AddrFrom4([4]byte{10, 0, 0, byte(20 - i)}))
	}
	all = append(all, netip.MustParseAddr("fd00::2"), netip.MustParseAddr("::ffff:10.0.0.1"), netip.MustParseAddr("fd00::1"), netip.MustParseAddr("fd00::2"))
	got := inTurn(all)
	if len(got) != maxFound+2 || got[0].String() != "10.0.0.1" || got[1].String() != "10.0.0.2" || got[maxFound].String() != "fd00::1" || got[maxFound+1].String() != "fd00::2" {
		t.Errorf("%v, want the first %d of IPv4 and then both of IPv6", got, maxFound)
	}
}
