package hostapi

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/cplieger/go/httpwire"
	"github.com/cplieger/go/textsafe"
)

// Backend is what the server serves: the supervisor. Each method answers
// from the host's own state; the server adds the instance ID, the bounds and
// the wire form.
type Backend interface {
	Status(ctx context.Context) Status
	// CreateRunner validates req against the host's own profile, records
	// the runner and answers at once, before any daemon call. A runner the
	// host already holds answers its record and starts nothing. It fails
	// with ErrUnknownProfile, ErrProfileRefused, ErrAgentKindMismatch or a
	// *NotReadyError.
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
	// Restarting is closed once the host announces a restart to apply its
	// section.
	Restarting() <-chan struct{}
}

// The errors a Backend fails with, each with its own answer.
var (
	ErrUnknownProfile = errors.New("the host's config defines no such profile")
	ErrProfileRefused = errors.New("the profile is refused on this host")
	// ErrAgentKindMismatch is a start whose agent is not the kind the
	// profile's image in service declares.
	ErrAgentKindMismatch = errors.New("the agent's kind is not the one the profile's image runs")
	ErrUnknownRunner     = errors.New("the host holds no such runner")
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
	Errors []httpwire.FieldError
}

func (e *SectionRefusedError) Error() string {
	return "the host refused the section: " + joinFields(e.Errors)
}

func joinFields(errs []httpwire.FieldError) string {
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

// The codes an error answer carries, which the client maps back.
const (
	codeBadRequest     = "bad_request"
	codeUnknownProfile = "unknown_profile"
	codeRefused        = "profile_refused"
	codeAgentKind      = "agent_kind_mismatch"
	codeNotReady       = "not_ready"
	codeUnknownRunner  = "unknown_runner"
	codeProbeTimeout   = "probe_timeout"
	codeProbeCancelled = "probe_cancelled"
	codeSectionRefused = "section_refused"
	codeWaiting        = "waiting_for_section"
	codeStarting       = "starting"
	codeApplying       = "applying"
	codeInternal       = "internal"
)

// errorBody is every error answer.
type errorBody struct {
	Code    string `json:"code"`
	Message string `json:"message"`
	Profile string `json:"profile,omitempty"`
	Reason  Reason `json:"reason,omitempty"`
	Detail  string `json:"detail,omitempty"`
	// Errors are a refused section's field errors.
	Errors []httpwire.FieldError `json:"errors,omitempty"`
}

// errorTextLimit caps an error answer's message.
const errorTextLimit = 1024

// runnerNameRe is a container name Docker accepts that fits 64 bytes, the
// longest runner name the control plane registers.
var runnerNameRe = regexp.MustCompile(`^[a-zA-Z0-9][a-zA-Z0-9_.-]{0,63}$`)

var (
	agentKindRe = regexp.MustCompile(`^[a-z][a-z0-9-]*$`)
	envNameRe   = regexp.MustCompile(`^[A-Z_][A-Z0-9_]*$`)
)

// CheckAgentKind refuses a string that is not an agent kind: a lowercase
// token of at most 63 bytes.
func CheckAgentKind(kind string) error {
	if len(kind) > agentKindLimit || !agentKindRe.MatchString(kind) {
		return fmt.Errorf("%q is not an agent kind: a lowercase letter, then letters, digits and hyphens, at most %d bytes",
			textsafe.SanitizeSingleLineBounded(kind, 80), agentKindLimit)
	}
	return nil
}

// Server serves the host API for one supervisor run.
type Server struct {
	backend    Backend
	log        *slog.Logger
	instanceID string
	// heartbeat is heartbeatEvery, a test seam.
	heartbeat time.Duration
}

// NewServer serves backend, stamping instanceID on every answer that names
// runners or the host. log may be nil for slog.Default.
func NewServer(backend Backend, instanceID string, log *slog.Logger) *Server {
	if log == nil {
		log = slog.Default()
	}
	return &Server{backend: backend, instanceID: instanceID, log: log, heartbeat: heartbeatEvery}
}

// Handler answers every route under /v1.
func (s *Server) Handler() http.Handler {
	mux := http.NewServeMux()
	mux.Handle("GET /v1/status", s.bounded(quickTimeout, s.status))
	mux.Handle("POST /v1/runners", s.bounded(quickTimeout, s.createRunner))
	mux.Handle("GET /v1/runners", s.bounded(callBound, s.runners))
	mux.Handle("DELETE /v1/runners/{name}", s.bounded(deleteBound, s.deleteRunner))
	mux.Handle("GET /v1/runners/{name}/logs", s.bounded(callBound, s.logs))
	mux.HandleFunc("GET /v1/events", s.events)
	mux.HandleFunc("POST /v1/probe", s.probe)
	mux.Handle("PUT /v1/section", s.bounded(callBound, s.putSection))
	return mux
}

// bounded cuts h's context at bound, its answer's write quickTimeout later,
// and the request's read at quickTimeout.
func (s *Server) bounded(bound time.Duration, h http.HandlerFunc) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		ctx, cancel := context.WithTimeout(r.Context(), bound)
		defer cancel()
		s.readDeadline(w, quickTimeout)
		s.writeDeadline(w, bound+quickTimeout)
		h(w, r.WithContext(ctx))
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

func (s *Server) status(w http.ResponseWriter, r *http.Request) {
	st := s.backend.Status(r.Context())
	st.InstanceID = s.instanceID
	s.writeJSON(w, http.StatusOK, &st)
}

func (s *Server) createRunner(w http.ResponseWriter, r *http.Request) {
	var req RunnerRequest
	if err := decodeBody(w, r, requestLimit, &req); err != nil {
		s.writeJSON(w, http.StatusBadRequest, &errorBody{Code: codeBadRequest, Message: err.Error()})
		return
	}
	if errs := checkRequest(&req); len(errs) > 0 {
		s.writeJSON(w, http.StatusBadRequest, &errorBody{Code: codeBadRequest, Message: "the request is refused: " + joinFields(errs), Errors: errs})
		return
	}
	run, err := s.backend.CreateRunner(r.Context(), &req)
	if err != nil {
		s.writeBackendError(w, err)
		return
	}
	s.writeJSON(w, http.StatusOK, &RunnerAnswer{InstanceID: s.instanceID, Runner: run})
}

func (s *Server) putSection(w http.ResponseWriter, r *http.Request) {
	var sec Section
	if err := decodeBody(w, r, SectionLimit, &sec); err != nil {
		s.writeJSON(w, http.StatusBadRequest, &errorBody{Code: codeBadRequest, Message: err.Error()})
		return
	}
	if sec.Settings.Kind() != '{' {
		s.writeJSON(w, http.StatusBadRequest, &errorBody{Code: codeBadRequest, Message: "settings is not an object"})
		return
	}
	ans, err := s.backend.PutSection(r.Context(), &sec)
	if err != nil {
		s.writeBackendError(w, err)
		return
	}
	s.writeJSON(w, http.StatusOK, &ans)
}

// checkRequest answers a field error for each field of req no host could
// serve. No message repeats an environment value.
func checkRequest(req *RunnerRequest) []httpwire.FieldError {
	var errs []httpwire.FieldError
	add := func(path, code, msg string) {
		errs = append(errs, httpwire.FieldError{Path: path, Code: code, Message: msg})
	}
	if req.Profile == "" {
		add("profile", fieldRequired, "empty")
	}
	if !runnerNameRe.MatchString(req.RunnerName) {
		add("runner_name", fieldPattern, fmt.Sprintf("%q is not a runner name", textsafe.SanitizeSingleLineBounded(req.RunnerName, 80)))
	}
	if req.Scope == "" {
		add("scope", fieldRequired, "empty")
	}
	if req.RunnerID <= 0 {
		add("runner_id", fieldRange, "not a runner ID")
	}
	if err := CheckAgentKind(req.Agent.Kind); err != nil {
		add("agent.kind", fieldPattern, err.Error())
	}
	if n := len(req.Agent.Env); n < 1 || n > agentEnvMax {
		add("agent.env", fieldRange, fmt.Sprintf("%d entries, want 1 to %d", n, agentEnvMax))
		return errs
	}
	seen := make(map[string]bool, len(req.Agent.Env))
	for i, e := range req.Agent.Env {
		at := "agent.env[" + strconv.Itoa(i) + "]"
		switch {
		case len(e.Name) > envNameLimit || !envNameRe.MatchString(e.Name):
			add(at+".name", fieldPattern, fmt.Sprintf("%q is not a variable name: an uppercase letter or underscore, then uppercase letters, digits and underscores, at most %d bytes",
				textsafe.SanitizeSingleLineBounded(e.Name, 80), envNameLimit))
		case seen[e.Name]:
			add(at+".name", fieldDuplicate, e.Name+" is set twice")
		}
		seen[e.Name] = true
		if len(e.Value) > envValueLimit {
			add(at+".value", fieldRange, fmt.Sprintf("%d bytes, over %d", len(e.Value), envValueLimit))
		}
	}
	return errs
}

func (s *Server) runners(w http.ResponseWriter, r *http.Request) {
	list, err := s.backend.Runners(r.Context())
	if err != nil {
		s.writeBackendError(w, err)
		return
	}
	if list == nil {
		list = []Runner{}
	}
	s.writeJSON(w, http.StatusOK, &RunnerList{InstanceID: s.instanceID, Runners: list})
}

func (s *Server) deleteRunner(w http.ResponseWriter, r *http.Request) {
	name, ok := s.runnerName(w, r)
	if !ok {
		return
	}
	diag, err := s.backend.DeleteRunner(r.Context(), name, r.URL.Query().Get("diag") == "1")
	if err != nil {
		s.writeBackendError(w, err)
		return
	}
	if len(diag) > DiagLimit {
		s.log.Warn("A deleted runner's _diag tar passed the limit and was dropped", "runner", name, "bytes", len(diag), "limit", DiagLimit)
		diag = nil
	}
	if diag == nil {
		w.WriteHeader(http.StatusNoContent)
		return
	}
	s.writeBytes(w, "application/x-tar", diag, DiagLimit)
}

func (s *Server) logs(w http.ResponseWriter, r *http.Request) {
	name, ok := s.runnerName(w, r)
	if !ok {
		return
	}
	tail := logTailDefault
	if raw := r.URL.Query().Get("tail"); raw != "" {
		n, err := strconv.Atoi(raw)
		if err != nil || n < 1 || n > logTailMax {
			s.writeJSON(w, http.StatusBadRequest, &errorBody{Code: codeBadRequest, Message: fmt.Sprintf("tail must be 1 to %d", logTailMax)})
			return
		}
		tail = n
	}
	b, err := s.backend.Logs(r.Context(), name, tail)
	if err != nil {
		s.writeBackendError(w, err)
		return
	}
	if cut := len(b) - logLimit; cut > 0 {
		onALine := b[cut-1] == '\n'
		b = b[cut:]
		if !onALine {
			_, b, _ = bytes.Cut(b, []byte("\n"))
		}
	}
	s.writeBytes(w, "text/plain; charset=utf-8", b, logLimit)
}

func (s *Server) runnerName(w http.ResponseWriter, r *http.Request) (string, bool) {
	name := r.PathValue("name")
	if !runnerNameRe.MatchString(name) {
		s.writeJSON(w, http.StatusBadRequest, &errorBody{Code: codeBadRequest, Message: "the path names no runner"})
		return "", false
	}
	return name, true
}

// events streams one JSON line per runner change, and a heartbeat line every
// heartbeat, until the client leaves, the host stops or eventsBound passes.
func (s *Server) events(w http.ResponseWriter, r *http.Request) {
	ctx, cancel := context.WithTimeout(r.Context(), eventsBound)
	defer cancel()
	changes, err := s.backend.Subscribe(ctx)
	if err != nil {
		s.writeBackendError(w, err)
		return
	}
	w.Header().Set("Content-Type", "application/x-ndjson")
	w.WriteHeader(http.StatusOK)
	enc := json.NewEncoder(w)
	tick := time.NewTicker(s.heartbeat)
	defer tick.Stop()
	restarting := s.backend.Restarting()
	write := func(ev *Event) bool { return s.writeLine(w, enc, ev) }
	if !write(&Event{Type: eventHeartbeat, Time: time.Now(), InstanceID: s.instanceID}) {
		return
	}
	for {
		var ev Event
		select {
		case <-ctx.Done():
			select {
			case <-restarting:
				write(&Event{Type: EventRestarting, Time: time.Now(), InstanceID: s.instanceID})
			default:
			}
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

// writeLine writes and flushes one events line within quickTimeout.
func (s *Server) writeLine(w http.ResponseWriter, enc *json.Encoder, ev *Event) bool {
	s.writeDeadline(w, quickTimeout)
	rc := http.NewResponseController(w)
	if enc.Encode(ev) != nil || rc.Flush() != nil {
		return false
	}
	// Go's HTTP/2 server resets a stream whose write deadline passes even
	// while the handler waits between writes, so the bound ends once the
	// line is written.
	if err := rc.SetWriteDeadline(time.Time{}); err != nil && !errors.Is(err, http.ErrNotSupported) {
		s.log.Warn("The host API could not lift an events line's write bound", "error", err)
	}
	return true
}

func (s *Server) probe(w http.ResponseWriter, r *http.Request) {
	bound := s.backend.ProbeDeadline()
	ctx, cancel := context.WithTimeout(r.Context(), bound)
	defer cancel()
	s.writeDeadline(w, bound+quickTimeout)
	rep, err := s.backend.Probe(ctx)
	if err == nil {
		rep.InstanceID = s.instanceID
		s.writeJSON(w, http.StatusOK, &rep)
		return
	}
	if ctx.Err() != nil && r.Context().Err() == nil && !errors.Is(err, ErrWaitingForSection) && !errors.Is(err, ErrStarting) && !errors.Is(err, ErrProbeCancelled) {
		err = fmt.Errorf("%w of %s", ErrProbeTimeout, bound)
	}
	s.writeBackendError(w, err)
}

// decodeBody reads one JSON object of at most limit bytes, refusing unknown
// fields and trailing data.
func decodeBody(w http.ResponseWriter, r *http.Request, limit int64, v any) error {
	dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, limit))
	dec.DisallowUnknownFields()
	if err := dec.Decode(v); err != nil {
		return fmt.Errorf("the body is not a request: %w", err)
	}
	if _, err := dec.Token(); !errors.Is(err, io.EOF) {
		return errors.New("the body holds more than one request")
	}
	return nil
}

func (s *Server) writeBackendError(w http.ResponseWriter, err error) {
	msg, _ := textsafe.SanitizeSingleLineCapped(err.Error(), errorTextLimit, "…")
	body := errorBody{Message: msg}
	var status int
	nr, isNotReady := errors.AsType[*NotReadyError](err)
	sr, isRefused := errors.AsType[*SectionRefusedError](err)
	switch {
	case isRefused:
		status, body.Code, body.Errors = http.StatusUnprocessableEntity, codeSectionRefused, sr.Errors
		body.Message = "the host refused the section"
	case errors.Is(err, ErrWaitingForSection):
		status, body.Code = http.StatusServiceUnavailable, codeWaiting
	case errors.Is(err, ErrStarting):
		status, body.Code = http.StatusServiceUnavailable, codeStarting
	case errors.Is(err, ErrApplying):
		status, body.Code = http.StatusServiceUnavailable, codeApplying
	case isNotReady:
		status, body.Code, body.Profile, body.Reason = http.StatusConflict, codeNotReady, nr.Profile, nr.Reason
		body.Detail, _ = textsafe.SanitizeSingleLineCapped(nr.Detail, errorTextLimit, "…")
	case errors.Is(err, ErrUnknownProfile):
		status, body.Code = http.StatusNotFound, codeUnknownProfile
	case errors.Is(err, ErrProfileRefused):
		status, body.Code = http.StatusForbidden, codeRefused
	case errors.Is(err, ErrAgentKindMismatch):
		status, body.Code = http.StatusConflict, codeAgentKind
	case errors.Is(err, ErrUnknownRunner):
		status, body.Code = http.StatusNotFound, codeUnknownRunner
	case errors.Is(err, ErrProbeTimeout):
		status, body.Code = http.StatusGatewayTimeout, codeProbeTimeout
	case errors.Is(err, ErrProbeCancelled):
		status, body.Code = http.StatusConflict, codeProbeCancelled
	default:
		status, body.Code = http.StatusInternalServerError, codeInternal
		s.log.Warn("A host API request failed", "error", textsafe.NewUntrusted(err.Error()))
	}
	s.writeJSON(w, status, &body)
}

func (s *Server) writeJSON(w http.ResponseWriter, status int, v any) {
	b, err := json.Marshal(v)
	if err != nil {
		s.log.Error("The host API could not encode an answer", "error", err)
		http.Error(w, "encoding the answer failed", http.StatusInternalServerError)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_, _ = w.Write(b)
}

// writeBytes answers b, refusing one over limit rather than cutting it: a
// cut tar would read as a whole one.
func (s *Server) writeBytes(w http.ResponseWriter, contentType string, b []byte, limit int) {
	if len(b) > limit {
		s.writeBackendError(w, fmt.Errorf("the answer passes %d bytes", limit))
		return
	}
	w.Header().Set("Content-Type", contentType)
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Set("Content-Length", strconv.Itoa(len(b)))
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write(b) //nolint:gosec // G705: a log tail or tar, served as text/plain or a tar with nosniff to the control plane, never a browser
}
