//go:build realjob

package main

import (
	"context"
	"encoding/json"
	"io"
	"net"
	"net/http"
	"os"
	"os/exec"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/actions/scaleset"
	"github.com/cplieger/go/masked/maskedtest"
	"github.com/cplieger/manade/internal/admin"
	"github.com/cplieger/manade/internal/config"
	"github.com/cplieger/manade/internal/hostapi"
	"github.com/cplieger/manade/internal/jobspec"
	"github.com/cplieger/manade/internal/settings"
)

// The test's port for its machines and how long it waits for the jobs.
const (
	realPort = "7465"
	realWait = 20 * time.Minute
	// realGateway is where the machines reach the control plane, and the
	// address the two jobs must not reach, on neither port: at otherPort any
	// program of this computer answers.
	realGateway = "172.17.0.1"
	otherPort   = "7466"
	// realVariable is the path of the variable manade keeps at the repository.
	realVariable = "/actions/variables/MANADE_RUNNER"
)

// realSettings are two machines that differ in one word, the internet, each
// with one kind of job named after it, for the one repository.
func realSettings(address string, repo int64) *config.Settings {
	set := config.Defaults()
	host, job := set.Hosts["default"], set.Profiles["default"]
	clear(set.Hosts)
	clear(set.Profiles)
	set.Installation.HostAddress = address
	for _, name := range []string{"closed", "open"} {
		host.Egress.Internet = name == "open"
		job.Hosts, job.MilliCPUs, job.Memory = []string{name}, 1000, 2<<30
		set.Hosts[name], set.Profiles["manade-"+name] = host, job
	}
	set.Repositories = map[string]config.Repository{config.RepositoryKey(repo): {DefaultProfile: "manade-closed", WriteVariable: true}}
	return set
}

// Two real jobs of a private repository wait at GitHub, "closed" and "open",
// in the same workflow run as this test. manade takes them, each on a machine
// of its own that joined over TLS, and leaves no runner at GitHub and no
// container behind. The jobs check for themselves what they reach. Then the
// repository is served no more, and manade takes its scale sets and its variable
// away at GitHub.
func TestARealJobRunsAndLeavesNothing(t *testing.T) {
	gh := realGitHub{repo: need(t, "GITHUB_REPOSITORY"), run: need(t, "GITHUB_RUN_ID"), key: need(t, "MANADE_TEST_TOKEN")}
	before := gh.runners(t) // a key that has run out ends the test here, with its sentence
	if gw := dockerRun(t, "network", "inspect", "bridge", "-f", "{{(index .IPAM.Config 0).Gateway}}"); gw != realGateway {
		t.Fatalf("Docker's bridge has the address %s, and the jobs try %s", gw, realGateway)
	}
	other, err := net.Listen("tcp4", realGateway+":"+otherPort)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = other.Close() })

	drop := func() { gh.dropSets(t); gh.dropVariable(t) }
	drop() // what a run that was cut off left
	t.Cleanup(drop)
	dir, set := t.TempDir(), realSettings(realGateway+":"+realPort, gh.number(t))
	t.Setenv("DATA_DIR", dir)
	code := setupCode(t, dir)
	settingsAt(t, dir, func(now *settings.State) *settings.Change {
		return &settings.Change{
			Who:          "test",
			Installation: &settings.Edit[config.Installation]{Tag: now.Tags["installation"], Value: set.Installation},
			Hosts:        &settings.Edit[map[string]config.Host]{Tag: now.Tags["hosts"], Value: set.Hosts},
			Profiles:     &settings.Edit[map[string]config.Profile]{Tag: now.Tags["profiles"], Value: set.Profiles},
			Repositories: &settings.Edit[map[string]config.Repository]{Tag: now.Tags["repositories"], Value: set.Repositories},
		}
	})
	useSocket(t)
	t.Setenv("HOSTS_LISTEN_ADDR", realGateway+":"+realPort)
	// Both hosts are one version behind, as after an update of the control
	// plane alone.
	hostapi.Version.Minor++
	t.Cleanup(func() { hostapi.Version.Minor-- })
	out, stop := startControlPlane(t)
	t.Cleanup(func() {
		if t.Failed() {
			t.Logf("the control plane's log:\n%s", out.String())
		}
	})
	setUp(t, out, dir, code).connect(t, "test", "test repository", gh.key)
	hosts := []string{realHost(t, "closed"), realHost(t, "open")}

	for name, runner := range gh.await(t, "closed", "open") {
		if runner == "" || !strings.Contains(out.String(), runner) {
			t.Errorf("job %s ran on %q, which this control plane does not know", name, runner)
		}
	}
	gone := func() string {
		var left []string
		for _, h := range hosts {
			left = append(left, strings.Fields(dockerRun(t, "exec", h, "docker", "ps", "-aq", "--filter", "label="+jobspec.LabelRunner))...)
		}
		for _, r := range gh.runners(t) {
			if !slices.Contains(before, r) { // one from before is a run's that was cut off
				left = append(left, r)
			}
		}
		return strings.Join(left, ", ")
	}
	behind := gone()
	for deadline := time.Now().Add(3 * time.Minute); behind != "" && time.Now().Before(deadline); behind = gone() {
		time.Sleep(10 * time.Second)
	}
	if behind != "" {
		t.Errorf("left behind: %s", behind)
	}
	if code := stop(); code != 0 {
		t.Errorf("the control plane ended with %d, want 0", code)
	}
	if n := strings.Count(out.String(), "behind=true"); n < len(hosts) {
		t.Errorf("the log names %d hosts as behind, want %d", n, len(hosts))
	}
	if maskedtest.Leak(out.String(), gh.key) {
		t.Error("the control plane's log shows the key")
	}
	if n := len(gh.sets(t)); n != 2 {
		t.Errorf("the repository has %d scale sets of the test after a stop, want both kept", n)
	}

	settingsAt(t, dir, func(now *settings.State) *settings.Change { return changeTo(now) })
	later, stop := startControlPlane(t)
	t.Cleanup(func() {
		if t.Failed() {
			t.Logf("the log of its second start:\n%s", later.String())
		}
	})
	left := func() (sets, kinds int) {
		return len(gh.sets(t)), 2 - strings.Count(later.String(), `msg="A repository has left a profile"`)
	}
	sets, kinds := left()
	for deadline := time.Now().Add(6 * time.Minute); sets+kinds > 0 && time.Now().Before(deadline); sets, kinds = left() {
		time.Sleep(10 * time.Second)
	}
	if sets+kinds > 0 {
		t.Errorf("a repository that is served no more has %d scale sets at GitHub and %d profiles to leave, want none", sets, kinds)
	}
	if status, body, err := gh.ask(t.Context(), realVariable); err != nil || status != http.StatusNotFound {
		t.Errorf("GitHub answers %d to its variable: %v %.300s; want it gone", status, err, body)
	}
	if code := stop(); code != 0 {
		t.Errorf("the control plane ended with %d the second time, want 0", code)
	}
}

func need(t *testing.T, name string) string {
	t.Helper()
	v := os.Getenv(name)
	if v == "" {
		t.Fatalf("%s is not set: this test runs in the workflow of a private repository, with a key for it", name)
	}
	return v
}

func dockerRun(t *testing.T, args ...string) string {
	t.Helper()
	out, err := exec.CommandContext(t.Context(), "docker", args...).CombinedOutput()
	if err != nil {
		t.Fatalf("docker %s: %v: %s", args[0], err, out)
	}
	return strings.TrimSpace(string(out))
}

// realHost starts a machine named name from the published image, joining with
// a code, and answers its container.
func realHost(t *testing.T, name string) string {
	t.Helper()
	tok, err := admin.CreateHostToken(t.Context(), os.Getenv("ADMIN_SOCKET"), &admin.HostTokenRequest{Name: name})
	if err != nil {
		t.Fatalf("a join code for %s: %v", name, err)
	}
	ctr := "manade-real-" + name
	t.Cleanup(func() {
		if t.Failed() {
			out, _ := exec.Command("docker", "logs", "--tail", "200", ctr).CombinedOutput()
			t.Logf("%s's log:\n%s", ctr, out)
		}
		if out, err := exec.Command("docker", "rm", "-f", "-v", ctr).CombinedOutput(); err != nil {
			t.Errorf("removing %s: %v: %s", ctr, err, out)
		}
	})
	// Jobs get the memory of the container's limit, and Docker starts a host
	// again that ends to restart.
	dockerRun(t, "run", "-d", "--name", ctr, "--privileged", "--cgroupns=private", "--memory=3g", "--restart=unless-stopped",
		"-e", "MANADE_JOIN_TOKEN="+tok.Token, "-v", "/var/lib/docker", jobspec.RunnerRepo+":host-dev")
	return ctr
}

// realGitHub reads the repository's workflow run and runners with the test's
// key.
type realGitHub struct{ repo, run, key string }

// dropSets deletes the scale sets the test's profiles have at the repository, since
// manade takes none over that another run of it made.
func (g *realGitHub) dropSets(t *testing.T) {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.WithoutCancel(t.Context()), time.Minute)
	defer cancel()
	c, sets := g.read(ctx, t)
	for i := range sets {
		if err := c.DeleteRunnerScaleSet(ctx, sets[i].ID); err != nil {
			t.Errorf("deleting the test's scale sets: %v", err)
		}
	}
}

// dropVariable deletes the repository's runner variable. One that is there before
// manade writes it was set by hand, and manade leaves it alone.
func (g *realGitHub) dropVariable(t *testing.T) {
	t.Helper()
	ctx := context.WithoutCancel(t.Context())
	if status, body, err := g.send(ctx, http.MethodDelete, realVariable); err != nil || status != http.StatusNoContent && status != http.StatusNotFound {
		t.Errorf("deleting the test's variable: GitHub answers %d, %v %.300s", status, err, body)
	}
}

// sets are the scale sets the test's profiles have at the repository.
func (g *realGitHub) sets(t *testing.T) []scaleset.RunnerScaleSet {
	t.Helper()
	ctx, cancel := context.WithTimeout(t.Context(), time.Minute)
	defer cancel()
	_, sets := g.read(ctx, t)
	return sets
}

func (g *realGitHub) read(ctx context.Context, t *testing.T) (*scaleset.Client, []scaleset.RunnerScaleSet) {
	t.Helper()
	c, err := scaleset.NewClientWithPersonalAccessToken(scaleset.NewClientWithPersonalAccessTokenConfig{
		GitHubConfigURL: "https://github.com/" + g.repo, PersonalAccessToken: g.key, SystemInfo: scaleset.SystemInfo{System: "manade", Subsystem: "test"},
	})
	var sets []scaleset.RunnerScaleSet
	if err == nil {
		sets, err = c.ListRunnerScaleSets(ctx, 1)
	}
	if err != nil {
		t.Errorf("reading the test's scale sets: %v", err)
	}
	return c, slices.DeleteFunc(sets, func(s scaleset.RunnerScaleSet) bool { return !strings.HasPrefix(s.Name, "manade-") })
}

// number is the repository's number.
func (g *realGitHub) number(t *testing.T) int64 {
	t.Helper()
	var r struct {
		ID int64 `json:"id"`
	}
	g.get(t, "", &r)
	return r.ID
}

func (g *realGitHub) get(t *testing.T, path string, v any) {
	t.Helper()
	for try := 1; ; try++ {
		status, body, err := g.ask(t.Context(), path)
		switch {
		case err == nil && status == http.StatusOK:
			if err := json.Unmarshal(body, v); err != nil {
				t.Fatal(err)
			}
			return
		case status == http.StatusUnauthorized:
			t.Fatal("GitHub refuses the key in MANADE_TEST_TOKEN: it has run out or was taken back, so the repository needs a new one")
		case try == 5 || err == nil && status < http.StatusInternalServerError:
			t.Fatalf("GitHub answers %d to %s: %v %.300s", status, path, err, body)
		}
		time.Sleep(10 * time.Second)
	}
}

func (g *realGitHub) ask(ctx context.Context, path string) (status int, body []byte, err error) {
	return g.send(ctx, http.MethodGet, path)
}

func (g *realGitHub) send(ctx context.Context, method, path string) (status int, body []byte, err error) {
	ctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, method, "https://api.github.com/repos/"+g.repo+path, http.NoBody)
	if err != nil {
		return 0, nil, err
	}
	req.Header.Set("Authorization", "Bearer "+g.key)
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return 0, nil, err
	}
	defer resp.Body.Close()
	body, err = io.ReadAll(io.LimitReader(resp.Body, 4<<20))
	return resp.StatusCode, body, err
}

// runners answers the names of the repository's runners.
func (g *realGitHub) runners(t *testing.T) []string {
	t.Helper()
	var l struct {
		Runners []struct{ Name string } `json:"runners"`
	}
	g.get(t, "/actions/runners?per_page=100", &l)
	names := make([]string, len(l.Runners))
	for i, r := range l.Runners {
		names[i] = r.Name
	}
	return names
}

// await waits until every job named has ended, fails for one that did not
// succeed, and answers the runner of each.
func (g *realGitHub) await(t *testing.T, names ...string) map[string]string {
	t.Helper()
	last, runners := map[string]string{}, map[string]string{}
	for deadline := time.Now().Add(realWait); time.Now().Before(deadline); time.Sleep(15 * time.Second) {
		var l struct {
			Jobs []struct {
				Name, Status, Conclusion string
				Runner                   string `json:"runner_name"`
			} `json:"jobs"`
		}
		g.get(t, "/actions/runs/"+g.run+"/jobs?per_page=100", &l)
		for _, j := range l.Jobs {
			if s := j.Status + " " + j.Conclusion; last[j.Name] != s {
				last[j.Name] = s
				t.Logf("%s: %s %s", j.Name, s, j.Runner)
			}
			if slices.Contains(names, j.Name) {
				runners[j.Name] = j.Runner
			}
		}
		done := 0
		for _, n := range names {
			if strings.HasPrefix(last[n], "completed") {
				done++
			}
		}
		if done == len(names) {
			break
		}
	}
	for _, n := range names {
		if last[n] != "completed success" {
			t.Errorf("job %s: %q, want it to succeed", n, last[n])
		}
	}
	return runners
}
