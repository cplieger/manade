// Package hostapitest holds the host API's behaviour cases, the ones its
// generated document cannot state: a start retried by its name, a secret
// never echoed, the heartbeat cadence and restarting as the last event. Run
// drives them against a host behind hostapi's server, over the wire and
// through hostapi's client.
package hostapitest

import (
	"bytes"
	"context"
	"encoding/json"
	"encoding/json/jsontext"
	"errors"
	"io"
	"net/http"
	"slices"
	"strings"
	"sync"
	"testing"
	"testing/synctest"
	"time"

	"github.com/cplieger/go/httpwire"
	"github.com/cplieger/go/sse/v3"
	"github.com/cplieger/manade/internal/hostapi"
)

// Fixture is one host under the contract: up on Section, serving Profile,
// its section changes applied while the case runs.
type Fixture struct {
	// Handler is hostapi.NewServer's handler over the host.
	Handler http.Handler
	Section *hostapi.Section
	// Restart is a section the host applies only by restarting.
	Restart *hostapi.Section
	Profile string
}

// Run runs every case against a fresh host from start, each in its own
// synctest bubble with start inside it: once over the wire, and once
// through hostapi's client, which must send the case's request and answer
// what the case wants of it.
func Run(t *testing.T, start func(t *testing.T) *Fixture) {
	t.Helper()
	for i := range cases {
		c := &cases[i]
		t.Run(c.name, func(t *testing.T) {
			t.Run("wire", func(t *testing.T) {
				synctest.Test(t, func(t *testing.T) {
					f := start(t)
					hc := &http.Client{Transport: served(t, f.Handler)}
					given(t, hc, f, c.given)
					var got reply
					if c.during != nil || c.wait > 0 {
						got = stream(t, hc, f, c)
					} else {
						got = do(t.Context(), t, hc, c.request(f))
					}
					c.want.onWire(t, f, &got)
				})
			})
			t.Run("client", func(t *testing.T) {
				synctest.Test(t, func(t *testing.T) {
					f := start(t)
					rec := &recorder{h: f.Handler}
					rt := served(t, rec)
					given(t, &http.Client{Transport: rt}, f, c.given)
					got, err := c.call(t.Context(), hostapi.NewClient(rt), f)
					rec.holds(t, c.request(f))
					c.want.ofClient(t, f, got, err)
				})
			})
		})
	}
}

// given makes each request in turn, each answered 2xx, and lets the host
// settle after each.
func given(t *testing.T, hc *http.Client, f *Fixture, reqs []func(*Fixture) request) {
	t.Helper()
	for _, r := range reqs {
		req := r(f)
		if got := do(t.Context(), t, hc, req); got.status/100 != 2 {
			t.Fatalf("given %s %s = %d %s", req.method, req.target, got.status, got.body)
		}
		synctest.Wait()
	}
}

// reply is an answer as the wire carried it: raw is every byte of its
// body, body the part a case reads.
type reply struct {
	typ    string
	body   []byte
	raw    []byte
	status int
}

func do(ctx context.Context, t *testing.T, hc *http.Client, r request) reply {
	t.Helper()
	resp, err := hc.Do(r.build(ctx, t))
	if err != nil {
		t.Fatalf("%s %s: %v", r.method, r.target, err)
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(resp.Body)
	if err != nil {
		t.Fatalf("%s %s: reading the answer: %v", r.method, r.target, err)
	}
	return reply{status: resp.StatusCode, typ: resp.Header.Get("Content-Type"), body: body, raw: body}
}

// stream opens the case's request as an event stream, makes its during
// request and waits its wait once the stream settles, and answers each
// frame's data as a JSON line until the host settles again, or until the
// host ends the stream for a case that ends.
func stream(t *testing.T, hc *http.Client, f *Fixture, c *contractCase) reply {
	t.Helper()
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	r := c.request(f)
	resp, err := hc.Do(r.build(ctx, t))
	if err != nil {
		t.Fatalf("%s %s: %v", r.method, r.target, err)
	}
	defer resp.Body.Close()
	got := reply{status: resp.StatusCode, typ: resp.Header.Get("Content-Type")}
	var fr frames
	done := make(chan struct{})
	go func(body io.Reader) {
		defer close(done)
		fr.read(t, body)
	}(resp.Body)
	synctest.Wait()
	if c.during != nil {
		during := c.during(f)
		if d := do(t.Context(), t, hc, during); d.status/100 != 2 {
			t.Fatalf("during the stream, %s %s = %d %s", during.method, during.target, d.status, d.body)
		}
	}
	time.Sleep(c.wait)
	synctest.Wait()
	if c.ends {
		select {
		case <-done:
		case <-time.After(2 * heartbeatEvery):
			t.Error("the host kept the stream open after its last event")
		}
	}
	got.body, got.raw = fr.bytes()
	cancel()
	<-done
	if hasIDField(got.raw) {
		t.Error("the events stream sent an id field; the host's stream has no replay")
	}
	return got
}

// frames holds each frame's data a stream sent, one compact JSON line each,
// and every byte the stream sent.
type frames struct {
	lines bytes.Buffer
	raw   bytes.Buffer
	mu    sync.Mutex
}

func (fr *frames) Write(p []byte) (int, error) {
	fr.mu.Lock()
	defer fr.mu.Unlock()
	return fr.raw.Write(p)
}

func (fr *frames) read(t *testing.T, body io.Reader) {
	rd := sse.NewReader(io.TeeReader(body, fr))
	for {
		f, err := rd.Next()
		if errors.Is(err, sse.ErrInvalidUTF8) || errors.Is(err, sse.ErrFrameTooLarge) || errors.Is(err, io.ErrUnexpectedEOF) {
			t.Errorf("the events stream broke its grammar: %v", err)
		}
		if err != nil {
			return
		}
		var line bytes.Buffer
		if !frameNamesItsType(f) || json.Compact(&line, f.Data) != nil {
			t.Error("a frame does not carry its name as its type")
			continue
		}
		fr.mu.Lock()
		fr.lines.Write(line.Bytes())
		fr.lines.WriteByte('\n')
		fr.mu.Unlock()
	}
}

func (fr *frames) bytes() (lines, raw []byte) {
	fr.mu.Lock()
	defer fr.mu.Unlock()
	return bytes.Clone(fr.lines.Bytes()), bytes.Clone(fr.raw.Bytes())
}

// frameNamesItsType reports whether f's event name is its data's type.
func frameNamesItsType(f sse.Frame) bool {
	var ev hostapi.Event
	return json.Unmarshal(f.Data, &ev) == nil && f.Event == string(ev.Type)
}

// hasIDField reports whether any line of raw is an id field, empty or not.
func hasIDField(raw []byte) bool {
	raw = bytes.ReplaceAll(bytes.ReplaceAll(raw, []byte("\r\n"), []byte("\n")), []byte("\r"), []byte("\n"))
	for line := range bytes.Lines(raw) {
		line = bytes.TrimSuffix(line, []byte("\n"))
		if bytes.Equal(line, []byte("id")) || bytes.HasPrefix(line, []byte("id:")) {
			return true
		}
	}
	return false
}

// request is one request of the contract, its body sent as JSON.
type request struct {
	body   any
	method string
	target string
}

func (r *request) bytes(t *testing.T) []byte {
	t.Helper()
	if r.body == nil {
		return nil
	}
	b, err := json.Marshal(r.body)
	if err != nil {
		t.Fatal(err)
	}
	return b
}

func (r *request) build(ctx context.Context, t *testing.T) *http.Request {
	t.Helper()
	var body io.Reader = http.NoBody
	b := r.bytes(t)
	if b != nil {
		body = bytes.NewReader(b)
	}
	req, err := http.NewRequestWithContext(ctx, r.method, "http://host"+r.target, body)
	if err != nil {
		t.Fatal(err)
	}
	if b != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	return req
}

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

func (rec *recorder) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	b, err := io.ReadAll(r.Body)
	if err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	rec.mu.Lock()
	rec.sent = append(rec.sent, sent{method: r.Method, target: r.URL.RequestURI(), body: b})
	rec.mu.Unlock()
	r.Body = io.NopCloser(bytes.NewReader(b))
	rec.h.ServeHTTP(w, r)
}

// holds fails t unless want is among the requests sent, its body equal to
// want's as canonical JSON.
func (rec *recorder) holds(t *testing.T, want request) {
	t.Helper()
	wantBody := canonical(t, want.bytes(t))
	rec.mu.Lock()
	defer rec.mu.Unlock()
	for _, s := range rec.sent {
		if s.method == want.method && s.target == want.target && bytes.Equal(canonical(t, s.body), wantBody) {
			return
		}
	}
	got := make([]string, len(rec.sent))
	for i, s := range rec.sent {
		got[i] = s.method + " " + s.target + " " + string(s.body)
	}
	t.Errorf("the client sent %q, want %s %s %s among them", got, want.method, want.target, want.bytes(t))
}

func canonical(t *testing.T, b []byte) []byte {
	t.Helper()
	if len(b) == 0 {
		return nil
	}
	v := jsontext.Value(bytes.Clone(b))
	if err := v.Canonicalize(); err != nil {
		t.Fatalf("%s is not JSON: %v", b, err)
	}
	return v
}

// answer is what a case wants: on the wire, a status with a content type
// and a body holds checks, or an error answer's code and field paths; of
// the client, no error and the same holds, or an error naming the fields.
type answer struct {
	holds  func(f *Fixture, body []byte) error
	typ    string
	code   string
	fields []string
	status int
}

func (a *answer) onWire(t *testing.T, f *Fixture, got *reply) {
	t.Helper()
	if got.status != a.status {
		t.Fatalf("status %d, want %d: %s", got.status, a.status, got.body)
	}
	if bytes.Contains(got.raw, []byte(secretValue)) {
		t.Error("the answer holds the start's secret value")
	}
	if a.code == "" {
		if got.typ != a.typ {
			t.Errorf("Content-Type %q, want %q", got.typ, a.typ)
		}
		if err := a.holds(f, got.body); err != nil {
			t.Error(err)
		}
		return
	}
	a.envelope(t, got)
}

// envelope checks an error answer against the case's code and field paths.
func (a *answer) envelope(t *testing.T, got *reply) {
	t.Helper()
	if got.typ != typeJSON {
		t.Errorf("an error answer's Content-Type %q, want %s", got.typ, typeJSON)
	}
	e, err := httpwire.DecodeEnvelope(got.body)
	if err != nil {
		t.Fatalf("the error answer %s: %v", got.body, err)
	}
	if e.Remediation == "" || e.RequestID == "" {
		t.Errorf("the error answer %s has no remediation or request ID", got.body)
	}
	paths := make([]string, len(e.Fields))
	for i, fe := range e.Fields {
		paths[i] = fe.Path
		if fe.Message == "" {
			t.Errorf("the field error at %s has no message", fe.Path)
		}
	}
	if string(e.Code) != a.code || e.Message == "" || !slices.Equal(paths, a.fields) {
		t.Errorf("error answer code %q, message %q, fields %q; want code %q, a message, fields %q", e.Code, e.Message, paths, a.code, a.fields)
	}
}

func (a *answer) ofClient(t *testing.T, f *Fixture, got any, err error) {
	t.Helper()
	if a.code == "" {
		a.answered(t, f, got, err)
		return
	}
	if err == nil {
		t.Fatalf("the client answered %+v and no error, want the %s answer", got, a.code)
	}
	if strings.Contains(err.Error(), secretValue) {
		t.Errorf("the client's error holds the start's secret value: %v", err)
	}
	for _, p := range a.fields {
		if !strings.Contains(err.Error(), p+":") {
			t.Errorf("the client's error %v names no field %s", err, p)
		}
	}
}

// answered checks a client's answer to a case that wants no error.
func (a *answer) answered(t *testing.T, f *Fixture, got any, err error) {
	t.Helper()
	if err != nil {
		t.Fatalf("the client answered %v, want no error", err)
	}
	body, ok := got.([]byte)
	if !ok {
		if body, err = json.Marshal(got); err != nil {
			t.Fatal(err)
		}
	}
	if err := a.holds(f, body); err != nil {
		t.Error(err)
	}
}
