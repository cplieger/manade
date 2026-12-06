package host

import (
	"context"
	"errors"
	"net/netip"
	"slices"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"github.com/cplieger/manade/internal/config"
	"github.com/cplieger/manade/internal/egress"
	"github.com/cplieger/manade/internal/host/platform"
	"github.com/cplieger/manade/internal/host/resolver"
	"github.com/cplieger/manade/internal/hostapi"
)

// metaBody is a GET /meta body in GitHub's shape, trimmed.
const metaBody = `{"domains":{"actions_inbound":{"full_domains":["github.com","api.github.com","codeload.github.com","ghcr.io"],
"wildcard_domains":["*.githubusercontent.com","*.github.com"]}}}`

func closedSection() *config.Host {
	h := section()
	h.Egress.Internet = false
	return h
}

func TestUpInternetFalse(t *testing.T) {
	t.Run("reads the list through its resolver, then resolves and starts", func(t *testing.T) {
		synctest.Test(t, func(t *testing.T) {
			f := newUpFixture(t)
			start := time.Now()
			n, err := bringUp(t.Context(), closedSection(), f.platform(), guardHooks{})
			if err != nil {
				t.Fatal(err)
			}
			if !slices.Equal(compact(f.events), []string{"rules", "resolver", "domains", "lookup", "daemon"}) {
				t.Errorf("events = %q, want the rules, the resolver, the list, the lookup, then the daemon", compact(f.events))
			}
			st := n.gitHubStatus()
			if st == nil || st.Source != resolver.SourceRead || !st.DomainsAt.Equal(start) {
				t.Errorf("GitHubStatus = %+v, want the list read at start", st)
			}
			if !strings.Contains(readAt(t, f.root, domainsFile), "codeload.github.com") {
				t.Error("the list was not saved on the data volume")
			}
			if n.iPv6Status() != nil {
				t.Error("an internet: false host reports a /64")
			}
			if err := n.stop(); err != nil || !f.dnsUDP.isClosed() || !f.dnsTCP.isClosed() || f.proc.stopped != 1 {
				t.Errorf("Stop = %v, want the daemon and the resolver stopped", err)
			}
		})
	})
	t.Run("a failed read with no saved list starts no daemon and leaves nothing serving", func(t *testing.T) {
		f := newUpFixture(t)
		f.fetchErr = errors.New("403 rate limit exceeded")
		_, err := bringUp(t.Context(), closedSection(), f.platform(), guardHooks{})
		if err == nil || !strings.Contains(err.Error(), "domain list") || !strings.Contains(err.Error(), "no saved copy") {
			t.Errorf("Up = %v, want the refusal naming the list", err)
		}
		if slices.Contains(f.events, "lookup") || slices.Contains(f.events, "daemon") || !f.dnsUDP.isClosed() || !f.dnsTCP.isClosed() {
			t.Errorf("events %q, resolver closed %v, want no lookup, no daemon and the resolver closed", f.events, f.dnsUDP.isClosed())
		}
	})
	t.Run("a failed read starts on the saved list", func(t *testing.T) {
		f := newUpFixture(t)
		writeAt(t, f.root, domainsFile, `{"read_at":"2026-11-01T00:00:00Z","full_domains":["api.github.com","github.com"]}`)
		f.fetchErr = errors.New("503")
		n := upNet(t, f, closedSection())
		if st := n.gitHubStatus(); st.Source != resolver.SourceSaved || st.DomainsAt.Format(time.DateOnly) != "2026-11-01" {
			t.Errorf("GitHubStatus = %+v, want the saved list with its age", st)
		}
	})
	t.Run("a failed lookup stops the resolver", func(t *testing.T) {
		f := newUpFixture(t)
		f.lookupErr = errors.New("i/o timeout")
		if _, err := bringUp(t.Context(), closedSection(), f.platform(), guardHooks{}); err == nil || !f.dnsUDP.isClosed() {
			t.Errorf("Up = %v, resolver closed %v", err, f.dnsUDP.isClosed())
		}
	})
	t.Run("an internet host serves its resolver and reads no list", func(t *testing.T) {
		f := newUpFixture(t)
		n := upNet(t, f, section())
		if !slices.Contains(f.events, "resolver") || slices.Contains(f.events, "domains") || n.gitHubStatus() != nil {
			t.Errorf("events %q, status %+v, want the resolver serving with no list", f.events, n.gitHubStatus())
		}
	})
}

// upNet brings host h up and stops it when the test ends, inside a
// synctest bubble too, whose goroutines must end with it.
func upNet(t *testing.T, f *upFixture, h *config.Host) *hostNet {
	t.Helper()
	n, err := bringUp(t.Context(), h, f.platform(), guardHooks{})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = n.stop() })
	return n
}

// learn adds recs through l, running the drain when the add starts one,
// and waits for their write.
func learn(ctx context.Context, l *resolver.Learner, recs []resolver.Record) {
	written, drain := l.Learn(recs)
	if drain != nil {
		drain(ctx)
	}
	<-written
}

// compact drops repeats in a row, the restores of one rule load.
func compact(events []string) []string { return slices.Compact(slices.Clone(events)) }

func TestLearnedAddressesInTheRules(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		f := newUpFixture(t)
		n := upNet(t, f, closedSection())
		learn(t.Context(), n.posture.Load().gh.learner, []resolver.Record{
			{Addr: netip.MustParseAddr("140.82.121.10"), TTL: time.Minute},
			{Addr: netip.MustParseAddr("192.168.1.10"), TTL: time.Minute},
		})
		ipset := f.kernel.payloads()
		if last := ipset[len(ipset)-1]; !strings.Contains(last, "add element inet manade manade-gh4 { 140.82.121.10 timeout 660s }") || strings.Contains(last, "192.168.1.10") {
			t.Errorf("learned payload = %q, want the public address with its TTL plus 10 minutes", last)
		}
		time.Sleep(2 * time.Minute)
		f.kernel.edit(func(tb map[string]*nftTableState) { tb["inet manade"].chains["forward"].rules = nil })
		if err := n.rulesGuard().check(t.Context()); err != nil {
			t.Fatal(err)
		}
		ipset = f.kernel.payloads()
		if last := ipset[len(ipset)-1]; !strings.Contains(last, "140.82.121.10 timeout 540s") || strings.Contains(last, "192.168.1.10") {
			t.Errorf("restore payload = %q, want the held address with its remaining 540 s", last)
		}
		if st := n.gitHubStatus(); st.Addresses != 1 {
			t.Errorf("GitHubStatus = %+v, want one address held", st)
		}
	})
}

func TestHoldEndsWhenTheResolverStops(t *testing.T) {
	for name, h := range map[string]*config.Host{"internet": section(), "internet: false": closedSection()} {
		t.Run(name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				f := newUpFixture(t)
				n := upNet(t, f, h)
				f.dnsUDP.end(errors.New("read udp 127.0.0.1:53: bad file descriptor"))
				err := n.hold(t.Context())
				if err == nil || !strings.Contains(err.Error(), "DNS resolver stopped") || f.proc.stopped != 1 {
					t.Errorf("Hold = %v, stopped %d, want the failure with the daemon stopped", err, f.proc.stopped)
				}
			})
		})
	}
}

func TestAddLearned(t *testing.T) {
	ls := []egress.Learned{
		{Addr: netip.MustParseAddr("140.82.121.10"), Left: 90 * time.Second},
		{Addr: netip.MustParseAddr("140.82.121.11"), Left: 10 * time.Minute},
	}
	t.Run("nftables", func(t *testing.T) {
		k := newFakeIPT(false)
		k.nft = true
		l := &ruleLoader{Run: k.run, Kernel: &platform.Kernel{Backend: egress.NFTables}}
		if err := l.addLearned(t.Context(), ls); err != nil {
			t.Fatal(err)
		}
		nft, _ := k.payloads()
		want := "add element inet manade manade-gh4 { 140.82.121.10 timeout 90s }\n" +
			"delete element inet manade manade-gh4 { 140.82.121.10 }\n" +
			"add element inet manade manade-gh4 { 140.82.121.10 timeout 90s }\n" +
			"add element inet manade manade-gh4 { 140.82.121.11 timeout 600s }\n" +
			"delete element inet manade manade-gh4 { 140.82.121.11 }\n" +
			"add element inet manade manade-gh4 { 140.82.121.11 timeout 600s }\n"
		if len(nft) != 1 || nft[0] != want {
			t.Errorf("nft payloads = %q, want one transaction %q", nft, want)
		}
	})
	t.Run("iptables", func(t *testing.T) {
		k := newFakeIPT(false)
		l := &ruleLoader{Run: k.run, Kernel: iptKernel()}
		if err := l.addLearned(t.Context(), ls); err != nil {
			t.Fatal(err)
		}
		_, ipset := k.payloads()
		if want := "add manade-gh4 140.82.121.10 timeout 90\nadd manade-gh4 140.82.121.11 timeout 600\n"; len(ipset) != 1 || ipset[0] != want {
			t.Errorf("ipset payloads = %q, want %q", ipset, want)
		}
	})
	t.Run("a refused write names what it added", func(t *testing.T) {
		k := newFakeIPT(false)
		k.fail["ipset restore"] = errors.New("Hash is full")
		l := &ruleLoader{Run: k.run, Kernel: iptKernel()}
		if err := l.addLearned(t.Context(), ls); err == nil || !strings.Contains(err.Error(), "learned GitHub addresses") {
			t.Errorf("AddLearned = %v", err)
		}
	})
}

// An internet: false host never learns the machine's /64, so no IPv6
// address learned for a GitHub name could be checked against it: none is
// learned, cold or after a section turns internet off on a host that had a
// /64.
func TestAnInternetFalseHostLearnsNoIPv6(t *testing.T) {
	inMachine64 := netip.MustParseAddr("2a01:e0a:1259:2710::153")
	unlearned := func(t *testing.T, f *upFixture, n *hostNet) {
		t.Helper()
		before := f.kernel.payloads()
		learn(t.Context(), n.posture.Load().gh.learner, []resolver.Record{{Addr: inMachine64, TTL: time.Minute}})
		if after := f.kernel.payloads(); len(after) != len(before) {
			t.Errorf("an IPv6 address was written to the learned set: %q", after[len(before):])
		}
		if slices.ContainsFunc(fwd6(f), func(r string) bool { return strings.Contains(r, "ip6 daddr @manade-gh") }) {
			t.Errorf("forward = %q, want no learned set matched for IPv6", fwd6(f))
		}
	}
	t.Run("cold", func(t *testing.T) {
		f := v6Fixture(t, &echoes{replies: []func() ([]byte, error){answer("2a01:e0a:1259:2710::7008")}})
		unlearned(t, f, upNet(t, f, closedV6Section()))
	})
	t.Run("after a section turns internet off on a host with a /64 learned", func(t *testing.T) {
		synctest.Test(t, func(t *testing.T) {
			f := v6Fixture(t, &echoes{replies: []func() ([]byte, error){answer("2a01:e0a:1259:2710::7008")}})
			s, run := upOn(t, sectionOf(1, v6Host, smallJSON), f.platform())
			changing(t, s, run)
			synctest.Wait()
			if st := s.net.iPv6Status(); st == nil || !st.Prefix.IsValid() {
				t.Fatalf("setup: IPv6Status = %+v, want a learned /64", st)
			}
			put(t, s, sectionOf(2, closedV6Host, smallJSON))
			synctest.Wait()
			if st := s.sectionStatus(); st.State != hostapi.SectionRunning || st.Revision != 2 {
				t.Fatalf("section = %+v", st)
			}
			unlearned(t, f, s.net)
		})
	})
}
