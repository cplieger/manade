package executor

import (
	"context"
	"fmt"
	"maps"
	"net/netip"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/cplieger/manade/internal/docker"
)

// Phase is how far a runner is.
type Phase string

// The phases, in their order.
const (
	Starting Phase = "starting"
	Running  Phase = "running"
	Ended    Phase = "ended"
)

// Ending is why a runner ended.
type Ending string

// The endings.
const (
	Finished      Ending = "finished"
	Failed        Ending = "failed" // the runner itself, not a job that is red
	NotStarted    Ending = "not_started"
	OutOfMemory   Ending = "out_of_memory"
	TooLong       Ending = "too_long"
	StoppedByCall Ending = "stopped"
	StoppedByWall Ending = "wall_open"
	Interrupted   Ending = "interrupted" // the executor was restarted
)

// Runner is one runner as the centre sees it.
type Runner struct {
	Created time.Time  `json:"created"`
	Ended   *time.Time `json:"ended,omitempty"`
	Name    string     `json:"name"`
	Profile string     `json:"profile"`
	Phase   Phase      `json:"phase"`
	Ending  Ending     `json:"ending,omitempty"`
	Exit    int        `json:"exit,omitempty"`
}

// Order is a runner to start.
type Order struct {
	Name      string `json:"name"`
	Profile   string `json:"profile"`
	Image     string `json:"image"` // a name from [Config.Images], never an address
	MilliCPUs int64  `json:"milli_cpus"`
	Memory    int64  `json:"memory"`
	PIDs      int64  `json:"pids"`
	Minutes   int64  `json:"minutes"`
	Internet  bool   `json:"internet"`
	// Ticket is GitHub's one-time ticket. It is given to the runner and kept nowhere.
	Ticket string `json:"ticket"`
}

type runner struct {
	Runner
	order Order              // without its ticket
	net   *docker.JobNetwork // nil for one an earlier run left behind
	log   []string
	slot  int
	// why is set by whoever ends a runner before it ends by itself.
	why Ending
}

const (
	labelProfile = "manade.profile"
	labelCreated = "manade.runner-created"
	labelOrder   = "manade.order"
	jitVariable  = "ACTIONS_RUNNER_INPUT_JITCONFIG"
	runnerStart  = "/home/runner/run.sh"

	logLines  = 400
	stopGrace = 10 * time.Second
	keepEnded = 24 * time.Hour // an ended runner nobody asked about is forgotten then

	// The least and the most of one runner.
	minMemory  = 256 << 20
	maxPIDs    = 65536
	maxMinutes = 5 * 24 * 60 // GitHub ends a job then

	// GatePort is where the way out of a job without internet stands.
	GatePort = 3128
)

var nameRule = regexp.MustCompile(`^[a-z0-9][a-z0-9-]{0,62}$`)

func (o *Order) check() error {
	switch {
	case !nameRule.MatchString(o.Name):
		return fmt.Errorf("%w: name", ErrBadRunner)
	case !nameRule.MatchString(o.Profile):
		return fmt.Errorf("%w: profile", ErrBadRunner)
	case o.MilliCPUs < 100:
		return fmt.Errorf("%w: milli_cpus", ErrBadRunner)
	case o.Memory < minMemory:
		return fmt.Errorf("%w: memory", ErrBadRunner)
	case o.PIDs < 64 || o.PIDs > maxPIDs:
		return fmt.Errorf("%w: pids", ErrBadRunner)
	case o.Minutes < 1 || o.Minutes > maxMinutes:
		return fmt.Errorf("%w: minutes", ErrBadRunner)
	case o.Ticket == "" || strings.ContainsAny(o.Ticket, "\x00\r\n"):
		return fmt.Errorf("%w: ticket", ErrBadRunner)
	}
	return nil
}

// Start begins a runner and answers before it runs. A name the executor holds
// already is that same runner, whatever else the order says: a caller that got
// no answer asks again and starts nothing twice.
func (e *Executor) Start(ctx context.Context, o Order) (Runner, error) { //nolint:gocritic // hugeParam: the order is changed here
	if err := o.check(); err != nil {
		return Runner{}, err
	}
	e.mu.Lock()
	defer e.mu.Unlock()
	if r, ok := e.runners[o.Name]; ok {
		return r.Runner, nil
	}
	image := e.images[o.Image]
	cpus, memory := e.used()
	switch {
	case e.stop:
		return Runner{}, ErrStopping
	case !e.wall.Proven:
		return Runner{}, ErrNoWall
	case image == "":
		return Runner{}, ErrNoImage
	case cpus+o.MilliCPUs > e.cfg.Limits.MilliCPUs || memory+o.Memory > e.cfg.Limits.Memory:
		return Runner{}, ErrNoRoom
	}
	network, number, err := e.nets.take(o.Internet)
	if err != nil {
		return Runner{}, fmt.Errorf("%w: %w", ErrNoRoom, err)
	}
	r := &runner{Runner: Runner{Name: o.Name, Profile: o.Profile, Phase: Starting, Created: e.now()}, order: o, net: network, slot: number}
	r.order.Ticket = ""
	e.runners[o.Name] = r
	e.touch()
	req := e.request(&o, r, image, network)
	ctx = context.WithoutCancel(ctx) // a caller that goes away does not break a start
	e.work.Go(func() { e.launch(ctx, r, req) })
	return r.Runner, nil
}

// used is what the runners that have not ended hold. The caller holds mu.
func (e *Executor) used() (cpus, memory int64) {
	for _, r := range e.runners {
		if r.Phase != Ended {
			cpus, memory = cpus+r.order.MilliCPUs, memory+r.order.Memory
		}
	}
	return cpus, memory
}

// request is the whole description of a job's container. Nothing in it but the
// numbers and the ticket comes from the order.
func (e *Executor) request(o *Order, r *runner, image string, n *docker.JobNetwork) *docker.CreateRequest {
	yes := true
	env := []string{jitVariable + "=" + o.Ticket}
	if !o.Internet {
		gate := "http://" + netip.AddrPortFrom(gateway(n), GatePort).String()
		env = append(env, "https_proxy="+gate, "HTTPS_PROXY="+gate)
	}
	return &docker.CreateRequest{
		Image: image, Entrypoint: []string{runnerStart}, Env: env,
		Labels: map[string]string{
			labelProfile: o.Profile, labelCreated: r.Created.UTC().Format(time.RFC3339Nano),
			labelOrder: strings.Join([]string{strconv.FormatInt(o.MilliCPUs, 10), strconv.FormatInt(o.Memory, 10), strconv.FormatInt(o.Minutes, 10)}, " "),
		},
		HostConfig: docker.HostConfig{
			NetworkMode: n.Name, Init: &yes, CapDrop: []string{"ALL"}, SecurityOpt: []string{"no-new-privileges:true"},
			NanoCPUs: o.MilliCPUs * 1_000_000, Memory: o.Memory, MemorySwap: o.Memory, PidsLimit: &o.PIDs,
			LogConfig: docker.LogConfig{Type: "json-file", Config: map[string]string{"max-size": "10m", "max-file": "2"}},
		},
	}
}

// launch creates the network and the container and starts it, unless somebody
// ended the runner meanwhile.
func (e *Executor) launch(ctx context.Context, r *runner, req *docker.CreateRequest) {
	err := e.docker.CreateJobNetwork(ctx, r.net)
	if err == nil {
		res := e.docker.Create(ctx, r.Name, req)
		if err = res.Err; res.Outcome == docker.Done && !e.told(r) {
			res = e.docker.Start(ctx, res.ID)
			err = res.Err
		}
	}
	e.mu.Lock()
	stopped := r.why != ""
	if err == nil && !stopped {
		r.Phase = Running
		e.touch()
		e.mu.Unlock()
		e.log.Info("A runner was started", "runner", r.Name, "profile", r.Profile)
		return
	}
	e.mu.Unlock()
	if err != nil {
		e.log.Error("A runner was not started", "runner", r.Name, "profile", r.Profile, "error", err)
	}
	e.finish(ctx, r, NotStarted, 0)
}

// told reports whether somebody ended r before it ran.
func (e *Executor) told(r *runner) bool {
	e.mu.Lock()
	defer e.mu.Unlock()
	return r.why != ""
}

// Stop ends a runner, or forgets one that has ended. One the executor does not
// hold is no error.
func (e *Executor) Stop(ctx context.Context, name string) {
	e.mu.Lock()
	r, ok := e.runners[name]
	if ok && r.Phase == Ended {
		delete(e.runners, name)
		e.touch()
		ok = false
	}
	e.mu.Unlock()
	if ok {
		e.end(ctx, name, StoppedByCall)
	}
}

// end stops a runner that has not ended, for why. One that is only starting is
// ended by its start.
func (e *Executor) end(ctx context.Context, name string, why Ending) {
	e.mu.Lock()
	r, ok := e.runners[name]
	if !ok || r.Phase == Ended || r.why != "" {
		e.mu.Unlock()
		return
	}
	r.why = why
	running := r.Phase == Running
	e.mu.Unlock()
	e.log.Warn("A runner is stopped", "runner", name, "why", why)
	if !running {
		return
	}
	ctx = context.WithoutCancel(ctx)
	grace := stopGrace
	if why == StoppedByWall {
		grace = 0 // first the end of the job, then everything else
	}
	if err := e.docker.StopContainer(ctx, name, grace); err != nil {
		e.log.Warn("A runner was not stopped, so it is removed", "runner", name, "error", err)
	}
	e.finish(ctx, r, why, 0)
}

// finish keeps the end of the log, removes the container and its network and
// only then calls the runner ended: until then its room is not free.
func (e *Executor) finish(ctx context.Context, r *runner, ending Ending, exit int) {
	lines, err := e.docker.Logs(ctx, r.Name, logLines)
	if err != nil && ending != NotStarted {
		e.log.Warn("The end of a runner's log was not read", "runner", r.Name, "error", err)
	}
	for wait := time.Second; ; wait = min(2*wait, time.Minute) {
		err := e.docker.RemoveOwned(ctx, r.Name)
		if err == nil {
			err = e.docker.RemoveNetwork(ctx, r.net.Name)
		}
		if err == nil {
			break
		}
		e.log.Warn("A runner that has ended was not removed yet", "runner", r.Name, "error", err)
		time.Sleep(wait)
	}
	e.mu.Lock()
	defer e.mu.Unlock()
	if r.why != "" {
		ending = r.why
	}
	at := e.now()
	r.Phase, r.Ending, r.Exit, r.Ended, r.log = Ended, ending, exit, &at, lines
	e.nets.give(r.slot)
	e.touch()
	e.log.Info("A runner ended", "runner", r.Name, "profile", r.Profile, "ending", ending, "exit", exit)
}

// Log is the end of the log of a runner that has ended or still runs.
func (e *Executor) Log(ctx context.Context, name string) (lines []string, found bool, err error) {
	e.mu.Lock()
	r, ok := e.runners[name]
	var phase Phase
	if ok {
		phase, lines = r.Phase, r.log
	}
	e.mu.Unlock()
	if ok && phase == Running {
		lines, err = e.docker.Logs(ctx, name, logLines)
	}
	return lines, ok, err
}

// Look finds the runners that have ended, stops those that ran too long and
// forgets old ones. It is called every second or two.
func (e *Executor) Look(ctx context.Context) error {
	list, err := e.docker.ListContainers(ctx)
	if err != nil {
		return err
	}
	alive := map[string]bool{}
	for i := range list {
		switch list[i].State {
		case docker.StateExited, docker.StateDead, docker.StateRemoving:
		default:
			alive[list[i].ID] = true
		}
	}
	now := e.now()
	e.mu.Lock()
	running := map[string]*runner{}
	for name, r := range e.runners {
		switch {
		case r.Phase == Ended && now.Sub(*r.Ended) > keepEnded:
			delete(e.runners, name)
			e.touch()
		case r.Phase == Running && r.why == "":
			running[name] = r
		}
	}
	e.mu.Unlock()
	for _, name := range slices.Sorted(maps.Keys(running)) {
		r := running[name]
		ctr, found, err := e.docker.InspectContainer(ctx, name)
		if err != nil {
			return err
		}
		switch {
		case found && alive[ctr.ID]:
			if now.Sub(r.Created) > time.Duration(r.order.Minutes)*time.Minute {
				e.work.Go(func() { e.end(ctx, name, TooLong) })
			}
			continue
		case found && ctr.State.Status != docker.StateExited && ctr.State.Status != docker.StateDead:
			continue // it began after the list was read
		}
		ending := Finished
		switch {
		case !found:
			ending = Failed
		case ctr.State.OOMKilled:
			ending = OutOfMemory
		case ctr.State.ExitCode != 0:
			ending = Failed
		}
		e.mu.Lock()
		mine := r.why == ""
		if mine {
			r.why = ending
		}
		e.mu.Unlock()
		if mine {
			e.work.Go(func() { e.finish(context.WithoutCancel(ctx), r, ending, ctr.State.ExitCode) })
		}
	}
	return nil
}

// Clean ends what an earlier run of the executor left behind: its Docker was
// stopped with it, so none of these jobs goes on. The centre hears of each.
func (e *Executor) Clean(ctx context.Context) error {
	list, err := e.docker.ListContainers(ctx)
	if err != nil {
		return err
	}
	for i := range list {
		ctr, found, err := e.docker.InspectContainer(ctx, list[i].ID)
		if err != nil {
			return err
		}
		name, created := strings.TrimPrefix(ctr.Name, "/"), list[i].Labels[labelCreated]
		if !found {
			continue
		}
		if at, err := time.Parse(time.RFC3339Nano, created); err == nil && nameRule.MatchString(name) {
			lines, _ := e.docker.Logs(ctx, ctr.ID, logLines)
			end := e.now()
			e.mu.Lock()
			e.runners[name] = &runner{
				Runner: Runner{Name: name, Profile: list[i].Labels[labelProfile], Phase: Ended, Ending: Interrupted, Exit: ctr.State.ExitCode, Created: at, Ended: &end},
				log:    lines, why: Interrupted,
			}
			e.touch()
			e.mu.Unlock()
		}
		if err := e.docker.RemoveOwned(ctx, ctr.ID); err != nil {
			return err
		}
	}
	names, err := e.docker.ListJobNetworks(ctx)
	if err != nil {
		return err
	}
	for _, name := range names {
		if err := e.docker.RemoveNetwork(ctx, name); err != nil {
			return err
		}
	}
	return nil
}
