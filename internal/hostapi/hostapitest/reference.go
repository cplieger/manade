package hostapitest

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"net/http"
	"slices"
	"sync"
	"testing"
	"time"

	"github.com/cplieger/go/httpwire"
	"github.com/cplieger/manade/internal/hostapi"
)

// referenceHost is the smallest host the contract admits: it records the
// runners it accepts and starts none.
type referenceHost struct {
	section *hostapi.Section
	runners map[string]hostapi.Runner
	subs    map[chan hostapi.Runner]struct{}
	profile string
	kind    string
	mu      sync.Mutex
}

var _ hostapi.Backend = (*referenceHost)(nil)

// reference is a fresh reference host as a Fixture.
func reference(t *testing.T) *Fixture {
	t.Helper()
	h := &referenceHost{
		section: &hostapi.Section{Revision: 1, Settings: []byte(`{"profiles": {"small": {}}}`)},
		runners: map[string]hostapi.Runner{}, subs: map[chan hostapi.Runner]struct{}{},
		profile: "small", kind: "reference-agent",
	}
	return &Fixture{
		Handler: hostapi.NewServer(h, "reference-instance", nil).Handler(),
		Section: h.section, Profile: h.profile, AgentKind: h.kind,
	}
}

func (h *referenceHost) Status(context.Context) hostapi.Status {
	h.mu.Lock()
	defer h.mu.Unlock()
	hash, _ := h.section.Hash()
	return hostapi.Status{
		Version:  "reference",
		Section:  hostapi.SectionStatus{State: hostapi.SectionRunning, Hash: hash, Revision: h.section.Revision},
		Profiles: []hostapi.ProfileStatus{{Name: h.profile, Ready: true, AgentKind: h.kind}},
	}
}

func (h *referenceHost) CreateRunner(_ context.Context, req *hostapi.RunnerRequest) (hostapi.Runner, error) {
	h.mu.Lock()
	defer h.mu.Unlock()
	if run, ok := h.runners[req.RunnerName]; ok {
		return run, nil
	}
	if req.Profile != h.profile {
		return hostapi.Runner{}, fmt.Errorf("%w: %s", hostapi.ErrUnknownProfile, req.Profile)
	}
	if req.Agent.Kind != h.kind {
		return hostapi.Runner{}, fmt.Errorf("%w: the image runs %s", hostapi.ErrAgentKindMismatch, h.kind)
	}
	run := hostapi.Runner{Name: req.RunnerName, Profile: req.Profile, Scope: req.Scope, RunnerID: req.RunnerID, State: hostapi.StateCreating}
	h.runners[run.Name] = run
	for ch := range h.subs {
		select {
		case ch <- run:
		default:
		}
	}
	return run, nil
}

func (h *referenceHost) Runners(context.Context) ([]hostapi.Runner, error) {
	h.mu.Lock()
	defer h.mu.Unlock()
	out := make([]hostapi.Runner, 0, len(h.runners))
	for _, name := range slices.Sorted(maps.Keys(h.runners)) {
		out = append(out, h.runners[name])
	}
	return out, nil
}

func (h *referenceHost) DeleteRunner(_ context.Context, name string, _ bool) ([]byte, error) {
	h.mu.Lock()
	defer h.mu.Unlock()
	delete(h.runners, name)
	return nil, nil
}

func (h *referenceHost) Logs(_ context.Context, name string, _ int) ([]byte, error) {
	h.mu.Lock()
	defer h.mu.Unlock()
	if _, ok := h.runners[name]; !ok {
		return nil, fmt.Errorf("%w: %s", hostapi.ErrUnknownRunner, name)
	}
	return []byte{}, nil
}

func (h *referenceHost) Subscribe(ctx context.Context) (<-chan hostapi.Runner, error) {
	ch := make(chan hostapi.Runner, 16)
	h.mu.Lock()
	h.subs[ch] = struct{}{}
	h.mu.Unlock()
	context.AfterFunc(ctx, func() {
		h.mu.Lock()
		defer h.mu.Unlock()
		delete(h.subs, ch)
		close(ch)
	})
	return ch, nil
}

func (*referenceHost) Probe(context.Context) (hostapi.ProbeReport, error) {
	return hostapi.ProbeReport{}, errors.New("the reference host runs no probe")
}

func (*referenceHost) ProbeDeadline() time.Duration { return time.Minute }

func (h *referenceHost) PutSection(_ context.Context, sec *hostapi.Section) (hostapi.SectionAnswer, error) {
	hash, err := sec.Hash()
	if err != nil {
		return hostapi.SectionAnswer{}, &hostapi.SectionRefusedError{Errors: []httpwire.FieldError{{Path: "settings", Code: hostapi.FieldMalformed, Message: err.Error()}}}
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	h.section = sec
	return hostapi.SectionAnswer{Hash: hash, Applies: hostapi.SectionApplied}, nil
}

// Restarting never closes: the reference host never restarts.
func (*referenceHost) Restarting() <-chan struct{} { return nil }

// recorder records each request it serves before h serves it.
type recorder struct {
	h    http.Handler
	sent []sent
	mu   sync.Mutex
}

// sent is one request a client sent: its method, its target and its body.
type sent struct {
	method, target string
	body           []byte
}
