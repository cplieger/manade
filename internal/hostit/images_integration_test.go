//go:build integration

package hostit

import (
	"encoding/json"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/cplieger/manade/internal/config"
	"github.com/cplieger/manade/internal/hostapi"
	"github.com/cplieger/manade/internal/jobspec"
)

// jobProfile is the profile member name, which runs command on image in place of the
// runner, with what more sets beside the usual.
func jobProfile(t *testing.T, name, image string, more map[string]any, command ...string) string {
	t.Helper()
	all := map[string]any{"image": image, "milli_cpus": 1000, "memory_bytes": int64(3 << 30), "pids": 4096, "max_lifetime_ms": 7200000, "idle_timeout_ms": 600000, "command": command}
	maps.Copy(all, more)
	p, err := json.Marshal(all)
	if err != nil {
		t.Fatal(err)
	}
	return `"` + name + `": ` + string(p)
}

// smokeProfile is a profile that runs image's images/runner-<image>/smoke.sh.
func smokeProfile(t *testing.T, image string) string {
	t.Helper()
	script, err := os.ReadFile(filepath.Join("..", "..", "images", "runner-"+image, "smoke.sh"))
	if err != nil {
		t.Fatal(err)
	}
	command := []string{"/bin/bash", "-c", string(script), "smoke"}
	if image == config.ShippedDocker { // its wrapper starts the job's own daemon first
		return jobProfile(t, image, image, map[string]any{"privileged": true, "allow_privilege_escalation": true}, slices.Concat([]string{"/usr/local/bin/manade-dockerd-run"}, command, []string{"overlay"})...)
	}
	return jobProfile(t, image, image, nil, command...)
}

// TestImages runs the shipped images' smoke tests as runners of an open host,
// each delivered to it over the channel, sudo with the rights that it needs
// and without, and an image of one's own that no registry has. No job leaves a
// volume behind.
func TestImages(t *testing.T) {
	images := []string{"base", "build", "browser", config.ShippedDocker}
	cp := newControlPlane(t)
	h := startHost(t, cp, []string{"ALLOW_OPEN=true"})
	open := `{"egress": {"open": true, "internet": true}}`
	if _, err := h.deliver(1, settings(open)); err != nil {
		t.Fatal(err)
	}
	h.up(hashOf(t, settings(open)))
	profiles := make([]string, 0, len(images))
	for _, name := range images {
		h.load(name)
		profiles = append(profiles, smokeProfile(t, name))
	}
	sudo := map[string]map[string]any{
		"sudo": nil, "sudo-docker-default": {"allow_privilege_escalation": true, "capabilities": []string{"docker-default"}},
		"sudo-its-two": {"allow_privilege_escalation": true, "capabilities": []string{"SETGID", "SETUID"}},
	}
	for name, more := range sudo {
		profiles = append(profiles, jobProfile(t, name, "base", more, "/usr/bin/sudo", "-n", "true"))
	}
	const own = "localhost/manadetest-own:1" // loaded by hand, as docs/machines.md says
	h.inner("create", "--name", "manadetest-own", jobspec.ImageRef(&config.Profile{Image: "base"}, "dev"))
	h.inner("commit", "--change", "VOLUME /scratch", "manadetest-own", own)
	h.inner("rm", "manadetest-own")
	profiles = append(profiles, jobProfile(t, "own", own, nil, "/usr/bin/grep", "-q", " /scratch ", "/proc/self/mountinfo"))
	volumes := h.inner("volume", "ls", "-q")
	if _, err := h.deliver(2, settings(open, profiles...)); err != nil {
		t.Fatal(err)
	}
	h.await("every profile ready", 10*time.Minute, func(st *hostapi.Status) bool {
		return len(st.Profiles) == len(profiles) && !slices.ContainsFunc(st.Profiles, func(p hostapi.ProfileStatus) bool { return !p.Ready })
	})
	for _, name := range images {
		t.Run(name, func(t *testing.T) {
			r, logs := h.run(t, name, 20*time.Minute)
			if *r.ExitCode != 0 || !strings.Contains(logs, "manade-runner "+name+" smoke: ok") {
				t.Fatalf("exit %d, logs:\n%s", *r.ExitCode, logs)
			}
		})
	}
	for name, more := range sudo {
		t.Run(name, func(t *testing.T) {
			if r, logs := h.run(t, name, 2*time.Minute); (*r.ExitCode == 0) != (more != nil) {
				t.Errorf("sudo ended with %d, want it to work: %v; logs:\n%s", *r.ExitCode, more != nil, logs)
			}
		})
	}
	t.Run("own", func(t *testing.T) {
		if r, logs := h.run(t, "own", 2*time.Minute); *r.ExitCode != 0 {
			t.Errorf("a job in an image of one's own ended with %d; logs:\n%s", *r.ExitCode, logs)
		}
	})
	left := h.inner("volume", "ls", "-q")
	for wait := time.Now().Add(time.Minute); left != volumes && time.Now().Before(wait); left = h.inner("volume", "ls", "-q") {
		time.Sleep(time.Second)
	}
	if left != volumes {
		t.Errorf("the jobs left the volumes\n%s\nbefore them there were\n%s", left, volumes)
	}
}
