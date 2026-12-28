//go:build integration

package hostit

import (
	"context"
	"errors"
	"os/exec"
	"slices"
	"testing"
	"time"

	"github.com/cplieger/manade/internal/github"
	"github.com/cplieger/manade/internal/hostapi"
)

// `docker stop` lets the running job end by itself, takes no other
// meanwhile, and then the host exits 0; a second SIGTERM ends host and job
// at once.
func TestDockerStopLetsTheRunningJobFinish(t *testing.T) {
	for _, tc := range []struct {
		name, seconds string
		twice         bool
	}{{"once", "45", false}, {"twice", "250", true}} {
		profile := `"slow": {"image": "base", "milli_cpus": 1000, "memory_bytes": 536870912, "pids": 1024, "max_lifetime_ms": 7200000, "idle_timeout_ms": 600000, "command": ["/bin/sleep", "` + tc.seconds + `"]}`
		t.Run(tc.name, func(t *testing.T) {
			h := startHost(t, newControlPlane(t), nil)
			if _, err := h.deliver(1, settings(`{}`)); err != nil {
				t.Fatal(err)
			}
			h.up(hashOf(t, settings(`{}`)))
			h.load("base")
			if _, err := h.deliver(2, settings(`{}`, profile)); err != nil {
				t.Fatal(err)
			}
			h.await("profile slow ready", 5*time.Minute, func(st *hostapi.Status) bool {
				return slices.ContainsFunc(st.Profiles, func(p hostapi.ProfileStatus) bool { return p.Ready })
			})
			api := h.api()
			exits := make(chan hostapi.Runner, 1)
			go func() {
				_ = api.Events(context.Background(), func(e *hostapi.Event) {
					if e.Runner != nil && e.Runner.State == hostapi.StateExited {
						select {
						case exits <- *e.Runner:
						default:
						}
					}
				})
			}()
			launch := func(name string) error {
				_, err := api.LaunchRunner(t.Context(), &hostapi.RunnerRequest{Profile: "slow", RunnerName: name, Scope: "acme/app", RunnerID: 1, Agent: github.JIT{Config: "unused"}.Agent()})
				return err
			}
			if err := launch("manadetest-slow"); err != nil {
				t.Fatal(err)
			}
			h.awaitRunner("manadetest-slow", func(r *hostapi.Runner, listed bool) bool { return listed && r.State == hostapi.StateRunning })
			stopped := make(chan error, 1)
			go func() { stopped <- exec.Command("docker", "stop", "-t", "300", h.ctr).Run() }()
			h.await("the host to finish", 20*time.Second, func(st *hostapi.Status) bool { return st.Profiles[0].Reason == hostapi.ReasonStopping })
			if nr, ok := errors.AsType[*hostapi.NotReadyError](launch("manadetest-late")); !ok || nr.Reason != hostapi.ReasonStopping {
				t.Errorf("a job sent to a host that finishes: %+v", nr)
			}
			second := time.Now()
			if tc.twice {
				docker(t, "kill", "--signal", "TERM", h.ctr)
			}
			if err := <-stopped; err != nil {
				t.Fatalf("docker stop: %v", err)
			}
			took := time.Since(second)
			if code := docker(t, "inspect", "-f", "{{.State.ExitCode}}", h.ctr); code != "0" {
				t.Errorf("the host exited %s", code)
			}
			if tc.twice {
				if took > time.Minute {
					t.Errorf("a second signal took %s to stop the host", took)
				}
				return
			}
			select {
			case r := <-exits:
				if *r.ExitCode != 0 {
					t.Errorf("the job ended with %d", *r.ExitCode)
				}
			case <-time.After(10 * time.Second):
				t.Error("the job's end never came")
			}
		})
	}
}
