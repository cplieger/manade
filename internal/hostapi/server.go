package hostapi

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/cplieger/go/errcode"
	"github.com/cplieger/go/httpwire"
	"github.com/cplieger/go/sse/v3"
	"github.com/cplieger/go/textsafe"
	"github.com/cplieger/manade/internal/codes"
)

// Backend is what the server serves: the supervisor. Each method answers
// from the host's own state; the server adds the instance ID, the bounds and
// the wire form.
type Backend interface {
	Status(ctx context.Context) Status
	// CreateRunner validates req against the host's own profile, records
	// the runner and answers at once, before any daemon call. A runner the
	// host already holds answers its record and starts nothing. It fails
	// with ErrUnknownProfile, ErrProfileRefused or a *NotReadyError.
	CreateRunner(ctx context.Context, req *RunnerRequest) (Runner, error)
	Runners(ctx context.Context) ([]Runner, error)
	// DeleteRunner stops and removes the runner's container and any orphan
	// under it and drops its record; with diag it first copies the runner's
	// _diag folder as a tar, nil when there is none. A runner with no
	// container is no error. The DELETE is bounded by deleteBound, whose
	// comment lists its waits, and gives the stop at most DeleteStopGrace.
	DeleteRunner(ctx context.Context, name string, diag bool) ([]byte, error)
	// Logs answers the runner's last tail lines, or ErrUnknownRunner.
	Logs(ctx context.Context, name string, tail int) ([]byte, error)
	// Subscribe sends each runner whose state changes until ctx ends, then
	// closes the channel; it may close it early for a reader that lags. A
	// host that is not up answers ErrWaitingForSection or ErrStarting.
	Subscribe(ctx context.Context) (<-chan Runner, error)
	// Probe runs the egress probe, after any run in progress ends.
	Probe(ctx context.Context) (ProbeReport, error)
	// ProbeDeadline bounds a probe request: two runs of the current plan.
	ProbeDeadline() time.Duration
	// PutSection checks section with the one parser, the host's ceiling and
	// its own facts, then writes it and applies it by how it changes the
	// section the host runs, answering how. A section it refuses fails with
	// a *SectionRefusedError and changes nothing.
	PutSection(ctx context.Context, section *Section) (SectionAnswer, error)
	// Restarting is closed once the host announces a restart.
	Restarting() <-chan struct{}
}

// The errors a Backend fails with, each with its own answer.
var (
	ErrUnknownProfile = errors.New("the host's config defines no such profile")
	ErrProfileRefused = errors.New("the profile is refused on this host")
	ErrUnknownRunner  = errors.New("the host holds no such runner")
	// ErrProbeTimeout is a probe request that passed its deadline.
	ErrProbeTimeout = errors.New("the probe request passed its deadline")
	// ErrProbeCancelled is a probe run the host cancelled because the
	// policy hash it ran under is no longer the running one; it decides
	// nothing.
	ErrProbeCancelled = errors.New("the probe run was cancelled: the host's policy hash changed")
	// ErrWaitingForSection is a request the host cannot serve before its
	// first section: no daemon runs yet.
	ErrWaitingForSection = errors.New("the host is waiting for its first settings")
	// ErrStarting is a request the host cannot serve while it brings its
	// first section up.
	ErrStarting = errors.New("the host is starting on its section")
	// ErrApplying is a section delivered while the host rebuilds its
	// egress for the one before; it changes nothing, so the control plane
	// delivers it again.
	ErrApplying = errors.New("the host is applying a section")
)

// SectionRefusedError is a section the host refused, each refusal at its
// settings field path.
type SectionRefusedError struct {
	Errors []httpwire.EnvelopeField
}

func (e *SectionRefusedError) Error() string {
	return "the host refused the section: " + joinFields(e.Errors)
}

func joinFields(errs []httpwire.EnvelopeField) string {
	lines := make([]string, len(errs))
	for i, fe := range errs {
		lines[i] = fe.Path + ": " + fe.Message
	}
	return strings.Join(lines, "; ")
}

// NotReadyError is a runner refused because its profile is not ready.
type NotReadyError struct {
	Profile string
	Reason  Reason
	Detail  string
}

func (e *NotReadyError) Error() string {
	s := "profile " + e.Profile + " is not ready on this host (" + string(e.Reason) + ")"
	if e.Detail != "" {
		s += ": " + e.Detail
	}
	return s
}

// errorTextLimit caps an error answer's message.
const errorTextLimit = 1024

// runnerNameRe is a container name Docker accepts that fits 64 bytes, the
// longest runner name the control plane registers.
var runnerNameRe = regexp.MustCompile(`^[a-zA-Z0-9][a-zA-Z0-9_.-]{0,63}$`)

var envNameRe = regexp.MustCompile(`^[A-Z_][A-Z0-9_]*$`)

// Server serves the host API for one supervisor run.
type Server struct {
	backend Backend
	log     *slog.Logger
	// idle, once made, closes when the last open events stream returns.
	idle       chan struct{}
	instanceID string
	// heartbeat is heartbeatEvery, a test seam.
	heartbeat time.Duration
	streams   int
	streamsMu sync.Mutex
}

// AwaitStreams waits until every open events stream has returned, or ctx
// ends, and at most two write timeouts: a stream's write under way, then
// its restarting frame.
func (s *Server) AwaitStreams(ctx context.Context) {
	s.streamsMu.Lock()
	if s.streams == 0 {
		s.streamsMu.Unlock()
		return
	}
	if s.idle == nil {
		s.idle = make(chan struct{})
	}
	idle := s.idle
	s.streamsMu.Unlock()
	t := time.NewTimer(2 * quickTimeout)
	defer t.Stop()
	select {
	case <-idle:
	case <-t.C:
	case <-ctx.Done():
	}
}

// openStream counts an events stream open until the func it answers runs.
func (s *Server) openStream() func() {
	s.streamsMu.Lock()
	s.streams++
	s.streamsMu.Unlock()
	return func() {
		s.streamsMu.Lock()
		defer s.streamsMu.Unlock()
		s.streams--
		if s.streams == 0 && s.idle != nil {
			close(s.idle)
			s.idle = nil
		}
	}
}

// NewServer serves backend, stamping instanceID on every answer that names
// runners or the host. log may be nil for slog.Default.
func NewServer(backend Backend, instanceID string, log *slog.Logger) *Server {
	if log == nil {
		log = slog.Default()
	}
	return &Server{backend: backend, instanceID: instanceID, log: log, heartbeat: heartbeatEvery}
}

// Handler answers every row of the host table under /v1, each bounded as
// its row's wait needs.
func (s *Server) Handler() http.Handler {
	api, err := httpwire.New(Table(), s.bindings(), httpwire.WithSchema(Document), httpwire.WithGuard(linkGuard{}), httpwire.WithLogger(s.log))
	if err != nil {
		panic("hostapi: the host table does not bind: " + err.Error())
	}
	mux := http.NewServeMux()
	mux.Handle("GET /v1/status", s.bounded(quickTimeout, api))
	mux.Handle("POST /v1/runners", s.bounded(quickTimeout, api))
	mux.Handle("GET /v1/runners", s.bounded(callBound, api))
	mux.Handle("DELETE /v1/runners/{name}", s.bounded(deleteBound, api))
	mux.Handle("GET /v1/runners/{name}/logs", s.bounded(callBound, api))
	mux.Handle("PUT /v1/section", s.bounded(callBound, api))
	mux.Handle("POST /v1/probe", s.probeBounded(api))
	mux.Handle("/", api)
	return mux
}

type none = httpwire.None

func (s *Server) bindings() []httpwire.Binding {
	return []httpwire.Binding{
		httpwire.Bind("status.get", s.status),
		httpwire.Bind("runners.start", s.createRunner),
		httpwire.Bind("runners.list", s.runners),
		httpwire.BindProducer("runners.delete", s.deleteRunner),
		httpwire.BindProducer("runners.logs", s.logs),
		httpwire.BindStream("events.stream", http.HandlerFunc(s.events)),
		httpwire.Bind("probe.run", s.probe),
		httpwire.Bind("section.put", s.putSection),
	}
}

// bounded cuts h's context at bound, its answer's write quickTimeout later,
// and the request's read at quickTimeout.
func (s *Server) bounded(bound time.Duration, h http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		ctx, cancel := context.WithTimeout(r.Context(), bound)
		defer cancel()
		s.readDeadline(w, quickTimeout)
		s.writeDeadline(w, bound+quickTimeout)
		h.ServeHTTP(w, r.WithContext(ctx))
	})
}

// probeBounded bounds a probe's write at the backend's probe deadline, which
// probe also cuts its run at. Off the link the guard refuses the request, so
// the backend is not read.
func (s *Server) probeBounded(h http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		s.readDeadline(w, quickTimeout)
		if r.Context().Value(linkKey{}) != nil {
			s.writeDeadline(w, s.backend.ProbeDeadline()+quickTimeout)
		}
		h.ServeHTTP(w, r)
	})
}

func (s *Server) readDeadline(w http.ResponseWriter, d time.Duration) {
	if err := http.NewResponseController(w).SetReadDeadline(time.Now().Add(d)); err != nil && !errors.Is(err, http.ErrNotSupported) {
		s.log.Warn("The host API could not bound a request's read", "error", err)
	}
}

func (s *Server) writeDeadline(w http.ResponseWriter, d time.Duration) {
	if err := http.NewResponseController(w).SetWriteDeadline(time.Now().Add(d)); err != nil && !errors.Is(err, http.ErrNotSupported) {
		s.log.Warn("The host API could not bound an answer's write", "error", err)
	}
}

func (s *Server) status(ctx context.Context, _ httpwire.Call[none, none, none, none]) (Status, error) {
	st := s.backend.Status(ctx)
	st.InstanceID = s.instanceID
	return st, nil
}

func (s *Server) createRunner(ctx context.Context, c httpwire.Call[none, none, RunnerRequest, none]) (RunnerAnswer, error) {
	if errs := checkRequest(&c.Body); len(errs) > 0 {
		return RunnerAnswer{}, &httpwire.Error{Code: codeInvalidBody, Message: "the start request is refused", Fields: errs}
	}
	run, err := s.backend.CreateRunner(ctx, &c.Body)
	if err != nil {
		return RunnerAnswer{}, s.refusal(ctx, err)
	}
	return RunnerAnswer{InstanceID: s.instanceID, Runner: run}, nil
}

func (s *Server) putSection(ctx context.Context, c httpwire.Call[none, none, Section, none]) (SectionAnswer, error) {
	if c.Body.Settings.Kind() != '{' {
		return SectionAnswer{}, &httpwire.Error{
			Code: codeInvalidBody, Message: "settings is not an object",
			Fields: []errcode.Field{{Path: "settings", Code: errcode.FieldMalformed}},
		}
	}
	ans, err := s.backend.PutSection(ctx, &c.Body)
	if err != nil {
		return SectionAnswer{}, s.refusal(ctx, err)
	}
	return ans, nil
}

// checkRequest answers a field fact for each field of req no host could
// serve.
func checkRequest(req *RunnerRequest) []errcode.Field {
	var errs []errcode.Field
	add := func(path string, code errcode.Code, r *errcode.Range) {
		errs = append(errs, errcode.Field{Path: path, Code: code, Range: r})
	}
	if req.Profile == "" {
		add("profile", errcode.FieldRequired, nil)
	}
	if !runnerNameRe.MatchString(req.RunnerName) {
		add("runner_name", errcode.FieldPattern, nil)
	}
	if req.Scope == "" {
		add("scope", errcode.FieldRequired, nil)
	}
	if req.RunnerID <= 0 {
		add("runner_id", errcode.FieldRange, &errcode.Range{Min: new(int64(1)), Of: errcode.RangeValue})
	}
	if n := len(req.Agent.Env); n < 1 || n > agentEnvMax {
		add("agent.env", errcode.FieldRange, &errcode.Range{Min: new(int64(1)), Max: new(int64(agentEnvMax)), Of: errcode.RangeItems})
		return errs
	}
	seen := make(map[string]bool, len(req.Agent.Env))
	for i, e := range req.Agent.Env {
		at := "agent.env[" + strconv.Itoa(i) + "]"
		switch {
		case len(e.Name) > envNameLimit || !envNameRe.MatchString(e.Name):
			add(at+".name", errcode.FieldPattern, nil)
		case seen[e.Name]:
			add(at+".name", errcode.FieldDuplicate, nil)
		}
		seen[e.Name] = true
		if len(e.Value) > envValueLimit {
			add(at+".value", errcode.FieldRange, &errcode.Range{Max: new(int64(envValueLimit)), Of: errcode.RangeBytes})
		}
	}
	return errs
}

func (s *Server) runners(ctx context.Context, _ httpwire.Call[none, none, none, none]) (RunnerList, error) {
	list, err := s.backend.Runners(ctx)
	if err != nil {
		return RunnerList{}, s.refusal(ctx, err)
	}
	if list == nil {
		list = []Runner{}
	}
	return RunnerList{InstanceID: s.instanceID, Runners: list}, nil
}

func (s *Server) deleteRunner(w http.ResponseWriter, r *http.Request) error {
	name := r.PathValue("name")
	diag, err := s.backend.DeleteRunner(r.Context(), name, r.URL.Query().Get("diag") == "true")
	if err != nil {
		codes.Catalog.WriteError(w, r, s.refusal(r.Context(), err))
		return nil
	}
	if len(diag) > DiagLimit {
		s.log.Warn("A deleted runner's _diag tar passed the limit and was dropped", "runner", name, "bytes", len(diag), "limit", DiagLimit)
		diag = nil
	}
	if diag == nil {
		w.WriteHeader(http.StatusNoContent)
		return nil
	}
	s.writeBytes(w, r, "application/x-tar", diag, DiagLimit)
	return nil
}

func (s *Server) logs(w http.ResponseWriter, r *http.Request) error {
	name := r.PathValue("name")
	tail := logTailDefault
	if raw := r.URL.Query().Get("tail"); raw != "" {
		n, err := strconv.Atoi(raw)
		if err != nil {
			return fmt.Errorf("a tail the table admitted does not parse: %w", err)
		}
		tail = n
	}
	b, err := s.backend.Logs(r.Context(), name, tail)
	if err != nil {
		codes.Catalog.WriteError(w, r, s.refusal(r.Context(), err))
		return nil
	}
	if cut := len(b) - logLimit; cut > 0 {
		onALine := b[cut-1] == '\n'
		b = b[cut:]
		if !onALine {
			_, b, _ = bytes.Cut(b, []byte("\n"))
		}
	}
	s.writeBytes(w, r, "text/plain; charset=utf-8", b, logLimit)
	return nil
}

// events writes restarting as the stream's last frame when the host restarts.
func (s *Server) events(w http.ResponseWriter, r *http.Request) {
	defer s.openStream()()
	ctx, cancel := context.WithTimeout(r.Context(), eventsBound)
	defer cancel()
	r = r.WithContext(ctx)
	changes, err := s.backend.Subscribe(ctx)
	if err != nil {
		codes.Catalog.WriteError(w, r, s.refusal(ctx, err))
		return
	}
	sw, err := sse.NewWriter(w, r, quickTimeout)
	switch {
	case errors.Is(err, sse.ErrStreamingUnsupported):
		s.log.Error("The host API cannot stream events through its response writer")
		codes.Catalog.WriteError(w, r, &httpwire.Error{Code: codes.StreamingUnsupported, Message: "the host cannot stream events"})
		return
	case err != nil:
		return
	}
	tick := time.NewTicker(s.heartbeat)
	defer tick.Stop()
	restarting := s.backend.Restarting()
	write := func(ev *Event) bool { return s.writeEvent(sw, ev) }
	if !write(&Event{Type: eventHeartbeat, Time: time.Now(), InstanceID: s.instanceID}) {
		return
	}
	for {
		var ev Event
		select {
		case <-ctx.Done():
			return
		case run, open := <-changes:
			if !open {
				return
			}
			ev = Event{Type: EventRunner, Runner: &run}
		case <-tick.C:
			ev = Event{Type: eventHeartbeat}
		case <-restarting:
			write(&Event{Type: EventRestarting, Time: time.Now(), InstanceID: s.instanceID})
			return
		}
		ev.Time, ev.InstanceID = time.Now(), s.instanceID
		if !write(&ev) {
			return
		}
	}
}

func (s *Server) writeEvent(sw *sse.Writer, ev *Event) bool {
	data, err := json.Marshal(ev)
	if err != nil {
		s.log.Error("The host API could not encode an event", "type", ev.Type, "error", err)
		return false
	}
	return sw.Event(string(ev.Type), data) == nil
}

func (s *Server) probe(ctx context.Context, _ httpwire.Call[none, none, none, none]) (ProbeReport, error) {
	bound := s.backend.ProbeDeadline()
	pctx, cancel := context.WithTimeout(ctx, bound)
	defer cancel()
	rep, err := s.backend.Probe(pctx)
	if err == nil {
		rep.InstanceID = s.instanceID
		return rep, nil
	}
	if pctx.Err() != nil && ctx.Err() == nil && !errors.Is(err, ErrWaitingForSection) && !errors.Is(err, ErrStarting) && !errors.Is(err, ErrProbeCancelled) {
		return ProbeReport{}, &httpwire.Error{Code: codes.ProbeTimeout, Message: fmt.Sprintf("%v of %s", ErrProbeTimeout, bound)}
	}
	return ProbeReport{}, s.refusal(ctx, err)
}

// httpwire's built-in codes this package answers; httpwire exports no
// constant for them.
const (
	// codeInternal is a backend failure the host does not name.
	codeInternal errcode.Code = "internal_error"
	// codeInvalidBody is a request body whose fields a handler refuses.
	codeInvalidBody errcode.Code = "invalid_body"
)

// sentinelCodes are the codes each backend sentinel answers.
var sentinelCodes = []struct {
	err  error
	code errcode.Code
}{
	{ErrWaitingForSection, codes.WaitingForSection},
	{ErrStarting, codes.Starting},
	{ErrApplying, codes.Applying},
	{ErrUnknownProfile, codes.UnknownProfile},
	{ErrProfileRefused, codes.ProfileRefused},
	{ErrUnknownRunner, codes.UnknownRunner},
	{ErrProbeTimeout, codes.ProbeTimeout},
	{ErrProbeCancelled, codes.ProbeCancelled},
}

// refusal answers the envelope a backend error is: a sentinel by its own
// text, since a wrapped one may name host paths, and any other error as
// internal_error, logged here on one line.
func (s *Server) refusal(ctx context.Context, err error) *httpwire.Error {
	if sr, ok := errors.AsType[*SectionRefusedError](err); ok {
		return &httpwire.Error{Code: codes.SectionRefused, Message: "the host refused the section", Fields: sectionFields(sr.Errors)}
	}
	if nr, ok := errors.AsType[*NotReadyError](err); ok {
		msg, _ := textsafe.SanitizeSingleLineCapped(nr.Detail, errorTextLimit, "…")
		return &httpwire.Error{Code: codes.NotReady, Reason: string(nr.Reason), Message: msg}
	}
	for _, sc := range sentinelCodes {
		if errors.Is(err, sc.err) {
			return &httpwire.Error{Code: sc.code, Message: sc.err.Error()}
		}
	}
	s.log.WarnContext(ctx, "A host API request failed", "error", textsafe.NewUntrusted(err.Error()))
	return &httpwire.Error{Code: codeInternal}
}

// sectionFields writes a section refusal's entries as the wire's field facts.
// A code outside httpwire.FieldCodes travels as section_refused, and an entry
// whose path errcode's grammar refuses is left out: httpwire answers
// internal_error for the whole refusal on one invalid field, and a refusal
// the host saved under an older release may hold either.
func sectionFields(errs []httpwire.EnvelopeField) []errcode.Field {
	fieldCodes := httpwire.FieldCodes()
	out := make([]errcode.Field, 0, len(errs))
	for _, e := range errs {
		f := errcode.Field{Path: e.Path, Code: codes.SectionRefused}
		if slices.Contains(fieldCodes, e.Code) {
			f.Code = e.Code
			f.Range = (*errcode.Range)(e.Range)
		}
		if f.Valid() {
			out = append(out, f)
		}
	}
	return out
}

// writeBytes answers b, refusing one over limit rather than cutting it: a
// cut tar would read as a whole one.
func (s *Server) writeBytes(w http.ResponseWriter, r *http.Request, contentType string, b []byte, limit int) {
	if len(b) > limit {
		codes.Catalog.WriteError(w, r, s.refusal(r.Context(), fmt.Errorf("the answer passes %d bytes", limit)))
		return
	}
	w.Header().Set("Content-Type", contentType)
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Set("Content-Length", strconv.Itoa(len(b)))
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write(b) //nolint:gosec // G705: a log tail or tar, served as text/plain or a tar with nosniff to the control plane, never a browser
}
