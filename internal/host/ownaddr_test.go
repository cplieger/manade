package host

import (
	"errors"
	"fmt"
	"log/slog"
	"net/netip"
	"slices"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"github.com/cplieger/manade/internal/hostapi"
)

func noAnswer() ([]byte, error) { return nil, errors.New("network is unreachable") }

// blockedOwn answers the addresses the loaded forward chain refuses jobs
// ahead of the connections it lets go on, nil for none.
func blockedOwn(t *testing.T, f *upFixture) []string {
	t.Helper()
	for _, r := range f.kernel.chain("forward") {
		if r == "ct state established accept" {
			return nil
		}
		if a, ok := strings.CutPrefix(r, `iifname "manade*" ip daddr `); ok && blocks(r) {
			a, _, _ = strings.Cut(a, " reject")
			return strings.Split(strings.Trim(a, "{ }"), ", ")
		}
	}
	return nil
}

func TestJobsAreKeptFromTheMachinesOwnAddress(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		f := newUpFixture(t)
		e := &echoes{own: []func() ([]byte, error){noAnswer, answer("192.168.1.5"), answer("198.51.100.7"), answer("198.51.100.8"), answer("198.51.100.8")}}
		f.echo, f.echoURL = e.echo, testEcho
		n := upNet(t, f, section())
		stop := holding(t, n)
		unknown := func(when, why string) {
			t.Helper()
			synctest.Wait()
			reason, detail := n.ownHold()
			if reason != hostapi.ReasonOwnAddressUnknown || !strings.Contains(detail, why) || !strings.Contains(detail, "MANADE_BLOCK") {
				t.Errorf("%s the hold = %q, %q, want it for %q with the way out", when, reason, detail, why)
			}
			if got := blockedOwn(t, f); got != nil {
				t.Errorf("%s the rules refuse %q", when, got)
			}
		}
		known := func(when string, want ...string) {
			t.Helper()
			synctest.Wait()
			if reason, detail := n.ownHold(); reason != "" {
				t.Errorf("%s the hold = %q, %q, want none", when, reason, detail)
			}
			if got := blockedOwn(t, f); !slices.Equal(got, want) {
				t.Errorf("%s the rules refuse %q, want %q", when, got, want)
			}
			if st := n.ownStatus(); len(st.Blocked) != len(want) {
				t.Errorf("%s the status = %+v, want %q", when, st, want)
			}
		}
		unknown("after a failed ask", "could not be reached over IPv4")
		time.Sleep(ownRetry)
		unknown("after a private answer", "not a public IPv4 address")
		time.Sleep(ownRetry)
		known("after the first answer", "198.51.100.7")
		time.Sleep(echoInterval)
		known("after another line's answer", "198.51.100.7", "198.51.100.8")
		if st := n.ownStatus(); st.Blocked[0].String() != "198.51.100.8" {
			t.Errorf("blocked = %v, want the newest first", st.Blocked)
		}
		if err := stop(); err != nil {
			t.Errorf("Hold = %v", err)
		}
	})
}

// A restart begins with the addresses kept, and still asks before a job
// starts: the machine may have come back under another one.
func TestARestartKeepsTheMachinesOwnAddress(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		f := newUpFixture(t)
		first := &echoes{own: []func() ([]byte, error){answer("198.51.100.7")}}
		f.echo, f.echoURL = first.echo, testEcho
		n := upNet(t, f, section())
		stop := holding(t, n)
		synctest.Wait()
		if err := stop(); err != nil {
			t.Fatal(err)
		}
		again := newUpFixture(t)
		again.root = f.root
		silent := &echoes{own: []func() ([]byte, error){noAnswer}}
		again.echo, again.echoURL = silent.echo, testEcho
		n = upNet(t, again, section())
		if got := blockedOwn(t, again); !slices.Equal(got, []string{"198.51.100.7"}) {
			t.Errorf("the first rules refuse %q, want the kept address", got)
		}
		if reason, _ := n.ownHold(); reason != hostapi.ReasonOwnAddressUnknown {
			t.Errorf("before the first ask the hold = %q", reason)
		}
		stop = holding(t, n)
		synctest.Wait()
		if reason, detail := n.ownHold(); reason != "" {
			t.Errorf("after a failed ask with an address kept the hold = %q, %q, want none", reason, detail)
		}
		if st := n.ownStatus(); st.Reason == "" || len(st.Blocked) != 1 {
			t.Errorf("status = %+v, want the failure and the kept address", st)
		}
		if err := stop(); err != nil {
			t.Errorf("Hold = %v", err)
		}
	})
}

func TestAnOwnAddressGoesAWeekAfterItWasSeen(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		path := t.TempDir() + "/own.json"
		quiet := slog.New(slog.DiscardHandler)
		first, second := netip.MustParseAddr("198.51.100.7"), netip.MustParseAddr("198.51.100.8")
		o := newOwnAddresses(t.Context(), path, quiet)
		o.add(first, time.Now())
		if now := time.Now(); o.moves(first, now) || !o.moves(second, now) {
			t.Error("the address held changes what is held, or a new one does not")
		}
		time.Sleep(ownKept - time.Hour)
		o.add(second, time.Now())
		o.save(t.Context())
		time.Sleep(time.Hour)
		for name, o := range map[string]*ownAddresses{"in the same run": o, "read again": newOwnAddresses(t.Context(), path, quiet)} {
			if got := fmt.Sprint(o.held()); got != "[198.51.100.8 198.51.100.7]" {
				t.Errorf("%s, before an answer: %s, want the one due still held", name, got)
			}
			now := time.Now()
			if !o.moves(second, now) {
				t.Errorf("%s: an address due changes nothing", name)
			}
			o.add(second, now)
			if got := fmt.Sprint(o.held()); got != "[198.51.100.8]" {
				t.Errorf("%s, after an answer: %s, want the second alone", name, got)
			}
		}
	})
}

// A host that was off for longer than a week keeps its old address blocked,
// but waits for an answer: its house may have another one by now.
func TestAnOldAddressAloneStartsNoJob(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		path := t.TempDir() + "/own.json"
		quiet := slog.New(slog.DiscardHandler)
		o := newOwnAddresses(t.Context(), path, quiet)
		o.add(netip.MustParseAddr("198.51.100.7"), time.Now())
		o.save(t.Context())
		time.Sleep(time.Hour)
		o = newOwnAddresses(t.Context(), path, quiet)
		o.ended(errors.New("no answer"))
		if reason, detail := o.hold(); reason != "" {
			t.Errorf("an hour later the hold = %q, %q, want none", reason, detail)
		}
		time.Sleep(ownKept)
		if reason, _ := o.hold(); reason != "" {
			t.Errorf("a week without an answer in the same run brings the hold %q", reason)
		}
		o = newOwnAddresses(t.Context(), path, quiet)
		o.ended(errors.New("no answer"))
		if reason, _ := o.hold(); reason != hostapi.ReasonOwnAddressUnknown || len(o.held()) != 1 {
			t.Errorf("a week later the hold = %q with %v held, want it to wait with the old one blocked", reason, o.held())
		}
	})
}

func TestOwnAddressesThatDoNotRead(t *testing.T) {
	f := newUpFixture(t)
	writeAt(t, f.root, ownFile, "{")
	e := &echoes{own: []func() ([]byte, error){noAnswer}}
	f.echo, f.echoURL = e.echo, testEcho
	n := upNet(t, f, section())
	if got := n.own.held(); len(got) != 0 {
		t.Errorf("held %v from a file that is no list", got)
	}
}
