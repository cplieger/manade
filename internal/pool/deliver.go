package pool

import (
	"cmp"
	"context"
	"errors"

	"github.com/cplieger/manade/internal/hostapi"
)

// Section is the section the control plane delivers a host, with its hash.
type Section struct {
	Hash string
	Body hostapi.Section
}

// deliver sends host i its section when st, its last status, says that it
// neither runs, holds nor refuses it. A host that starts or applies one is
// asked again at the next pass, and so is one that did not answer.
func (g *generation) deliver(ctx context.Context, i int, st *hostapi.Status) {
	h, held := g.hosts[i], &st.Section
	want, ok := g.sections[h.cfg.Name]
	if !ok || cmp.Or(held.PendingHash, held.Hash) == want.Hash || held.Refused != nil && held.Refused.Hash == want.Hash {
		return
	}
	var ans hostapi.SectionAnswer
	var err error
	g.await(i, func() { ans, err = g.api(i).DeliverSection(ctx, &want.Body) })
	refused, isRefused := errors.AsType[*hostapi.SectionRefusedError](err)
	switch {
	case ctx.Err() != nil || errors.Is(err, hostapi.ErrStarting) || errors.Is(err, hostapi.ErrApplying) || errors.Is(err, errDisconnected):
	case isRefused:
		g.log.Error("A host refuses its settings, so it takes no job until they or the host's own limits change", "host", h.cfg.Name, "error", refused)
	case err != nil:
		g.d.Metrics.HostLinkError(h.cfg.Name)
		g.log.Warn("Sending a host its settings failed, so they are sent again at the next pass", "host", h.cfg.Name, "error", err)
	default:
		g.log.Info("Sent a host its settings", "host", h.cfg.Name, "revision", int64(want.Body.Revision), "applies", string(ans.Applies))
		wake(h.wake)
	}
}
