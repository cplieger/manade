package pool

import (
	"context"
	"errors"
	"fmt"
	"net/netip"
	"slices"
	"time"

	"github.com/cplieger/go/httpclient/v2"
	"github.com/cplieger/manade/internal/config"
	"github.com/cplieger/manade/internal/hostapi"
)

// reproveEvery is how often a serving host is proved again.
const reproveEvery = 10 * time.Minute

// host is the pool's view of one host of the settings, read from its
// status and proofs over its connection.
type host struct {
	// admit is the refusal of the host's capacity against st, nil once
	// admitted.
	admit error
	// want asks for a proof; the prover is its one reader, so triggers
	// that arrive during a run fold into one follow-up run. wake asks the
	// host's reconcile loop for a pass the same way.
	want, wake chan struct{}
	// beat is when the host's reconcile loop last began or ended a pass
	// or a call it waited on, and passed when it last ended a pass.
	// provedAt is when the proof in proved passed, and probeUntil the
	// deadline of the probe of probing.
	beat, passed, provedAt, probeUntil time.Time
	// asked is when somebody asked for a check last, and answered when one that began
	// after that ended, zero before.
	asked, answered time.Time
	// judgedAt is when the host last took or refused its section; refusal is
	// why it refuses it, "" once it runs it, and undelivered why sending it
	// failed, "" once it did not. The host's pass alone uses them.
	judgedAt             time.Time
	refusal, undelivered string
	// st is the last status read, nil until one answers; report is the
	// last probe's report, nil until one answers.
	st     *hostapi.Status
	report *hostapi.ProbeReport
	// stopProbe cancels the proof in flight, nil while none runs.
	stopProbe context.CancelCauseFunc
	cfg       *config.Host
	// fprint is st's proof fingerprint; tried is the fingerprint the last
	// proof began at; probing, the one a proof in flight runs at; proved,
	// the one the last passing proof ran at, "" when the last proof failed
	// or none passed; failed, the one the last failed proof ran at. failure
	// is why the last proof failed. instance is the supervisor st came from.
	proved, instance, fprint, tried, probing, failed, failure string
	// failedAs is the code of failure, one of CheckFailures.
	failedAs string
	// noted is the state last handed to the history, with notedDetail.
	noted       HostState
	notedDetail string
	notedAt     time.Time
	// ready holds, by profile index, the readiness st reports.
	ready []bool
	// seq numbers the host's POST answers and list beginnings, so a list
	// judges only the runners whose POST was answered before it began.
	seq uint64
	// current reports st running the section this generation delivers the
	// host; reachable, that the last pass read st and the runner list, or
	// st alone from a host not up; up, that st came from a host up on a
	// section, which answers its other calls; judged, that a pass has tried
	// it; waiting, that its reconcile loop waits on a call; settled, that
	// its last pass adopted or removed every runner it listed that no
	// record held.
	current, reachable, up, judged, waiting, settled bool
}

// tells reports a host that can say what runs on it.
func (h *host) tells() bool {
	return h.reachable && (h.st == nil || h.st.Section.State != hostapi.SectionWaiting)
}

// serving reports whether the host takes new slots at now: reachable,
// settled, accepting, running its delivered section, its capacity
// admitted and a proof holding for its status.
func (h *host) serving(now time.Time) bool {
	return h.reachable && h.settled && h.cfg.Accepting && h.admit == nil && h.current && h.proof(now) == proofHeld
}

// proofState is where a host's proof of its status stands.
type proofState int

const (
	// proofHeld is a passing proof of the status's fingerprint, inside
	// reproveEvery or with a re-proof of it running inside its deadline.
	proofHeld proofState = iota
	// proofPending is no proof of the fingerprint completed, and one
	// running inside its deadline or asked for.
	proofPending
	// proofMissing is a failed proof of the fingerprint, or a pass too old
	// with none running.
	proofMissing
)

func (h *host) proof(now time.Time) proofState {
	running := h.fprint != "" && h.probing == h.fprint && now.Before(h.probeUntil)
	switch {
	case h.proved != "" && h.proved == h.fprint && (now.Sub(h.provedAt) <= reproveEvery || running):
		return proofHeld
	case h.failed != h.fprint && h.proved != h.fprint && (running || h.tried != h.fprint):
		return proofPending
	}
	return proofMissing
}

// reproofDue reports a passing proof of the status that reaches
// reproveEvery with none running, which the next pass asks for.
func (h *host) reproofDue(now time.Time) bool {
	return h.proved == h.fprint && h.probing == "" && now.Sub(h.provedAt) >= reproveEvery
}

// carry takes what old's generation learned of the same host: its status,
// proof, supervisor and sequence. The settings-derived verdicts are judged
// again for the new settings.
func (h *host) carry(o *host) {
	h.st, h.report, h.beat, h.passed, h.seq = o.st, o.report, o.beat, o.passed, o.seq
	h.proved, h.instance, h.fprint, h.tried, h.failure, h.failedAs = o.proved, o.instance, o.fprint, o.tried, o.failure, o.failedAs
	h.provedAt, h.probing, h.probeUntil, h.failed = o.provedAt, o.probing, o.probeUntil, o.failed
	h.asked, h.answered = o.asked, o.answered
	h.reachable, h.judged, h.settled = o.reachable, o.judged, o.settled
	h.noted, h.notedDetail, h.notedAt = o.noted, o.notedDetail, o.notedAt
}

// stopping reports a host that was told to stop and lets its jobs finish.
func (h *host) stopping() bool {
	return h.st != nil && slices.ContainsFunc(h.st.Profiles, func(p hostapi.ProfileStatus) bool { return p.Reason == hostapi.ReasonStopping })
}

// fingerprint is what a proof stands for in a status: the supervisor, its
// policy hash and the egress state it reports. Any change of it asks for a
// new proof, and the host serves nothing until that proof passes.
func fingerprint(st *hostapi.Status) string {
	ipv6 := ""
	if st.IPv6 != nil {
		ipv6 = st.IPv6.Prefix.String()
	}
	var own []netip.Addr
	if st.OwnAddress != nil {
		own = slices.SortedFunc(slices.Values(st.OwnAddress.Blocked), netip.Addr.Compare)
	}
	return fmt.Sprintf("%s|%s|%d|%t|%v|%v|%v|%t|%s|%v",
		st.InstanceID, st.PolicyHash, st.Rules.Restored, st.Rules.RawOff,
		st.Outward, st.DNS.Configured, st.DNS.Original, st.DNS.OriginalUnknown, ipv6, own)
}

// rekey moves a passing proof to st's fingerprint when st only narrowed
// the policy it passed under and no proof runs: a running one is of the
// old hash and decides nothing for the new.
func (h *host) rekey(st *hostapi.Status) {
	if st.PolicyNarrowedFrom == "" || h.proved == "" || h.proved == h.fprint || h.probing != "" {
		return
	}
	was := *st
	was.PolicyHash = st.PolicyNarrowedFrom
	if fingerprint(&was) == h.proved {
		h.proved, h.tried = h.fprint, h.fprint
	}
}

// applyStatus takes a status host i answered; g.mu is held.
func (g *generation) applyStatus(i int, st *hostapi.Status) {
	h := g.hosts[i]
	was := h.serving(g.now())
	if h.instance != "" && h.instance != st.InstanceID && g.busyOn(i) > 0 {
		g.log.Warn("A host restarted with jobs running, which ends them", "host", h.cfg.Name, "jobs", g.busyOn(i))
	}
	if h.instance != st.InstanceID {
		h.settled = false
	}
	h.st, h.instance, h.reachable, h.judged = st, st.InstanceID, true, true
	g.judge(i)
	h.fprint = fingerprint(st)
	h.rekey(st)
	if h.probing != "" && h.probing != h.fprint && h.stopProbe != nil {
		h.stopProbe(errStatusChanged)
	}
	if h.fprint != h.tried || h.reproofDue(g.now()) {
		wake(h.want)
	}
	g.d.Hosts.Status(h.cfg.Name, g.now(), st)
	g.served(i, was)
}

// judge reads host i's last status against this generation's settings: its
// readiness, its section and its capacity; g.mu is held.
func (g *generation) judge(i int) {
	h, st := g.hosts[i], g.hosts[i].st
	h.ready = readiness(g.cfg, h.cfg.Name, st)
	want, ok := g.sections[h.cfg.Name]
	h.current = ok && st.Section.State == hostapi.SectionRunning && st.Section.Hash == want.Hash
	if !h.up {
		// A host not up reports no limits to judge its capacity by.
		return
	}
	hb := &g.l.hosts[i]
	if hb.reported {
		hb.budget.cpu, hb.budget.mem = int64(st.Limits.MilliCPUs), int64(st.Memory.Admissible)
		h.admit = nil
		return
	}
	err := admit(h.cfg, st)
	switch {
	case err != nil && (h.admit == nil || h.admit.Error() != err.Error()):
		g.log.Error("A host's capacity is more than it reports it can give, so it serves nothing", "host", h.cfg.Name, "error", err)
	case err == nil && h.admit != nil:
		g.log.Info("A host's capacity fits what it reports again", "host", h.cfg.Name)
	}
	h.admit = err
}

// unreachable records that host i did not answer or is not connected;
// g.mu is held. Its runners keep their reservations: their jobs may still
// run there.
func (g *generation) unreachable(i int, err error) {
	h := g.hosts[i]
	was := h.serving(g.now())
	// A host not yet connected at a pass before any judged it is a start,
	// not a loss.
	if h.reachable || (!h.judged && !errors.Is(err, errDisconnected)) {
		g.log.Warn("A host does not answer, so it takes no new jobs; its runners keep their reservations", "host", h.cfg.Name, "error", err, "cause", httpclient.CauseOf(err))
	}
	h.reachable, h.judged = false, true
	if !errors.Is(err, errDisconnected) {
		g.d.Metrics.HostLinkError(h.cfg.Name)
	}
	g.served(i, was)
}

// served records a change of host i's serving and state; g.mu is held.
func (g *generation) served(i int, was bool) {
	h := g.hosts[i]
	g.noteState(i)
	if now := h.serving(g.now()); now && !was {
		g.log.Info("A host serves jobs", "host", h.cfg.Name)
	}
}

// busyOn counts the runners on host i a job holds; g.mu is held.
func (g *generation) busyOn(i int) int {
	n := 0
	for _, b := range g.l.books {
		n += b.runningOn(i)
	}
	return n
}

// runProver proves host i whenever its want fires and every reproveEvery,
// one proof at a time, until ctx ends.
func (g *generation) runProver(ctx context.Context, i int) {
	t := time.NewTicker(reproveEvery)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-g.hosts[i].want:
		case <-t.C:
		}
		g.proveHost(ctx, i)
	}
}

// errStatusChanged cancels a proof whose status the host has left.
var errStatusChanged = errors.New("the host's status changed during its proof")

// proveHost runs one proof of host i's status. A proof counts only for the
// status it began at; a status that changed meanwhile has asked for the
// next.
func (g *generation) proveHost(ctx context.Context, i int) {
	h := g.hosts[i]
	g.mu.Lock()
	if !h.reachable || !h.up || h.st == nil {
		g.mu.Unlock()
		return
	}
	fp, deadline := h.fprint, h.st.ProbeDeadline.Duration()
	pctx, stop := context.WithCancelCause(ctx)
	defer stop(nil)
	began := g.now()
	h.tried, h.probing, h.probeUntil, h.stopProbe = fp, fp, began.Add(deadline), stop
	g.mu.Unlock()
	r, err := g.api(i).Probe(pctx, deadline)
	if pctx.Err() != nil || errors.Is(err, hostapi.ErrProbeCancelled) {
		// A cut proof, or one of a status the host has left, decided
		// nothing; the next status read asks again.
		g.mu.Lock()
		h.probing, h.tried, h.stopProbe = "", "", nil
		g.mu.Unlock()
		wake(h.wake)
		return
	}
	code, why := probeVerdict(&r, err)
	rep := &r
	g.mu.Lock()
	defer g.mu.Unlock()
	h.probing, h.stopProbe = "", nil
	now := g.now()
	if !h.asked.IsZero() && !h.asked.After(began) && h.answered.IsZero() {
		h.answered = now
	}
	was := h.serving(now)
	switch {
	case why == "" && h.fprint == fp:
		h.proved, h.provedAt, h.failed, h.failure, h.failedAs = fp, now, "", "", ""
	case why == "":
	default:
		if why != h.failure {
			g.log.Error("A host failed its egress proof, so it takes no new jobs", "host", h.cfg.Name, "check", why)
		}
		h.proved, h.failed, h.failure, h.failedAs = "", fp, why, code
	}
	if err != nil {
		rep = nil
	} else {
		h.report = rep
	}
	g.d.Hosts.Proved(h.cfg.Name, now, rep, why)
	g.served(i, was)
	g.gate()
	g.poke()
}

// The codes for how a proof fails: out of time, with no answer, over before its checks
// were, and a check that did not pass.
const (
	checkTimeout    = "check_timeout"
	checkUnanswered = "check_unanswered"
	checkUnfinished = "check_unfinished"
	checkDidNotPass = "check_not_passed"
)

// CheckFailures are all of them.
var CheckFailures = []string{checkTimeout, checkUnanswered, checkUnfinished, checkDidNotPass}

// probeVerdict is why a probe answer fails the proof, as a code and in words, both ""
// when it passes.
func probeVerdict(rep *hostapi.ProbeReport, err error) (code, why string) {
	switch {
	case errors.Is(err, hostapi.ErrProbeTimeout):
		return checkTimeout, "unproven: " + err.Error()
	case err != nil:
		return checkUnanswered, "the probe request failed: " + err.Error()
	case rep.Proven:
		return "", ""
	case rep.Unproven != "":
		return checkUnfinished, "unproven: " + rep.Unproven
	}
	for _, c := range rep.Checks {
		if c.Required && !c.Pass {
			return checkDidNotPass, fmt.Sprintf("%s (%s leg, %s): %s", c.Name, c.Leg, c.Target, c.Reason)
		}
	}
	return checkUnfinished, "the probe reported the host unproven with no failed check"
}
