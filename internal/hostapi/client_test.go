package hostapi

import (
	"context"
	"errors"
	"io"
	"net"
	"net/http"
	"slices"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"github.com/cplieger/go/sse/v3"
)

// h2cConn answers a client over one prior-knowledge HTTP/2 connection to
// addr, the shape of a host's link.
func h2cConn(t *testing.T, addr string) *Client {
	t.Helper()
	var p http.Protocols
	p.SetUnencryptedHTTP2(true)
	tr := &http.Transport{Protocols: &p}
	cc, err := tr.NewClientConn(t.Context(), "http", addr)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = cc.Close() })
	return NewClient(cc)
}

// linkClient serves b over HTTP/2 and answers a client for it.
func linkClient(t *testing.T, b *fakeBackend) *Client {
	t.Helper()
	var lc net.ListenConfig
	ln, err := lc.Listen(t.Context(), "tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	var p http.Protocols
	p.SetUnencryptedHTTP2(true)
	srv := &http.Server{Handler: NewServer(b, "inst-1", nil).Handler(), Protocols: &p, ReadHeaderTimeout: quickTimeout, ConnContext: OverLink}
	go func() { _ = srv.Serve(ln) }()
	t.Cleanup(func() { _ = srv.Close() })
	return h2cConn(t, ln.Addr().String())
}

func TestClientRoundTrips(t *testing.T) {
	b := &fakeBackend{
		status:  Status{Version: "v1.0.0-dev.11", ProbeDeadline: MillisOf(time.Minute)},
		runners: []Runner{{Name: "r1", State: StateFailed, Reason: "create refused", Orphans: []string{"c9"}}},
		logs:    []byte("one\ntwo\n"),
		diag:    []byte("tar"),
		changes: make(chan Runner),
	}
	c := linkClient(t, b)

	t.Run("status", func(t *testing.T) {
		st, err := c.Status(t.Context())
		if err != nil || st.InstanceID != "inst-1" || st.Version != "v1.0.0-dev.11" || st.ProbeDeadline.Duration() != time.Minute {
			t.Errorf("status = %+v, %v", st, err)
		}
	})
	t.Run("create", func(t *testing.T) {
		req := validRequest()
		a, err := c.LaunchRunner(t.Context(), &req)
		if err != nil || a.InstanceID != "inst-1" || a.Runner.Name != req.RunnerName || a.Runner.RunnerID != req.RunnerID {
			t.Errorf("answer = %+v, %v", a, err)
		}
		if len(b.created) != 1 || !slices.Equal(b.created[0].Agent.Env, req.Agent.Env) {
			t.Errorf("the host received %+v, want the agent %+v as sent", b.created, req.Agent)
		}
	})
	t.Run("list", func(t *testing.T) {
		l, err := c.Runners(t.Context())
		if err != nil || l.InstanceID != "inst-1" || len(l.Runners) != 1 || l.Runners[0].Orphans[0] != "c9" {
			t.Errorf("list = %+v, %v", l, err)
		}
	})
	t.Run("delete without diag", func(t *testing.T) {
		got, err := c.DeleteRunner(t.Context(), "r1", false)
		if err != nil || got != nil || b.diagAsk {
			t.Errorf("delete = %q, %v (diag asked %v)", got, err, b.diagAsk)
		}
	})
	t.Run("delete with diag", func(t *testing.T) {
		got, err := c.DeleteRunner(t.Context(), "r1", true)
		if err != nil || string(got) != "tar" || !b.diagAsk {
			t.Errorf("delete = %q, %v (diag asked %v)", got, err, b.diagAsk)
		}
	})
	t.Run("logs", func(t *testing.T) {
		got, err := c.Logs(t.Context(), "r1", 2)
		if err != nil || string(got) != "one\ntwo\n" {
			t.Errorf("logs = %q, %v", got, err)
		}
	})
	t.Run("probe", func(t *testing.T) {
		rep, err := c.Probe(t.Context(), time.Minute)
		if err != nil || !rep.Proven || rep.InstanceID != "inst-1" {
			t.Errorf("probe = %+v, %v", rep, err)
		}
	})
	t.Run("events", func(t *testing.T) {
		got := make(chan *Event, 8)
		done := make(chan error, 1)
		go func() { done <- c.Events(t.Context(), func(ev *Event) { got <- ev }) }()
		if ev := <-got; ev.Type != eventHeartbeat || ev.InstanceID != "inst-1" {
			t.Errorf("first event = %+v", ev)
		}
		b.changes <- Runner{Name: "r1", State: StateRunning}
		if ev := <-got; ev.Type != EventRunner || ev.Runner == nil || ev.Runner.Name != "r1" {
			t.Errorf("event = %+v", ev)
		}
		close(b.changes)
		if err := <-done; err != nil {
			t.Errorf("Events after the host ended the stream: %v", err)
		}
	})
}

func TestClientTypedErrors(t *testing.T) {
	req := validRequest()
	t.Run("not ready", func(t *testing.T) {
		c := linkClient(t, &fakeBackend{err: &NotReadyError{Profile: "small", Reason: ReasonRefused, Detail: "203.0.113.9 outside allow"}})
		_, err := c.LaunchRunner(t.Context(), &req)
		nr, ok := errors.AsType[*NotReadyError](err)
		if !ok || nr.Profile != "small" || nr.Reason != ReasonRefused || nr.Detail != "203.0.113.9 outside allow" {
			t.Errorf("err = %#v", err)
		}
	})
	t.Run("not ready on one line", func(t *testing.T) {
		c := linkClient(t, &fakeBackend{err: &NotReadyError{Profile: "other", Reason: ReasonPulling, Detail: "pulling\r\nlevel=ERROR forged"}})
		_, err := c.LaunchRunner(t.Context(), &req)
		nr, ok := errors.AsType[*NotReadyError](err)
		if !ok || strings.ContainsAny(err.Error(), "\r\n") || strings.ContainsAny(nr.Detail, "\r\n") || nr.Profile != req.Profile || nr.Reason != ReasonPulling {
			t.Errorf("err = %q (%#v), want one line", err, err)
		}
	})
	for name, sentinel := range map[string]error{"unknown profile": ErrUnknownProfile, "refused profile": ErrProfileRefused} {
		t.Run(name, func(t *testing.T) {
			c := linkClient(t, &fakeBackend{err: sentinel})
			if _, err := c.LaunchRunner(t.Context(), &req); !errors.Is(err, sentinel) {
				t.Errorf("err = %v, want %v", err, sentinel)
			}
		})
	}
	t.Run("unknown runner", func(t *testing.T) {
		c := linkClient(t, &fakeBackend{err: ErrUnknownRunner})
		if _, err := c.Logs(t.Context(), "r1", 5); !errors.Is(err, ErrUnknownRunner) {
			t.Errorf("err = %v", err)
		}
	})
	t.Run("other failures", func(t *testing.T) {
		c := linkClient(t, &fakeBackend{err: errors.New("daemon gone")})
		_, err := c.Runners(t.Context())
		e, ok := errors.AsType[*apiError](err)
		if !ok || e.Status != http.StatusInternalServerError || e.Code != string(codeInternalError) || strings.Contains(e.Message, "daemon gone") {
			t.Errorf("err = %#v", err)
		}
	})
	t.Run("a refusal only a newer host knows", func(t *testing.T) {
		const envelope = `{"code":"disk_encrypted","message":"m","remediation":"r","request_id":"q1"}`
		for _, tc := range []struct {
			body   string
			status int
			want   bool
		}{{envelope, http.StatusConflict, true}, {envelope, http.StatusInternalServerError, false}, {"no such page", http.StatusNotFound, false}} {
			c := rawHost(t, func(w http.ResponseWriter, _ *http.Request) {
				w.Header().Set("Content-Type", "application/json")
				w.WriteHeader(tc.status)
				_, _ = io.WriteString(w, tc.body)
			})
			if _, err := c.LaunchRunner(t.Context(), &req); err == nil || errors.Is(err, ErrRefused) != tc.want {
				t.Errorf("%d %s: err = %v, a refusal %t, want %t", tc.status, tc.body, err, !tc.want, tc.want)
			}
		}
	})
	t.Run("probe past its deadline", func(t *testing.T) {
		c := linkClient(t, &fakeBackend{deadline: 50 * time.Millisecond, probe: func(ctx context.Context) (ProbeReport, error) {
			<-ctx.Done()
			return ProbeReport{}, ctx.Err()
		}})
		if _, err := c.Probe(t.Context(), 50*time.Millisecond); !errors.Is(err, ErrProbeTimeout) {
			t.Errorf("err = %v", err)
		}
	})
	t.Run("probe cancelled by a policy change", func(t *testing.T) {
		c := linkClient(t, &fakeBackend{probe: func(context.Context) (ProbeReport, error) {
			return ProbeReport{}, ErrProbeCancelled
		}})
		if _, err := c.Probe(t.Context(), time.Minute); !errors.Is(err, ErrProbeCancelled) || errors.Is(err, ErrProbeTimeout) {
			t.Errorf("err = %v, want the cancellation", err)
		}
	})
	// silentHost is a client of a host that accepts and never answers.
	silentHost := func(t *testing.T) *Client {
		t.Helper()
		var lc net.ListenConfig
		ln, err := lc.Listen(t.Context(), "tcp", "127.0.0.1:0")
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = ln.Close() })
		go func() {
			for {
				conn, err := ln.Accept()
				if err != nil {
					return
				}
				t.Cleanup(func() { _ = conn.Close() })
			}
		}()
		return h2cConn(t, ln.Addr().String())
	}
	t.Run("a host that never answers its probe", func(t *testing.T) {
		saved := clientSlack
		clientSlack = 20 * time.Millisecond
		t.Cleanup(func() { clientSlack = saved })
		if _, err := silentHost(t).Probe(t.Context(), 30*time.Millisecond); !errors.Is(err, ErrProbeTimeout) || !strings.Contains(err.Error(), "30ms") {
			t.Errorf("err = %v, want the probe timeout named", err)
		}
	})
	t.Run("a caller deadline before the probe's is the caller's", func(t *testing.T) {
		ctx, cancel := context.WithTimeout(t.Context(), 20*time.Millisecond)
		defer cancel()
		if _, err := silentHost(t).Probe(ctx, time.Minute); errors.Is(err, ErrProbeTimeout) || !errors.Is(err, context.DeadlineExceeded) {
			t.Errorf("err = %v, want the caller's deadline, not the probe timeout", err)
		}
	})
	t.Run("probe with no deadline", func(t *testing.T) {
		c := linkClient(t, &fakeBackend{})
		if _, err := c.Probe(t.Context(), 0); err == nil {
			t.Error("a probe with no deadline was sent")
		}
	})
}

func rawHost(t *testing.T, h http.HandlerFunc) *Client {
	t.Helper()
	return NewClient(overH2C(t, h).Transport)
}

func writeRaw(w http.ResponseWriter, chunks ...string) {
	w.Header().Set("Content-Type", "text/event-stream")
	for _, c := range chunks {
		_, _ = io.WriteString(w, c)
		_ = http.NewResponseController(w).Flush()
	}
}

func TestClientEventsRefusesAMalformedFrame(t *testing.T) {
	heartbeat := "event: heartbeat\ndata: {\"type\":\"heartbeat\",\"instance_id\":\"inst-1\",\"time\":\"2026-12-10T00:00:00Z\"}\n\n"
	for name, tc := range map[string]struct {
		want  error
		frame string
	}{
		"not UTF-8":                               {want: sse.ErrInvalidUTF8, frame: "event: runner\ndata: {\"type\":\"runner\",\"x\":\"\xff\"}\n\n"},
		"above the frame bound":                   {want: sse.ErrFrameTooLarge, frame: "event: runner\ndata: " + strings.Repeat("x", sse.MaxFrameBytes) + "\n\n"},
		"cut inside a frame":                      {want: io.ErrUnexpectedEOF, frame: "event: runner\ndata: {"},
		"data that is not an event":               {frame: "event: runner\ndata: {\n\n"},
		"a name that is not its type":             {frame: "event: heartbeat\ndata: {\"type\":\"runner\",\"instance_id\":\"inst-1\"}\n\n"},
		"an unnamed null":                         {frame: "data: null\n\n"},
		"a time that is no time":                  {frame: "event: heartbeat\ndata: {\"type\":\"heartbeat\",\"instance_id\":\"inst-1\",\"time\":\"" + canary + "\"}\n\n"},
		"a runner event with no runner":           {frame: "event: runner\ndata: {\"type\":\"runner\",\"instance_id\":\"inst-1\",\"time\":\"2026-12-10T00:00:00Z\"}\n\n"},
		"a runner event whose runner has no name": {frame: "event: runner\ndata: {\"type\":\"runner\",\"instance_id\":\"inst-1\",\"time\":\"2026-12-10T00:00:00Z\",\"runner\":{\"state\":\"running\"}}\n\n"},
		"a heartbeat carrying a runner":           {frame: "event: heartbeat\ndata: {\"type\":\"heartbeat\",\"instance_id\":\"inst-1\",\"time\":\"2026-12-10T00:00:00Z\",\"runner\":{\"name\":\"r1\"}}\n\n"},
		"an event with no time":                   {frame: "event: heartbeat\ndata: {\"type\":\"heartbeat\",\"instance_id\":\"inst-1\"}\n\n"},
		"an event with no instance":               {frame: "event: heartbeat\ndata: {\"type\":\"heartbeat\",\"time\":\"2026-12-10T00:00:00Z\"}\n\n"},
	} {
		t.Run(name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				c := rawHost(t, func(w http.ResponseWriter, r *http.Request) {
					writeRaw(w, heartbeat, tc.frame)
					if !errors.Is(tc.want, io.ErrUnexpectedEOF) {
						<-r.Context().Done()
					}
				})
				var got []EventType
				start := time.Now()
				err := c.Events(t.Context(), func(ev *Event) { got = append(got, ev.Type) })
				if err == nil || (tc.want != nil && !errors.Is(err, tc.want)) {
					t.Errorf("Events = %v, want a failure (%v)", err, tc.want)
				}
				if err != nil && strings.Contains(err.Error(), canary) {
					t.Error("the failure carries what the frame sent")
				}
				if !slices.Equal(got, []EventType{eventHeartbeat}) {
					t.Errorf("events read %v, want the heartbeat alone", got)
				}
				if took := time.Since(start); took != 0 {
					t.Errorf("Events failed %s after the frame from a peer still open, want at once", took)
				}
			})
		})
	}
}

// A host of a later Minor may send events this client does not know.
func TestClientEventsSkipsANewerHostsEvent(t *testing.T) {
	event := func(typ, rest string) string {
		return "event: " + typ + "\ndata: {\"type\":\"" + typ + "\",\"instance_id\":\"inst-1\",\"time\":\"2026-12-10T00:00:00Z\"" + rest + "}\n\n"
	}
	c := rawHost(t, func(w http.ResponseWriter, _ *http.Request) {
		writeRaw(w, event("heartbeat", ""), event("disk", ",\"free\":1"), event("runner", ",\"runner\":{\"name\":\"r1\"}"))
	})
	var got []EventType
	if err := c.Events(t.Context(), func(ev *Event) { got = append(got, ev.Type) }); err != nil {
		t.Errorf("Events = %v, want the stream read to its end", err)
	}
	if !slices.Equal(got, []EventType{eventHeartbeat, EventRunner}) {
		t.Errorf("events read %v, want the two known ones", got)
	}
}

// canary stands for a value a broken host could put in a frame.
const canary = "CANARY-https://user:pass@example.invalid/x"

// A stream answer that is not a 200 of text/event-stream is no stream.
func TestClientEventsRefusesAnAnswerThatIsNoStream(t *testing.T) {
	for name, answer := range map[string]func(w http.ResponseWriter){
		"no content": func(w http.ResponseWriter) { w.WriteHeader(http.StatusNoContent) },
		"an empty 200 of JSON": func(w http.ResponseWriter) {
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(http.StatusOK)
		},
		"a 200 with no type": func(w http.ResponseWriter) {
			w.Header()["Content-Type"] = nil
			w.WriteHeader(http.StatusOK)
		},
	} {
		t.Run(name, func(t *testing.T) {
			c := rawHost(t, func(w http.ResponseWriter, _ *http.Request) { answer(w) })
			if err := c.Events(t.Context(), func(*Event) {}); err == nil {
				t.Error("Events = nil, want a failure")
			}
		})
	}
	t.Run("a stream type with parameters", func(t *testing.T) {
		c := rawHost(t, func(w http.ResponseWriter, _ *http.Request) {
			w.Header().Set("Content-Type", "text/event-stream; charset=utf-8")
			w.WriteHeader(http.StatusOK)
		})
		if err := c.Events(t.Context(), func(*Event) {}); err != nil {
			t.Errorf("Events = %v, want the stream's end", err)
		}
	})
}

// The silence watchdog resets on each frame and not on comment lines,
// which can arrive with no frame for ever.
func TestClientEventsWatchdogResetsPerFrame(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		const frames = 4
		heartbeat := "event: heartbeat\ndata: {\"type\":\"heartbeat\",\"instance_id\":\"inst-1\",\"time\":\"2026-12-10T00:00:00Z\"}\n\n"
		c := rawHost(t, func(w http.ResponseWriter, r *http.Request) {
			pause := func(d time.Duration) bool {
				select {
				case <-r.Context().Done():
					return false
				case <-time.After(d):
					return true
				}
			}
			for range frames {
				writeRaw(w, heartbeat)
				if !pause(2 * heartbeatEvery) {
					return
				}
			}
			for {
				writeRaw(w, ": idle\n")
				if !pause(heartbeatEvery / 3) {
					return
				}
			}
		})
		start := time.Now()
		n := 0
		err := c.Events(t.Context(), func(*Event) { n++ })
		if err == nil || !strings.Contains(err.Error(), "no event for") || n != frames {
			t.Errorf("Events = %v after %d frames, want the silence after %d", err, n, frames)
		}
		if took, want := time.Since(start), time.Duration(frames-1)*2*heartbeatEvery+3*heartbeatEvery; took != want {
			t.Errorf("the silence was found after %s, want %s: three heartbeats past the last frame", took, want)
		}
	})
}

// The host is asked for a newer image of one profile, which it has to have.
func TestPullImage(t *testing.T) {
	c := linkClient(t, &fakeBackend{})
	if err := c.PullImage(t.Context(), "small"); err != nil {
		t.Error(err)
	}
	if err := c.PullImage(t.Context(), "nobody"); err == nil || !strings.Contains(err.Error(), ErrUnknownProfile.Error()) {
		t.Errorf("a profile that is not there: %v", err)
	}
	if err := linkClient(t, &fakeBackend{err: ErrStarting}).PullImage(t.Context(), "small"); !errors.Is(err, ErrStarting) {
		t.Errorf("a host that starts: %v", err)
	}
}
