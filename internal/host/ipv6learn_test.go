package host

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"

	"github.com/cplieger/manade/internal/config"
)

// trace is a cdn-cgi/trace body in Cloudflare's shape with addr as ip=.
func trace(addr string) []byte {
	return []byte("fl=123f45\nh=cloudflare.com\nip=" + addr + "\nts=1763100000.123\nvisit_scheme=https\nloc=FR\n")
}

const testEcho = "https://echo.example/trace"

// echoes answers its replies in turn, the last one again once they run out:
// replies over IPv6, own over IPv4, the same address each time when nil.
type echoes struct {
	urls    []string
	replies []func() ([]byte, error)
	own     []func() ([]byte, error)
	owns    int
	mu      sync.Mutex
}

// echo answers the next reply, or ctx's error once ctx ends, as an HTTP
// client does.
func (e *echoes) echo(ctx context.Context, network, url string) ([]byte, error) {
	e.mu.Lock()
	var r func() ([]byte, error)
	switch {
	case network == "tcp6":
		e.urls = append(e.urls, url)
		r = e.replies[min(len(e.urls), len(e.replies))-1]
	case e.own == nil:
		r = answer("198.51.100.7")
	default:
		e.owns++
		r = e.own[min(e.owns, len(e.own))-1]
	}
	e.mu.Unlock()
	type got struct {
		err  error
		body []byte
	}
	ch := make(chan got, 1)
	go func() {
		b, err := r()
		ch <- got{body: b, err: err}
	}()
	select {
	case g := <-ch:
		return g.body, g.err
	case <-ctx.Done():
		return nil, ctx.Err()
	}
}

func answer(addr string) func() ([]byte, error) {
	return func() ([]byte, error) { return trace(addr), nil }
}

func TestLearn64(t *testing.T) {
	const url = "https://cloudflare.com/cdn-cgi/trace"
	for _, tc := range []struct {
		name  string
		reply func() ([]byte, error)
		want  string
		err   string
	}{
		{name: "an IPv6 answer", reply: answer("2a01:e0a:1259:2710:1c29:a0ff:fed1:7008"), want: "2a01:e0a:1259:2710::/64"},
		{name: "an IPv4 answer", reply: answer("82.65.12.34"), err: "an IPv4 address"},
		{name: "a mapped IPv4 answer", reply: answer("::ffff:82.65.12.34"), err: "an IPv4 address"},
		{name: "a ULA answer", reply: answer("fd00::1"), err: "not a global IPv6 address"},
		{name: "no ip line", reply: func() ([]byte, error) { return []byte("h=cloudflare.com\n"), nil }, err: "no ip= line"},
		{name: "a bad ip line", reply: func() ([]byte, error) { return []byte("ip=nope\n"), nil }, err: "not an address"},
		{name: "a failure", reply: func() ([]byte, error) { return nil, errors.New("Get " + url + ": dial tcp6: network is unreachable") }, err: "could not be reached"},
		{name: "a timeout", reply: func() ([]byte, error) { return nil, context.DeadlineExceeded }, err: "did not answer in time"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			e := &echoes{replies: []func() ([]byte, error){tc.reply}}
			p, err := ask64(t.Context(), e.echo, url)
			if tc.err != "" {
				if err == nil || !strings.Contains(err.Error(), tc.err) || !strings.Contains(err.Error(), "MANADE_ADDRESS_ECHO") ||
					strings.Contains(err.Error(), "cloudflare") || strings.Contains(err.Error(), "nope") || strings.Contains(err.Error(), "82.65") {
					t.Errorf("Learn64 = %v, %v, want an error naming %q and MANADE_ADDRESS_ECHO, with no URL or answer text", p, err, tc.err)
				}
				return
			}
			if err != nil || p.String() != tc.want {
				t.Errorf("Learn64 = %v, %v, want %s", p, err, tc.want)
			}
		})
	}
}

func TestEchoKeepsToItsFamily(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write(trace(r.RemoteAddr))
	}))
	defer srv.Close()
	echo := echoDirect()
	if _, err := echo(t.Context(), "tcp6", srv.URL); err == nil {
		t.Errorf("an IPv4 server at %s answered an IPv6-only echo", srv.URL)
	}
	if b, err := echo(t.Context(), "tcp4", srv.URL); err != nil || !strings.Contains(string(b), "ip=127.0.0.1:") {
		t.Errorf("over IPv4 = %q, %v, want the trace", b, err)
	}
}

// v6Fixture is an IPv6 host with a global address on its own network, in
// another /64 than the machine's.
func v6Fixture(t *testing.T, e *echoes) *upFixture {
	t.Helper()
	f := newUpFixture(t)
	f.kernel = newFakeNFT(true)
	f.echo, f.echoURL = e.echo, testEcho
	writeAt(t, f.root, "/proc/net/if_inet6", "2a010e0a125927ff0000000000000005 07 40 00 80     eth0\n")
	writeAt(t, f.root, "/proc/net/ipv6_route", "00000000000000000000000000000000 00 00000000000000000000000000000000 00 2a010e0a125927100000000000000001 00000400 00000001 00000000 00000003     eth0\n")
	writeAt(t, f.root, "/proc/sys/net/ipv6/conf/all/forwarding", "0\n")
	return f
}

func v6Section() *config.Host {
	h := section()
	h.Egress.IPv6 = true
	return h
}

// fwd6 answers the loaded forward chain.
func fwd6(f *upFixture) []string { return f.kernel.chain("forward") }

// blocks reports whether rule line r stops the packets it matches.
func blocks(r string) bool {
	return strings.HasSuffix(r, " drop") || strings.HasSuffix(r, " reject with icmpx admin-prohibited")
}

func dropsPrefix(rules []string, p string) bool {
	return slices.ContainsFunc(rules, func(r string) bool {
		return strings.HasPrefix(r, `iifname "manade*" ip6 daddr `) && blocks(r) &&
			(strings.Contains(r, " "+p+",") || strings.Contains(r, " "+p+" "))
	})
}

// passes6 reports whether jobs' global IPv6 passes: only what lies outside
// 2000::/3 is blocked, not all of it.
func passes6(rules []string) bool {
	return slices.Contains(rules, `iifname "manade*" ip6 daddr != 2000::/3 reject with icmpx admin-prohibited`)
}

func restores(f *upFixture) int {
	n := 0
	for _, c := range f.kernel.payloads() {
		if strings.Contains(c, "chain ") {
			n++
		}
	}
	return n
}

func TestHoldLearns64(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		e := &echoes{replies: []func() ([]byte, error){
			func() ([]byte, error) { return nil, errors.New("timeout") },
			answer("2a01:e0a:1259:2710::7008"),
			answer("2a01:e0a:1259:2710::7009"),
			answer("2a01:e0a:aaaa:bbbb::1"),
			func() ([]byte, error) { return nil, errors.New("timeout") },
		}}
		f := v6Fixture(t, e)
		n := upNet(t, f, v6Section())
		if st := n.iPv6Status(); st == nil || st.Reason == "" || st.Prefix.IsValid() {
			t.Errorf("IPv6Status before any ask = %+v, want a reason", st)
		}
		if passes6(fwd6(f)) {
			t.Error("job IPv6 passes before the /64 is learned")
		}
		ctx, cancel := context.WithCancel(t.Context())
		done := make(chan error)
		go func() { done <- n.hold(ctx) }()
		synctest.Wait()
		if st := n.iPv6Status(); st.Prefix.IsValid() || !strings.Contains(st.Reason, "MANADE_ADDRESS_ECHO") {
			t.Errorf("IPv6Status after a failed ask = %+v, want the failure", st)
		}
		time.Sleep(echoInterval)
		synctest.Wait()
		if st := n.iPv6Status(); st.Prefix != pfx("2a01:e0a:1259:2710::/64") {
			t.Errorf("IPv6Status = %+v, want the learned /64", st)
		}
		if r := fwd6(f); !passes6(r) || !dropsPrefix(r, "2a01:e0a:1259:2710::/64") {
			t.Errorf("forward = %q, want IPv6 passing with the learned /64 dropped", r)
		}
		loads := restores(f)
		time.Sleep(echoInterval)
		synctest.Wait()
		if got := restores(f); got != loads {
			t.Errorf("the same /64 loaded the rules again (%d restores, then %d)", loads, got)
		}
		time.Sleep(echoInterval)
		synctest.Wait()
		if r := fwd6(f); !dropsPrefix(r, "2a01:e0a:aaaa:bbbb::/64") || dropsPrefix(r, "2a01:e0a:1259:2710::/64") {
			t.Errorf("forward = %q, want the rotated /64 followed", r)
		}
		time.Sleep(echoInterval)
		synctest.Wait()
		if st := n.iPv6Status(); st.Prefix.IsValid() || !strings.Contains(st.Reason, "MANADE_ADDRESS_ECHO") {
			t.Errorf("IPv6Status after a failed ask = %+v, want the failure, no /64 kept", st)
		}
		if passes6(fwd6(f)) {
			t.Error("job IPv6 still passes after a failed ask, under a /64 that may have rotated")
		}
		cancel()
		if err := <-done; err != nil {
			t.Errorf("Hold = %v", err)
		}
		if !slices.Equal(slices.Compact(slices.Clone(e.urls)), []string{testEcho}) {
			t.Errorf("asked %q, want MANADE_ADDRESS_ECHO", e.urls)
		}
	})
}

func TestHoldEndsWhenA64CannotLoad(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		f := v6Fixture(t, &echoes{replies: []func() ([]byte, error){answer("2a01:e0a:1259:2710::7008")}})
		n := upNet(t, f, v6Section())
		f.kernel.fail["nft -f -"] = errors.New("refused")
		if err := n.hold(t.Context()); err == nil || !strings.Contains(err.Error(), "loading the egress rules again") || f.proc.stopped != 1 {
			t.Errorf("Hold = %v, stopped %d, want the failure with the daemon stopped", err, f.proc.stopped)
		}
	})
}

// A host asks nothing when it is told to ask nobody, and nothing without the
// internet: its jobs reach GitHub alone.
func TestAHostThatAsksNobody(t *testing.T) {
	closed := section()
	closed.Egress.Internet = false
	for name, tc := range map[string]struct {
		h   *config.Host
		url string
	}{"told none": {section(), ""}, "without the internet": {closed, testEcho}} {
		t.Run(name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				f := newUpFixture(t)
				f.echoURL = tc.url
				f.echo = func(_ context.Context, network, _ string) ([]byte, error) {
					t.Errorf("asked over %s", network)
					return nil, errors.New("no")
				}
				n := upNet(t, f, tc.h)
				stop := holding(t, n)
				time.Sleep(time.Hour)
				synctest.Wait()
				if reason, _ := n.ownHold(); n.iPv6Status() != nil || n.ownStatus() != nil || reason != "" {
					t.Errorf("reports a /64 %v, an address %v, a hold %q; want none", n.iPv6Status(), n.ownStatus(), reason)
				}
				if err := stop(); err != nil {
					t.Errorf("Hold = %v", err)
				}
			})
		})
	}
}

func (e *echoes) asked() int {
	e.mu.Lock()
	defer e.mu.Unlock()
	return len(e.urls)
}

// closedV6Section is v6Section with internet off, where nothing is learned.
func closedV6Section() *config.Host {
	h := v6Section()
	h.Egress.Internet = false
	return h
}

// holding runs n's hold until the test ends and answers its result.
func holding(t *testing.T, n *hostNet) (stop func() error) {
	t.Helper()
	ctx, cancel := context.WithCancel(t.Context())
	done := make(chan error, 1)
	go func() { done <- n.hold(ctx) }()
	return func() error {
		cancel()
		return <-done
	}
}

// A change or a stop that cancels the learner's rule load ends the posture
// as cleanly as one between two asks.
func TestAnEndedPostureMidLoadIsNoFailure(t *testing.T) {
	// blockedLoad is a platform whose first restore once armed waits for
	// its context, as exec.CommandContext's load does when a change ends
	// the posture.
	blockedLoad := func(t *testing.T) (f *upFixture, p *seams, arm func(), blocked <-chan struct{}) {
		t.Helper()
		f = v6Fixture(t, &echoes{replies: []func() ([]byte, error){answer("2a01:e0a:1259:2710::7008")}})
		p = f.platform()
		var armed atomic.Bool
		ch := make(chan struct{})
		run := p.Run
		p.Run = func(ctx context.Context, stdin []byte, name string, args ...string) ([]byte, error) {
			if isRuleLoad(stdin, name) && armed.CompareAndSwap(true, false) {
				close(ch)
				<-ctx.Done()
				return nil, ctx.Err()
			}
			return run(ctx, stdin, name, args...)
		}
		return f, p, func() { armed.Store(true) }, ch
	}
	t.Run("a section changing internet rebuilds to the new posture", func(t *testing.T) {
		f, p, arm, blocked := blockedLoad(t)
		s, run := upOn(t, sectionOf(1, v6Host, smallJSON), p)
		arm()
		changing(t, s, run)
		<-blocked
		put(t, s, sectionOf(2, closedV6Host, smallJSON))
		appliedRevision(t, s, 2)
		if st := s.net.iPv6Status(); st != nil {
			t.Errorf("IPv6Status = %+v, want the internet: false posture's none", st)
		}
		f.proc.mu.Lock()
		stopped := f.proc.stopped
		f.proc.mu.Unlock()
		if stopped != 0 || run.Err() != nil {
			t.Errorf("the daemon was stopped %d times, the run ended with %v; want both running", stopped, context.Cause(run))
		}
	})
	t.Run("a stop ends the hold with no error", func(t *testing.T) {
		_, p, arm, blocked := blockedLoad(t)
		n, err := bringUp(t.Context(), v6Section(), p, guardHooks{})
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = n.stop() })
		arm()
		stop := holding(t, n)
		<-blocked
		if err := stop(); err != nil {
			t.Errorf("Hold = %v, want nil", err)
		}
	})
}

// The host's own /64 change is loaded under the guard's lock, so a check
// that runs while it is made finds the new rules loaded and restores
// nothing.
func TestALearned64IsNoRestore(t *testing.T) {
	var restored []string
	f := v6Fixture(t, &echoes{replies: []func() ([]byte, error){answer("2a01:e0a:1259:2710::7008")}})
	p := f.platform()
	n, err := bringUp(t.Context(), v6Section(), p, guardHooks{Restored: func(w string) { restored = append(restored, w) }})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = n.stop() })
	g := n.rulesGuard()
	checked := make(chan error, 1)
	err = g.refresh(t.Context(), func() {
		n.posture.Load().self64.Store(&learned64{prefix: pfx("2a01:e0a:1259:2710::/64")})
		go func() { checked <- g.check(t.Context()) }()
		// The window a check would need to load the new /64 itself and
		// count it restored, were apply run outside the guard's lock.
		time.Sleep(50 * time.Millisecond)
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := <-checked; err != nil {
		t.Fatal(err)
	}
	if len(restored) != 0 {
		t.Errorf("restored %q, want the host's own /64 load counted as none", restored)
	}
	if !dropsPrefix(fwd6(f), "2a01:e0a:1259:2710::/64") {
		t.Error("the learned /64 was not loaded")
	}
}
