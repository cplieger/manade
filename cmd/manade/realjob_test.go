//go:build realjob

package main

import (
	"bytes"
	"cmp"
	"context"
	"encoding/json"
	"io"
	"maps"
	"net"
	"net/http"
	"os"
	"os/exec"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/actions/scaleset"
	"github.com/cplieger/go/core/masked/maskedtest"
	"github.com/cplieger/go/httpwire"
	"github.com/cplieger/go/storewire/settingsapi"
	"github.com/cplieger/manade/internal/config"
	"github.com/cplieger/manade/internal/hostapi"
	"github.com/cplieger/manade/internal/jobspec"
	"github.com/cplieger/manade/internal/status"
	"github.com/cplieger/manade/internal/wire"
)

// The test's port for its machines and how long it waits for the jobs.
const (
	realPort = "7465"
	realWait = 20 * time.Minute
	// realGateway is where the machines reach the control plane, and the
	// address the two jobs must not reach, on neither port: at otherPort any
	// program of this computer answers.
	realGateway = "172.17.0.1"
	// realName is what the machines know the control plane by, at the test's own resolver.
	realName  = "control-plane.manade.test"
	otherPort = "7466"
	// realVariable is the path of the variable manade keeps at the repository.
	realVariable = "/actions/variables/MANADE_RUNNER"
	// realGroups begins the name of a runner group of the test's at an organization.
	realGroups = "manade-manade-"
)

// arrange sets manade up from an empty folder, as somebody does with its page or an agent
// with a key: two machines that differ in one word, the internet, each with one kind of
// job named after it, for the one repository. It answers each machine's join code.
func (c *caller) arrange(t *testing.T, address, key string, repo int64) (joins map[string]string) {
	t.Helper()
	at := read[settingsapi.View[config.Installation]](t, c.call(t, http.MethodGet, "/api/settings/installation", nil), http.StatusOK)
	read[settingsapi.View[config.Installation]](t, c.call(t, http.MethodPut, "/api/settings/installation", map[string]any{"value": config.Installation{HostAddress: address}}, "If-Match", quoted(at.Tag)), http.StatusOK)
	c.connect(t, "test", "test repository", key)
	usual := read[wire.HostView](t, c.call(t, http.MethodGet, "/api/hosts/default", nil), http.StatusOK)
	kind := read[wire.ProfileView](t, c.call(t, http.MethodGet, "/api/profiles/default", nil), http.StatusOK)
	joins = map[string]string{}
	for _, name := range []string{"closed", "open"} {
		host, job := usual.Value, kind.Value
		host.Network.Egress.Internet = name == "open"
		job.Hosts, job.MilliCPUs, job.Memory = []string{name}, 1000, 2<<30
		if name == "closed" { // until breaks has looked at one
			job.Command = []string{"/bin/sh", "-c", "echo made to break; exit 3"}
		}
		read[wire.HostView](t, c.call(t, http.MethodPost, "/api/hosts", wire.NewHost{Name: wire.HostName(name), Value: &host}), http.StatusCreated)
		read[wire.ProfileView](t, c.call(t, http.MethodPost, "/api/profiles", wire.NewProfile{Name: wire.ProfileName("manade-" + name), Value: &job}), http.StatusCreated)
		joins[name] = c.joinCode(t, name)
	}
	c.remove(t, "/api/profiles/default", kind.Tag)
	c.remove(t, "/api/hosts/default", usual.Tag)
	c.serve(t, repo, wire.RepositorySettings{Served: true, DefaultProfile: "manade-closed", WriteVariable: true})
	return joins
}

// breaks waits until a runner of the machine name has broken before it had the job that
// waits for it, reads what it left, and repairs its kind.
func (c *caller) breaks(t *testing.T, name string) {
	t.Helper()
	at := "/api/hosts/" + name + "/broken"
	var all []wire.BrokenRunner
	for deadline := time.Now().Add(5 * time.Minute); len(all) == 0 && time.Now().Before(deadline); time.Sleep(2 * time.Second) {
		all = read[httpwire.List[wire.BrokenRunner]](t, c.call(t, http.MethodGet, at, nil), http.StatusOK).Items
	}
	if len(all) == 0 || all[0].Exit != "failed" || all[0].ExitCode == nil || *all[0].ExitCode != 3 {
		t.Fatalf("the broken runners of %s are %+v, want one that ended with 3", name, all)
	}
	if a := c.call(t, http.MethodGet, at+"/"+strconv.FormatInt(int64(all[0].ID), 10)+"/log", nil); a.status != http.StatusOK || strings.TrimSpace(string(a.body)) != "made to break" {
		t.Errorf("its log is %d %q", a.status, a.body)
	}
	kind := "/api/profiles/manade-" + name
	now := read[wire.ProfileView](t, c.call(t, http.MethodGet, kind, nil), http.StatusOK)
	now.Value.Command = nil
	read[wire.ProfileView](t, c.call(t, http.MethodPut, kind, wire.SaveProfile{Value: now.Value}, "If-Match", quoted(now.Tag)), http.StatusOK)
}

// serve saves v for the repository, once the key's first reading has found it.
func (c *caller) serve(t *testing.T, repo int64, v wire.RepositorySettings) {
	t.Helper()
	path := "/api/repositories/" + strconv.FormatInt(repo, 10)
	a := c.call(t, http.MethodGet, path, nil)
	for deadline := time.Now().Add(time.Minute); a.status == http.StatusNotFound && time.Now().Before(deadline); a = c.call(t, http.MethodGet, path, nil) {
		time.Sleep(time.Second)
	}
	now := read[wire.RepositoryView](t, a, http.StatusOK)
	read[wire.RepositoryView](t, c.call(t, http.MethodPut, path, wire.SaveRepository{Value: v}, "If-Match", quoted(now.Tag)), http.StatusOK)
}

func (c *caller) remove(t *testing.T, path, tag string) {
	t.Helper()
	if a := c.call(t, http.MethodDelete, path, nil, "If-Match", quoted(tag)); a.status != http.StatusNoContent {
		t.Fatalf("taking %s away: %d %s", path, a.status, a.body)
	}
}

// remembers looks up that each of hosts has been ready, and the checks of its last test.
func (c *caller) remembers(t *testing.T, hosts ...string) {
	t.Helper()
	for _, name := range hosts {
		at := "/api/hosts/" + name
		if all := read[wire.Rows[wire.HostEvent]](t, c.call(t, http.MethodGet, at+"/events?kind=state", nil), http.StatusOK).Items; !slices.ContainsFunc(all, func(e wire.HostEvent) bool { return e.Is == "ready" }) {
			t.Errorf("what happened to %s is %+v, want that it was ready", name, all)
		}
		tests := read[httpwire.List[wire.HostTest]](t, c.call(t, http.MethodGet, at+"/tests", nil), http.StatusOK).Items
		if len(tests) == 0 || !tests[0].Passed {
			t.Errorf("the tests of %s are %+v, want the last one passed", name, tests)
			continue
		}
		one := read[wire.HostTestView](t, c.call(t, http.MethodGet, at+"/tests/"+strconv.FormatInt(int64(tests[0].ID), 10), nil), http.StatusOK)
		if len(one.Made) == 0 || len(one.Made) != int(one.Checks) {
			t.Errorf("the last test of %s has %d checks and names %d", name, one.Checks, len(one.Made))
		}
	}
}

func quoted(tag string) string { return `"` + tag + `"` }

// Three real jobs of a private repository, a person's or an organization's, wait at GitHub, "closed" and "open" in the
// same workflow run as this test and "stopped" in one of its own, which the workflow
// deletes afterwards. The first runner for "closed" breaks, and says why. manade takes the jobs, on two machines that joined over TLS, ends the
// third when it is asked to, and leaves no runner at GitHub and no container behind. The jobs check for themselves what they reach. Then the
// repository is served no more, and manade takes its scale sets and its variable
// away at GitHub, and lets the machines go. All of it is asked for over the API.
func TestARealJobRunsAndLeavesNothing(t *testing.T) {
	gh := realGitHub{repo: "/repos/" + need(t, "GITHUB_REPOSITORY"), run: need(t, "GITHUB_RUN_ID"), toEnd: need(t, "RUN_TO_END"), key: need(t, "MANADE_TEST_TOKEN")}
	gh.know(t) // a key that has run out ends the test here, with its sentence
	before := gh.runners(t)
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
	// As those of an earlier installation, the second one for other jobs.
	there, others := gh.makeSet(t, "manade-closed", "manade-closed"), gh.makeSet(t, "manade-open", "something-else")
	groups := gh.groups(t)
	dir := t.TempDir()
	t.Setenv("DATA_DIR", dir)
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
	code, _ := onTheServer(t, out, "setup-token")
	me := setUp(t, out, dir, code)
	answerName(t)
	joins := me.arrange(t, realName+":"+realPort, gh.key, gh.number)
	for _, a := range read[httpwire.List[wire.GitHubAccountView]](t, me.call(t, http.MethodGet, "/api/accounts", nil), http.StatusOK).Items {
		t.Logf("the key reaches %d private repositories of its account, an organization %v, served by groups: %q", a.Private, a.Organization, a.RunnerGroups)
	}
	hosts := []string{realHost(t, "closed", joins["closed"]), realHost(t, "open", joins["open"])}

	for profile, set := range map[string]int{"manade-closed": there, "manade-open": others} {
		if gh.org != "" {
			me.takesOver(t, gh.place, profile, "runner_group", groups["manade-"+profile])
		}
		me.takesOver(t, gh.place, profile, "scale_set", set)
	}
	now := map[string]int{}
	for _, s := range gh.sets(t) {
		now[s.Name] = s.ID
	}
	if now["manade-closed"] != there || now["manade-open"] == others || now["manade-open"] == 0 {
		t.Errorf("the scale sets are %v, want %d kept and %d made anew", now, there, others)
	}
	if now := gh.groups(t); !maps.Equal(now, groups) {
		t.Errorf("the runner groups are %v, want %v kept", now, groups)
	}
	me.breaks(t, "closed")
	me.looksForImages(t, "manade-closed")
	me.ends(t, &gh, "stopped")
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
	if names := me.blocked(t, "closed"); !slices.Contains(names, "registry.npmjs.org") {
		t.Errorf("the job was kept from %q, want the package server it tried among them", names)
	}
	me.counts(t, "closed", "open")
	me.remembers(t, "closed", "open")
	if s := read[wire.StatusView](t, me.call(t, http.MethodGet, "/api/status", nil), http.StatusOK); len(s.Conditions.Conditions) > 0 {
		t.Errorf("after the jobs %+v is wrong, want nothing", s.Conditions)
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
	gh.counts(t, "after the jobs")
	if n := len(gh.sets(t)); n != 2 {
		t.Errorf("the repository has %d scale sets of the test after a stop, want both kept", n)
	}

	later, stop := startControlPlane(t)
	t.Cleanup(func() {
		if t.Failed() {
			t.Logf("the log of its second start:\n%s", later.String())
		}
	})
	again, _ := ports(t, later, dir)
	me = &caller{Client: withoutCookies(again.Client), base: again.base, key: me.key}
	for _, name := range []string{"closed", "open"} {
		me.await(t, name, func(h wire.HostView) bool { return h.State.Is == "ready" && h.State.JoinedAt.After(time.Time{}) })
	}
	me.serve(t, gh.number, wire.RepositorySettings{})
	left := func() (sets, kinds int) {
		return len(gh.sets(t)), 2 - strings.Count(later.String(), `msg=repository.leaving.finished`)
	}
	sets, kinds := left()
	for deadline := time.Now().Add(6 * time.Minute); sets+kinds > 0 && time.Now().Before(deadline); sets, kinds = left() {
		time.Sleep(10 * time.Second)
	}
	if sets+kinds > 0 {
		t.Errorf("a repository that is served no more has %d scale sets at GitHub and %d profiles to leave, want none", sets, kinds)
	}
	if left := gh.groups(t); gh.org != "" && len(left) > 0 {
		t.Errorf("the organization still has the runner groups %v, want none", left)
	}
	if status, body, err := gh.ask(t.Context(), gh.repo+realVariable); err != nil || status != http.StatusNotFound {
		t.Errorf("GitHub answers %d to its variable: %v %.300s; want it gone", status, err, body)
	}
	for _, name := range []string{"closed", "open"} {
		me.remove(t, "/api/profiles/manade-"+name, read[wire.ProfileView](t, me.call(t, http.MethodGet, "/api/profiles/manade-"+name, nil), http.StatusOK).Tag)
		me.remove(t, "/api/hosts/"+name, read[wire.HostView](t, me.call(t, http.MethodGet, "/api/hosts/"+name, nil), http.StatusOK).Tag)
	}
	// Each machine calls again, and is not let in any more.
	for _, h := range hosts {
		gone := func() bool { return strings.Contains(dockerLogs(t, h), "bad certificate") }
		for deadline := time.Now().Add(2 * time.Minute); !gone() && time.Now().Before(deadline); {
			time.Sleep(5 * time.Second)
		}
		if !gone() {
			t.Errorf("%s was taken away and does not say that it is refused", h)
		}
	}
	if code := stop(); code != 0 {
		t.Errorf("the control plane ended with %d the second time, want 0", code)
	}
}

// takesOver has manade work with the scale set or the runner group number, which has the
// name of what manade makes at place for the kind of job profile, once manade says that it
// is in the way.
func (c *caller) takesOver(t *testing.T, place, profile, kind string, number int) {
	t.Helper()
	inTheWay := func() bool {
		return slices.ContainsFunc(read[wire.StatusView](t, c.call(t, http.MethodGet, "/api/status", nil), http.StatusOK).Conditions.Conditions, func(w httpwire.Condition[status.ConditionCode]) bool {
			it, _ := w.Facts.Text("number")
			what, _ := w.Facts.Text("kind")
			return w.Code == "name_taken" && w.ID == place+":"+profile && what == kind && it == strconv.Itoa(number)
		})
	}
	wait := func(want bool, what string) {
		t.Helper()
		for deadline := time.Now().Add(3 * time.Minute); inTheWay() != want; time.Sleep(2 * time.Second) {
			if time.Now().After(deadline) {
				t.Fatal(what)
			}
		}
	}
	wait(true, "manade does not say that somebody else's "+kind+" is in the way")
	if a := c.call(t, http.MethodPost, "/api/connections/take-over", wire.TakeOver{Place: wire.PlaceName(place), Profile: wire.ProfileName(profile), Kind: wire.TakenKind(kind), Number: wire.GitHubID(number)}); a.status != http.StatusAccepted {
		t.Fatalf("taking the %s over: %d %s", kind, a.status, a.body)
	}
	wait(false, "the "+kind+" that was taken over is still in the way")
}

// looksForImages has the machine of profile look for a newer image, and waits until it
// has.
func (c *caller) looksForImages(t *testing.T, profile string) {
	t.Helper()
	path := "/api/profiles/" + profile
	a := c.call(t, http.MethodPost, path+"/pull", nil)
	for deadline := time.Now().Add(3 * time.Minute); a.status == http.StatusConflict && time.Now().Before(deadline); a = c.call(t, http.MethodPost, path+"/pull", nil) {
		time.Sleep(2 * time.Second) // its machine has not joined yet
	}
	asked := read[wire.ProfileView](t, a, http.StatusAccepted).State.PullAskedAt
	for deadline := time.Now().Add(3 * time.Minute); ; time.Sleep(2 * time.Second) {
		images := read[wire.ProfileView](t, c.call(t, http.MethodGet, path, nil), http.StatusOK).State.Images
		if len(images) == 1 && images[0].CheckedAt.After(asked) && images[0].Digest != "" && images[0].Runner != "" {
			return
		}
		if time.Now().After(deadline) {
			t.Fatalf("asked at %v the images are %+v", asked, images)
		}
	}
}

// blocked answers the names that the finished job name was kept from.
func (c *caller) blocked(t *testing.T, name string) []string {
	t.Helper()
	for _, r := range read[httpwire.List[wire.RunView]](t, c.call(t, http.MethodGet, "/api/runs", nil), http.StatusOK).Items {
		if r.Job == name {
			return read[wire.BlockedNames](t, c.call(t, http.MethodGet, "/api/runs/"+strconv.FormatInt(int64(r.ID), 10)+"/blocked", nil), http.StatusOK).Names
		}
	}
	t.Fatalf("the history does not have the job %s", name)
	return nil
}

// ends ends the job name once it runs, and waits until GitHub and the history know it.
func (c *caller) ends(t *testing.T, gh *realGitHub, name string) {
	t.Helper()
	var id string
	for deadline := time.Now().Add(realWait); id == "" && time.Now().Before(deadline); time.Sleep(2 * time.Second) {
		for _, j := range read[httpwire.List[wire.JobView]](t, c.call(t, http.MethodGet, "/api/jobs?state=running", nil), http.StatusOK).Items {
			if j.Job == name {
				id = strconv.FormatInt(int64(j.ID), 10)
			}
		}
	}
	if id == "" {
		t.Fatalf("%s never ran", name)
	}
	gh.counts(t, "while "+name+" runs")
	if j := read[wire.JobView](t, c.call(t, http.MethodPost, "/api/jobs/"+id+"/cancel", nil), http.StatusAccepted); j.State != wire.JobEnding {
		t.Errorf("%+v, want it ending", j)
	}
	if got := gh.conclusion(t, name); got != "failure" {
		t.Errorf("GitHub calls the job that was ended %q, want failure", got)
	}
	r := c.call(t, http.MethodGet, "/api/runs/"+id, nil)
	for deadline := time.Now().Add(time.Minute); r.status == http.StatusNotFound && time.Now().Before(deadline); r = c.call(t, http.MethodGet, "/api/runs/"+id, nil) {
		time.Sleep(time.Second)
	}
	if run := read[wire.RunView](t, r, http.StatusOK); run.Exit != "cancelled" {
		t.Errorf("the history has %+v, want its runner stopped", run)
	}
}

// counts has the statistics know each of jobs, how long it took and what it used.
func (c *caller) counts(t *testing.T, jobs ...string) {
	t.Helper()
	all := read[httpwire.List[wire.JobStats]](t, c.call(t, http.MethodGet, "/api/stats/jobs", nil), http.StatusOK).Items
	for _, name := range jobs {
		i := slices.IndexFunc(all, func(j wire.JobStats) bool { return j.Job == name })
		if i < 0 {
			t.Errorf("the statistics do not know the job %s: %+v", name, all)
			continue
		}
		if j := &all[i]; j.Runs != 1 || j.Ran.P95 <= 0 || j.Used == nil || j.Used.Memory <= 0 || j.Used.Memory > j.Used.OfMemory || j.Used.Processors <= 0 {
			t.Errorf("the statistics of %s are %+v, used %+v", name, j, j.Used)
		} else {
			t.Logf("%s: waited %d ms, ran %d ms, used %d of %d bytes and %d of %d thousandths of a processor", name, j.Waited.Median, j.Ran.Median, j.Used.Memory, j.Used.OfMemory, j.Used.Processors, j.Used.OfProcessors)
		}
	}
}

// await waits until the machine name is as ok says.
func (c *caller) await(t *testing.T, name string, ok func(wire.HostView) bool) {
	t.Helper()
	var h wire.HostView
	for deadline := time.Now().Add(3 * time.Minute); time.Now().Before(deadline); time.Sleep(2 * time.Second) {
		if h = read[wire.HostView](t, c.call(t, http.MethodGet, "/api/hosts/"+name, nil), http.StatusOK); ok(h) {
			return
		}
	}
	t.Fatalf("%s is %+v", name, h)
}

func dockerLogs(t *testing.T, ctr string) string {
	t.Helper()
	out, err := exec.CommandContext(t.Context(), "docker", "logs", "--since", "2m", ctr).CombinedOutput()
	if err != nil {
		t.Fatal(err)
	}
	return string(out)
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

// answerName is the resolver of a home network until the test ends: at realGateway it says
// that realName is there too, and of every other name that there is none.
func answerName(t *testing.T) {
	t.Helper()
	pc, err := net.ListenPacket("udp4", realGateway+":53")
	if err != nil {
		t.Fatalf("%v; a program without rights opens port 53 after sysctl net.ipv4.ip_unprivileged_port_start=53", err)
	}
	t.Cleanup(func() { _ = pc.Close() })
	var asked []byte // realName as a message has it
	for label := range strings.SplitSeq(realName, ".") {
		asked = append(append(asked, byte(len(label))), label...)
	}
	asked = append(asked, 0)
	go func() {
		q := make([]byte, 512)
		for {
			n, from, err := pc.ReadFrom(q)
			if err != nil {
				return
			}
			end := 12 + bytes.IndexByte(q[min(12, n):n], 0) + 5 // the header, the name, its type and class
			if n < 17 || end > n || end < 17 {
				continue
			}
			a := slices.Clone(q[:end])
			copy(a[2:12], []byte{0x81, 0x80, 0, 1, 0, 0, 0, 0, 0, 0})
			switch kind := a[end-3]; {
			case !bytes.EqualFold(a[12:end-4], asked):
				a[3] |= 3 // no such name
			case kind == 1: // an IPv4 address
				a[7] = 1
				a = append(append(a, 0xc0, 12, 0, 1, 0, 1, 0, 0, 0, 5, 0, 4), net.ParseIP(realGateway).To4()...)
			}
			_, _ = pc.WriteTo(a, from)
		}
	}()
}

// realHost starts a machine named name from the published image, joining with
// code, and answers its container.
func realHost(t *testing.T, name, code string) string {
	t.Helper()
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
		"--dns="+realGateway, "-e", "JOIN_CODE="+code, "-v", "/var/lib/docker", "ghcr.io/escarcelle/manade-host:dev")
	return ctr
}

// realGitHub reads the repository's workflow run and runners with the test's
// key.
type realGitHub struct {
	// repo is the repository's path, and org its organization's where runner groups serve
	// that, "" else.
	repo, org, run, toEnd, key string
	// login and account are the owner's.
	login   string
	account int64
	// place is what manade calls the one of the two that has the runners.
	place  string
	number int64
}

// know reads who the repository is.
func (g *realGitHub) know(t *testing.T) {
	t.Helper()
	var r struct {
		Owner struct {
			Login, Type string
			ID          int64
		}
		ID int64
	}
	g.get(t, g.repo, &r)
	g.login, g.account = r.Owner.Login, r.Owner.ID
	g.number, g.place = r.ID, "repository:"+strconv.FormatInt(r.ID, 10)
	if r.Owner.Type == "Organization" && g.plan(t) != "" && g.plan(t) != "free" {
		g.org, g.place = "/orgs/"+g.login, "organization:"+strconv.FormatInt(g.account, 10)
	}
}

// plan is the plan of the organization, "" where GitHub does not show it to the key.
func (g *realGitHub) plan(t *testing.T) string {
	t.Helper()
	var o struct{ Plan struct{ Name string } }
	g.get(t, "/orgs/"+g.login, &o)
	return o.Plan.Name
}

// groups are the test's runner groups by name, or the one that a repository has.
func (g *realGitHub) groups(t *testing.T) map[string]int {
	t.Helper()
	if g.org == "" {
		return map[string]int{"": 1}
	}
	var l struct {
		Groups []struct {
			Name string
			ID   int
		} `json:"runner_groups"`
	}
	g.get(t, g.org+"/actions/runner-groups?per_page=100", &l)
	out := map[string]int{}
	for _, one := range l.Groups {
		if strings.HasPrefix(one.Name, realGroups) {
			out[one.Name] = one.ID
		}
	}
	return out
}

// dropSets deletes the scale sets the test's profiles have, and their runner groups,
// since manade takes none over that another run of it made.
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
	if g.org == "" {
		return
	}
	for name, id := range g.groups(t) {
		if status, body, err := g.send(ctx, http.MethodDelete, g.org+"/actions/runner-groups/"+strconv.Itoa(id), nil); err != nil || status != http.StatusNoContent {
			t.Errorf("deleting the runner group %s: GitHub answers %d, %v %.300s", name, status, err, body)
		}
	}
}

// makeSet makes a scale set called name for the jobs that ask for label, at an
// organization in a runner group of its own, and answers its number.
func (g *realGitHub) makeSet(t *testing.T, name, label string) int {
	t.Helper()
	ctx, cancel := context.WithTimeout(t.Context(), time.Minute)
	defer cancel()
	group := 1
	if g.org != "" {
		ask, _ := json.Marshal(map[string]any{"name": "manade-" + name, "visibility": "selected", "selected_repository_ids": []int64{g.number}})
		status, body, err := g.send(ctx, http.MethodPost, g.org+"/actions/runner-groups", ask)
		var made struct{ ID int }
		if err == nil {
			err = json.Unmarshal(body, &made)
		}
		if err != nil || status != http.StatusCreated {
			t.Fatalf("making a runner group: GitHub answers %d, %v %.300s", status, err, body)
		}
		group = made.ID
	}
	c, _ := g.read(ctx, t)
	s, err := c.CreateRunnerScaleSet(ctx, &scaleset.RunnerScaleSet{Name: name, RunnerGroupID: group, Labels: []scaleset.Label{{Name: label, Type: "System"}}})
	if err != nil {
		t.Fatalf("making a scale set: %v", err)
	}
	return s.ID
}

// counts logs what GitHub says of the jobs at each of the test's scale sets, asked for by its
// number.
func (g *realGitHub) counts(t *testing.T, when string) {
	t.Helper()
	ctx, cancel := context.WithTimeout(t.Context(), time.Minute)
	defer cancel()
	c, sets := g.read(ctx, t)
	for i := range sets {
		s, err := c.GetRunnerScaleSetByID(ctx, sets[i].ID)
		if err != nil || s == nil || s.Statistics == nil {
			t.Errorf("%s: the scale set %s has no word on its jobs: %+v, %v", when, sets[i].Name, s, err)
			continue
		}
		t.Logf("%s: %s has %+v", when, s.Name, *s.Statistics)
	}
}

// dropVariable deletes the repository's runner variable. One that is there before
// manade writes it was set by hand, and manade leaves it alone.
func (g *realGitHub) dropVariable(t *testing.T) {
	t.Helper()
	ctx := context.WithoutCancel(t.Context())
	if status, body, err := g.send(ctx, http.MethodDelete, g.repo+realVariable, nil); err != nil || status != http.StatusNoContent && status != http.StatusNotFound {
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
		GitHubConfigURL: "https://github.com/" + strings.TrimPrefix(cmp.Or(strings.TrimPrefix(g.org, "/orgs/"), g.repo), "/repos/"), PersonalAccessToken: g.key, SystemInfo: scaleset.SystemInfo{System: "manade", Subsystem: "test"},
	})
	var sets []scaleset.RunnerScaleSet
	for _, group := range g.groups(t) {
		if err == nil {
			var in []scaleset.RunnerScaleSet
			in, err = c.ListRunnerScaleSets(ctx, group)
			sets = append(sets, in...)
		}
	}
	if err != nil {
		t.Errorf("reading the test's scale sets: %v", err)
	}
	return c, slices.DeleteFunc(sets, func(s scaleset.RunnerScaleSet) bool { return !strings.HasPrefix(s.Name, "manade-") })
}

func (g *realGitHub) get(t *testing.T, path string, v any) {
	t.Helper()
	for try := 1; ; try++ {
		status, body, err := g.ask(context.WithoutCancel(t.Context()), path) // also after the test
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
	return g.send(ctx, http.MethodGet, path, nil)
}

func (g *realGitHub) send(ctx context.Context, method, path string, ask []byte) (status int, body []byte, err error) {
	ctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, method, "https://api.github.com"+path, bytes.NewReader(ask))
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

// runners answers the names of the runners that the repository or its organization has.
func (g *realGitHub) runners(t *testing.T) []string {
	t.Helper()
	var l struct {
		Runners []struct{ Name string } `json:"runners"`
	}
	g.get(t, cmp.Or(g.org, g.repo)+"/actions/runners?per_page=100", &l)
	names := make([]string, len(l.Runners))
	for i, r := range l.Runners {
		names[i] = r.Name
	}
	return names
}

// conclusion is what GitHub calls the end of the job name, "" where it has none in time.
func (g *realGitHub) conclusion(t *testing.T, name string) string {
	t.Helper()
	for deadline := time.Now().Add(10 * time.Minute); time.Now().Before(deadline); time.Sleep(10 * time.Second) {
		var l struct {
			Jobs []struct{ Name, Conclusion string } `json:"jobs"`
		}
		g.get(t, g.repo+"/actions/runs/"+g.toEnd+"/jobs?per_page=100", &l)
		for _, j := range l.Jobs {
			if j.Name == name && j.Conclusion != "" {
				return j.Conclusion
			}
		}
	}
	return ""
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
		g.get(t, g.repo+"/actions/runs/"+g.run+"/jobs?per_page=100", &l)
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
