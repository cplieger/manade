package hostapitest

import (
	"bytes"
	"context"
	"encoding/json"
	"encoding/json/jsontext"
	"errors"
	"fmt"
	"net/http"
	"slices"
	"strings"
	"testing/synctest"

	"github.com/cplieger/manade/internal/hostapi"
)

// The names and the secret every case's starts use.
const (
	runnerName  = "contract-runner-1"
	absentName  = "contract-runner-0"
	secretValue = "contract-secret-value"
)

// contractCase is one exchange of the contract: given requests the host
// answers 2xx first, then request, answered as want. A case with during
// opens request as a stream and makes during while it is open. call makes
// request through hostapi's client; nil for a request the client never
// sends.
type contractCase struct {
	request func(*Fixture) request
	during  func(*Fixture) request
	call    func(ctx context.Context, c *hostapi.Client, f *Fixture) (any, error)
	name    string
	given   []func(*Fixture) request
	want    answer
}

func startOf(f *Fixture) *hostapi.RunnerRequest {
	return &hostapi.RunnerRequest{
		Profile: f.Profile, RunnerName: runnerName, Scope: "binding-1", RunnerID: 101,
		Agent: hostapi.Agent{Kind: f.AgentKind, Env: []hostapi.EnvVar{
			{Name: "CONTRACT_SECRET", Value: secretValue, Secret: true},
			{Name: "CONTRACT_MODE", Value: "ephemeral"},
		}},
	}
}

func post(edit func(*hostapi.RunnerRequest, *Fixture)) func(*Fixture) request {
	return func(f *Fixture) request {
		req := startOf(f)
		edit(req, f)
		return request{method: http.MethodPost, target: "/v1/runners", body: req}
	}
}

var start = post(func(*hostapi.RunnerRequest, *Fixture) {})

func callStart(edit func(*hostapi.RunnerRequest, *Fixture)) func(context.Context, *hostapi.Client, *Fixture) (any, error) {
	return func(ctx context.Context, c *hostapi.Client, f *Fixture) (any, error) {
		req := startOf(f)
		edit(req, f)
		return c.CreateRunner(ctx, req)
	}
}

func get(target string) func(*Fixture) request {
	return func(*Fixture) request { return request{method: http.MethodGet, target: target} }
}

func deleteOf(name string) func(*Fixture) request {
	return func(*Fixture) request { return request{method: http.MethodDelete, target: "/v1/runners/" + name} }
}

// atBounds is a start at every bound of its agent: the longest runner name,
// 16 entries, each name 128 bytes, one value 48 KiB.
func atBounds(req *hostapi.RunnerRequest, _ *Fixture) {
	req.RunnerName = runnerName + strings.Repeat("x", 64-len(runnerName))
	req.Agent.Env = req.Agent.Env[:1]
	for i := range 15 {
		req.Agent.Env = append(req.Agent.Env, hostapi.EnvVar{Name: fmt.Sprintf("N%s%02d", strings.Repeat("N", 125), i)})
	}
	req.Agent.Env[15].Value = strings.Repeat("v", 48<<10)
}

// refusals are the start's fields no host serves, each a 400 naming its
// path.
var refusals = []struct {
	edit func(*hostapi.RunnerRequest, *Fixture)
	name string
	path string
}{
	{func(r *hostapi.RunnerRequest, _ *Fixture) { r.Profile = "" }, "an empty profile", "profile"},
	{func(r *hostapi.RunnerRequest, _ *Fixture) { r.RunnerName = "-contract" }, "a runner name Docker refuses", "runner_name"},
	{func(r *hostapi.RunnerRequest, _ *Fixture) { r.RunnerName = strings.Repeat("r", 65) }, "a runner name of 65 bytes", "runner_name"},
	{func(r *hostapi.RunnerRequest, _ *Fixture) { r.Scope = "" }, "an empty scope", "scope"},
	{func(r *hostapi.RunnerRequest, _ *Fixture) { r.RunnerID = 0 }, "no runner ID", "runner_id"},
	{func(r *hostapi.RunnerRequest, _ *Fixture) { r.Agent.Kind = "" }, "an empty agent kind", pathKind},
	{func(r *hostapi.RunnerRequest, _ *Fixture) { r.Agent.Kind = "Contract" }, "an agent kind with a capital", pathKind},
	{func(r *hostapi.RunnerRequest, _ *Fixture) { r.Agent.Kind = "a" + strings.Repeat("b", 63) }, "an agent kind of 64 bytes", pathKind},
	{func(r *hostapi.RunnerRequest, _ *Fixture) { r.Agent.Env = []hostapi.EnvVar{} }, "no environment", "agent.env"},
	{func(r *hostapi.RunnerRequest, _ *Fixture) {
		for i := range 16 {
			r.Agent.Env = append(r.Agent.Env, hostapi.EnvVar{Name: fmt.Sprintf("EXTRA_%d", i)})
		}
	}, "18 entries", "agent.env"},
	{func(r *hostapi.RunnerRequest, _ *Fixture) { r.Agent.Env[0].Name = "contract_secret" }, "a lowercase name", pathFirstName},
	{func(r *hostapi.RunnerRequest, _ *Fixture) { r.Agent.Env[0].Name = "1ST" }, "a name opening with a digit", pathFirstName},
	{func(r *hostapi.RunnerRequest, _ *Fixture) { r.Agent.Env[0].Name = "A=B" }, "a name holding =", pathFirstName},
	{func(r *hostapi.RunnerRequest, _ *Fixture) { r.Agent.Env[0].Name = strings.Repeat("N", 129) }, "a name of 129 bytes", pathFirstName},
	{func(r *hostapi.RunnerRequest, _ *Fixture) { r.Agent.Env[1].Name = r.Agent.Env[0].Name }, "a name set twice", "agent.env[1].name"},
	{func(r *hostapi.RunnerRequest, _ *Fixture) { r.Agent.Env[1].Value = strings.Repeat("v", 48<<10+1) }, "a value over 48 KiB", "agent.env[1].value"},
}

// malformed are start bodies no host reads, each a 400 with no field.
var malformed = []struct {
	name string
	body string
}{
	{"a body that is not JSON", `{"profile": `},
	{"an unknown field", `{"profile": "small", "image": "any"}`},
	{"two objects", `{} {}`},
	{"a body over 64 KiB", `{"profile": "` + strings.Repeat("p", 64<<10) + `"}`},
}

const (
	codeBadRequest = "bad_request"
	pathKind       = "agent.kind"
	pathFirstName  = "agent.env[0].name"
	typeJSON       = "application/json"
	typeText       = "text/plain; charset=utf-8"
	typeEvents     = "application/x-ndjson"
)

var cases = func() []contractCase {
	cs := make([]contractCase, 0, 24+len(refusals)+len(malformed))
	cs = append(cs, []contractCase{
		{
			name: "the status names the instance, the section and the profile's agent", request: get("/v1/status"),
			call: func(ctx context.Context, c *hostapi.Client, _ *Fixture) (any, error) { return c.Status(ctx) },
			want: answer{status: http.StatusOK, typ: typeJSON, holds: holdsStatus},
		},
		{
			name: "a start is accepted at once", request: start,
			call: callStart(func(*hostapi.RunnerRequest, *Fixture) {}),
			want: answer{status: http.StatusOK, typ: typeJSON, holds: holdsStarted(runnerName)},
		},
		{
			name: "a repeated start answers the runner the host holds", given: []func(*Fixture) request{start}, request: start,
			call: callStart(func(*hostapi.RunnerRequest, *Fixture) {}),
			want: answer{status: http.StatusOK, typ: typeJSON, holds: holdsStarted(runnerName)},
		},
		{
			name: "a start at every bound is accepted", request: post(atBounds), call: callStart(atBounds),
			want: answer{status: http.StatusOK, typ: typeJSON, holds: holdsStarted(runnerName + strings.Repeat("x", 64-len(runnerName)))},
		},
		{
			name: "a profile the host does not define", request: post(func(r *hostapi.RunnerRequest, _ *Fixture) { r.Profile = "contract-undefined" }),
			call: callStart(func(r *hostapi.RunnerRequest, _ *Fixture) { r.Profile = "contract-undefined" }),
			want: answer{status: http.StatusNotFound, code: "unknown_profile", is: hostapi.ErrUnknownProfile},
		},
		{
			name: "an agent of another kind than the image's", request: post(otherKind), call: callStart(otherKind),
			want: answer{status: http.StatusConflict, code: "agent_kind_mismatch", is: hostapi.ErrAgentKindMismatch},
		},
		{
			name: "an empty host lists no runner", request: get("/v1/runners"),
			call: func(ctx context.Context, c *hostapi.Client, _ *Fixture) (any, error) { return c.Runners(ctx) },
			want: answer{status: http.StatusOK, typ: typeJSON, holds: holdsList()},
		},
		{
			name: "the list holds a started runner", given: []func(*Fixture) request{start}, request: get("/v1/runners"),
			call: func(ctx context.Context, c *hostapi.Client, _ *Fixture) (any, error) { return c.Runners(ctx) },
			want: answer{status: http.StatusOK, typ: typeJSON, holds: holdsList(runnerName)},
		},
		{
			name: "a deleted runner leaves the list", given: []func(*Fixture) request{start, deleteOf(runnerName)}, request: get("/v1/runners"),
			call: func(ctx context.Context, c *hostapi.Client, _ *Fixture) (any, error) { return c.Runners(ctx) },
			want: answer{status: http.StatusOK, typ: typeJSON, holds: holdsList()},
		},
		{
			name: "a started runner is deleted", given: []func(*Fixture) request{start}, request: deleteOf(runnerName),
			call: func(ctx context.Context, c *hostapi.Client, _ *Fixture) (any, error) {
				return c.DeleteRunner(ctx, runnerName, false)
			},
			want: answer{status: http.StatusNoContent, holds: holdsEmpty},
		},
		{
			name: "deleting a runner the host does not hold is no error", request: deleteOf(absentName),
			call: func(ctx context.Context, c *hostapi.Client, _ *Fixture) (any, error) {
				return c.DeleteRunner(ctx, absentName, false)
			},
			want: answer{status: http.StatusNoContent, holds: holdsEmpty},
		},
		{
			name: "a started runner's log tail", given: []func(*Fixture) request{start}, request: get("/v1/runners/" + runnerName + "/logs?tail=2"),
			call: func(ctx context.Context, c *hostapi.Client, _ *Fixture) (any, error) {
				return c.Logs(ctx, runnerName, 2)
			},
			want: answer{status: http.StatusOK, typ: typeText, holds: holdsTail(2)},
		},
		{
			name: "the log of a runner the host does not hold", request: get("/v1/runners/" + absentName + "/logs?tail=2"),
			call: func(ctx context.Context, c *hostapi.Client, _ *Fixture) (any, error) {
				return c.Logs(ctx, absentName, 2)
			},
			want: answer{status: http.StatusNotFound, code: "unknown_runner", is: hostapi.ErrUnknownRunner},
		},
		{
			name: "a log path naming no runner", request: get("/v1/runners/-contract/logs?tail=2"),
			call: func(ctx context.Context, c *hostapi.Client, _ *Fixture) (any, error) {
				return c.Logs(ctx, "-contract", 2)
			},
			want: answer{status: http.StatusBadRequest, code: codeBadRequest},
		},
		{
			name: "the events stream opens on a heartbeat", request: get("/v1/events"), during: get("/v1/status"),
			call: func(ctx context.Context, c *hostapi.Client, _ *Fixture) (any, error) {
				return events(ctx, c, func(context.Context) error { return nil })
			},
			want: answer{status: http.StatusOK, typ: typeEvents, holds: holdsHeartbeat},
		},
		{
			name: "a start while the stream is open is a runner line", request: get("/v1/events"), during: start,
			call: func(ctx context.Context, c *hostapi.Client, f *Fixture) (any, error) {
				return events(ctx, c, func(ctx context.Context) error {
					_, err := c.CreateRunner(ctx, startOf(f))
					return err
				})
			},
			want: answer{status: http.StatusOK, typ: typeEvents, holds: holdsRunnerLine},
		},
		{
			name: "the section the host runs is applied again", request: putSection(func(f *Fixture) *hostapi.Section { return f.Section }),
			call: func(ctx context.Context, c *hostapi.Client, f *Fixture) (any, error) {
				return c.PutSection(ctx, f.Section)
			},
			want: answer{status: http.StatusOK, typ: typeJSON, holds: holdsApplied},
		},
		{
			name: "settings that are not an object", request: putSection(func(*Fixture) *hostapi.Section { return notAnObject }),
			call: func(ctx context.Context, c *hostapi.Client, _ *Fixture) (any, error) {
				return c.PutSection(ctx, notAnObject)
			},
			want: answer{status: http.StatusBadRequest, code: codeBadRequest},
		},
	}...)
	for _, tail := range []struct {
		query string
		lines int
	}{{"0", 0}, {"1001", 1001}, {"two", -1}} {
		tc := contractCase{
			name: "a log tail of " + tail.query, given: []func(*Fixture) request{start}, request: get("/v1/runners/" + runnerName + "/logs?tail=" + tail.query),
			want: answer{status: http.StatusBadRequest, code: codeBadRequest},
		}
		if tail.lines >= 0 {
			tc.call = func(ctx context.Context, c *hostapi.Client, _ *Fixture) (any, error) {
				return c.Logs(ctx, runnerName, tail.lines)
			}
		}
		cs = append(cs, tc)
	}
	for _, r := range refusals {
		cs = append(cs, contractCase{
			name: "a start with " + r.name, request: post(r.edit), call: callStart(r.edit),
			want: answer{status: http.StatusBadRequest, code: codeBadRequest, fields: []string{r.path}},
		})
	}
	for _, m := range malformed {
		cs = append(cs, contractCase{
			name: "a start with " + m.name,
			request: func(*Fixture) request {
				return request{method: http.MethodPost, target: "/v1/runners", raw: []byte(m.body)}
			},
			want: answer{status: http.StatusBadRequest, code: codeBadRequest},
		})
	}
	return cs
}()

func otherKind(r *hostapi.RunnerRequest, f *Fixture) { r.Agent.Kind = f.AgentKind + "-other" }

var notAnObject = &hostapi.Section{Revision: 2, Settings: jsontext.Value(`[1]`)}

func putSection(sec func(*Fixture) *hostapi.Section) func(*Fixture) request {
	return func(f *Fixture) request { return request{method: http.MethodPut, target: "/v1/section", body: sec(f)} }
}

// events reads the client's events stream, runs during once it settles,
// and answers each line read as JSON lines once the host settles again.
func events(ctx context.Context, c *hostapi.Client, during func(context.Context) error) ([]byte, error) {
	sctx, cancel := context.WithCancel(ctx)
	defer cancel()
	var lines []byte
	done := make(chan error, 1)
	go func() {
		done <- c.Events(sctx, func(ev *hostapi.Event) {
			b, _ := json.Marshal(ev)
			lines = append(append(lines, b...), '\n')
		})
	}()
	synctest.Wait()
	if err := during(ctx); err != nil {
		return nil, err
	}
	synctest.Wait()
	cancel()
	if err := <-done; err != nil && !errors.Is(err, context.Canceled) {
		return nil, err
	}
	return lines, nil
}

func holdsStatus(f *Fixture, body []byte) error {
	var st hostapi.Status
	if err := json.Unmarshal(body, &st); err != nil {
		return fmt.Errorf("the status %s: %w", body, err)
	}
	hash, err := f.Section.Hash()
	if err != nil {
		return err
	}
	if st.InstanceID == "" || st.Version == "" || st.Section.State != hostapi.SectionRunning || st.Section.Hash != hash {
		return fmt.Errorf("the status names instance %q, version %q, section %+v; want both set and section %s applied", st.InstanceID, st.Version, st.Section, hash)
	}
	i := slices.IndexFunc(st.Profiles, func(p hostapi.ProfileStatus) bool { return p.Name == f.Profile })
	if i < 0 || !st.Profiles[i].Ready || st.Profiles[i].AgentKind != f.AgentKind {
		return fmt.Errorf("the status's profiles %+v; want %s ready, running agent %s", st.Profiles, f.Profile, f.AgentKind)
	}
	return nil
}

func holdsStarted(name string) func(*Fixture, []byte) error {
	return func(f *Fixture, body []byte) error {
		var a hostapi.RunnerAnswer
		if err := json.Unmarshal(body, &a); err != nil {
			return fmt.Errorf("the start's answer %s: %w", body, err)
		}
		r := a.Runner
		if a.InstanceID == "" || r.Name != name || r.Profile != f.Profile || r.Scope != "binding-1" || r.RunnerID != 101 {
			return fmt.Errorf("the start answered %s; want the instance and runner %s of profile %s, scope binding-1, ID 101", body, name, f.Profile)
		}
		if !slices.Contains([]hostapi.RunnerState{hostapi.StateCreating, hostapi.StateStarting, hostapi.StateRunning}, r.State) {
			return fmt.Errorf("the started runner is %s, want creating, starting or running", r.State)
		}
		return nil
	}
}

func holdsList(names ...string) func(*Fixture, []byte) error {
	return func(_ *Fixture, body []byte) error {
		var l struct {
			Runners    *[]hostapi.Runner `json:"runners"`
			InstanceID string            `json:"instance_id"`
		}
		if err := json.Unmarshal(body, &l); err != nil {
			return fmt.Errorf("the list %s: %w", body, err)
		}
		if l.InstanceID == "" || l.Runners == nil {
			return fmt.Errorf("the list %s; want the instance and a runners array", body)
		}
		got := make([]string, len(*l.Runners))
		for i := range *l.Runners {
			got[i] = (*l.Runners)[i].Name
		}
		if !slices.Equal(got, names) {
			return fmt.Errorf("the list names %q, want %q", got, names)
		}
		return nil
	}
}

func holdsEmpty(_ *Fixture, body []byte) error {
	if len(body) != 0 {
		return fmt.Errorf("the answer holds %q, want no body", body)
	}
	return nil
}

func holdsTail(lines int) func(*Fixture, []byte) error {
	return func(_ *Fixture, body []byte) error {
		if len(body) > 0 && (body[len(body)-1] != '\n' || bytes.Count(body, []byte("\n")) > lines) {
			return fmt.Errorf("the tail %q; want at most %d lines, each ending in a newline", body, lines)
		}
		return nil
	}
}

func eventLines(body []byte) ([]hostapi.Event, error) {
	var out []hostapi.Event
	for line := range bytes.Lines(body) {
		var ev hostapi.Event
		if err := json.Unmarshal(bytes.TrimSuffix(line, []byte("\n")), &ev); err != nil {
			return nil, fmt.Errorf("the events line %q: %w", line, err)
		}
		out = append(out, ev)
	}
	return out, nil
}

func holdsHeartbeat(_ *Fixture, body []byte) error {
	evs, err := eventLines(body)
	if err != nil {
		return err
	}
	if len(evs) == 0 || evs[0].Type != "heartbeat" || evs[0].Runner != nil || evs[0].InstanceID == "" || evs[0].Time.IsZero() {
		return fmt.Errorf("the stream opened on %+v; want a heartbeat with the instance and a time", evs)
	}
	return nil
}

func holdsRunnerLine(_ *Fixture, body []byte) error {
	evs, err := eventLines(body)
	if err != nil {
		return err
	}
	if !slices.ContainsFunc(evs, func(ev hostapi.Event) bool {
		return ev.Type == hostapi.EventRunner && ev.Runner != nil && ev.Runner.Name == runnerName && ev.InstanceID != ""
	}) {
		return fmt.Errorf("the stream read %s; want a runner line for %s", body, runnerName)
	}
	return nil
}

func holdsApplied(f *Fixture, body []byte) error {
	var a hostapi.SectionAnswer
	if err := json.Unmarshal(body, &a); err != nil {
		return fmt.Errorf("the section's answer %s: %w", body, err)
	}
	hash, err := f.Section.Hash()
	if err != nil {
		return err
	}
	if a.Applies != hostapi.SectionApplied || a.Hash != hash {
		return fmt.Errorf("the section answered %+v, want applied with hash %s", a, hash)
	}
	return nil
}
