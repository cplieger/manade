package hostapi

import (
	"bytes"
	"context"
	"encoding/json"
	jsonv2 "encoding/json/v2"
	"errors"
	"fmt"
	"io"
	"mime"
	"net/http"
	"net/url"
	"slices"
	"strconv"
	"time"

	"github.com/cplieger/go/core/errcode"
	"github.com/cplieger/go/core/textsafe"
	"github.com/cplieger/go/httpclient/v2"
	"github.com/cplieger/go/httpwire"
	"github.com/cplieger/go/sse/v3"
	"github.com/cplieger/manade/internal/codes"
	"github.com/cplieger/manade/internal/connerr"
)

// apiError is an error answer the client has no sentinel for.
type apiError struct {
	Op      string
	Code    string
	Message string
	Fields  []httpwire.EnvelopeField
	Status  int
}

// ErrRefused is a host's refusal by a code this package gives no error of its
// own, one a host of a later Minor brings among them.
var ErrRefused = errors.New("the host refused")

// Is reports e as ErrRefused when the host answered it in an envelope of a
// 4xx: it then did nothing of what it was asked.
func (e *apiError) Is(target error) bool {
	return target == ErrRefused && e.Code != codeUnknown && e.Status >= 400 && e.Status < 500
}

func (e *apiError) Error() string {
	s := "host API " + e.Op + ": status " + strconv.Itoa(e.Status) + " (" + e.Code + "): " + e.Message
	if len(e.Fields) > 0 {
		s += ": " + joinFields(problemsOf(e.Fields))
	}
	return s
}

// Client calls one host's API. It is safe for concurrent use.
type Client struct {
	api *http.Client
	// stream has no client timeout, for the events stream and the probe,
	// which their contexts bound.
	stream *http.Client
	base   string
}

// NewClient calls a host through rt, the client of the connection the host
// opened (hostlink's), which carries every call.
func NewClient(rt http.RoundTripper) *Client {
	return &Client{
		api:    &http.Client{Transport: rt, Timeout: deleteBound + 2*clientSlack, CheckRedirect: httpclient.RefuseAllRedirects},
		stream: &http.Client{Transport: rt, CheckRedirect: httpclient.RefuseAllRedirects},
		base:   "http://host",
	}
}

// Status reads the host's status.
func (c *Client) Status(ctx context.Context) (Status, error) {
	var st Status
	err := c.callJSON(ctx, "status", quickTimeout, http.MethodGet, "/status", nil, &st)
	return st, err
}

// LaunchRunner asks the host to launch a runner; repeating it for the same
// runner answers the record the host holds. It fails with
// ErrUnknownProfile, ErrProfileRefused or a *NotReadyError, after which the
// host has created nothing.
func (c *Client) LaunchRunner(ctx context.Context, req *RunnerRequest) (RunnerAnswer, error) {
	var a RunnerAnswer
	err := c.callJSON(ctx, "launch runner", quickTimeout, http.MethodPost, "/runners/launch", req, &a)
	if nr, ok := errors.AsType[*NotReadyError](err); ok {
		nr.Profile = req.Profile
	}
	return a, err
}

// Runners lists every runner the host holds.
func (c *Client) Runners(ctx context.Context) (RunnerList, error) {
	var l RunnerList
	err := c.callJSON(ctx, "list runners", callBound, http.MethodGet, "/runners/all", nil, &l)
	return l, err
}

// DeleteRunner removes the runner's container, any orphan under it and its
// record; with diag it answers the runner's _diag tar first, nil when there
// is none.
func (c *Client) DeleteRunner(ctx context.Context, name string, diag bool) ([]byte, error) {
	path := "/runners/" + url.PathEscape(name)
	if diag {
		path += "?diag=true"
	}
	b, status, err := c.callBytes(ctx, "delete runner", deleteBound, http.MethodDelete, path, DiagLimit)
	if err != nil || status == http.StatusNoContent {
		return nil, err
	}
	return b, nil
}

// Logs answers the runner's last tail lines, or fails with ErrUnknownRunner.
func (c *Client) Logs(ctx context.Context, name string, tail int) ([]byte, error) {
	path := "/runners/" + url.PathEscape(name) + "/logs?tail=" + strconv.Itoa(tail)
	b, _, err := c.callBytes(ctx, "runner logs", callBound, http.MethodGet, path, logLimit)
	return b, err
}

// Probe runs the host's egress probe. deadline is the host's reported
// ProbeDeadline; a run that passes it fails with ErrProbeTimeout.
func (c *Client) Probe(ctx context.Context, deadline time.Duration) (ProbeReport, error) {
	if deadline <= 0 {
		return ProbeReport{}, errors.New("host API probe: the host reported no probe deadline")
	}
	pctx, cancel := context.WithTimeout(ctx, deadline+clientSlack)
	defer cancel()
	resp, err := c.send(pctx, c.stream, "probe", http.MethodPost, "/probe/run", nil)
	if err != nil {
		if pctx.Err() != nil && ctx.Err() == nil && errors.Is(err, context.DeadlineExceeded) {
			return ProbeReport{}, fmt.Errorf("%w of %s", ErrProbeTimeout, deadline)
		}
		return ProbeReport{}, err
	}
	var rep ProbeReport
	err = decodeAnswer(resp.body, "probe", &rep)
	return rep, err
}

// DeliverSection delivers section to the host. A section the host refuses fails
// with a *SectionRefusedError naming each field it refused.
func (c *Client) DeliverSection(ctx context.Context, section *Section) (SectionAnswer, error) {
	var ans SectionAnswer
	err := c.callJSON(ctx, "deliver section", callBound, http.MethodPost, "/section/deliver", section, &ans)
	return ans, err
}

// PullImage has the host look for a newer image of profile now, and answers at once. A
// host whose version is older than 1.2 does not know the call.
func (c *Client) PullImage(ctx context.Context, profile string) error {
	ctx, cancel := context.WithTimeout(ctx, quickTimeout+clientSlack)
	defer cancel()
	resp, err := c.send(ctx, c.api, "pull image", http.MethodPost, "/images/pull", &imagePull{Profile: profile})
	if err != nil {
		return err
	}
	httpclient.DrainClose(resp.body)
	return nil
}

// Events calls fn with each event of the host's events stream until ctx
// ends, the host ends the stream (nil) or the link fails. A stream that
// sends no frame for three heartbeats is a failed link, whatever comment
// lines it sends.
func (c *Client) Events(ctx context.Context, fn func(*Event)) error {
	ctx, cancel := context.WithCancelCause(ctx)
	defer cancel(nil)
	errSilent := fmt.Errorf("host API events: no event for %s", 3*heartbeatEvery)
	watchdog := time.AfterFunc(3*heartbeatEvery, func() { cancel(errSilent) })
	defer watchdog.Stop()
	resp, err := c.send(ctx, c.stream, "events", http.MethodGet, "/events", nil)
	if err != nil {
		return errors.Join(err, context.Cause(ctx))
	}
	// Closed, never drained: a peer that broke the grammar may hold the
	// stream open.
	defer resp.body.Close()
	if mt, _, _ := mime.ParseMediaType(resp.typ); resp.status != http.StatusOK || mt != "text/event-stream" {
		return errNoStream
	}
	rd := sse.NewReader(resp.body)
	for {
		f, err := rd.Next()
		if cause := context.Cause(ctx); cause != nil {
			return cause
		}
		if errors.Is(err, io.EOF) {
			return nil
		}
		if err != nil {
			return fmt.Errorf("host API events: %w", err)
		}
		watchdog.Reset(3 * heartbeatEvery)
		if f.Event != "" && !slices.Contains(EventType("").Values(), f.Event) {
			continue // a newer host's
		}
		var ev Event
		if err := decodeEvent(f, &ev); err != nil {
			return err
		}
		fn(&ev)
	}
}

// The events stream's failures name no value a frame carried.
var (
	errNoStream = errors.New("host API events: the answer is not an event stream")
	errBadEvent = errors.New("host API events: a frame is not an event of its name")
)

// decodeEvent reads the data of f, an event of a known type, into ev: the type
// that names f, a time, the instance, and a named runner on a runner event
// alone.
func decodeEvent(f sse.Frame, ev *Event) error {
	if json.Unmarshal(f.Data, ev) != nil || f.Event != string(ev.Type) || ev.Time.IsZero() || ev.InstanceID == "" {
		return errBadEvent
	}
	if ev.Type != EventRunner && ev.Runner != nil || ev.Type == EventRunner && (ev.Runner == nil || ev.Runner.Name == "") {
		return errBadEvent
	}
	return nil
}

// callJSON sends in (nil for no body) and decodes the answer into out,
// bounded by the server's bound plus clientSlack.
func (c *Client) callJSON(ctx context.Context, op string, bound time.Duration, method, path string, in, out any) error {
	ctx, cancel := context.WithTimeout(ctx, bound+clientSlack)
	defer cancel()
	resp, err := c.send(ctx, c.api, op, method, path, in)
	if err != nil {
		return err
	}
	return decodeAnswer(resp.body, op, out)
}

// callBytes answers a body of at most limit bytes and its status.
func (c *Client) callBytes(ctx context.Context, op string, bound time.Duration, method, path string, limit int64) (data []byte, status int, err error) {
	ctx, cancel := context.WithTimeout(ctx, bound+clientSlack)
	defer cancel()
	resp, err := c.send(ctx, c.api, op, method, path, nil)
	if err != nil {
		return nil, 0, err
	}
	defer httpclient.DrainClose(resp.body)
	if data, err = httpclient.ReadLimitedBody(resp.body, limit); err != nil {
		return nil, 0, fmt.Errorf("host API %s: %w", op, err)
	}
	return data, resp.status, nil
}

// answered is a 2xx answer: its body, which the caller closes, its
// Content-Type and its status.
type answered struct {
	body   io.ReadCloser
	typ    string
	status int
}

// send answers a 2xx answer or the error answer's error.
func (c *Client) send(ctx context.Context, hc *http.Client, op, method, path string, in any) (answered, error) {
	var body io.Reader = http.NoBody
	if in != nil {
		// v2 adds no newline and escapes neither HTML nor U+2028 and
		// U+2029, so a section within SectionLimit stays within the host's
		// body cap.
		b, err := jsonv2.Marshal(in)
		if err != nil {
			return answered{}, fmt.Errorf("host API %s: %w", op, err)
		}
		body = bytes.NewReader(b)
	}
	req, err := http.NewRequestWithContext(ctx, method, c.base+path, body)
	if err != nil {
		return answered{}, fmt.Errorf("host API %s: %w", op, err)
	}
	if in != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	resp, err := hc.Do(req) //nolint:bodyclose // a 2xx body goes to the caller, who closes it; any other is drained below
	if err != nil {
		return answered{}, connerr.Wrap("host API "+op, err)
	}
	if resp.StatusCode >= 200 && resp.StatusCode < 300 {
		return answered{body: resp.Body, typ: resp.Header.Get("Content-Type"), status: resp.StatusCode}, nil
	}
	defer httpclient.DrainClose(resp.Body)
	return answered{}, answerError(op, resp)
}

func decodeAnswer(body io.ReadCloser, op string, out any) error {
	defer httpclient.DrainClose(body)
	b, err := httpclient.ReadLimitedBody(body, answerLimit)
	if err != nil {
		return fmt.Errorf("host API %s: %w", op, err)
	}
	if err := json.Unmarshal(b, out); err != nil {
		return fmt.Errorf("host API %s: decoding the answer: %w", op, err)
	}
	return nil
}

// codeUnknown is an error answer that is not the envelope.
const codeUnknown = "unknown"

// answerError maps an error answer back to the error the host's backend
// failed with.
func answerError(op string, resp *http.Response) error {
	b, err := httpclient.ReadLimitedBody(resp.Body, answerLimit)
	if err != nil {
		return &apiError{Op: op, Status: resp.StatusCode, Code: codeUnknown, Message: http.StatusText(resp.StatusCode)}
	}
	env, err := httpwire.DecodeEnvelope(b)
	if err != nil {
		return &apiError{Op: op, Status: resp.StatusCode, Code: codeUnknown, Message: oneLine(string(b))}
	}
	msg := oneLine(env.Message)
	for _, sc := range sentinelCodes {
		if env.Code == sc.code {
			return fmt.Errorf("%w: %s", sc.err, msg)
		}
	}
	switch env.Code {
	case codes.NotReady:
		return &NotReadyError{Reason: Reason(oneLine(env.Reason)), Detail: msg}
	case codes.SectionRefused:
		return &SectionRefusedError{Errors: problemsOf(oneLineFields(env.Fields))}
	default:
		return &apiError{Op: op, Status: resp.StatusCode, Code: string(env.Code), Message: msg, Fields: oneLineFields(env.Fields)}
	}
}

func oneLine(s string) string {
	out, _ := textsafe.SanitizeSingleLineCapped(s, errorTextLimit, "…")
	return out
}

func problemsOf(fs []httpwire.EnvelopeField) []SectionProblem {
	out := make([]SectionProblem, len(fs))
	for i, fe := range fs {
		out[i] = SectionProblem{Path: fe.Path, Message: fe.Message}
	}
	return out
}

func oneLineFields(fs []httpwire.EnvelopeField) []httpwire.EnvelopeField {
	out := make([]httpwire.EnvelopeField, len(fs))
	for i, fe := range fs {
		out[i] = httpwire.EnvelopeField{Path: oneLine(fe.Path), Code: errcode.Code(oneLine(string(fe.Code))), Message: oneLine(fe.Message), Range: fe.Range}
	}
	return out
}
