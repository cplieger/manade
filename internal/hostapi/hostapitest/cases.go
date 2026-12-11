package hostapitest

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"slices"
	"strings"
	"testing/synctest"
	"time"

	"github.com/cplieger/manade/internal/hostapi"
)

// The names and the secret every case's starts use.
const (
	runnerName  = "contract-runner-1"
	secretValue = "contract-secret-value"
)

// heartbeatEvery is the cadence the contract promises an idle stream.
const heartbeatEvery = 30 * time.Second

// contractCase is one exchange of the contract: given requests the host
// answers 2xx first, then request, answered as want. A case with during or
// wait opens request as a stream, then makes during and waits wait while it
// is open. call makes the case through hostapi's client.
type contractCase struct {
	request func(*Fixture) request
	during  func(*Fixture) request
	call    func(ctx context.Context, c *hostapi.Client, f *Fixture) (any, error)
	name    string
	given   []func(*Fixture) request
	want    answer
	wait    time.Duration
	// ends is a stream the host ends itself once during is made.
	ends bool
}

func startOf(f *Fixture) *hostapi.RunnerRequest {
	return &hostapi.RunnerRequest{
		Profile: f.Profile, RunnerName: runnerName, Scope: "binding-1", RunnerID: 101,
		Agent: hostapi.Agent{Env: []hostapi.EnvVar{
			{Name: "CONTRACT_SECRET", Value: secretValue, Secret: true},
			{Name: "CONTRACT_MODE", Value: "ephemeral"},
		}},
	}
}

func post(edit func(*hostapi.RunnerRequest)) func(*Fixture) request {
	return func(f *Fixture) request {
		req := startOf(f)
		edit(req)
		return request{method: http.MethodPost, target: "/v1/runners", body: req}
	}
}

var start = post(func(*hostapi.RunnerRequest) {})

func callStart(edit func(*hostapi.RunnerRequest)) func(context.Context, *hostapi.Client, *Fixture) (any, error) {
	return func(ctx context.Context, c *hostapi.Client, f *Fixture) (any, error) {
		req := startOf(f)
		edit(req)
		return c.CreateRunner(ctx, req)
	}
}

func get(target string) func(*Fixture) request {
	return func(*Fixture) request { return request{method: http.MethodGet, target: target} }
}

// oversizeSecret makes the secret entry's value break its bound, so the
// refusal is about the value itself.
func oversizeSecret(r *hostapi.RunnerRequest) {
	r.Agent.Env[0].Value = secretValue + strings.Repeat("v", 48<<10)
}

const (
	typeJSON   = "application/json"
	typeEvents = "text/event-stream"
)

var cases = []contractCase{
	{
		name: "a repeated start answers the runner the host holds", given: []func(*Fixture) request{start}, request: start,
		call: callStart(func(*hostapi.RunnerRequest) {}),
		want: answer{status: http.StatusOK, typ: typeJSON, holds: holdsStarted},
	},
	{
		name: "a start's secret is in no list", given: []func(*Fixture) request{start}, request: get("/v1/runners"),
		call: func(ctx context.Context, c *hostapi.Client, _ *Fixture) (any, error) { return c.Runners(ctx) },
		want: answer{status: http.StatusOK, typ: typeJSON, holds: holdsList},
	},
	{
		name: "a start's secret is in no status", given: []func(*Fixture) request{start}, request: get("/v1/status"),
		call: func(ctx context.Context, c *hostapi.Client, _ *Fixture) (any, error) { return c.Status(ctx) },
		want: answer{status: http.StatusOK, typ: typeJSON, holds: holdsStatus},
	},
	{
		name: "a start's secret is in no event", request: get("/v1/events"), during: start,
		call: func(ctx context.Context, c *hostapi.Client, f *Fixture) (any, error) {
			return events(ctx, c, func(ctx context.Context) error {
				_, err := c.CreateRunner(ctx, startOf(f))
				return err
			})
		},
		want: answer{status: http.StatusOK, typ: typeEvents, holds: holdsRunnerEvent},
	},
	{
		name: "a refused start's secret is in no answer", request: post(oversizeSecret), call: callStart(oversizeSecret),
		want: answer{status: http.StatusUnprocessableEntity, code: "runner_refused", fields: []string{"agent.env[0].value"}},
	},
	{
		name: "an idle stream writes a heartbeat at its cadence", request: get("/v1/events"), wait: 2*heartbeatEvery + time.Second,
		call: func(ctx context.Context, c *hostapi.Client, _ *Fixture) (any, error) {
			return events(ctx, c, func(context.Context) error {
				time.Sleep(2*heartbeatEvery + time.Second)
				return nil
			})
		},
		want: answer{status: http.StatusOK, typ: typeEvents, holds: holdsCadence},
	},
	{
		name: "restarting is the stream's last event", request: get("/v1/events"), during: putRestart, ends: true,
		call: func(ctx context.Context, c *hostapi.Client, f *Fixture) (any, error) {
			return endedEvents(ctx, c, func(ctx context.Context) error {
				_, err := c.PutSection(ctx, f.Restart)
				return err
			})
		},
		want: answer{status: http.StatusOK, typ: typeEvents, holds: holdsRestartLast},
	},
}

func putRestart(f *Fixture) request {
	return request{method: http.MethodPut, target: "/v1/section", body: f.Restart}
}

// events reads the client's events stream, runs during once it settles,
// and answers each event read as JSON lines once the host settles again.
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

// endedEvents reads the client's events stream, runs during once it
// settles, and answers each event read as JSON lines once the host ends the
// stream itself, which it must within two heartbeats.
func endedEvents(ctx context.Context, c *hostapi.Client, during func(context.Context) error) ([]byte, error) {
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
	select {
	case err := <-done:
		return lines, err
	case <-time.After(2 * heartbeatEvery):
		return nil, errors.New("the host kept the stream open after its last event")
	}
}

func holdsStatus(f *Fixture, body []byte) error {
	var st hostapi.Status
	if err := json.Unmarshal(body, &st); err != nil {
		return fmt.Errorf("the status %s: %w", body, err)
	}
	if i := slices.IndexFunc(st.Profiles, func(p hostapi.ProfileStatus) bool { return p.Name == f.Profile }); st.InstanceID == "" || i < 0 {
		return fmt.Errorf("the status %s; want the instance and profile %s", body, f.Profile)
	}
	return nil
}

func holdsStarted(f *Fixture, body []byte) error {
	var a hostapi.RunnerAnswer
	if err := json.Unmarshal(body, &a); err != nil {
		return fmt.Errorf("the start's answer %s: %w", body, err)
	}
	r := a.Runner
	if a.InstanceID == "" || r.Name != runnerName || r.Profile != f.Profile || r.Scope != "binding-1" || r.RunnerID != 101 {
		return fmt.Errorf("the start answered %s; want the instance and runner %s of profile %s, scope binding-1, ID 101", body, runnerName, f.Profile)
	}
	if !slices.Contains([]hostapi.RunnerState{hostapi.StateCreating, hostapi.StateStarting, hostapi.StateRunning}, r.State) {
		return fmt.Errorf("the started runner is %s, want creating, starting or running", r.State)
	}
	return nil
}

func holdsList(_ *Fixture, body []byte) error {
	var l hostapi.RunnerList
	if err := json.Unmarshal(body, &l); err != nil {
		return fmt.Errorf("the list %s: %w", body, err)
	}
	if len(l.Runners) != 1 || l.Runners[0].Name != runnerName {
		return fmt.Errorf("the list %s; want runner %s alone", body, runnerName)
	}
	return nil
}

func eventLines(body []byte) ([]hostapi.Event, error) {
	var out []hostapi.Event
	for line := range bytes.Lines(body) {
		var ev hostapi.Event
		if err := json.Unmarshal(bytes.TrimSuffix(line, []byte("\n")), &ev); err != nil {
			return nil, fmt.Errorf("the event %q: %w", line, err)
		}
		out = append(out, ev)
	}
	return out, nil
}

func holdsRunnerEvent(_ *Fixture, body []byte) error {
	evs, err := eventLines(body)
	if err != nil {
		return err
	}
	if !slices.ContainsFunc(evs, func(ev hostapi.Event) bool {
		return ev.Type == hostapi.EventRunner && ev.Runner != nil && ev.Runner.Name == runnerName
	}) {
		return fmt.Errorf("the stream read %s; want a runner event for %s", body, runnerName)
	}
	return nil
}

// holdsCadence wants three heartbeats a cadence apart: the one the stream
// opens on and one per cadence passed.
func holdsCadence(_ *Fixture, body []byte) error {
	evs, err := eventLines(body)
	if err != nil {
		return err
	}
	if len(evs) != 3 || slices.ContainsFunc(evs, func(ev hostapi.Event) bool { return ev.Type != "heartbeat" || ev.InstanceID == "" }) {
		return fmt.Errorf("the idle stream read %s; want three heartbeats with the instance", body)
	}
	for i := 1; i < len(evs); i++ {
		if gap := evs[i].Time.Sub(evs[i-1].Time); gap != heartbeatEvery {
			return fmt.Errorf("heartbeat %d came %s after the one before, want %s", i, gap, heartbeatEvery)
		}
	}
	return nil
}

func holdsRestartLast(_ *Fixture, body []byte) error {
	evs, err := eventLines(body)
	if err != nil {
		return err
	}
	if len(evs) == 0 || evs[len(evs)-1].Type != hostapi.EventRestarting || slices.IndexFunc(evs, func(ev hostapi.Event) bool { return ev.Type == hostapi.EventRestarting }) != len(evs)-1 {
		return fmt.Errorf("the stream read %s; want restarting once, as its last event", body)
	}
	return nil
}
