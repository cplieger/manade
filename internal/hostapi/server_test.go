package hostapi

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strconv"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"github.com/cplieger/go/core/errcode"
	"github.com/cplieger/go/httpwire"
	"github.com/cplieger/go/sse/v3"
	"github.com/cplieger/manade/internal/codes"
)

func serve(t *testing.T, b *fakeBackend) *httptest.Server {
	t.Helper()
	return linkServer(t, NewServer(b, "inst-1", nil).Handler())
}

// linkServer serves h with each connection marked as the host's link, until
// the test ends.
func linkServer(t *testing.T, h http.Handler) *httptest.Server {
	t.Helper()
	srv := httptest.NewUnstartedServer(h)
	srv.Config.ConnContext = OverLink
	srv.Start()
	t.Cleanup(srv.Close)
	return srv
}

// reply is what a test reads of an answer whose body do has read and closed.
type reply struct {
	Header     http.Header
	StatusCode int
}

func do(t *testing.T, method, url, body string) (reply, []byte) {
	t.Helper()
	req, err := http.NewRequestWithContext(t.Context(), method, url, strings.NewReader(body))
	if err != nil {
		t.Fatal(err)
	}
	if body != "" {
		req.Header.Set("Content-Type", "application/json")
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	b, err := io.ReadAll(resp.Body)
	if err != nil {
		t.Fatal(err)
	}
	return reply{Header: resp.Header, StatusCode: resp.StatusCode}, b
}

func requestJSON(t *testing.T, req RunnerRequest) string {
	t.Helper()
	b, err := json.Marshal(req)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

// The built-in codes' wire strings, the oracle the answers are checked
// against.
const (
	codeInternalError errcode.Code = "internal_error"
	codeInvalidBody   errcode.Code = "invalid_body"
)

func errorOf(t *testing.T, b []byte) httpwire.Envelope {
	t.Helper()
	e, err := httpwire.DecodeEnvelope(b)
	if err != nil {
		t.Fatalf("error answer %q: %v", b, err)
	}
	if e.Remediation == "" || e.RequestID == "" {
		t.Errorf("error answer %q has no remediation or request ID", b)
	}
	return e
}

func TestStatusCarriesTheInstanceID(t *testing.T) {
	srv := serve(t, &fakeBackend{status: Status{Version: "v1.0.0-dev.11", InstanceID: "stale"}})
	resp, b := do(t, http.MethodGet, srv.URL+"/status", "")
	var st Status
	if err := json.Unmarshal(b, &st); err != nil || resp.StatusCode != http.StatusOK {
		t.Fatalf("status %d %q: %v", resp.StatusCode, b, err)
	}
	if st.InstanceID != "inst-1" || st.Version != "v1.0.0-dev.11" {
		t.Errorf("status = %+v", st)
	}
}

func TestLaunchRunner(t *testing.T) {
	t.Run("accepted with the instance ID", func(t *testing.T) {
		b := &fakeBackend{}
		srv := serve(t, b)
		resp, body := do(t, http.MethodPost, srv.URL+"/runners/launch", requestJSON(t, validRequest()))
		var a RunnerAnswer
		if err := json.Unmarshal(body, &a); err != nil || resp.StatusCode != http.StatusOK {
			t.Fatalf("answer %d %q: %v", resp.StatusCode, body, err)
		}
		if a.InstanceID != "inst-1" || a.Runner.Name != validRequest().RunnerName || a.Runner.State != StateCreating {
			t.Errorf("answer = %+v", a)
		}
		if len(b.created) != 1 || !reflect.DeepEqual(b.created[0], validRequest()) {
			t.Errorf("backend got %+v", b.created)
		}
	})
	t.Run("a repeated POST answers the same runner", func(t *testing.T) {
		b := &fakeBackend{}
		srv := serve(t, b)
		do(t, http.MethodPost, srv.URL+"/runners/launch", requestJSON(t, validRequest()))
		resp, body := do(t, http.MethodPost, srv.URL+"/runners/launch", requestJSON(t, validRequest()))
		var a RunnerAnswer
		if err := json.Unmarshal(body, &a); err != nil || resp.StatusCode != http.StatusOK {
			t.Fatalf("answer %d %q: %v", resp.StatusCode, body, err)
		}
		if len(b.created) != 1 || a.Runner.Name != validRequest().RunnerName || a.InstanceID != "inst-1" {
			t.Errorf("created %d, answer %+v", len(b.created), a)
		}
	})
	refusals := []struct {
		err    error
		name   string
		code   errcode.Code
		status int
	}{
		{name: "unknown profile", err: ErrUnknownProfile, status: http.StatusNotFound, code: codes.UnknownProfile},
		{name: "refused profile", err: ErrProfileRefused, status: http.StatusForbidden, code: codes.ProfileRefused},
		{name: "backend failure", err: errors.New("disk on fire"), status: http.StatusInternalServerError, code: codeInternalError},
	}
	for _, tc := range refusals {
		t.Run(tc.name, func(t *testing.T) {
			srv := serve(t, &fakeBackend{err: tc.err})
			resp, body := do(t, http.MethodPost, srv.URL+"/runners/launch", requestJSON(t, validRequest()))
			if resp.StatusCode != tc.status || errorOf(t, body).Code != tc.code {
				t.Errorf("answer %d %s, want %d %s", resp.StatusCode, body, tc.status, tc.code)
			}
		})
	}
	t.Run("not ready is 409 with the reason and the detail as the message", func(t *testing.T) {
		srv := serve(t, &fakeBackend{err: &NotReadyError{Profile: "small", Reason: ReasonImageMissing, Detail: "pulling again"}})
		resp, body := do(t, http.MethodPost, srv.URL+"/runners/launch", requestJSON(t, validRequest()))
		e := errorOf(t, body)
		if resp.StatusCode != http.StatusConflict || e.Code != codes.NotReady || e.Reason != string(ReasonImageMissing) || e.Message != "pulling again" {
			t.Errorf("answer %d %+v", resp.StatusCode, e)
		}
	})
}

func TestLaunchRunnerRefusesABadBody(t *testing.T) {
	cases := map[string]struct {
		body   string
		code   errcode.Code
		status int
	}{
		"oversize body": {`{"profile":"` + strings.Repeat("a", requestLimit) + `"}`, "body_too_large", http.StatusRequestEntityTooLarge},
		"unknown field": {strings.TrimSuffix(requestJSON(t, validRequest()), "}") + `,"network":"host"}`, codeInvalidBody, http.StatusBadRequest},
		"two requests":  {requestJSON(t, validRequest()) + requestJSON(t, validRequest()), "bad_body", http.StatusBadRequest},
		"not JSON":      {"profile=small", "bad_body", http.StatusBadRequest},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			b := &fakeBackend{}
			srv := serve(t, b)
			resp, answer := do(t, http.MethodPost, srv.URL+"/runners/launch", tc.body)
			if resp.StatusCode != tc.status || errorOf(t, answer).Code != tc.code {
				t.Errorf("answer %d %s, want %d %s", resp.StatusCode, answer, tc.status, tc.code)
			}
			if len(b.created) != 0 {
				t.Errorf("backend reached with %+v", b.created)
			}
		})
	}
}

// TestLaunchRunnerRefusesEachBadField pins the launch request's bounds: each
// broken field is a 400 invalid_body whose one field names it with its code
// and broken bound, and the backend is never reached.
func TestLaunchRunnerRefusesEachBadField(t *testing.T) {
	with := func(edit func(*RunnerRequest)) RunnerRequest {
		r := validRequest()
		edit(&r)
		return r
	}
	env := func(n int) []EnvVar {
		out := make([]EnvVar, n)
		for i := range out {
			out[i] = EnvVar{Name: "V" + strconv.Itoa(i), Value: "x"}
		}
		return out
	}
	envRange := &httpwire.EnvelopeRange{Min: new(int64(1)), Max: new(int64(16)), Of: errcode.RangeItems}
	cases := []struct {
		name  string
		req   RunnerRequest
		path  string
		code  errcode.Code
		bound *httpwire.EnvelopeRange
	}{
		{"empty profile", with(func(r *RunnerRequest) { r.Profile = "" }), "profile", errcode.FieldRequired, nil},
		{"bad runner name", with(func(r *RunnerRequest) { r.RunnerName = "../Canary7x" }), "runner_name", errcode.FieldPattern, nil},
		{"long runner name", with(func(r *RunnerRequest) { r.RunnerName = strings.Repeat("r", 65) }), "runner_name", errcode.FieldPattern, nil},
		{"empty scope", with(func(r *RunnerRequest) { r.Scope = "" }), "scope", errcode.FieldRequired, nil},
		{"no runner ID", with(func(r *RunnerRequest) { r.RunnerID = 0 }), "runner_id", errcode.FieldRange, &httpwire.EnvelopeRange{Min: new(int64(1)), Of: errcode.RangeValue}},
		{"no env entry", with(func(r *RunnerRequest) { r.Agent.Env = nil }), "agent.env", errcode.FieldRange, envRange},
		{"17 env entries", with(func(r *RunnerRequest) { r.Agent.Env = env(17) }), "agent.env", errcode.FieldRange, envRange},
		{"empty name", with(func(r *RunnerRequest) { r.Agent.Env[1].Name = "" }), "agent.env[1].name", errcode.FieldPattern, nil},
		{"lowercase name", with(func(r *RunnerRequest) { r.Agent.Env[1].Name = "canary7x" }), "agent.env[1].name", errcode.FieldPattern, nil},
		{"name starting with a digit", with(func(r *RunnerRequest) { r.Agent.Env[1].Name = "1MODE" }), "agent.env[1].name", errcode.FieldPattern, nil},
		{"name with an equals sign", with(func(r *RunnerRequest) { r.Agent.Env[1].Name = "MODE=X" }), "agent.env[1].name", errcode.FieldPattern, nil},
		{"name of 129 bytes", with(func(r *RunnerRequest) { r.Agent.Env[1].Name = "A" + strings.Repeat("B", 128) }), "agent.env[1].name", errcode.FieldPattern, nil},
		{"duplicate name", with(func(r *RunnerRequest) { r.Agent.Env[1].Name = "AGENT_TOKEN" }), "agent.env[1].name", errcode.FieldDuplicate, nil},
		{"value over 48 KiB", with(func(r *RunnerRequest) { r.Agent.Env[0].Value = strings.Repeat("v", 48<<10+1) }), "agent.env[0].value", errcode.FieldRange, &httpwire.EnvelopeRange{Max: new(int64(48 << 10)), Of: errcode.RangeBytes}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			b := &fakeBackend{}
			srv := serve(t, b)
			resp, answer := do(t, http.MethodPost, srv.URL+"/runners/launch", requestJSON(t, tc.req))
			e := errorOf(t, answer)
			if resp.StatusCode != http.StatusBadRequest || e.Code != codeInvalidBody {
				t.Errorf("answer %d %s, want 400 %s", resp.StatusCode, answer, codeInvalidBody)
			}
			if len(e.Fields) != 1 || e.Fields[0].Path != tc.path || e.Fields[0].Code != tc.code || e.Fields[0].Message == "" {
				t.Fatalf("field errors = %+v, want one at %s with code %s", e.Fields, tc.path, tc.code)
			}
			if !reflect.DeepEqual(e.Fields[0].Range, tc.bound) {
				t.Errorf("range = %+v, want %+v", e.Fields[0].Range, tc.bound)
			}
			if strings.Contains(strings.ToLower(e.Fields[0].Message), "canary7x") || strings.Contains(e.Fields[0].Message, "AGENT_TOKEN") {
				t.Errorf("field error = %+v, want no value of the request in it", e.Fields[0])
			}
			if len(b.created) != 0 {
				t.Errorf("backend reached with %+v", b.created)
			}
		})
	}
	t.Run("a secret value is never in the answer", func(t *testing.T) {
		req := with(func(r *RunnerRequest) { r.Agent.Env[1].Name = "AGENT_TOKEN" })
		srv := serve(t, &fakeBackend{})
		_, answer := do(t, http.MethodPost, srv.URL+"/runners/launch", requestJSON(t, req))
		if strings.Contains(string(answer), "one-time-start-secret") {
			t.Errorf("answer %s holds the secret", answer)
		}
	})
	t.Run("the bounds themselves pass", func(t *testing.T) {
		req := with(func(r *RunnerRequest) {
			r.Agent.Env = env(16)
			r.Agent.Env[0] = EnvVar{Name: "_" + strings.Repeat("A", 127), Value: strings.Repeat("v", 48<<10-512), Secret: true}
		})
		b := &fakeBackend{}
		srv := serve(t, b)
		resp, answer := do(t, http.MethodPost, srv.URL+"/runners/launch", requestJSON(t, req))
		if resp.StatusCode != http.StatusOK || len(b.created) != 1 {
			t.Errorf("answer %d %s, want 200 for a request at every bound", resp.StatusCode, answer)
		}
	})
}

// A start names no agent kind: its agent is its environment alone.
func TestAStartNamesNoAgentKind(t *testing.T) {
	b, err := json.Marshal(validAgent())
	if err != nil {
		t.Fatal(err)
	}
	var keys map[string]json.RawMessage
	if err := json.Unmarshal(b, &keys); err != nil {
		t.Fatal(err)
	}
	if _, ok := keys["env"]; len(keys) != 1 || !ok {
		t.Errorf("agent = %s, want env as its one member", b)
	}
	be := &fakeBackend{}
	srv := serve(t, be)
	body := `{"profile":"small","runner_name":"manade-small-0123456789ab","scope":"acme/app","runner_id":42,` +
		`"agent":{"env":[{"name":"AGENT_TOKEN","value":"one-time-start-secret","secret":true}]}}`
	resp, answer := do(t, http.MethodPost, srv.URL+"/runners/launch", body)
	if resp.StatusCode != http.StatusOK || len(be.created) != 1 {
		t.Errorf("answer %d %s, want 200 for a start with no agent kind", resp.StatusCode, answer)
	}
}

func TestRunnersCarriesTheInstanceID(t *testing.T) {
	t.Run("a list", func(t *testing.T) {
		srv := serve(t, &fakeBackend{runners: []Runner{{Name: "r1", State: StateRunning, RunnerID: 3, Limits: Limits{MilliCPUs: 1000, Memory: 1 << 30}, RemovedBy: ""}}})
		_, body := do(t, http.MethodGet, srv.URL+"/runners/all", "")
		var l RunnerList
		if err := json.Unmarshal(body, &l); err != nil {
			t.Fatal(err)
		}
		if l.InstanceID != "inst-1" || len(l.Runners) != 1 || l.Runners[0].RunnerID != 3 || l.Runners[0].Limits.MilliCPUs != 1000 {
			t.Errorf("list = %+v", l)
		}
	})
	t.Run("an empty list is an array", func(t *testing.T) {
		srv := serve(t, &fakeBackend{})
		_, body := do(t, http.MethodGet, srv.URL+"/runners/all", "")
		if !strings.Contains(string(body), `"runners":[]`) || !strings.Contains(string(body), `"instance_id":"inst-1"`) {
			t.Errorf("list = %s", body)
		}
	})
}

func TestDeleteRunner(t *testing.T) {
	t.Run("no diag answers 204", func(t *testing.T) {
		b := &fakeBackend{}
		srv := serve(t, b)
		resp, _ := do(t, http.MethodDelete, srv.URL+"/runners/r1", "")
		if resp.StatusCode != http.StatusNoContent || len(b.deleted) != 1 || b.deleted[0] != "r1" || b.diagAsk {
			t.Errorf("answer %d, deleted %v diag %v", resp.StatusCode, b.deleted, b.diagAsk)
		}
	})
	t.Run("diag asked and found answers the tar", func(t *testing.T) {
		b := &fakeBackend{diag: []byte("tar bytes")}
		srv := serve(t, b)
		resp, body := do(t, http.MethodDelete, srv.URL+"/runners/r1?diag=true", "")
		if resp.StatusCode != http.StatusOK || string(body) != "tar bytes" || !b.diagAsk || resp.Header.Get("Content-Type") != "application/x-tar" {
			t.Errorf("answer %d %q diag %v", resp.StatusCode, body, b.diagAsk)
		}
	})
	t.Run("an oversized diag is dropped with a warning and answers 204", func(t *testing.T) {
		var logs bytes.Buffer
		b := &fakeBackend{diag: make([]byte, DiagLimit+1)}
		srv := linkServer(t, NewServer(b, "inst-1", slog.New(slog.NewTextHandler(&logs, nil))).Handler())
		resp, body := do(t, http.MethodDelete, srv.URL+"/runners/r1?diag=true", "")
		if resp.StatusCode != http.StatusNoContent || len(body) != 0 || len(b.deleted) != 1 {
			t.Errorf("answer %d with %d bytes, deleted %v; want 204 and the runner deleted", resp.StatusCode, len(body), b.deleted)
		}
		if l := logs.String(); !strings.Contains(l, "level=WARN") || !strings.Contains(l, "runner=r1") || !strings.Contains(l, "bytes=8388609") {
			t.Errorf("logs = %q, want one WARN naming the runner and the size", l)
		}
	})
	t.Run("a diag at the limit is answered whole", func(t *testing.T) {
		b := &fakeBackend{diag: make([]byte, DiagLimit)}
		srv := serve(t, b)
		resp, body := do(t, http.MethodDelete, srv.URL+"/runners/r1?diag=true", "")
		if resp.StatusCode != http.StatusOK || len(body) != DiagLimit {
			t.Errorf("answer %d with %d bytes, want 200 with %d", resp.StatusCode, len(body), DiagLimit)
		}
	})
	t.Run("diag asked with no container answers 204", func(t *testing.T) {
		srv := serve(t, &fakeBackend{})
		resp, _ := do(t, http.MethodDelete, srv.URL+"/runners/r1?diag=true", "")
		if resp.StatusCode != http.StatusNoContent {
			t.Errorf("answer %d, want 204", resp.StatusCode)
		}
	})
	t.Run("a failure is 500", func(t *testing.T) {
		srv := serve(t, &fakeBackend{err: errors.New("daemon gone")})
		resp, _ := do(t, http.MethodDelete, srv.URL+"/runners/r1", "")
		if resp.StatusCode != http.StatusInternalServerError {
			t.Errorf("answer %d, want 500", resp.StatusCode)
		}
	})
	t.Run("a path that names no runner", func(t *testing.T) {
		b := &fakeBackend{}
		srv := serve(t, b)
		resp, body := do(t, http.MethodDelete, srv.URL+"/runners/-r1", "")
		if resp.StatusCode != http.StatusNotFound || errorOf(t, body).Code != "invalid_path" || len(b.deleted) != 0 {
			t.Errorf("answer %d, deleted %v", resp.StatusCode, b.deleted)
		}
	})
}

func TestABackendFailureIsLoggedClean(t *testing.T) {
	var logs bytes.Buffer
	b := &fakeBackend{err: errors.New("disk\u202eon\x01fire\nnext")}
	srv := linkServer(t, NewServer(b, "inst-1", slog.New(slog.NewJSONHandler(&logs, nil))).Handler())
	if resp, _ := do(t, http.MethodDelete, srv.URL+"/runners/r1", ""); resp.StatusCode != http.StatusInternalServerError {
		t.Fatalf("answer %d, want 500", resp.StatusCode)
	}
	var rec struct{ Msg, Error string }
	if err := json.Unmarshal(logs.Bytes(), &rec); err != nil || strings.Count(logs.String(), "\n") != 1 {
		t.Fatalf("logs = %q (%v), want one JSON line", logs.String(), err)
	}
	if rec.Msg != "A host API request failed" || rec.Error != "disk on fire\nnext" {
		t.Errorf("logged %+v, want the error with its unsafe runes replaced", rec)
	}
}

func TestLogs(t *testing.T) {
	t.Run("a path that names no runner", func(t *testing.T) {
		srv := serve(t, &fakeBackend{logs: []byte("a\n")})
		for _, name := range []string{"-r1", strings.Repeat("r", 65)} {
			resp, body := do(t, http.MethodGet, srv.URL+"/runners/"+name+"/logs", "")
			if resp.StatusCode != http.StatusNotFound || errorOf(t, body).Code != "invalid_path" {
				t.Errorf("%.8s answered %d %s, want 404 invalid_path", name, resp.StatusCode, body)
			}
		}
	})
	t.Run("the host is asked for the runner's last lines", func(t *testing.T) {
		f := &fakeBackend{logs: []byte("a\n")}
		srv := serve(t, f)
		for q, want := range map[string]string{"": "r1 50", "?tail=200": "r1 200"} {
			do(t, http.MethodGet, srv.URL+"/runners/r1/logs"+q, "")
			if f.logAsk != want {
				t.Errorf("logs%s asked for %q, want %q", q, f.logAsk, want)
			}
		}
	})
	t.Run("tail bounds", func(t *testing.T) {
		srv := serve(t, &fakeBackend{logs: []byte("a\n")})
		for _, q := range []string{"0", "1001", "x", "-1"} {
			resp, _ := do(t, http.MethodGet, srv.URL+"/runners/r1/logs?tail="+q, "")
			if resp.StatusCode != http.StatusBadRequest {
				t.Errorf("tail=%s answered %d, want 400", q, resp.StatusCode)
			}
		}
		resp, body := do(t, http.MethodGet, srv.URL+"/runners/r1/logs?tail=1000", "")
		if resp.StatusCode != http.StatusOK || string(body) != "a\n" {
			t.Errorf("tail=1000 answered %d %q", resp.StatusCode, body)
		}
	})
	t.Run("an oversize tail keeps its last whole lines", func(t *testing.T) {
		big := strings.Repeat("x", logLimit) + "\nlast line\n"
		srv := serve(t, &fakeBackend{logs: []byte(big)})
		_, body := do(t, http.MethodGet, srv.URL+"/runners/r1/logs", "")
		if string(body) != "last line\n" {
			t.Errorf("tail = %d bytes ending %q", len(body), body[max(0, len(body)-20):])
		}
	})
	t.Run("an oversize tail with no whole line is empty", func(t *testing.T) {
		srv := serve(t, &fakeBackend{logs: []byte(strings.Repeat("x", logLimit+1))})
		resp, body := do(t, http.MethodGet, srv.URL+"/runners/r1/logs", "")
		if resp.StatusCode != http.StatusOK || len(body) != 0 {
			t.Errorf("answer %d with %d bytes, want 200 with none", resp.StatusCode, len(body))
		}
	})
	t.Run("an oversize tail keeps a line its window starts on", func(t *testing.T) {
		window := strings.Repeat("abc\n", logLimit/4)
		srv := serve(t, &fakeBackend{logs: []byte("x\n" + window)})
		_, body := do(t, http.MethodGet, srv.URL+"/runners/r1/logs", "")
		if string(body) != window {
			t.Errorf("tail = %d bytes starting %q, want the %d-byte window", len(body), body[:min(len(body), 8)], len(window))
		}
	})
	t.Run("an unknown runner is 404", func(t *testing.T) {
		srv := serve(t, &fakeBackend{err: ErrUnknownRunner})
		resp, body := do(t, http.MethodGet, srv.URL+"/runners/r1/logs", "")
		if resp.StatusCode != http.StatusNotFound || errorOf(t, body).Code != codes.UnknownRunner {
			t.Errorf("answer %d %s", resp.StatusCode, body)
		}
	})
}

func eventFrames(t *testing.T, resp *http.Response) func() (Event, bool) {
	t.Helper()
	if ct := resp.Header.Get("Content-Type"); !strings.HasPrefix(ct, "text/event-stream") {
		t.Fatalf("events answer Content-Type %q, want text/event-stream", ct)
	}
	rd := sse.NewReader(resp.Body)
	return func() (Event, bool) {
		t.Helper()
		f, err := rd.Next()
		if errors.Is(err, io.EOF) {
			return Event{}, false
		}
		if err != nil {
			t.Fatalf("stream: %v", err)
		}
		var ev Event
		if err := json.Unmarshal(f.Data, &ev); err != nil {
			t.Fatalf("frame %q: %v", f.Data, err)
		}
		if f.Event != string(ev.Type) || f.ID != "" {
			t.Errorf("frame named %q with id %q carries a %s event, want its type as the name and no id", f.Event, f.ID, ev.Type)
		}
		return ev, true
	}
}

func TestEvents(t *testing.T) {
	b := &fakeBackend{changes: make(chan Runner)}
	s := NewServer(b, "inst-1", nil)
	s.heartbeat = 20 * time.Millisecond
	srv := linkServer(t, s.Handler())
	req, err := http.NewRequestWithContext(t.Context(), http.MethodGet, srv.URL+"/events", http.NoBody)
	if err != nil {
		t.Fatal(err)
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	frames := eventFrames(t, resp)
	next := func() Event {
		t.Helper()
		ev, ok := frames()
		if !ok {
			t.Fatal("stream ended")
		}
		return ev
	}
	if ev := next(); ev.Type != eventHeartbeat || ev.InstanceID != "inst-1" {
		t.Errorf("first frame = %+v, want a heartbeat", ev)
	}
	b.changes <- Runner{Name: "r1", State: StateExited}
	for {
		ev := next()
		if ev.Type == eventHeartbeat {
			continue
		}
		if ev.Type != EventRunner || ev.Runner == nil || ev.Runner.Name != "r1" || ev.Runner.State != StateExited || ev.InstanceID != "inst-1" {
			t.Errorf("event = %+v", ev)
		}
		break
	}
	close(b.changes)
	for {
		ev, ok := frames()
		if !ok {
			break
		}
		if ev.Type != eventHeartbeat {
			t.Errorf("after the backend closed: %+v", ev)
		}
	}
}

// A writer that cannot bound its writes is refused before anything is
// committed, so the answer is the envelope and not an empty 200.
func TestEventsRefuseAWriterThatCannotStream(t *testing.T) {
	s := NewServer(&fakeBackend{changes: make(chan Runner)}, "inst-1", nil)
	w := httptest.NewRecorder()
	s.events(w, httptest.NewRequestWithContext(t.Context(), http.MethodGet, "/events", http.NoBody))
	if w.Code != http.StatusInternalServerError || errorOf(t, w.Body.Bytes()).Code != codes.StreamingUnsupported {
		t.Errorf("answer %d %s, want 500 %s", w.Code, w.Body.Bytes(), codes.StreamingUnsupported)
	}
}

// An events stream asked of a host that is not up answers its 503, as
// every route but status and the section does, which the client reads as
// the same refusal.
func TestEventsBeforeTheHostIsUp(t *testing.T) {
	for code, err := range map[errcode.Code]error{codes.WaitingForSection: ErrWaitingForSection, codes.Starting: ErrStarting} {
		t.Run(string(code), func(t *testing.T) {
			b := &fakeBackend{subscribeErr: err}
			resp, body := do(t, http.MethodGet, serve(t, b).URL+"/events", "")
			if resp.StatusCode != http.StatusServiceUnavailable || errorOf(t, body).Code != code {
				t.Errorf("answer %d %s, want 503 %s", resp.StatusCode, body, code)
			}
			got := linkClient(t, b).Events(t.Context(), func(*Event) { t.Error("a frame from a host that is not up") })
			if !errors.Is(got, err) {
				t.Errorf("Events = %v, want %v", got, err)
			}
		})
	}
}

// An events stream served over HTTP/2, as the host channel serves it, stays
// open however long its frames are apart.
func TestEventsStayOpenBetweenFramesOverHTTP2(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		b := &fakeBackend{changes: make(chan Runner)}
		s := NewServer(b, "inst-1", nil)
		s.heartbeat = time.Hour
		req, err := http.NewRequestWithContext(t.Context(), http.MethodGet, "http://host/events", http.NoBody)
		if err != nil {
			t.Fatal(err)
		}
		resp, err := overH2C(t, s.Handler()).Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer resp.Body.Close()
		frames := eventFrames(t, resp)
		if _, ok := frames(); !ok {
			t.Fatal("no first frame")
		}
		time.Sleep(3 * quickTimeout)
		select {
		case b.changes <- Runner{Name: "r1", State: StateRunning}:
		case <-time.After(time.Minute):
			t.Fatal("the stream's handler took no change after a silence")
		}
		ev, ok := frames()
		if !ok {
			t.Fatalf("the stream ended after %s of silence", 3*quickTimeout)
		}
		if ev.Runner == nil || ev.Runner.Name != "r1" {
			t.Errorf("frame after the silence = %+v; want r1's change", ev)
		}
	})
}

func TestProbe(t *testing.T) {
	t.Run("a report carries the instance ID", func(t *testing.T) {
		srv := serve(t, &fakeBackend{})
		resp, body := do(t, http.MethodPost, srv.URL+"/probe/run", "")
		var rep ProbeReport
		if err := json.Unmarshal(body, &rep); err != nil || resp.StatusCode != http.StatusOK || rep.InstanceID != "inst-1" || !rep.Proven {
			t.Errorf("answer %d %s", resp.StatusCode, body)
		}
	})
	t.Run("past the deadline is a probe timeout", func(t *testing.T) {
		srv := serve(t, &fakeBackend{deadline: 50 * time.Millisecond, probe: func(ctx context.Context) (ProbeReport, error) {
			<-ctx.Done()
			return ProbeReport{}, ctx.Err()
		}})
		resp, body := do(t, http.MethodPost, srv.URL+"/probe/run", "")
		e := errorOf(t, body)
		if resp.StatusCode != http.StatusGatewayTimeout || e.Code != codes.ProbeTimeout || !strings.Contains(e.Message, "50ms") {
			t.Errorf("answer %d %+v", resp.StatusCode, e)
		}
	})
	t.Run("a run cancelled by a policy change is a conflict, not a timeout", func(t *testing.T) {
		srv := serve(t, &fakeBackend{deadline: 50 * time.Millisecond, probe: func(ctx context.Context) (ProbeReport, error) {
			<-ctx.Done()
			return ProbeReport{}, ErrProbeCancelled
		}})
		resp, body := do(t, http.MethodPost, srv.URL+"/probe/run", "")
		if e := errorOf(t, body); resp.StatusCode != http.StatusConflict || e.Code != codes.ProbeCancelled {
			t.Errorf("answer %d %+v", resp.StatusCode, e)
		}
	})
	t.Run("a backend failure is not a timeout", func(t *testing.T) {
		srv := serve(t, &fakeBackend{probe: func(context.Context) (ProbeReport, error) { return ProbeReport{}, errors.New("no daemon") }})
		resp, body := do(t, http.MethodPost, srv.URL+"/probe/run", "")
		if resp.StatusCode != http.StatusInternalServerError || errorOf(t, body).Code != codeInternalError {
			t.Errorf("answer %d %s", resp.StatusCode, body)
		}
	})
}

func TestUnknownRoutes(t *testing.T) {
	srv := serve(t, &fakeBackend{})
	for _, tc := range []struct{ method, path string }{
		{http.MethodGet, "/v1/status"},
		{http.MethodPost, "/status"},
		{http.MethodPut, "/runners"},
		{http.MethodPost, "/runners"},
		{http.MethodGet, "/runners"},
		{http.MethodPut, "/section"},
	} {
		resp, _ := do(t, tc.method, srv.URL+tc.path, "")
		if resp.StatusCode != http.StatusNotFound && resp.StatusCode != http.StatusMethodNotAllowed {
			t.Errorf("%s %s answered %d", tc.method, tc.path, resp.StatusCode)
		}
	}
}
