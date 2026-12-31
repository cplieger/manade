package history

import (
	"context"
	"log/slog"
	"net/netip"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/cplieger/go/core/slogx/capture"
	"github.com/cplieger/manade/internal/config"
	"github.com/cplieger/manade/internal/github"
	"github.com/cplieger/manade/internal/hostapi"
	"github.com/cplieger/manade/internal/pool"
	"github.com/cplieger/manade/internal/store"
)

// events answers host's events, oldest first, each as kind, then state or
// outcome, then detail, joined by slashes with the empty tail cut.
func events(t *testing.T, st *store.Store, host string) []string {
	t.Helper()
	var out []string
	for _, e := range hostEvents(t, st, host) {
		out = append(out, strings.TrimRight(e.Kind+"/"+e.State+e.Outcome+"/"+e.Detail, "/"))
	}
	return out
}

// hostEvents answers host's events, oldest first.
func hostEvents(t *testing.T, st *store.Store, host string) []store.HostEvent {
	t.Helper()
	got, err := st.HostEvents(t.Context(), host, nil, nil, false, 1000, false)
	if err != nil {
		t.Fatal(err)
	}
	for i := range got.Rows {
		got.Rows[i].ID = 0
	}
	slices.Reverse(got.Rows)
	return got.Rows
}

// probes answers host's probes, newest first.
func probes(t *testing.T, st *store.Store, host string) []store.Probe {
	t.Helper()
	got, err := st.Probes(t.Context(), host, nil, false, 1000)
	if err != nil {
		t.Fatal(err)
	}
	for i := range got.Rows {
		p, _, err := st.Probe(t.Context(), host, got.Rows[i].ID)
		if err != nil {
			t.Fatal(err)
		}
		p.ID, p.Made = 0, 0
		got.Rows[i] = p
	}
	return got.Rows
}

// again is a new recorder over st, as a control-plane restart makes.
func again(st *store.Store, at *time.Time) *Recorder {
	rec := NewRecorder(st, slog.New(slog.DiscardHandler))
	rec.now = func() time.Time { return *at }
	return rec
}

func equal(a, b []string) bool { return strings.Join(a, "|") == strings.Join(b, "|") }

// A state is written at each change and never while it holds, across a
// control-plane restart too.
func TestAStateIsWrittenAtEachChange(t *testing.T) {
	at := queued
	rec, st := recorder(t, &at)
	rec.writeState(t.Context(), "nas", at, "proving", "")
	rec.writeState(t.Context(), "nas", at.Add(time.Second), "ready", "")
	rec.writeState(t.Context(), "nas", at.Add(2*time.Second), "ready", "")
	rec.writeState(t.Context(), "nas", at.Add(3*time.Second), "unproved", "dns (job leg, 1.1.1.1:53): refused")
	rec.writeState(t.Context(), "nas", at.Add(4*time.Second), "unproved", "github (job leg, github.com:443): timeout")
	want := []string{"state/proving", "state/ready", "state/unproved/dns (job leg, 1.1.1.1:53): refused", "state/unproved/github (job leg, github.com:443): timeout"}
	if got := events(t, st, "nas"); !equal(got, want) {
		t.Fatalf("events = %v, want %v", got, want)
	}
	t.Run("acrossARestart", func(t *testing.T) {
		rec := again(st, &at)
		rec.writeState(t.Context(), "nas", at.Add(time.Minute), "unproved", "github (job leg, github.com:443): timeout")
		rec.writeState(t.Context(), "nas", at.Add(2*time.Minute), "ready", "")
		if got := events(t, st, "nas"); !equal(got, append(want, "state/ready")) {
			t.Errorf("events = %v, want the unchanged state skipped and ready added", got)
		}
	})
}

// What the history last recorded of a host is read from the file at each
// observation, never kept from an earlier one, so a record another write
// changed, or a file swapped in, decides what is new.
func TestAnObservationReadsTheFile(t *testing.T) {
	at := queued
	rec, st := recorder(t, &at)
	log, logs := capture.New()
	rec.log = log
	rec.writeState(t.Context(), "nas", at, "ready", "")
	rec.writeState(t.Context(), "nas", at, "ready", "")
	if err := st.UpdateHistory(t.Context(), func(h *store.HistoryTx) error {
		return h.PutHostSeen("nas", &store.HostSeen{State: "disconnected"})
	}); err != nil {
		t.Fatal(err)
	}
	rec.writeState(t.Context(), "nas", at.Add(time.Second), "ready", "")
	if got, want := events(t, st, "nas"), []string{"state/ready", "state/ready"}; !equal(got, want) {
		t.Errorf("events = %v, want %v", got, want)
	}
	if n := logs.CountLevel(slog.LevelWarn, ""); n != 0 {
		t.Errorf("an observation that records nothing warned %d times: %v", n, logs.Messages())
	}
	files, err := st.Files(t.Context())
	if n := files["manade"].Failed; err != nil || n != 0 {
		t.Errorf("an observation that records nothing counts as %d failed saves", n)
	}
}

// A write on a closed store is a skipped one: nothing is warned of.
func TestAClosedStoreSkipsTheRecordersWrites(t *testing.T) {
	at := queued
	st := newStore(t)
	log, logs := capture.New()
	rec := NewRecorder(st, log)
	rec.now = func() time.Time { return at }
	if err := st.Close(); err != nil {
		t.Fatal(err)
	}
	rec.writeState(t.Context(), "nas", at, "ready", "")
	rec.writeStatus(t.Context(), "nas", at, &facts{instance: "i1"})
	rec.Exited(t.Context(), &pool.RunnerExit{Host: "nas", Runner: "r1", Reason: pool.ExitCompleted})
	rec.Listed(t.Context(), "nas", nil)
	m := message(github.Started, 7, "r1", "")
	rec.write(t.Context(), &jobMsg{at: at, ss: ss, host: "nas", e: m})
	if n := logs.CountLevel(slog.LevelWarn, ""); n != 0 {
		t.Errorf("a closed store's writes warned %d times: %v", n, logs.Messages())
	}
}

// status is a host's status with instance inst, policy hash policy, the
// rules restored restored times, and each profile name's digest from
// digests, "" while it pulls.
func status(inst, policy string, restored uint64, digests ...string) *hostapi.Status {
	st := &hostapi.Status{InstanceID: inst, PolicyHash: policy, Rules: hostapi.RulesStatus{Restored: hostapi.Count(restored)}}
	for i := 0; i < len(digests); i += 2 {
		st.Profiles = append(st.Profiles, hostapi.ProfileStatus{Name: digests[i], Image: "ghcr.io/cplieger/manade-runner:" + digests[i], Digest: digests[i+1]})
	}
	return st
}

// Each status is compared with the facts last recorded: the first records
// them with no event, and each later one writes what changed, never again
// after a control-plane restart.
func TestAStatusWritesWhatChanged(t *testing.T) {
	at := queued
	rec, st := recorder(t, &at)
	steps := []struct {
		st   *hostapi.Status
		name string
		want []string
	}{
		{name: "first", st: status("i1", "p1", 1, "small", "sha256:a")},
		{name: "same", st: status("i1", "p1", 1, "small", "sha256:a")},
		{name: "rulesRestored", st: status("i1", "p1", 4, "small", "sha256:a"), want: []string{"network_restored"}},
		{name: "postureRebuilt", st: status("i1", "p2", 4, "small", "sha256:a"), want: []string{"network_changed"}},
		{name: "pulling", st: status("i1", "p2", 4, "small", "")},
		{name: "theSameImageBack", st: status("i1", "p2", 4, "small", "sha256:a")},
		{name: "imagePulled", st: status("i1", "p2", 4, "small", "sha256:b", "large", "sha256:c"), want: []string{"image_changed", "image_changed"}},
		{name: "restarted", st: status("i2", "p2", 0, "small", "sha256:b", "large", "sha256:c"), want: []string{"restarted"}},
		{name: "waitingForItsSection", st: status("i2", "", 0)},
		{name: "backOnAnotherPolicy", st: status("i2", "p3", 0, "small", "sha256:b"), want: []string{"network_changed", "image_changed"}},
	}
	n := 0
	for _, s := range steps {
		t.Run(s.name, func(t *testing.T) {
			at = at.Add(time.Second)
			rec.writeStatus(t.Context(), "nas", at, new(factsOf(s.st)))
			evs := hostEvents(t, st, "nas")
			var got []string
			for _, e := range evs[n:] {
				got = append(got, e.Kind)
				if !e.At.Equal(at) || e.Instance != s.st.InstanceID {
					t.Errorf("event %+v, want at %v on instance %s", e, at, s.st.InstanceID)
				}
			}
			n = len(evs)
			if !equal(got, s.want) {
				t.Errorf("events = %v, want %v", got, s.want)
			}
		})
	}
	evs := hostEvents(t, st, "nas")
	t.Run("rulesRestoredCountsTheRestores", func(t *testing.T) {
		if e := evs[0]; e.Count != 3 {
			t.Errorf("event = %+v, want the 3 restores since the last status", e)
		}
	})
	t.Run("imagePulledNamesItsImage", func(t *testing.T) {
		if e := evs[2]; e.Profile != "large" || e.Digest != "sha256:c" || e.Image != "ghcr.io/cplieger/manade-runner:large" {
			t.Errorf("event = %+v, want large's new image", e)
		}
		if e := evs[6]; e.Profile != "small" || e.Digest != "sha256:b" {
			t.Errorf("event = %+v, want small back in service", e)
		}
	})
	t.Run("nothingAgainAfterARestart", func(t *testing.T) {
		again(st, &at).writeStatus(t.Context(), "nas", at, new(factsOf(status("i2", "p3", 0, "small", "sha256:b"))))
		if got := len(hostEvents(t, st, "nas")); got != n {
			t.Errorf("%d events, want %d: the restart recorded the same facts again", got, n)
		}
	})
}

// The limits of a host are kept as it says them, without an event, and read back.
func TestTheLimitsOfAHostAreKept(t *testing.T) {
	at := queued
	rec, st := recorder(t, &at)
	many := make([]netip.Prefix, checksMax+1)
	for i := range many {
		many[i] = netip.PrefixFrom(netip.AddrFrom4([4]byte{10, 0, byte(i >> 8), byte(i)}), 32)
	}
	home := []netip.Prefix{netip.MustParsePrefix("10.0.0.0/24")}
	for name, tc := range map[string]struct {
		says hostapi.Ceiling
		want *config.Ceiling
	}{
		"the usual ones": {hostapi.Ceiling{AllowInternet: true, AllowPrivate: []netip.Prefix{}, Block: []netip.Prefix{}, Warnings: []string{"a word"}}, &config.Ceiling{}},
		"all set":        {hostapi.Ceiling{AllowOpen: true, AllowIPv6: true, AllowPrivate: home, Block: many[:1]}, &config.Ceiling{Open: true, NoInternet: true, IPv6: true, Private: home, Block: many[:1]}},
		"as many as fit": {hostapi.Ceiling{AllowPrivate: many[1:]}, &config.Ceiling{NoInternet: true, Private: many[1:]}},
		"one too many":   {hostapi.Ceiling{Block: many}, nil},
	} {
		t.Run(name, func(t *testing.T) {
			says := status("i1", "p1", 1)
			says.Ceiling = tc.says
			rec.writeStatus(t.Context(), "nas", at, new(factsOf(says)))
			var seen store.HostSeen
			if err := st.UpdateHistory(t.Context(), func(h *store.HistoryTx) (err error) {
				seen, _, err = h.HostSeen("nas")
				return err
			}); err != nil || !reflect.DeepEqual(seen.Ceiling, tc.want) {
				t.Errorf("kept %+v, %v; want %+v", seen.Ceiling, err, tc.want)
			}
			if _, evs, _, changed := apply(&seen, func(s *store.HostSeen) ([]store.HostEvent, *store.Probe) {
				s.Ceiling = factsOf(says).ceiling
				return nil, nil
			}); changed || len(evs) != 0 {
				t.Error("the same limits once more are written again")
			}
		})
	}
	if evs := hostEvents(t, st, "nas"); len(evs) != 0 {
		t.Errorf("events %+v, want none", evs)
	}
}

// Every completed proof is a probe row; a proof event marks each change of
// verdict and never a re-proof that keeps it.
func TestProofsWriteProbesAndVerdictChanges(t *testing.T) {
	at := queued
	rec, st := recorder(t, &at)
	pass := &hostapi.ProbeReport{InstanceID: "i1", Proven: true, Checks: []hostapi.ProbeCheck{{Name: "github", Leg: "job", Target: "github.com:443", Outcome: "connected", Duration: 1500, Pass: true, Required: true}}}
	rec.writeProbe(t.Context(), new(probeOf("nas", at, pass, "", "")))
	rec.writeProbe(t.Context(), new(probeOf("nas", at.Add(time.Minute), pass, "", "")))
	rec.writeProbe(t.Context(), new(probeOf("nas", at.Add(2*time.Minute), &hostapi.ProbeReport{InstanceID: "i1"}, "check_not_passed", "dns: refused")))
	rec.writeProbe(t.Context(), new(probeOf("nas", at.Add(3*time.Minute), nil, "check_unanswered", "the probe request failed: closed")))
	rec.writeProbe(t.Context(), new(probeOf("nas", at.Add(4*time.Minute), nil, "check_unanswered", "the probe request failed: closed")))
	want := []string{"tested/passed", "tested/failed/check_not_passed", "tested/failed/check_unanswered"}
	if got := events(t, st, "nas"); !equal(got, want) {
		t.Errorf("events = %v, want %v", got, want)
	}
	ps := probes(t, st, "nas")
	if len(ps) != 5 {
		t.Fatalf("%d probes, want 5", len(ps))
	}
	t.Run("newestFirst", func(t *testing.T) {
		if !ps[0].At.Equal(at.Add(4*time.Minute)) || !ps[4].At.Equal(at) {
			t.Errorf("probes run from %v to %v, want newest first", ps[0].At, ps[4].At)
		}
	})
	t.Run("aPassKeepsItsChecks", func(t *testing.T) {
		p := ps[4]
		want := store.ProbeCheck{Name: "github", Leg: "job", Target: "github.com:443", Outcome: "connected", DurationMS: 1500, Pass: true, Required: true}
		if !p.Proven || p.Failure != "" || p.Instance != "i1" || len(p.Checks) != 1 || p.Checks[0] != want {
			t.Errorf("probe = %+v, want the passing report", p)
		}
	})
	t.Run("aFailedRequestHasNoChecks", func(t *testing.T) {
		if p := ps[0]; p.Proven || p.Checks != nil || p.Failure != "the probe request failed: closed" {
			t.Errorf("probe = %+v, want the failure alone", p)
		}
	})
}

// A host's text is kept on one line and at most 512 bytes, and a probe
// keeps at most 256 checks with the number dropped.
func TestHostTextIsBounded(t *testing.T) {
	at := queued
	rec, st := recorder(t, &at)
	long := "line one\nline two " + strings.Repeat("x", 1000)
	rep := &hostapi.ProbeReport{InstanceID: long}
	for range 300 {
		rep.Checks = append(rep.Checks, hostapi.ProbeCheck{Name: long, Reason: long})
	}
	rec.writeProbe(t.Context(), new(probeOf("nas", at, rep, "check_not_passed", long)))
	rec.State("nas", at, pool.HostState("unproved"), long)
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	rec.Run(ctx)
	bounded := func(s string) bool { return len(s) <= 512 && !strings.ContainsAny(s, "\n\r") }
	p := probes(t, st, "nas")[0]
	if len(p.Checks) != 256 || p.Dropped != 44 {
		t.Errorf("%d checks, %d dropped; want 256 and 44", len(p.Checks), p.Dropped)
	}
	if !bounded(p.Instance) || !bounded(p.Failure) || !bounded(p.Checks[0].Name) || !bounded(p.Checks[255].Reason) {
		t.Error("a probe kept a host's text unbounded")
	}
	for _, e := range hostEvents(t, st, "nas") {
		if !bounded(e.Detail) || !bounded(e.Instance) {
			t.Errorf("event %s kept a host's text unbounded", e.Kind)
		}
	}
}

// A stopping recorder writes what is queued, then a gap for every host
// whose state it recorded and that is not in a gap already.
func TestAStopWritesAGapPerObservedHost(t *testing.T) {
	at := queued
	rec, st := recorder(t, &at)
	rec.State("nas", at, "ready", "")
	rec.State("box", at, "disconnected", "")
	rec.State("old", at, "ready", "")
	rec.State("old", at.Add(time.Second), "", pool.DetailHostRemoved)
	rec.Status("quiet", at, status("i1", "p1", 0))
	at = at.Add(time.Minute)
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	rec.Run(ctx)
	for host, want := range map[string][]string{
		"nas":   {"state/ready", "state//" + detailStopped},
		"box":   {"state/disconnected", "state//" + detailStopped},
		"old":   {"state/ready", "state//" + pool.DetailHostRemoved},
		"quiet": nil,
	} {
		t.Run(host, func(t *testing.T) {
			if got := events(t, st, host); !equal(got, want) {
				t.Errorf("events = %v, want %v", got, want)
			}
		})
	}
	t.Run("theGapIsAtTheStop", func(t *testing.T) {
		if evs := hostEvents(t, st, "nas"); !evs[1].At.Equal(at) {
			t.Errorf("gap at %v, want %v", evs[1].At, at)
		}
	})
}

// Host events and probes leave after 30 days, and what the history
// recorded of a host leaves with the host's settings.
func TestHostRetention(t *testing.T) {
	now := time.Date(2026, 11, 20, 12, 0, 0, 0, time.UTC)
	rec, st := recorder(t, &now)
	for _, host := range []string{"nas", "gone"} {
		rec.writeState(t.Context(), host, now.Add(-31*day), "proving", "")
		rec.writeState(t.Context(), host, now.Add(-29*day), "ready", "")
		rec.writeProbe(t.Context(), new(probeOf(host, now.Add(-31*day), &hostapi.ProbeReport{Proven: true}, "", "")))
		rec.writeProbe(t.Context(), new(probeOf(host, now.Add(-29*day), &hostapi.ProbeReport{Proven: true}, "", "")))
	}
	cfg := settings(7*day, 2*day)
	cfg.Hosts = []config.Host{{Name: "nas"}}
	if err := housekeeper(st, &cfg).keep(t.Context(), cfg, now); err != nil {
		t.Fatal(err)
	}
	t.Run("events", func(t *testing.T) {
		if got := events(t, st, "nas"); !equal(got, []string{"state/ready"}) {
			t.Errorf("events = %v, want the 29-day-old one alone", got)
		}
	})
	t.Run("probes", func(t *testing.T) {
		if ps := probes(t, st, "nas"); len(ps) != 1 || !ps[0].At.Equal(now.Add(-29*day)) {
			t.Errorf("probes = %+v, want the 29-day-old one alone", ps)
		}
	})
	t.Run("seen", func(t *testing.T) {
		if err := st.UpdateHistory(t.Context(), func(h *store.HistoryTx) error {
			for host, want := range map[string]bool{"nas": true, "gone": false} {
				if _, found, err := h.HostSeen(host); err != nil || found != want {
					t.Errorf("%s recorded = %v (%v), want %v", host, found, err, want)
				}
			}
			return nil
		}); err != nil {
			t.Fatal(err)
		}
	})
}
