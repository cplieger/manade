// Package executor runs jobs in containers behind a wall. It has a Docker of
// its own inside its container and is told by the centre which runner to start;
// it never takes a container's description from it. What a job may reach stands
// in the executor's own start entry.
package executor

import (
	"context"
	"errors"
	"log/slog"
	"net/netip"
	"slices"
	"sync"
	"time"

	"github.com/cplieger/manade/internal/docker"
)

// Limits are the most this executor gives away, to all runners together.
type Limits struct {
	MilliCPUs int64 `json:"milli_cpus"`
	Memory    int64 `json:"memory"`
}

// Config is an executor's start entry.
type Config struct {
	Resolvers []netip.Addr
	// Images are the job images it may run, by the name a profile uses.
	Images map[string]string
	// Subnet is what the networks of the jobs are cut from.
	Subnet netip.Prefix
	Limits Limits
	// CallPort is where the centre calls.
	CallPort uint16
	// Finish is how long running jobs may go on when the executor is stopped.
	Finish time.Duration
}

// Docker is what the executor asks of its daemon.
type Docker interface {
	Create(ctx context.Context, name string, req *docker.CreateRequest) docker.Result
	Start(ctx context.Context, id string) docker.Result
	InspectContainer(ctx context.Context, ref string) (docker.Container, bool, error)
	ListContainers(ctx context.Context) ([]docker.Summary, error)
	Logs(ctx context.Context, id string, n int) ([]string, error)
	StopContainer(ctx context.Context, id string, grace time.Duration) error
	RemoveOwned(ctx context.Context, ref string) error
	CreateJobNetwork(ctx context.Context, n *docker.JobNetwork) error
	RemoveNetwork(ctx context.Context, name string) error
	ListJobNetworks(ctx context.Context) ([]string, error)
	InspectImage(ctx context.Context, ref string) (docker.Image, bool, error)
	PullImage(ctx context.Context, ref, auth string) error
}

// Why a runner is not started.
var (
	ErrStopping  = errors.New("the executor is being stopped")
	ErrNoWall    = errors.New("the wall around the jobs is not proven")
	ErrNoImage   = errors.New("the executor may not run this image, or does not have it yet")
	ErrNoRoom    = errors.New("the executor has no room for this runner")
	ErrBadRunner = errors.New("the runner is not described as it must be")
)

// Wall is what is known of the wall.
type Wall struct {
	// Proven is whether the last look found it whole. Without it no job starts.
	Proven bool `json:"proven"`
	// Problem is a [Problem]'s name while it is not.
	Problem Problem   `json:"problem,omitempty"`
	Since   time.Time `json:"since"`
}

// Problem says what is wrong with the wall.
type Problem string

// The problems. After WallOpen running jobs are stopped; the others only keep
// new ones from starting.
const (
	WallUntested   Problem = "untested"
	WallOpen       Problem = "open"
	WallNoGitHub   Problem = "github_unreachable"
	WallTestFailed Problem = "test_failed"
)

// State is everything the centre needs to know. Revision grows with every
// change, so a caller can wait for the next one.
type State struct {
	Wall     Wall              `json:"wall"`
	Images   map[string]string `json:"images"` // the image each name stands for now, "" while it is not there
	Runners  []Runner          `json:"runners"`
	Limits   Limits            `json:"limits"`
	Revision uint64            `json:"revision"`
	Stopping bool              `json:"stopping"`
}

// Executor holds the runners. Its methods are safe for concurrent use.
type Executor struct {
	docker Docker
	log    *slog.Logger
	now    func() time.Time
	// changed is closed and replaced at every change.
	changed chan struct{}
	runners map[string]*runner
	images  map[string]string
	nets    *nets
	cfg     Config
	wall    Wall
	rev     uint64
	mu      sync.Mutex
	stop    bool
	work    sync.WaitGroup
}

// New is an executor on daemon d. Nothing starts before [Executor.SetWall] says
// that the wall is proven.
func New(cfg *Config, d Docker, log *slog.Logger) *Executor {
	e := &Executor{
		cfg: *cfg, docker: d, log: log, now: time.Now, changed: make(chan struct{}),
		runners: map[string]*runner{}, images: map[string]string{}, nets: newNets(cfg.Subnet),
	}
	e.wall = Wall{Problem: WallUntested, Since: e.now()}
	return e
}

// touch marks a change. The caller holds mu.
func (e *Executor) touch() {
	e.rev++
	close(e.changed)
	e.changed = make(chan struct{})
}

// SetWall records what a look at the wall found. An open wall stops every job.
func (e *Executor) SetWall(ctx context.Context, p Problem) {
	e.mu.Lock()
	if e.wall.Proven != (p == "") || e.wall.Problem != p {
		e.wall = Wall{Proven: p == "", Problem: p, Since: e.now()}
		e.touch()
		if p == "" {
			e.log.Info("The wall around the jobs is proven")
		} else {
			e.log.Error("The wall around the jobs is not proven, so no job starts", "problem", p)
		}
	}
	var names []string
	if p == WallOpen {
		for name, r := range e.runners {
			if r.Phase != Ended {
				names = append(names, name)
			}
		}
	}
	e.mu.Unlock()
	var all sync.WaitGroup
	for _, name := range names {
		all.Go(func() { e.end(ctx, name, StoppedByWall) })
	}
	all.Wait()
}

// State answers at once when the state has moved on from since, and otherwise
// waits for a change until ctx ends.
func (e *Executor) State(ctx context.Context, since uint64) State {
	for {
		e.mu.Lock()
		if e.rev != since || ctx.Err() != nil {
			defer e.mu.Unlock()
			s := State{Wall: e.wall, Images: map[string]string{}, Runners: make([]Runner, 0, len(e.runners)), Limits: e.cfg.Limits, Revision: e.rev, Stopping: e.stop}
			for name := range e.cfg.Images {
				s.Images[name] = e.images[name]
			}
			for _, r := range e.runners {
				s.Runners = append(s.Runners, r.Runner)
			}
			slices.SortFunc(s.Runners, func(a, b Runner) int { return a.Created.Compare(b.Created) })
			return s
		}
		changed := e.changed
		e.mu.Unlock()
		select {
		case <-changed:
		case <-ctx.Done():
		}
	}
}

// Finish refuses new runners and waits for the running ones, as long as the
// start entry says or until ctx ends. It answers how many were still running.
func (e *Executor) Finish(ctx context.Context) int {
	ctx, cancel := context.WithTimeout(ctx, e.cfg.Finish)
	defer cancel()
	e.mu.Lock()
	if !e.stop {
		e.stop = true
		e.touch()
	}
	e.mu.Unlock()
	for {
		e.mu.Lock()
		left := 0
		for _, r := range e.runners {
			if r.Phase != Ended {
				left++
			}
		}
		changed := e.changed
		e.mu.Unlock()
		if left == 0 {
			return 0
		}
		select {
		case <-changed:
		case <-ctx.Done():
			return left
		}
	}
}
