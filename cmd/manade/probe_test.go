//go:build realjob

package main

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"os"
	"sync"
	"testing"
	"time"

	"github.com/actions/scaleset"
)

// TestProbe asks GitHub which scale sets of an organization get a job: one in the default
// runner group, and ones in groups of their own.
func TestProbe(t *testing.T) {
	gh := realGitHub{repo: "/repos/" + need(t, "GITHUB_REPOSITORY"), key: need(t, "MANADE_TEST_TOKEN")}
	gh.know(t)
	t.Logf("repository %d, place %s", gh.number, gh.place)
	hub := realGitHub{repo: gh.repo, key: need(t, "GH_TOKEN")}
	ctx, cancel := context.WithTimeout(t.Context(), 12*time.Minute)
	defer cancel()
	var wg sync.WaitGroup
	for name, group := range map[string]map[string]any{
		"probe-default":  nil,
		"probe-selected": {"name": "probe-selected", "visibility": "selected", "selected_repository_ids": []int64{gh.number}},
		"probe-all":      {"name": "probe-all", "visibility": "all"},
	} {
		number := 1
		if group != nil {
			ask, _ := json.Marshal(group)
			status, body, err := gh.send(ctx, http.MethodPost, gh.org+"/actions/runner-groups", ask)
			var made struct{ ID int }
			_ = json.Unmarshal(body, &made)
			t.Logf("%s: group %d, %v %s", name, status, err, body)
			if number = made.ID; number == 0 {
				continue
			}
			defer func() {
				status, _, err := gh.send(context.WithoutCancel(ctx), http.MethodDelete, gh.org+"/actions/runner-groups/"+itoa(number), nil)
				t.Logf("%s: group deleted %d %v", name, status, err)
			}()
		}
		c, err := scaleset.NewClientWithPersonalAccessToken(scaleset.NewClientWithPersonalAccessTokenConfig{
			GitHubConfigURL: "https://github.com/" + os.Getenv("GITHUB_REPOSITORY_OWNER"), PersonalAccessToken: gh.key, SystemInfo: scaleset.SystemInfo{System: "manade", Subsystem: "probe"},
		})
		if err != nil {
			t.Fatal(err)
		}
		set, err := c.CreateRunnerScaleSet(ctx, &scaleset.RunnerScaleSet{Name: name, RunnerGroupID: number, Labels: []scaleset.Label{{Name: name, Type: "System"}}, RunnerSetting: scaleset.RunnerSetting{DisableUpdate: true}})
		if err != nil {
			t.Errorf("%s: %v", name, err)
			continue
		}
		defer func() { t.Logf("%s: set deleted %v", name, c.DeleteRunnerScaleSet(context.WithoutCancel(ctx), set.ID)) }()
		text, _ := json.Marshal(set)
		t.Logf("%s: set %s", name, text)
		s, err := c.MessageSessionClient(ctx, set.ID, "probe")
		if err != nil {
			t.Errorf("%s: session %v", name, err)
			continue
		}
		defer func() { t.Logf("%s: session closed %v", name, s.Close(context.WithoutCancel(ctx))) }()
		ask, _ := json.Marshal(map[string]any{"ref": "dev", "inputs": map[string]string{"label": name}})
		status, body, err := hub.send(ctx, http.MethodPost, gh.repo+"/actions/workflows/probe-job.yaml/dispatches", ask)
		t.Logf("%s: job started at %s: %d %v %s", name, time.Now().UTC().Format(time.TimeOnly), status, err, bytes.TrimSpace(body))
		wg.Go(func() {
			last := 0
			for deadline := time.Now().Add(4 * time.Minute); time.Now().Before(deadline); {
				began := time.Now()
				m, err := s.GetMessage(ctx, last, 1)
				switch {
				case err != nil:
					t.Logf("%s: poll %v", name, err)
					time.Sleep(5 * time.Second)
				case m == nil:
					t.Logf("%s: nothing after %s", name, time.Since(began).Round(time.Second))
				default:
					last = m.MessageID
					stats, _ := json.Marshal(m.Statistics)
					t.Logf("%s: at %s available %d assigned %d started %d completed %d, %s", name, time.Now().UTC().Format(time.TimeOnly), len(m.JobAvailableMessages), len(m.JobAssignedMessages), len(m.JobStartedMessages), len(m.JobCompletedMessages), stats)
					_ = s.DeleteMessage(ctx, m.MessageID)
					if len(m.JobAssignedMessages) > 0 {
						return
					}
				}
			}
			t.Logf("%s: NO JOB in four minutes", name)
		})
	}
	wg.Wait()
}

func itoa(n int) string { b, _ := json.Marshal(n); return string(b) }
