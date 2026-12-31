//go:build integration

// Package hostit runs runner hosts from the built host image on the
// machine's Docker and drives them as the control plane does: each host
// dials the hosts socket of a relay to the test, and the test calls its API
// over that connection. It needs the docker CLI, a daemon that runs
// privileged containers, and the images CI's docker job bakes (or a local
// build of them, each tagged manade-<folder>:test, and the root Dockerfile
// tagged as MANADE_APP_IMAGE names, default ci-smoke:latest):
//
//	docker buildx bake --load
//	docker tag ghcr.io/escarcelle/manade-host:dev manade-host:test
//	(and so on for runner-base, runner-build and runner-browser)
//	docker build -t ci-smoke:latest .
//	go test -tags integration ./internal/hostit/
package hostit

import (
	"bytes"
	"cmp"
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json/jsontext"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/cplieger/manade/internal/config"
	"github.com/cplieger/manade/internal/github"
	"github.com/cplieger/manade/internal/hostapi"
	"github.com/cplieger/manade/internal/hostlink"
	"github.com/cplieger/manade/internal/jobspec"
)

// baked is the name that the CI and a local build give image name for the tests: that of its
// folder below images/, where a runner image is runner-<name>.
func baked(name string) string {
	if name != "host" {
		name = "runner-" + name
	}
	return "manade-" + name + ":test"
}

// appImage is the control plane's image.
func appImage() string { return cmp.Or(os.Getenv("MANADE_APP_IMAGE"), "ci-smoke:latest") }

// innerSocket is the host's own daemon, inside its container.
const innerSocket = "unix:///run/docker.sock"

// controlPlane is the test's side of the host channel: the volume that
// holds the hosts socket, which each host mounts where the control plane does.
type controlPlane struct {
	srv *hostlink.Server
	vol string
}

// newControlPlane serves the host channel in the test. A host talks only to
// a socket the control plane's user listens on, which the test is not, so
// testdata/relay stands between them in a container of the control plane's
// image.
func newControlPlane(t *testing.T) *controlPlane {
	t.Helper()
	needImage(t, appImage())
	dir := t.TempDir()
	sock, bin := filepath.Join(dir, "test.sock"), filepath.Join(dir, "relay")
	ln, err := hostlink.ListenSocket(sock)
	if err != nil {
		t.Fatal(err)
	}
	id := randHex(t)
	cp := &controlPlane{srv: hostlink.NewServer(&hostlink.ServerOptions{Log: slog.New(slog.NewTextHandler(os.Stderr, nil))}), vol: "manadetest-sock-" + id}
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() { done <- cp.srv.Serve(ctx, ln) }()
	t.Cleanup(func() {
		cancel()
		if err := <-done; err != nil {
			t.Errorf("the hosts listener: %v", err)
		}
	})
	build := exec.CommandContext(t.Context(), "go", "build", "-o", bin, "./testdata/relay")
	build.Env = append(os.Environ(), "CGO_ENABLED=0")
	if out, err := build.CombinedOutput(); err != nil {
		t.Fatalf("building the relay: %v: %s", err, out)
	}
	// The relay runs as another user than the test.
	for path, mode := range map[string]os.FileMode{dir: 0o755, bin: 0o755, sock: 0o666} {
		if err := os.Chmod(path, mode); err != nil {
			t.Fatal(err)
		}
	}
	relay := "manadetest-relay-" + id
	t.Cleanup(func() {
		if t.Failed() {
			out, _ := exec.Command("docker", "logs", "--tail", "50", relay).CombinedOutput()
			t.Logf("relay log:\n%s", out)
		}
		for _, args := range [][]string{{"rm", "-f", relay}, {"volume", "rm", "-f", cp.vol}} {
			if out, err := exec.Command("docker", args...).CombinedOutput(); err != nil {
				t.Errorf("docker %s: %v: %s", strings.Join(args, " "), err, out)
			}
		}
	})
	docker(t, "run", "-d", "--name", relay, "--network", "none", "-v", cp.vol+":"+filepath.Dir(hostlink.SocketPath), "-v", dir+":/t",
		"--entrypoint", "/t/relay", appImage(), "/t/test.sock", hostlink.SocketPath)
	return cp
}

// host is one runner host container connected to srv.
type host struct {
	t       *testing.T
	srv     *hostlink.Server
	name    string
	ctr     string
	stopped bool
}

// startHost runs host default from the baked host image with env and the
// docker run flags extra, and waits for its connection. ghcr.io resolves to
// loopback in the host, so its daemon never replaces a loaded image with
// the registry's copy, which is not this tree's.
func startHost(t *testing.T, cp *controlPlane, env []string, extra ...string) *host {
	t.Helper()
	needImage(t, baked("host"))
	h := &host{t: t, srv: cp.srv, name: "default", ctr: "manadetest-hostit-" + randHex(t)}
	args := []string{
		"create", "--name", h.ctr, "--privileged", cgroupns(t),
		"--memory=8g", "--add-host=ghcr.io:127.0.0.1", "-e", "LOG_LEVEL=debug",
		"-v", cp.vol + ":" + filepath.Dir(hostlink.SocketPath), "-v", "/var/lib/docker",
	}
	for _, e := range env {
		args = append(args, "-e", e)
	}
	args = append(append(args, extra...), baked("host"))
	t.Cleanup(h.stop) // first: a call that fails can leave the container
	docker(t, args...)
	seedDomains(t, h.ctr)
	docker(t, "start", h.ctr)
	h.link("")
	return h
}

// seedDomains gives the created host ctr a saved copy of GitHub's domain
// list, which an internet: false host starts with when GitHub, asked without
// an account, refuses the runner's address another read.
func seedDomains(t *testing.T, ctr string) {
	t.Helper()
	dir := filepath.Join(t.TempDir(), "manade")
	if err := os.Mkdir(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	list := `{"read_at": "2026-12-27T00:00:00Z", "full_domains": ["api.github.com", "github.com", "ghcr.io"], "wildcard_domains": ["*.actions.githubusercontent.com"]}`
	if err := os.WriteFile(filepath.Join(dir, "github-domains.json"), []byte(list), 0o600); err != nil {
		t.Fatal(err)
	}
	docker(t, "cp", dir, ctr+":/var/lib/docker/")
}

// stop prints the host's log tail when the test failed, then removes the
// container and its anonymous data volume; a second call does nothing.
func (h *host) stop() {
	if h.stopped {
		return
	}
	h.stopped = true
	if h.t.Failed() {
		out, _ := exec.Command("docker", "logs", "--tail", "200", h.ctr).CombinedOutput()
		h.t.Logf("host %s log:\n%s", h.ctr, out)
	}
	if out, err := exec.Command("docker", "rm", "-f", "-v", h.ctr).CombinedOutput(); err != nil {
		h.t.Errorf("removing host %s: %v: %s", h.ctr, err, out)
	}
}

// link waits for the host's connection from an instance other than not.
func (h *host) link(not string) *hostlink.Link {
	h.t.Helper()
	for deadline := time.Now().Add(3 * time.Minute); time.Now().Before(deadline); {
		if l, ok := h.srv.Link(h.name); ok && l.Instance != not {
			return l
		}
		time.Sleep(time.Second)
	}
	h.t.Fatalf("host %s did not connect", h.ctr)
	return nil
}

// api is the host's API over its current connection.
func (h *host) api() *hostapi.Client { return h.link("").API }

// deliver puts the section settings at revision rev, again while the host
// answers that it is starting or applying, as the control plane does.
func (h *host) deliver(rev uint64, settings string) (hostapi.SectionAnswer, error) {
	h.t.Helper()
	sec := &hostapi.Section{Revision: hostapi.Revision(rev), Settings: jsontext.Value(settings)}
	for deadline := time.Now().Add(5 * time.Minute); ; {
		ctx, cancel := context.WithTimeout(h.t.Context(), 2*time.Minute)
		ans, err := h.api().DeliverSection(ctx, sec)
		cancel()
		if (!errors.Is(err, hostapi.ErrStarting) && !errors.Is(err, hostapi.ErrApplying)) || time.Now().After(deadline) {
			return ans, err
		}
		time.Sleep(2 * time.Second)
	}
}

// await polls the host's status until ok holds, failing the test past
// within.
func (h *host) await(what string, within time.Duration, ok func(*hostapi.Status) bool) *hostapi.Status {
	h.t.Helper()
	deadline := time.Now().Add(within)
	var last error
	for time.Now().Before(deadline) {
		ctx, cancel := context.WithTimeout(h.t.Context(), 10*time.Second)
		st, err := h.api().Status(ctx)
		cancel()
		if err == nil && ok(&st) {
			return &st
		}
		if err != nil {
			last = err
		} else {
			last = fmt.Errorf("section %+v, profiles %+v", st.Section, st.Profiles)
		}
		time.Sleep(2 * time.Second)
	}
	h.t.Fatalf("host %s: waited %s for %s; last: %v", h.ctr, within, what, last)
	return nil
}

// up waits for the host to run the section of hash, its rules loaded.
func (h *host) up(hash string) *hostapi.Status {
	h.t.Helper()
	return h.await("it to run its section", 5*time.Minute, func(st *hostapi.Status) bool {
		return st.Section.State == hostapi.SectionRunning && st.Section.Hash == hash && st.PolicyHash != ""
	})
}

// load copies baked image name from the machine's daemon into the host's,
// tagged only as the host resolves a profile on it.
func (h *host) load(name string) {
	h.t.Helper()
	needImage(h.t, baked(name))
	save := exec.CommandContext(h.t.Context(), "docker", "save", baked(name))
	load := exec.CommandContext(h.t.Context(), "docker", "exec", "-i", h.ctr, "docker", "-H", innerSocket, "load", "-q")
	pipe, err := save.StdoutPipe()
	if err != nil {
		h.t.Fatal(err)
	}
	var saveErr, loadOut bytes.Buffer
	save.Stderr, load.Stdin, load.Stdout, load.Stderr = &saveErr, pipe, &loadOut, &loadOut
	if err := save.Start(); err != nil {
		h.t.Fatal(err)
	}
	loadErr := load.Run()
	// A load can end before it has read all: with nobody at the pipe, save
	// would wait for ever.
	_, _ = io.Copy(io.Discard, pipe)
	if err := save.Wait(); err != nil || loadErr != nil {
		h.t.Fatalf("loading %s into host %s: save %v: %s; load %v: %s", name, h.ctr, err, saveErr.Bytes(), loadErr, loadOut.Bytes())
	}
	ref := jobspec.ImageRef(&config.Profile{Image: name}, "dev")
	h.inner("tag", baked(name), ref)
	h.inner("image", "rm", baked(name))
}

// inner runs the docker CLI against the host's own daemon.
func (h *host) inner(args ...string) string {
	h.t.Helper()
	return docker(h.t, append([]string{"exec", h.ctr, "docker", "-H", innerSocket}, args...)...)
}

// run starts a runner of profile, waits for it to exit within, and answers
// it as the host lists it exited, and its log tail; the runner is deleted
// when t ends.
func (h *host) run(t *testing.T, profile string, within time.Duration) (exited hostapi.Runner, logs string) {
	t.Helper()
	name := "manadetest-" + profile + "-" + randHex(t)
	req := &hostapi.RunnerRequest{Profile: profile, RunnerName: name, Scope: "acme/app", RunnerID: 1, Agent: github.JIT{Config: "unused"}.Agent()}
	if _, err := h.api().LaunchRunner(t.Context(), req); err != nil {
		t.Fatalf("POST /runners/launch for %s: %v", profile, err)
	}
	t.Cleanup(func() {
		if _, err := h.api().DeleteRunner(context.Background(), name, false); err != nil {
			t.Errorf("DELETE runner %s: %v", name, err)
		}
	})
	for deadline := time.Now().Add(within); time.Now().Before(deadline); time.Sleep(5 * time.Second) {
		l, err := h.api().Runners(t.Context())
		if err != nil {
			t.Fatalf("GET /runners/all: %v", err)
		}
		for _, r := range l.Runners {
			if r.Name != name {
				continue
			}
			switch r.State {
			case hostapi.StateFailed:
				t.Fatalf("runner %s failed: %s", name, r.Reason)
			case hostapi.StateExited:
				out, err := h.api().Logs(t.Context(), name, 100)
				if err != nil {
					t.Fatalf("logs of %s: %v", name, err)
				}
				return r, string(out)
			}
		}
	}
	t.Fatalf("runner %s did not exit within %s", name, within)
	return hostapi.Runner{}, ""
}

// settings is a host's section: its network network, on the default resolvers,
// serving profiles, each a "name": {...} member.
func settings(network string, profiles ...string) string {
	more := strings.TrimPrefix(network, "{")
	if more != "}" {
		more = ", " + more
	}
	return `{"image_refresh_ms": 3600000, "network": {"dns": ["1.1.1.1", "8.8.8.8"]` + more + `, "containers": {` + strings.Join(profiles, ", ") + `}}`
}

// hashOf is the hash a host reports for settings.
func hashOf(t *testing.T, settings string) string {
	t.Helper()
	h, err := (&hostapi.Section{Settings: jsontext.Value(settings)}).Hash()
	if err != nil {
		t.Fatal(err)
	}
	return h
}

// cgroupns is the docker run flag a host needs for its cgroup namespace:
// private on cgroup v2, where the host refuses the machine's, and the
// default on cgroup v1, where a 4.4 kernel has no cgroup namespace.
func cgroupns(t *testing.T) string {
	t.Helper()
	if docker(t, "info", "--format", "{{.CgroupVersion}}") == "2" {
		return "--cgroupns=private"
	}
	return "--cgroupns=host"
}

// needImage fails the test when the machine's daemon lacks image ref.
func needImage(t *testing.T, ref string) {
	t.Helper()
	if err := exec.Command("docker", "image", "inspect", ref).Run(); err != nil {
		t.Fatalf("image %s is not in the daemon; build it first (see the package doc)", ref)
	}
}

// docker runs the docker CLI and answers its trimmed output.
func docker(t *testing.T, args ...string) string {
	t.Helper()
	out, err := exec.CommandContext(t.Context(), "docker", args...).CombinedOutput()
	if err != nil {
		t.Fatalf("docker %s: %v: %s", strings.Join(args, " "), err, out)
	}
	return strings.TrimSpace(string(out))
}

// dockerNetwork makes a Docker network on this machine, gone when t ends.
func dockerNetwork(t *testing.T, args ...string) string {
	t.Helper()
	name := "manadetest-net-" + randHex(t)
	docker(t, append(append([]string{"network", "create"}, args...), name)...)
	t.Cleanup(func() {
		if out, err := exec.Command("docker", "network", "rm", name).CombinedOutput(); err != nil {
			t.Errorf("removing network %s: %v: %s", name, err, out)
		}
	})
	return name
}

func randHex(t *testing.T) string {
	t.Helper()
	b := make([]byte, 4)
	if _, err := rand.Read(b); err != nil {
		t.Fatal(err)
	}
	return hex.EncodeToString(b)
}
