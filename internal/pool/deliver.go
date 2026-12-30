package pool

import (
	"cmp"
	"context"
	"errors"
	"time"

	"github.com/cplieger/go/core/textsafe"
	"github.com/cplieger/manade/internal/hostapi"
)

// Section is the section the control plane delivers a host, with its hash.
type Section struct {
	Hash string
	Body hostapi.Section
}

// refusedAgain is how long after a host judged a section it refuses it is
// sent it again: the network or GitHub can have been out of reach just then.
const refusedAgain = 5 * time.Minute

// deliver sends host i its section when st, its last status, says that it
// lacks it. A host that starts or applies one is asked again at the next
// pass, and so is one that did not answer.
func (g *generation) deliver(ctx context.Context, i int, st *hostapi.Status) {
	h := g.hosts[i]
	want, ok := g.sections[h.cfg.Name]
	if !ok {
		return
	}
	g.tellRefusal(h, &st.Section, want.Hash)
	if !h.lacks(&st.Section, want.Hash, g.now()) {
		return
	}
	var ans hostapi.SectionAnswer
	var err error
	g.await(i, func() { ans, err = g.api(i).DeliverSection(ctx, &want.Body) })
	_, refused := errors.AsType[*hostapi.SectionRefusedError](err)
	switch {
	case refused:
		h.judgedAt = g.now()
	case ctx.Err() != nil || errors.Is(err, hostapi.ErrStarting) || errors.Is(err, hostapi.ErrApplying) || errors.Is(err, errDisconnected):
	case err != nil:
		g.d.Metrics.HostLinkError(h.cfg.Name)
		if news(&h.undelivered, err.Error()) {
			g.log.Warn("pool.host_settings.send_failed", "detail", "they are sent again at the next pass", "host", h.cfg.Name, "error", err)
		}
	default:
		h.judgedAt, h.undelivered = g.now(), ""
		g.log.Info("pool.host_settings.sent", "host", h.cfg.Name, "revision", int64(want.Body.Revision), "applies", string(ans.Applies))
		wake(h.wake)
	}
}

// lacks reports whether the host, whose section status is held, is to be
// sent the section of hash want at now: it neither runs, holds nor refuses
// it, or refused it a while ago. One that refused another since is sent the
// one it runs once more, which ends the refusal.
func (h *host) lacks(held *hostapi.SectionStatus, want string, now time.Time) bool {
	if held.Refused == nil {
		return cmp.Or(held.PendingHash, held.Hash) != want
	}
	return held.Refused.Hash != want || !now.Before(h.judgedAt.Add(refusedAgain))
}

// tellRefusal logs that h refuses the section of hash want. It reads the
// status, since a host that took a section can refuse it at its boot.
func (g *generation) tellRefusal(h *host, held *hostapi.SectionStatus, want string) {
	switch r := held.Refused; {
	case r != nil && r.Hash == want:
		why := &hostapi.SectionRefusedError{Errors: r.Errors}
		if news(&h.refusal, why.Error()) {
			g.log.Error("pool.host_settings.refused", "detail", "the host takes no job; the settings are sent again every few minutes", "host", h.cfg.Name, "error", textsafe.NewUntrusted(why.Error()))
		}
	case r == nil && held.State == hostapi.SectionRunning && held.Hash == want:
		h.refusal = ""
	}
}

// news keeps why in told and reports whether it was another, so each reason
// is logged once.
func news(told *string, why string) bool {
	was := *told
	*told = why
	return was != why
}
