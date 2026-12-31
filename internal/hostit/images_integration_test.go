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

// smokeProfile is a profile that runs image's images/<image>/smoke.sh.
func smokeProfile(t *testing.T, image string) string {
	t.Helper()
	script, err := os.ReadFile(filepath.Join("..", "..", "images", image, "smoke.sh"))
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
// each delivered to it over the channel, and sudo with the rights that it needs
// and without.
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
}
