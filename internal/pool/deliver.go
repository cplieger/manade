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
// neither runs, holds nor refuses it. A host that refused another one since
// is sent the one it runs once more, which ends the refusal. A host that
// starts or applies one is asked again at the next pass, and so is one that
// did not answer. A failure is logged once until it is another.
func (g *generation) deliver(ctx context.Context, i int, st *hostapi.Status) {
	h, held := g.hosts[i], &st.Section
	want, ok := g.sections[h.cfg.Name]
	switch {
	case !ok:
		return
	case held.Refused == nil:
		if cmp.Or(held.PendingHash, held.Hash) == want.Hash {
			return
		}
	case held.Refused.Hash == want.Hash && g.now().Before(h.sentAt.Add(refusedAgain)):
		return
	}
	h.sentAt = g.now()
	var ans hostapi.SectionAnswer
	var err error
	g.await(i, func() { ans, err = g.api(i).DeliverSection(ctx, &want.Body) })
	refused, isRefused := errors.AsType[*hostapi.SectionRefusedError](err)
	switch {
	case ctx.Err() != nil || errors.Is(err, hostapi.ErrStarting) || errors.Is(err, hostapi.ErrApplying) || errors.Is(err, errDisconnected):
	case isRefused:
		if h.undelivered != refused.Error() {
			g.log.Error("A host refuses its settings, so it takes no job; they are sent again every few minutes", "host", h.cfg.Name, "error", refused)
		}
		h.undelivered = refused.Error()
	case err != nil:
		g.d.Metrics.HostLinkError(h.cfg.Name)
		if h.undelivered != err.Error() {
			g.log.Warn("Sending a host its settings failed, so they are sent again at the next pass", "host", h.cfg.Name, "error", err)
		}
		h.undelivered = err.Error()
	default:
		h.undelivered = ""
		g.log.Info("Sent a host its settings", "host", h.cfg.Name, "revision", int64(want.Body.Revision), "applies", string(ans.Applies))
		wake(h.wake)
	}
}
