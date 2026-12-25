package executor

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/netip"
	"slices"
	"strings"
	"sync"
	"testing"
	"testing/synctest"
	"time"

	"github.com/cplieger/manade/internal/docker"
)

// fake is a daemon in memory that writes down what it was asked.
type fake struct {
	Docker
	made  map[string]*docker.Container
	reqs  map[string]*docker.CreateRequest
	hold  chan struct{} // a create waits for it when set
	err   error
	calls []string
	mu    sync.Mutex
}

func (f *fake) did(format string, a ...any) { f.calls = append(f.calls, fmt.Sprintf(format, a...)) }

func (f *fake) Create(_ context.Context, name string, req *docker.CreateRequest) docker.Result {
	if f.hold != nil {
		<-f.hold
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	f.did("create %s", name)
	if f.err != nil {
		return docker.Result{Outcome: docker.Failed, Err: f.err}
	}
	c := &docker.Container{ID: name, Name: "/" + name}
	c.State.Status = docker.StateCreated
	f.made[name], f.reqs[name] = c, req
	return docker.Result{Outcome: docker.Done, ID: name}
}

func (f *fake) Start(_ context.Context, id string) docker.Result {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.did("start %s", id)
	f.made[id].State.Status = docker.StateRunning
	return docker.Result{Outcome: docker.Done, ID: id}
}

func (f *fake) InspectContainer(_ context.Context, ref string) (docker.Container, bool, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if c, ok := f.made[ref]; ok {
		return *c, true, nil
	}
	return docker.Container{}, false, nil
}

func (f *fake) ListContainers(context.Context) ([]docker.Summary, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	var out []docker.Summary
	for name, c := range f.made {
		s := docker.Summary{ID: c.ID, State: c.State.Status}
		if r := f.reqs[name]; r != nil {
			s.Labels = r.Labels
		}
		out = append(out, s)
	}
	return out, nil
}

func (f *fake) Logs(_ context.Context, id string, _ int) ([]string, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.did("logs %s", id)
	return []string{"last line"}, nil
}

func (f *fake) StopContainer(_ context.Context, id string, grace time.Duration) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.did("stop %s %s", id, grace)
	if c, ok := f.made[id]; ok {
		c.State.Status = docker.StateExited
	}
	return nil
}

func (f *fake) RemoveOwned(_ context.Context, ref string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.did("remove %s", ref)
	delete(f.made, ref)
	return nil
}

func (f *fake) CreateJobNetwork(_ context.Context, n *docker.JobNetwork) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.did("network %s", n.Name)
	return nil
}

func (f *fake) RemoveNetwork(_ context.Context, name string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.did("no network %s", name)
	return nil
}

func (f *fake) ListJobNetworks(context.Context) ([]string, error) { return []string{"mjo-7"}, nil }

func (f *fake) end(name string, code int, oom bool) {
	f.mu.Lock()
	defer f.mu.Unlock()
	s := &f.made[name].State
	s.Status, s.ExitCode, s.OOMKilled = docker.StateExited, code, oom
}

func (f *fake) said() string { f.mu.Lock(); defer f.mu.Unlock(); return strings.Join(f.calls, "\n") }

func room(t *testing.T) (*Executor, *fake) {
	t.Helper()
	f := &fake{made: map[string]*docker.Container{}, reqs: map[string]*docker.CreateRequest{}}
	e := New(&Config{
		Subnet: netip.MustParsePrefix("10.201.0.0/24"), Images: map[string]string{"base": "x/base:1"},
		Limits: Limits{MilliCPUs: 4000, Memory: 8 << 30}, Finish: time.Minute,
	}, f, slog.New(slog.DiscardHandler))
	e.images["base"] = "sha256:1"
	e.SetWall(t.Context(), "")
	return e, f
}

func order(name string) Order {
	return Order{Name: name, Profile: "default", Image: "base", MilliCPUs: 2000, Memory: 4 << 30, PIDs: 512, Minutes: 60, Internet: true, Ticket: "secret-ticket"}
}

func one(e *Executor, name string) Runner {
	for _, r := range e.State(context.Background(), ^uint64(0)).Runners {
		if r.Name == name {
			return r
		}
	}
	return Runner{}
}

func TestStart_refusals(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		ctx := t.Context()
		e, f := room(t)
		for name, change := range map[string]func(*Order){
			"a path as name": func(o *Order) { o.Name = "../x" }, "no processor": func(o *Order) { o.MilliCPUs = 0 },
			"hardly memory": func(o *Order) { o.Memory = 1 }, "a line in the ticket": func(o *Order) { o.Ticket = "a\nb" },
			"no end": func(o *Order) { o.Minutes = 0 }, "negative memory": func(o *Order) { o.Memory = -1 << 40 },
		} {
			o := order("a")
			change(&o)
			if _, err := e.Start(ctx, o); !errors.Is(err, ErrBadRunner) {
				t.Errorf("%s: %v", name, err)
			}
		}
		o := order("a")
		o.Image = "x/base:1" // the address instead of the name
		if _, err := e.Start(ctx, o); !errors.Is(err, ErrNoImage) {
			t.Errorf("a foreign image: %v", err)
		}
		e.SetWall(ctx, WallNoGitHub)
		if _, err := e.Start(ctx, order("a")); !errors.Is(err, ErrNoWall) {
			t.Errorf("without a proven wall: %v", err)
		}
		e.SetWall(ctx, "")
		for _, name := range []string{"a", "b", "a"} { // the second "a" is the first
			if _, err := e.Start(ctx, order(name)); err != nil {
				t.Fatal(err)
			}
		}
		if _, err := e.Start(ctx, order("c")); !errors.Is(err, ErrNoRoom) {
			t.Errorf("a third in a room for two: %v", err)
		}
		synctest.Wait()
		if n := strings.Count(f.said(), "create "); n != 2 {
			t.Errorf("%d containers for two names:\n%s", n, f.said())
		}
	})
}

func TestRequest_givesNothingAway(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		e, f := room(t)
		o := order("shut")
		o.Internet = false
		for _, o := range []Order{order("open"), o} {
			if _, err := e.Start(t.Context(), o); err != nil {
				t.Fatal(err)
			}
		}
		synctest.Wait()
		for name, req := range f.reqs {
			h := req.HostConfig
			if h.Privileged || len(h.Mounts) != 0 || len(h.CapAdd) != 0 || !slices.Equal(h.CapDrop, []string{"ALL"}) || h.Memory == 0 || h.MemorySwap != h.Memory || h.PidsLimit == nil || h.NanoCPUs == 0 {
				t.Errorf("%s: %+v", name, h)
			}
			if proxied := slices.ContainsFunc(req.Env, func(v string) bool { return strings.HasPrefix(v, "https_proxy=http://10.201.0.") }); proxied != (name == "shut") {
				t.Errorf("%s: proxy set: %t", name, proxied)
			}
			if strings.Contains(fmt.Sprint(req.Labels), "secret-ticket") {
				t.Errorf("%s: the ticket stands in a label", name)
			}
		}
		for _, r := range e.runners {
			if r.order.Ticket != "" {
				t.Error("the executor keeps a ticket")
			}
		}
	})
}

func TestWallOpen_stopsJobsFirst(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		ctx := t.Context()
		e, f := room(t)
		if _, err := e.Start(ctx, order("runs")); err != nil {
			t.Fatal(err)
		}
		synctest.Wait()
		f.hold = make(chan struct{})
		if _, err := e.Start(ctx, order("starts")); err != nil {
			t.Fatal(err)
		}
		synctest.Wait()
		e.SetWall(ctx, WallOpen)
		if r := one(e, "runs"); r.Phase != Ended || r.Ending != StoppedByWall {
			t.Errorf("the running job: %+v", r)
		}
		said := f.said()
		if stop, logs := strings.Index(said, "stop runs 0s"), strings.Index(said, "logs runs"); stop < 0 || logs < stop {
			t.Errorf("the job was not stopped at once and first:\n%s", said)
		}
		close(f.hold)
		synctest.Wait()
		if r := one(e, "starts"); r.Phase != Ended || r.Ending != StoppedByWall || strings.Contains(f.said(), "start starts") {
			t.Errorf("the job that was only starting: %+v\n%s", r, f.said())
		}
		if _, err := e.Start(ctx, order("later")); !errors.Is(err, ErrNoWall) {
			t.Errorf("a job behind an open wall: %v", err)
		}
	})
}

func TestLook_endings(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		ctx := t.Context()
		e, f := room(t)
		look := func() {
			t.Helper()
			if err := e.Look(ctx); err != nil {
				t.Fatal(err)
			}
			synctest.Wait()
		}
		for _, c := range []struct {
			name   string
			end    func()
			ending Ending
			exit   int
		}{
			{"well", func() { f.end("well", 0, false) }, Finished, 0},
			{"badly", func() { f.end("badly", 3, false) }, Failed, 3},
			{"memory", func() { f.end("memory", 137, true) }, OutOfMemory, 137},
			{"gone", func() { _ = f.RemoveOwned(ctx, "gone") }, Failed, 0},
			{"long", func() { time.Sleep(61 * time.Minute) }, TooLong, 0},
		} {
			o := order(c.name)
			o.MilliCPUs = 4000 // each needs the whole room, so the last one gave it back
			if _, err := e.Start(ctx, o); err != nil {
				t.Fatalf("%s: %v", c.name, err)
			}
			synctest.Wait()
			look()
			if r := one(e, c.name); r.Phase != Running {
				t.Fatalf("%s: %+v", c.name, r)
			}
			c.end()
			look()
			if r := one(e, c.name); r.Phase != Ended || r.Ending != c.ending || r.Exit != c.exit || r.Ended == nil {
				t.Errorf("%s: %+v, want %s %d", c.name, r, c.ending, c.exit)
			}
			if lines, found, err := e.Log(ctx, c.name); !found || err != nil || len(lines) != 1 {
				t.Errorf("%s: log %v %t %v", c.name, lines, found, err)
			}
		}
		e.Stop(ctx, "well")
		if r := one(e, "well"); r.Name != "" {
			t.Error("an ended runner was not forgotten")
		}
		time.Sleep(25 * time.Hour)
		look()
		if n := len(e.runners); n != 0 {
			t.Errorf("%d ended runners are kept for ever", n)
		}
	})
}

func TestStart_failureGivesTheRoomBack(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		e, f := room(t)
		f.err = errors.New("no")
		if _, err := e.Start(t.Context(), order("a")); err != nil {
			t.Fatal(err)
		}
		synctest.Wait()
		if r := one(e, "a"); r.Phase != Ended || r.Ending != NotStarted {
			t.Errorf("%+v", r)
		}
		if len(e.nets.taken) != 0 || !strings.Contains(f.said(), "no network mjo-0") {
			t.Errorf("its network stays: %v\n%s", e.nets.taken, f.said())
		}
	})
}

func TestState_waitsForAChange(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		e, _ := room(t)
		rev := e.State(t.Context(), ^uint64(0)).Revision
		got := make(chan State, 1)
		go func() { got <- e.State(t.Context(), rev) }()
		synctest.Wait()
		if len(got) != 0 {
			t.Fatal("it answered without a change")
		}
		if _, err := e.Start(t.Context(), order("a")); err != nil {
			t.Fatal(err)
		}
		if s := <-got; s.Revision == rev || len(s.Runners) != 1 {
			t.Errorf("%+v", s)
		}
		synctest.Wait()
		short, cancel := context.WithTimeout(t.Context(), time.Second)
		defer cancel()
		if s := e.State(short, e.rev); s.Revision != e.rev {
			t.Errorf("at the end of the wait: %+v", s)
		}
	})
}

func TestFinish_waitsForRunningJobs(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		e, f := room(t)
		if _, err := e.Start(t.Context(), order("a")); err != nil {
			t.Fatal(err)
		}
		synctest.Wait()
		left := make(chan int, 1)
		go func() { left <- e.Finish(t.Context()) }()
		synctest.Wait()
		if _, err := e.Start(t.Context(), order("b")); !errors.Is(err, ErrStopping) {
			t.Errorf("a new job while stopping: %v", err)
		}
		f.end("a", 0, false)
		if err := e.Look(t.Context()); err != nil {
			t.Fatal(err)
		}
		if n := <-left; n != 0 {
			t.Errorf("%d left", n)
		}
	})
}

func TestClean_tellsWhatWasInterrupted(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		e, f := room(t)
		f.made["old"] = &docker.Container{ID: "old", Name: "/old"}
		f.reqs["old"] = &docker.CreateRequest{Labels: map[string]string{labelProfile: "default", labelCreated: time.Now().Format(time.RFC3339Nano)}}
		f.made["manade-test-mjo-1"] = &docker.Container{ID: "manade-test-mjo-1", Name: "/manade-test-mjo-1"}
		if err := e.Clean(t.Context()); err != nil {
			t.Fatal(err)
		}
		if r := one(e, "old"); r.Ending != Interrupted || r.Profile != "default" {
			t.Errorf("%+v", r)
		}
		if len(f.made) != 0 || len(e.runners) != 1 || !strings.Contains(f.said(), "no network mjo-7") {
			t.Errorf("left: %v, runners %v\n%s", f.made, e.runners, f.said())
		}
	})
}

func TestNets(t *testing.T) {
	n := newNets(netip.MustParsePrefix("10.201.0.0/28")) // room for two
	a, i, err := n.take(true)
	b, _, err2 := n.take(false)
	if err != nil || err2 != nil || a.Subnet.Overlaps(b.Subnet) || a.Internal || !b.Internal || a.Bridge != "mjo-0" || b.Bridge != "mjs-1" {
		t.Fatalf("%+v %+v %v %v", a, b, err, err2)
	}
	if gateway(b).String() != "10.201.0.9" {
		t.Errorf("gateway %s", gateway(b))
	}
	if _, _, err := n.take(true); !errors.Is(err, errNoSubnet) {
		t.Errorf("a third: %v", err)
	}
	n.give(i)
	if c, _, err := n.take(true); err != nil || c.Subnet != a.Subnet {
		t.Errorf("after giving one back: %v %v", c, err)
	}
}

func TestVerdict(t *testing.T) {
	for _, c := range []struct {
		lines []string
		want  Problem
		bad   bool
	}{
		{[]string{"done"}, "", false},
		{[]string{"no_github", "done"}, WallNoGitHub, false},
		{[]string{"no_github", "leak", "done"}, WallOpen, false},
		{[]string{"leak"}, WallOpen, false},
		{nil, "", true},
		{[]string{"no_github"}, "", true},
	} {
		if got, err := verdict(c.lines); got != c.want || (err != nil) != c.bad {
			t.Errorf("%v: %q %v", c.lines, got, err)
		}
	}
}

func TestGuard_seesAChange(t *testing.T) {
	kernel := "chain { policy drop; policy drop; policy drop; }"
	g := &Guard{nft: func(_ context.Context, _ string, args ...string) (string, error) {
		if args[0] == "-f" {
			return "", nil
		}
		if kernel == "" {
			return "", errors.New("no such table")
		}
		return kernel, nil
	}}
	if g.Stands(t.Context()) {
		t.Error("it stands before it was loaded")
	}
	if err := g.Load(t.Context()); err != nil || !g.Stands(t.Context()) {
		t.Fatalf("after loading: %v", err)
	}
	for _, now := range []string{"", kernel + "accept", "chain { policy accept; policy drop; policy drop; }"} {
		kernel = now
		if g.Stands(t.Context()) {
			t.Errorf("%q still stands", now)
		}
	}
	if err := g.Load(t.Context()); err == nil {
		t.Error("a kernel that lists other rules was believed")
	}
}
