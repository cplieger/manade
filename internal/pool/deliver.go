package pool

import (
	"cmp"
	"context"
	"errors"
	"time"

	"github.com/cplieger/manade/internal/hostapi"
)

// Section is the section the control plane delivers a host, with its hash.
type Section struct {
	Hash string
	Body hostapi.Section
}

// refusedAgain is how long after a host was sent a section it refuses it is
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
	h.sentAt = g.now()
	var ans hostapi.SectionAnswer
	var err error
	g.await(i, func() { ans, err = g.api(i).DeliverSection(ctx, &want.Body) })
	_, refused := errors.AsType[*hostapi.SectionRefusedError](err)
	switch {
	case ctx.Err() != nil || refused || errors.Is(err, hostapi.ErrStarting) || errors.Is(err, hostapi.ErrApplying) || errors.Is(err, errDisconnected):
	case err != nil:
		g.d.Metrics.HostLinkError(h.cfg.Name)
		if h.failsAnew(err) {
			g.log.Warn("Sending a host its settings failed, so they are sent again at the next pass", "host", h.cfg.Name, "error", err)
		}
	default:
		g.log.Info("Sent a host its settings", "host", h.cfg.Name, "revision", int64(want.Body.Revision), "applies", string(ans.Applies))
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
	return held.Refused.Hash != want || !now.Before(h.sentAt.Add(refusedAgain))
}

// tellRefusal logs that h refuses the section of hash want. It reads the
// status, since a host that took a section can refuse it at its boot.
func (g *generation) tellRefusal(h *host, held *hostapi.SectionStatus, want string) {
	switch r := held.Refused; {
	case r != nil && r.Hash == want:
		if why := (&hostapi.SectionRefusedError{Errors: r.Errors}); h.failsAnew(why) {
			g.log.Error("A host refuses its settings, so it takes no job; they are sent again every few minutes", "host", h.cfg.Name, "error", why)
		}
	case r == nil && held.State == hostapi.SectionRunning && held.Hash == want:
		h.undelivered = ""
	}
}

// failsAnew keeps why the host lacks its section and reports whether that is
// news, so each reason is logged once.
func (h *host) failsAnew(why error) bool {
	was := h.undelivered
	h.undelivered = why.Error()
	return was != h.undelivered
}
