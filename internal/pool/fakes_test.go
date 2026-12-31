package pool

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"maps"
	"net"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/cplieger/manade/internal/config"
	"github.com/cplieger/manade/internal/github"
	"github.com/cplieger/manade/internal/hostapi"
	"github.com/cplieger/manade/internal/serving"
)

// poolConfig is testConfig with one repository per key, the pool's
// name, and each profile's lifetimes.
func poolConfig(hosts []hostSpec, profiles []profileSpec, scopes ...string) *config.Config {
	cfg := testConfig(hosts, profiles)
	cfg.Pool.Name, cfg.Pool.RunnerVariable, cfg.Pool.ImageRefresh = "manade", "MANADE_RUNNER", config.MillisOf(time.Hour)
	for i := range cfg.Profiles {
		cfg.Profiles[i].MaxLifetime, cfg.Profiles[i].IdleTimeout = config.MillisOf(2*time.Hour), config.MillisOf(idleFor)
	}
	for _, key := range scopes {
		addRepo(cfg, key)
	}
	return cfg
}

// repoOf is the repository with key, served every profile of cfg, the first its
// default. Its name is never its key, so that no test takes one for the other.
func repoOf(cfg *config.Config, key string) config.Repo {
	owner, _, _ := strings.Cut(key, "/")
	r := config.Repo{Key: key, Name: "the " + key, Owner: owner, Kind: config.ScopeRepo, WriteVariable: true}
	for i := range cfg.Profiles {
		r.Profiles = append(r.Profiles, cfg.Profiles[i].Name)
	}
	if len(r.Profiles) > 0 {
		r.DefaultProfile = r.Profiles[0]
	}
	return r
}

// addRepo serves the repository with key too.
func addRepo(cfg *config.Config, key string) {
	cfg.Repos = append(cfg.Repos, repoOf(cfg, key))
	seat(cfg)
}

// seat makes the scopes of cfg's repositories: one each, or one for each
// profile of an owner that begins with org.
func seat(cfg *config.Config) {
	cfg.Scopes = nil
	for i := range cfg.Repos {
		r := &cfg.Repos[i]
		served := slices.Concat(r.Profiles, r.Leaving)
		if !strings.HasPrefix(r.Owner, "org") {
			if len(served) > 0 {
				cfg.Scopes = append(cfg.Scopes, config.Scope{Place: r.Place, Profiles: served, Repos: []string{r.Key}})
			}
			continue
		}
		for _, p := range served {
			key := r.Owner + "/" + p
			at := slices.IndexFunc(cfg.Scopes, func(s config.Scope) bool { return s.Key == key })
			if at < 0 {
				at = len(cfg.Scopes)
				cfg.Scopes = append(cfg.Scopes, config.Scope{Key: key, Name: "the " + r.Owner, Owner: r.Owner, Kind: config.ScopeOrg, Profiles: []string{p}})
			}
			cfg.Scopes[at].Repos = append(cfg.Scopes[at].Repos, r.Key)
		}
	}
}

// leave has profile leave each repository of cfg among keys, whose new jobs may
// no longer use it.
func leave(cfg *config.Config, profile string, keys ...string) {
	for _, r := range takeAway(cfg, profile, keys...) {
		r.Leaving = append(slices.Clone(r.Leaving), profile)
	}
	seat(cfg)
}

// turnOff has every profile leave the repository with key.
func turnOff(cfg *config.Config, key string) {
	for i := range cfg.Profiles {
		leave(cfg, cfg.Profiles[i].Name, key)
	}
}

// takeAway has each repository of cfg among keys served profile no more, and
// answers them.
func takeAway(cfg *config.Config, profile string, keys ...string) []*config.Repo {
	var out []*config.Repo
	other := func(p string) bool { return p == profile }
	for i := range cfg.Repos {
		if r := &cfg.Repos[i]; slices.Contains(keys, r.Key) {
			r.Profiles = slices.DeleteFunc(slices.Clone(r.Profiles), other)
			r.Leaving = slices.DeleteFunc(slices.Clone(r.Leaving), other)
			out = append(out, r)
		}
	}
	seat(cfg)
	return out
}

// cloneConfig copies cfg deep enough that editing the copy's hosts,
// profiles and scopes leaves cfg as it was.
func cloneConfig(cfg *config.Config) *config.Config {
	c := *cfg
	c.Hosts = slices.Clone(cfg.Hosts)
	for i := range c.Hosts {
		if r := c.Hosts[i].Room; r != nil {
			room := *r
			c.Hosts[i].Room = &room
		}
	}
	c.Repos, c.Scopes = slices.Clone(cfg.Repos), slices.Clone(cfg.Scopes)
	c.Profiles = slices.Clone(cfg.Profiles)
	for i := range c.Profiles {
		c.Profiles[i].Hosts = slices.Clone(cfg.Profiles[i].Hosts)
	}
	return &c
}

var errLink = errors.New("fake: the link is down")

// fakeHost is a host's API over an in-memory record of its runners, each
// entry standing for its record and its container alike.
type fakeHost struct {
	// runner is the version of GitHub's runner in its images.
	runner string
	// arch is its processor.
	arch string
	// notUp, set, is a host waiting for its first section or booting it:
	// its status says so and every other call answers notUp.
	notUp    error
	hold     chan struct{}
	runs     map[string]*hostapi.Runner
	probe    func(ctx context.Context) (hostapi.ProbeReport, error)
	notReady map[string]bool
	// refusal is what a host that refuses answers, NotReadyError when nil.
	refusal error
	reasons map[string]hostapi.Reason
	cfg     *config.Config
	held    chan struct{}
	name    string
	section string
	// pending and refused are the sections it holds and refuses beside it;
	// delivery, set, is its answer to a delivery, each kept in delivered.
	pending, refused string
	// waitingFor names the runners that its pending section waits for.
	waitingFor []string
	// letGo reports that the pool holds it no more.
	letGo     bool
	delivery  error
	delivered []hostapi.Section
	// policy is the policy hash the status reports, "policy" when empty;
	// narrowed its PolicyNarrowedFrom.
	policy, narrowed string
	state            hostapi.SectionState
	deleted          []string
	pulled           []string
	probes           int
	streams          int
	timeouts         int
	posts            int
	inst             int
	lost             int
	// stopOnly is how many deletes stop the container and then fail.
	stopOnly int
	// cut is how many of the next calls close the connection mid-call:
	// the call's effect lands and its answer is lost.
	cut          int
	mu           sync.Mutex
	down         bool
	disconnected bool
	refuse       bool
	failStart    bool
	// streamEnds, set, ends each events stream at once, as a host does at
	// its stream's bound.
	streamEnds bool
	// agents is each POST's agent, in order.
	agents []hostapi.Agent
	// enrolled is a host on the TLS listener. Its connection is closed
	// until its next redial, or waiting, refused at every handshake until
	// its machine restarts with a new token (Join again, Reset the CA).
	enrolled, closed, waiting bool
}

// errCut is a call whose connection closed before its answer came.
var errCut = fmt.Errorf("fake: the connection closed mid-call: %w", net.ErrClosed)

// cutCall reports that the connection closes in the middle of this call,
// closing it; f.mu is held.
func (f *fakeHost) cutCall() bool {
	if f.cut == 0 {
		return false
	}
	f.cut--
	f.closed = true
	return true
}

// rejoin is the machine's restart with its new token: the supervisor
// restarts, ending every running container, and the host connects again.
func (f *fakeHost) rejoin() {
	f.restart(crashExitCode)
	f.set(func(f *fakeHost) { f.waiting = false })
}

func (f *fakeHost) isWaiting() bool {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.waiting
}

func newFakeHost(cfg *config.Config, name, section string) *fakeHost {
	return &fakeHost{cfg: cfg, name: name, section: section, runs: map[string]*hostapi.Runner{}, notReady: map[string]bool{}, reasons: map[string]hostapi.Reason{}}
}

// ran has runner name say how long its container has run.
func (f *fakeHost) ran(name string, d time.Duration) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.runs[name].Ran = hostapi.MillisOf(d)
}

func (f *fakeHost) instance() string { return fmt.Sprintf("%s-%d", f.name, f.inst) }

func (f *fakeHost) Status(context.Context) (hostapi.Status, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.down {
		return hostapi.Status{}, errLink
	}
	if f.cutCall() {
		return hostapi.Status{}, errCut
	}
	if f.notUp != nil {
		return hostapi.Status{InstanceID: f.instance(), Section: hostapi.SectionStatus{State: cmp.Or(f.state, hostapi.SectionWaiting), Hash: f.section}}, nil
	}
	h, _ := f.cfg.Host(f.name)
	sec := hostapi.SectionStatus{State: cmp.Or(f.state, hostapi.SectionRunning), Hash: f.section, PendingHash: f.pending, Waiting: f.waitingFor}
	if f.refused != "" {
		sec.Refused = &hostapi.SectionRefusal{Hash: f.refused}
	}
	st := hostapi.Status{
		Architecture: f.arch,
		InstanceID:   f.instance(), PolicyHash: cmp.Or(f.policy, "policy"), PolicyNarrowedFrom: f.narrowed,
		Section:       sec,
		Limits:        hostapi.HostLimits{MilliCPUs: hostapi.Quantity(max(h.Budget().MilliCPUs, 64000)), Memory: 1 << 50},
		Memory:        hostapi.MemoryStatus{Limit: 1 << 50, Admissible: 1 << 49, Reserve: 1 << 28},
		Data:          hostapi.DataStatus{Size: 1 << 50, Free: 1 << 49},
		ProbeDeadline: hostapi.MillisOf(time.Minute),
	}
	for i := range f.cfg.Profiles {
		if pr := &f.cfg.Profiles[i]; slices.Contains(pr.Hosts, f.name) {
			st.Profiles = append(st.Profiles, hostapi.ProfileStatus{Name: pr.Name, Ready: !f.notReady[pr.Name], Reason: f.reasons[pr.Name], Runner: f.runner})
		}
	}
	return st, nil
}

// DeliverSection takes a section, whose settings a test's are its hash, and
// runs it at once.
func (f *fakeHost) DeliverSection(_ context.Context, sec *hostapi.Section) (hostapi.SectionAnswer, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.delivered = append(f.delivered, *sec)
	if f.delivery != nil {
		return hostapi.SectionAnswer{}, f.delivery
	}
	f.section, f.pending, f.refused = strings.Trim(string(sec.Settings), `"`), "", ""
	if errors.Is(f.notUp, hostapi.ErrWaitingForSection) {
		f.notUp = nil
	}
	return hostapi.SectionAnswer{Hash: f.section, Applies: hostapi.SectionApplied}, nil
}

func (f *fakeHost) deliveries() []hostapi.Section {
	f.mu.Lock()
	defer f.mu.Unlock()
	return slices.Clone(f.delivered)
}

func (f *fakeHost) LaunchRunner(_ context.Context, req *hostapi.RunnerRequest) (hostapi.RunnerAnswer, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.posts++
	f.agents = append(f.agents, req.Agent)
	if f.down {
		return hostapi.RunnerAnswer{}, errLink
	}
	if f.notUp != nil {
		return hostapi.RunnerAnswer{}, f.notUp
	}
	if r := f.runs[req.RunnerName]; r != nil {
		return hostapi.RunnerAnswer{InstanceID: f.instance(), Runner: *r}, nil
	}
	pr, ok := f.cfg.Profile(req.Profile)
	if !ok || !slices.Contains(pr.Hosts, f.name) {
		return hostapi.RunnerAnswer{}, hostapi.ErrUnknownProfile
	}
	if f.refuse && f.refusal != nil {
		return hostapi.RunnerAnswer{}, f.refusal
	}
	if f.refuse || f.notReady[req.Profile] {
		return hostapi.RunnerAnswer{}, &hostapi.NotReadyError{Profile: req.Profile, Reason: hostapi.ReasonImageMissing}
	}
	r := &hostapi.Runner{
		Name: req.RunnerName, Profile: req.Profile, Scope: req.Scope, RunnerID: req.RunnerID, State: hostapi.StateRunning, Image: "sha256:of-" + req.Profile,
		Limits: hostapi.Limits{MilliCPUs: hostapi.Quantity(pr.MilliCPUs), Memory: hostapi.Bytes(pr.Memory), Disk: hostapi.Bytes(pr.Disk)},
	}
	if f.failStart {
		r.State, r.Reason = hostapi.StateFailed, "the daemon refused the create"
	}
	f.runs[r.Name] = r
	if f.cutCall() {
		return hostapi.RunnerAnswer{}, errCut
	}
	if f.timeouts > 0 {
		f.timeouts--
		return hostapi.RunnerAnswer{}, context.DeadlineExceeded
	}
	return hostapi.RunnerAnswer{InstanceID: f.instance(), Runner: *r}, nil
}

func (f *fakeHost) Runners(context.Context) (hostapi.RunnerList, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.down {
		return hostapi.RunnerList{}, errLink
	}
	if f.notUp != nil {
		return hostapi.RunnerList{}, f.notUp
	}
	if f.cutCall() {
		return hostapi.RunnerList{}, errCut
	}
	l := hostapi.RunnerList{InstanceID: f.instance()}
	for _, name := range slices.Sorted(maps.Keys(f.runs)) {
		l.Runners = append(l.Runners, *f.runs[name])
	}
	return l, nil
}

func (f *fakeHost) DeleteRunner(_ context.Context, name string, diag bool) ([]byte, error) {
	f.mu.Lock()
	hold, held := f.hold, f.held
	f.mu.Unlock()
	if hold != nil {
		held <- struct{}{}
		<-hold
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.down {
		return nil, errLink
	}
	if r := f.runs[name]; f.stopOnly > 0 && r != nil {
		f.stopOnly--
		code := hostapi.ExitCode(137)
		r.State, r.ExitCode = hostapi.StateExited, &code
		return nil, errLink
	}
	delete(f.runs, name)
	f.deleted = append(f.deleted, name)
	if f.cutCall() {
		return nil, errCut
	}
	if f.lost > 0 {
		f.lost--
		return nil, errLink
	}
	if diag {
		return []byte("diag of " + name), nil
	}
	return nil, nil
}

func (*fakeHost) Logs(_ context.Context, name string, tail int) ([]byte, error) {
	return fmt.Appendf(nil, "the last %d lines of %s", tail, name), nil
}

func (f *fakeHost) PullImage(ctx context.Context, profile string) error {
	if _, ok := ctx.Deadline(); !ok {
		return errors.New("test: whoever asked would wait as long as the host does")
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.down {
		return errLink
	}
	f.pulled = append(f.pulled, profile)
	return nil
}

func (f *fakeHost) Probe(ctx context.Context, _ time.Duration) (hostapi.ProbeReport, error) {
	f.mu.Lock()
	f.probes++
	probe, down, notUp, cut := f.probe, f.down, f.notUp, f.cutCall()
	f.mu.Unlock()
	switch {
	case down:
		return hostapi.ProbeReport{}, errLink
	case cut:
		return hostapi.ProbeReport{}, errCut
	case notUp != nil:
		return hostapi.ProbeReport{}, notUp
	case probe != nil:
		return probe(ctx)
	}
	return hostapi.ProbeReport{Proven: true}, nil
}

func (f *fakeHost) Events(ctx context.Context, _ func(*hostapi.Event)) error {
	f.mu.Lock()
	f.streams++
	notUp, ends := f.notUp, f.streamEnds
	f.mu.Unlock()
	if notUp != nil {
		return notUp
	}
	if ends {
		return nil
	}
	<-ctx.Done()
	return ctx.Err()
}

// streamCount answers how many events streams were asked of f.
func (f *fakeHost) streamCount() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.streams
}

// exitBlocked is what every runner the fake host ends was kept from.
var exitBlocked = []string{"registry.npmjs.org"}

// exitUsage is what every runner the fake host ends reports it used.
var exitUsage = hostapi.Usage{CPU: hostapi.MillisOf(90 * time.Second), Ran: hostapi.MillisOf(5 * time.Minute), PeakMemory: 300 << 20}

// exit ends runner name's container with code, reporting exitUsage.
func (f *fakeHost) exit(name string, code int) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if r := f.runs[name]; r != nil && r.State == hostapi.StateRunning {
		u := exitUsage
		c := hostapi.ExitCode(code)
		r.State, r.ExitCode, r.Usage, r.BlockedNames = hostapi.StateExited, &c, &u, exitBlocked
	}
}

// restart is a new supervisor: every running container ends with code,
// and the records of runners with no container are gone.
func (f *fakeHost) restart(code int) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.inst++
	for name, r := range f.runs {
		switch r.State {
		case hostapi.StateRunning:
			c := hostapi.ExitCode(code)
			r.State, r.ExitCode = hostapi.StateExited, &c
		case hostapi.StateFailed, hostapi.StateCreating, hostapi.StateStarting:
			delete(f.runs, name)
		case hostapi.StateExited:
		}
	}
}

func (f *fakeHost) running() []string {
	f.mu.Lock()
	defer f.mu.Unlock()
	var out []string
	for name, r := range f.runs {
		if r.State == hostapi.StateRunning {
			out = append(out, name)
		}
	}
	slices.Sort(out)
	return out
}

func (f *fakeHost) set(fn func(*fakeHost)) {
	f.mu.Lock()
	defer f.mu.Unlock()
	fn(f)
}

// fakeLinks is the host listeners' registry over the fake hosts: a host
// is connected unless it is marked disconnected, closed or waiting.
type fakeLinks struct{ hosts []*fakeHost }

func (l *fakeLinks) LetGo(_ context.Context, name string) {
	for _, h := range l.hosts {
		if h.name == name {
			h.set(func(f *fakeHost) { f.letGo, f.disconnected = true, true })
		}
	}
}

func (l *fakeLinks) Host(name string) (HostAPI, bool) {
	for _, h := range l.hosts {
		if h.name != name {
			continue
		}
		h.mu.Lock()
		defer h.mu.Unlock()
		return h, !h.disconnected && !h.closed && !h.waiting
	}
	return nil, false
}

// fakeGitHub is GitHub's scale sets and REST reads: registrations by ID,
// and the ones that hold a job, which GitHub refuses to remove.
type fakeGitHub struct {
	// looked are the scopes of the organization that was last looked around in.
	looked []string
	// onJIT runs before each JIT config.
	onJIT func()
	// names holds what somebody else made in the place of a scale set or group.
	names map[setKey]github.Taken
	// lists are the repositories of each runner group.
	lists map[string][]int64
	// refuses fails every read of a runner.
	refuses bool
	// ends is when each version of the runner gets no more jobs, endsErr fails the
	// question, and endsAsked is each one asked.
	ends      map[string]time.Time
	endsErr   error
	endsAsked []string
	// renamed is the name of a repository that has another one now.
	renamed string
	cfg     *config.Config
	regs    map[int64]bool
	busy    map[int64]bool
	public  map[string]bool
	removed []int64
	// privateFail fails every visibility read, each counted.
	privateFail  bool
	privateReads int
	// vars holds each scope's variables by scope and name without case;
	// varOps, every variable write in order, as "set scope name value" or
	// "delete scope name".
	vars   map[string]string
	varOps []string
	// gone holds the scale sets GitHub no longer has, by goneKey;
	// deleteErr, the scopes whose deletions of one fail. asked and
	// deleted are every such call's scope and scale set.
	gone      map[string]bool
	deleteErr map[string]error
	asked     []config.Scope
	deleted   []github.ScaleSet
	next      int64
	// idBase is added to every ID Ensure answers, and ids replaces the ID
	// of a scale set GitHub created again.
	idBase int
	ids    map[setKey]int
	// varErr answers every variable call when set.
	varErr error
	// writeErr answers every set, and onWrite runs before one.
	writeErr error
	onWrite  func()
	// ensureHold, when set, runs at the start of each ensure, outside mu;
	// with ensureBlock, each ensure answers only once its context ends,
	// keeping each one's deadline in blockedUntil and the most blocked at
	// once in blockedPeak.
	ensureHold   func()
	blockedUntil []time.Time
	blocked      int
	blockedPeak  int
	ensureBlock  bool
	mu           sync.Mutex
	// jitFail refuses each JIT config; ensureFail, each ensure; and ensureCut fails each
	// once what it made is saved.
	jitFail, ensureFail, ensureCut bool
	// ensures counts every ensure asked.
	ensures int
}

func newFakeGitHub(cfg *config.Config) *fakeGitHub {
	return &fakeGitHub{
		cfg: cfg, regs: map[int64]bool{}, busy: map[int64]bool{}, public: map[string]bool{}, vars: map[string]string{},
		gone: map[string]bool{}, deleteErr: map[string]error{}, ids: map[setKey]int{}, names: map[setKey]github.Taken{}, lists: map[string][]int64{},
	}
}

func varKey(scope, name string) string { return strings.ToLower(scope + "\x00" + name) }

func (g *fakeGitHub) Variable(_ context.Context, s *config.Place, name string) (string, bool, error) {
	g.mu.Lock()
	defer g.mu.Unlock()
	if g.varErr != nil {
		return "", false, g.varErr
	}
	v, ok := g.vars[varKey(s.Key, name)]
	return v, ok, nil
}

func (g *fakeGitHub) SetVariable(ctx context.Context, s *config.Place, name, value string) error {
	g.mu.Lock()
	defer g.mu.Unlock()
	if g.onWrite != nil {
		g.onWrite()
	}
	if err := cmp.Or(ctx.Err(), g.varErr, g.writeErr); err != nil {
		return err
	}
	g.vars[varKey(s.Key, name)] = value
	g.varOps = append(g.varOps, "set "+s.Key+" "+name+" "+value)
	return nil
}

func (g *fakeGitHub) DeleteVariable(_ context.Context, s *config.Place, name string) error {
	g.mu.Lock()
	defer g.mu.Unlock()
	if err := cmp.Or(g.varErr, g.writeErr); err != nil {
		return err
	}
	delete(g.vars, varKey(s.Key, name))
	g.varOps = append(g.varOps, "delete "+s.Key+" "+name)
	return nil
}

// variable answers scope's variable name as GitHub holds it.
func (g *fakeGitHub) variable(scope, name string) (string, bool) {
	g.mu.Lock()
	defer g.mu.Unlock()
	v, ok := g.vars[varKey(scope, name)]
	return v, ok
}

// takeOps answers the variable writes since the last call.
func (g *fakeGitHub) takeOps() []string {
	g.mu.Lock()
	defer g.mu.Unlock()
	out := g.varOps
	g.varOps = nil
	return out
}

func (g *fakeGitHub) Ensure(ctx context.Context, _ *config.Config, at *github.Stand, save func(github.ScaleSet) error) (sets []github.ScaleSet, taken map[string]github.Taken, err error) {
	sc := at.Scope
	g.mu.Lock()
	g.ensures++
	hold, block := g.ensureHold, g.ensureBlock
	g.mu.Unlock()
	if hold != nil {
		hold()
	}
	if block {
		g.mu.Lock()
		dl, _ := ctx.Deadline()
		g.blockedUntil = append(g.blockedUntil, dl)
		g.blocked++
		g.blockedPeak = max(g.blockedPeak, g.blocked)
		g.mu.Unlock()
		<-ctx.Done()
		g.mu.Lock()
		g.blocked--
		g.mu.Unlock()
		return nil, nil, ctx.Err()
	}
	g.mu.Lock()
	defer g.mu.Unlock()
	if g.ensureFail {
		return nil, nil, errors.New("fake: GitHub is unreachable")
	}
	taken = map[string]github.Taken{}
	for i := range g.cfg.Profiles {
		if pr := &g.cfg.Profiles[i]; sc.Serves(pr.Name) {
			id := g.idBase + i + 1
			if v, ok := g.ids[setKey{sc.Key, pr.Name}]; ok {
				id = v
			}
			if other, ok := g.names[setKey{sc.Key, pr.Name}]; ok {
				if ours := at.Made[pr.Name]; int64(ours.ID) != other.ID && ours.Group != other.ID {
					taken[pr.Name] = other
					continue
				}
				id = int(other.ID)
			}
			ss := github.ScaleSet{Scope: sc.Key, Name: sc.Name, Profile: pr.Name, ID: id}
			if sc.Kind == config.ScopeOrg {
				ss.Group = 7
				g.lists[sc.Key] = slices.Clone(at.Repos)
			}
			if at.Made[pr.Name].ID != id {
				if err := save(ss); err != nil {
					return nil, nil, err
				}
			}
			sets = append(sets, ss)
		}
	}
	if g.ensureCut {
		return nil, nil, errors.New("fake: GitHub went away")
	}
	return sets, taken, nil
}

func (*fakeGitHub) Listen(ctx context.Context, _ *config.Scope, _ github.ScaleSet, _ string, _ github.Handler) {
	<-ctx.Done()
}

func (g *fakeGitHub) JIT(context.Context, *config.Scope, github.ScaleSet, string) (github.JIT, error) {
	if g.onJIT != nil {
		g.onJIT()
	}
	g.mu.Lock()
	defer g.mu.Unlock()
	if g.jitFail {
		return github.JIT{}, errors.New("fake: JIT refused")
	}
	g.next++
	g.regs[g.next] = true
	return github.JIT{Config: fmt.Sprintf("jit-config-%d", g.next), RunnerID: g.next}, nil
}

func (g *fakeGitHub) RemoveRunner(_ context.Context, _ *config.Scope, id int64) error {
	g.mu.Lock()
	defer g.mu.Unlock()
	if g.busy[id] {
		return github.ErrRunnerBusy
	}
	delete(g.regs, id)
	g.removed = append(g.removed, id)
	return nil
}

// goneKey names a scale set in fakeGitHub.gone.
func goneKey(scope string, id int) string { return strings.ToLower(scope) + "\x00" + strconv.Itoa(id) }

func (g *fakeGitHub) Delete(_ context.Context, s *config.Scope, ss github.ScaleSet) error {
	g.mu.Lock()
	defer g.mu.Unlock()
	g.asked, g.deleted = append(g.asked, *s), append(g.deleted, ss)
	if err := g.deleteErr[s.Key]; err != nil {
		return err
	}
	g.gone[goneKey(s.Key, ss.ID)] = true
	return nil
}

func (g *fakeGitHub) LookAround(_ context.Context, all []*github.Stand) {
	g.mu.Lock()
	defer g.mu.Unlock()
	var keys []string
	for _, at := range all {
		keys = append(keys, at.Scope.Key)
	}
	g.looked = keys
}

func (g *fakeGitHub) Private(_ context.Context, at *github.Stand) (bool, error) {
	g.mu.Lock()
	defer g.mu.Unlock()
	s := at.Scope
	g.privateReads++
	if g.privateFail {
		return false, errors.New("fake: GitHub is unreachable")
	}
	if g.renamed == s.Name {
		return false, errors.New("fake: it has another name now")
	}
	if s.Kind == config.ScopeOrg {
		for _, id := range g.lists[s.Key] {
			if !slices.Contains(at.Repos, id) || g.public[s.Key] {
				return false, errors.New("fake: the runner group is not as it was made")
			}
		}
		return true, nil
	}
	return !g.public[s.Key], nil
}

func (g *fakeGitHub) Runner(_ context.Context, _ *config.Place, id int64) (github.Runner, bool, error) {
	g.mu.Lock()
	defer g.mu.Unlock()
	if g.refuses {
		return github.Runner{}, false, errors.New("fake: the key is refused")
	}
	return github.Runner{Busy: g.busy[id]}, g.regs[id], nil
}

func (g *fakeGitHub) RunnerEnd(_ context.Context, s *config.Place, version string) (time.Time, error) {
	g.mu.Lock()
	defer g.mu.Unlock()
	g.endsAsked = append(g.endsAsked, s.Name+" "+version)
	return g.ends[version], g.endsErr
}

func (*fakeGitHub) Run(ctx context.Context, _ *config.Config, _ func() bool, _ func(time.Time, []github.Queue)) {
	<-ctx.Done()
}

func (g *fakeGitHub) set(fn func(*fakeGitHub)) {
	g.mu.Lock()
	defer g.mu.Unlock()
	fn(g)
}

func (g *fakeGitHub) removals(id int64) int {
	g.mu.Lock()
	defer g.mu.Unlock()
	n := 0
	for _, r := range g.removed {
		if r == id {
			n++
		}
	}
	return n
}

func (g *fakeGitHub) wasRemoved(id int64) bool {
	g.mu.Lock()
	defer g.mu.Unlock()
	return slices.Contains(g.removed, id)
}

// fakeMetrics counts what the pool records.
type fakeMetrics struct {
	linkErrors map[string]int
	starts     map[string]int
	exits      map[ExitReason]int
	// events holds each RunnerExited and Generation call in order, the
	// nth generation as "generation n"; generations, each Generation's
	// settings.
	events      []string
	generations []*config.Config
	mu          sync.Mutex
}

func newFakeMetrics() *fakeMetrics {
	return &fakeMetrics{linkErrors: map[string]int{}, starts: map[string]int{}, exits: map[ExitReason]int{}}
}

func (m *fakeMetrics) RunnerStarted(_ string, _ github.ScaleSet, ok bool) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.starts[fmt.Sprint(ok)]++
}

func (m *fakeMetrics) RunnerExited(_ string, ss github.ScaleSet, reason ExitReason) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.exits[reason]++
	m.events = append(m.events, "exit "+ss.Profile+" "+string(reason))
}

func (*fakeMetrics) JobAssigned(string, time.Duration)            {}
func (*fakeMetrics) JobFinished(string, JobResult, time.Duration) {}
func (m *fakeMetrics) HostLinkError(host string) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.linkErrors[host]++
}

func (m *fakeMetrics) linkErrorsOf(host string) int {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.linkErrors[host]
}

func (m *fakeMetrics) Generation(cfg *config.Config, _ time.Time) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.generations = append(m.generations, cfg)
	m.events = append(m.events, fmt.Sprint("generation ", len(m.generations)))
}

// fakeSettler keeps each Settle call; the test decides what the settings
// owner commits.
type fakeSettler struct {
	calls []settleCall
	mu    sync.Mutex
}

type settleCall struct {
	ran, gone []serving.Out
	turn      uint64
}

func (s *fakeSettler) Settle(turn uint64, ran, gone []serving.Out) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.calls = append(s.calls, settleCall{turn: turn, ran: ran, gone: gone})
}

// take answers the calls since the last take.
func (s *fakeSettler) take() []settleCall {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := s.calls
	s.calls = nil
	return out
}

// fakeRecords is the store's scale-set and route records, which outlive a
// restart.
type fakeRecords struct {
	sets   map[setKey]github.ScaleSet
	routes map[string]Route
	// drops is every record dropped, in order.
	drops []github.ScaleSet
	// fail refuses every read and write; writeFails refuses that many
	// scale-set writes next. writes counts the scale-set writes made.
	fail               bool
	writeFails, writes int
	// hold, when set, runs at the start of each scale-set write, outside mu.
	hold func()
	mu   sync.Mutex
}

func (f *fakeRecords) ScaleSets(context.Context) ([]github.ScaleSet, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.fail {
		return nil, errors.New("fake: the store refused the read")
	}
	return slices.Collect(maps.Values(f.sets)), nil
}

func (f *fakeRecords) RecordScaleSets(_ context.Context, sets []github.ScaleSet, _ time.Time) error {
	f.mu.Lock()
	hold := f.hold
	f.mu.Unlock()
	if hold != nil {
		hold()
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.fail || f.writeFails > 0 {
		f.writeFails = max(f.writeFails-1, 0)
		return errors.New("fake: the store refused the write")
	}
	f.writes++
	for _, ss := range sets {
		f.sets[keyOf(ss)] = ss
	}
	return nil
}

func (f *fakeRecords) DropScaleSet(_ context.Context, ss github.ScaleSet, _ time.Time) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.fail {
		return errors.New("fake: the store refused the write")
	}
	if cur, ok := f.sets[keyOf(ss)]; ok && cur.ID == ss.ID {
		delete(f.sets, keyOf(ss))
		f.drops = append(f.drops, ss)
	}
	return nil
}

func newRecords() *fakeRecords {
	return &fakeRecords{sets: map[setKey]github.ScaleSet{}, routes: map[string]Route{}}
}

func (f *fakeRecords) Routes(context.Context) ([]Route, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.fail {
		return nil, errors.New("fake: the store refused the read")
	}
	return slices.Collect(maps.Values(f.routes)), nil
}

func (f *fakeRecords) RecordRoute(_ context.Context, rt Route, _ time.Time) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.fail {
		return errors.New("fake: the store refused the write")
	}
	f.routes[strings.ToLower(rt.Repo)] = rt
	return nil
}

// fakeRuns keeps what the pool hands the run history.
type fakeRuns struct {
	open   []OpenJob
	listed map[string][][]string
	jobs   []runJob
	exits  []RunnerExit
	mu     sync.Mutex
}

// runJob is one job message the run history took.
type runJob struct {
	e      github.Event
	ss     github.ScaleSet
	host   string
	waited JobReason
}

func newFakeRuns() *fakeRuns { return &fakeRuns{listed: map[string][][]string{}} }

func (f *fakeRuns) Job(ss github.ScaleSet, host string, e *github.Event, waited JobReason) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.jobs = append(f.jobs, runJob{ss: ss, host: host, e: *e, waited: waited})
}

func (f *fakeRuns) Exited(_ context.Context, x *RunnerExit) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.exits = append(f.exits, *x)
}

func (f *fakeRuns) Listed(_ context.Context, host string, runners []string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.listed[host] = append(f.listed[host], slices.Sorted(slices.Values(runners)))
}

// exitOf answers the exits handed over for runner name.
func (f *fakeRuns) exitOf(name string) []RunnerExit {
	f.mu.Lock()
	defer f.mu.Unlock()
	var out []RunnerExit
	for _, x := range f.exits {
		if x.Runner == name {
			out = append(out, x)
		}
	}
	return out
}

// fakeHostLog keeps what the pool hands the host history.
type fakeHostLog struct {
	states   []noted
	proofs   []proved
	statuses map[string]int
	mu       sync.Mutex
}

// noted is one state handed over.
type noted struct {
	at                  time.Time
	host, state, detail string
}

// proved is one proof handed over.
type proved struct {
	rep           *hostapi.ProbeReport
	host, failure string
}

func newFakeHostLog() *fakeHostLog { return &fakeHostLog{statuses: map[string]int{}} }

func (f *fakeHostLog) State(host string, at time.Time, state HostState, detail string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.states = append(f.states, noted{at: at, host: host, state: string(state), detail: detail})
}

func (f *fakeHostLog) Status(host string, _ time.Time, _ *hostapi.Status) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.statuses[host]++
}

func (f *fakeHostLog) Proved(host string, _ time.Time, rep *hostapi.ProbeReport, _, failure string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.proofs = append(f.proofs, proved{host: host, rep: rep, failure: failure})
}

// statesOf answers the states handed over for host, each as state or
// state/detail.
func (f *fakeHostLog) statesOf(host string) []string {
	f.mu.Lock()
	defer f.mu.Unlock()
	var out []string
	for _, n := range f.states {
		if n.host == host {
			out = append(out, strings.TrimSuffix(n.state+"/"+n.detail, "/"))
		}
	}
	return out
}

// rig is a pool over fake hosts and a fake GitHub, on a clock the test
// moves, with a log the test can read. Its generations are installed in
// line and run no loops, so each step runs where the test calls it.
type rig struct {
	// identity tells a host from one that had its name before.
	identity map[string]string
	// unseen is a scope the last readings of the accounts do not know.
	unseen string
	t      testing.TB
	now    time.Time
	cfg    *config.Config
	reg    *Registry
	p      *generation
	gh     *fakeGitHub
	// sides are the GitHub sides by account; nil is side for account 0.
	sides map[int64]*GitHub
	// side is the credential's GitHub side every revision names.
	side    *GitHub
	m       *fakeMetrics
	log     *logBuf
	links   *fakeLinks
	settler *fakeSettler
	records *fakeRecords
	// runs, hostLog and sessions outlive a restart, as the store and
	// GitHub do.
	sessions *fakeSessions
	runs     *fakeRuns
	hostLog  *fakeHostLog
	hosts    []*fakeHost
	rev      uint64
	// out are the repositories the settings have out of a profile.
	out []serving.Out
	// rereads counts the pool's calls of Reread.
	rereads int
}

func newRig(t testing.TB, cfg *config.Config) *rig { return buildRig(t, cfg, &logBuf{}) }

// quietRig is newRig with its log discarded.
func quietRig(t testing.TB, cfg *config.Config) *rig { return buildRig(t, cfg, &logBuf{discard: true}) }

func buildRig(t testing.TB, cfg *config.Config, log *logBuf) *rig {
	gh := newFakeGitHub(cfg)
	r := &rig{
		t: t, now: epoch, cfg: cfg, gh: gh, side: sideOf(gh), log: log, rev: 1, settler: &fakeSettler{}, records: newRecords(),
		sessions: &fakeSessions{t: t}, runs: newFakeRuns(), hostLog: newFakeHostLog(),
	}
	for i := range cfg.Hosts {
		r.hosts = append(r.hosts, newFakeHost(cfg, cfg.Hosts[i].Name, sectionHash(r.rev)))
	}
	r.links = &fakeLinks{hosts: r.hosts}
	r.restart()
	return r
}

// sideOf is g as one credential's GitHub side.
func sideOf(g interface {
	scaleSets
	restAPI
	sweeper
},
) *GitHub {
	return &GitHub{ScaleSets: g, REST: g, Sweep: g}
}

// sectionHash is the hash of the section revision rev delivers.
func sectionHash(rev uint64) string { return fmt.Sprintf("section-%d", rev) }

// section is revision rev's section of a fake host.
func section(rev uint64) Section {
	return Section{Hash: sectionHash(rev), Body: hostapi.Section{Revision: hostapi.Revision(rev), Settings: []byte(strconv.Quote(sectionHash(rev)))}}
}

// settings is the rig's current revision as the pool reads it.
func (r *rig) settings() *Settings {
	sides := r.sides
	if sides == nil {
		sides = map[int64]*GitHub{0: r.side}
	}
	s := &Settings{Config: r.cfg, Sides: sides, Revision: r.rev, Turn: r.rev, Out: r.out, Identity: r.identity, Sections: map[string]Section{}, Place: func(key string) (config.Scope, bool) {
		return config.Scope{Place: repoOf(r.cfg, key).Place}, !strings.HasPrefix(key, "unknown/") && key != r.unseen
	}}
	for i := range r.cfg.Hosts {
		s.Sections[r.cfg.Hosts[i].Name] = section(r.rev)
	}
	return s
}

// restart is a new control-plane process over the same hosts and GitHub:
// the old process's sessions end with it, and a new registry boots its
// first generation, reads every scope's visibility, proves every host and
// opens its sessions.
func (r *rig) restart() {
	r.sessions.endAll()
	r.m = newFakeMetrics()
	r.reg = NewRegistry(r.settings(), &Deps{
		Links: r.links, Metrics: r.m, Runs: r.runs, Hosts: r.hostLog, Settle: r.settler, Records: r.records, Routes: r.records, Reread: func() { r.rereads++ },
		Log: slog.New(slog.NewTextHandler(r.log, &slog.HandlerOptions{Level: slog.LevelDebug})),
	})
	r.reg.now = func() time.Time { return r.now }
	r.reg.spawn = r.sessions.spawn
	_ = r.reg.record(context.Background(), nil)
	r.reg.before.read(r.runs.open)
	s, _ := r.reg.take()
	r.install(s)
}

// apply commits cfg as the next revision: every host is delivered its new
// section, unless lagging names it, and the registry installs the
// generation that serves it.
func (r *rig) apply(cfg *config.Config, lagging ...string) {
	r.cfg, r.rev = cfg, r.rev+1
	r.gh.set(func(g *fakeGitHub) { g.cfg = cfg })
	for _, h := range r.hosts {
		if !slices.ContainsFunc(cfg.Hosts, func(c config.Host) bool { return c.Name == h.name }) {
			continue // it goes on by what it was given last
		}
		h.set(func(f *fakeHost) {
			f.cfg = cfg
			if !slices.Contains(lagging, f.name) {
				f.section = sectionHash(r.rev)
			}
		})
	}
	r.install(r.settings())
}

// install installs s as Run does, then opens the sessions it serves.
func (r *rig) install(s *Settings) {
	r.reg.Apply(s)
	s, _ = r.reg.take()
	r.p = r.reg.install(context.Background(), s)
	r.p.ensureTick(context.Background()) // the loop's first
	r.p.visibility(context.Background())
	r.prove()
	r.reg.sync()
}

// prove runs every host's pending proof.
func (r *rig) prove() {
	for i, h := range r.p.hosts {
		select {
		case <-h.want:
			r.p.proveHost(context.Background(), i)
		default:
		}
	}
}

// pass runs the ensures due, the visibility reads due, each host's pass
// in turn, the pool-wide step, the proofs the passes asked for, and the starts.
func (r *rig) pass() {
	r.p.retryEnsure(context.Background())
	r.reg.sync()
	r.p.visibility(context.Background())
	for i := range r.p.hosts {
		r.p.passHost(context.Background(), i)
	}
	r.p.step(context.Background())
	r.prove()
	r.starts()
}

// starts runs the start worker's starts in line.
func (r *rig) starts() {
	for _, j := range r.p.owed() {
		r.p.start(context.Background(), j)
	}
}

func (r *rig) book(scope, profile string) *book { return r.p.bookOf(scope, profile) }

// view answers host's view in the current snapshot.
func (r *rig) view(host string) HostView {
	r.t.Helper()
	for _, h := range r.reg.Snapshot().Hosts {
		if h.Host == host {
			return h
		}
	}
	r.t.Fatalf("the snapshot has no host %s", host)
	return HostView{}
}

// serving reports host serving in the current snapshot.
func (r *rig) serving(host string) bool { return r.view(host).Serving }

// poll runs one poll of b: its capacity, then an answer with events and
// stats.
func (r *rig) poll(b *book, st github.Stats, events ...github.Event) {
	r.reg.Capacity(b.ss, r.now)
	r.reg.Polled(b.ss, &github.Poll{Started: r.now, Ended: r.now, Stats: &st, Events: events, Idle: len(events) == 0})
}

// logBuf is a log sink safe for concurrent writers; a discarding one
// keeps nothing.
type logBuf struct {
	b       strings.Builder
	mu      sync.Mutex
	discard bool
}

func (l *logBuf) Write(p []byte) (int, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.discard {
		return len(p), nil
	}
	return l.b.Write(p)
}

func (l *logBuf) String() string {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.b.String()
}

var _ io.Writer = (*logBuf)(nil)

// fakeSessions is GitHub's message sessions as the rig's registry opens
// them. GitHub holds one session per scale set: a create while another
// holds it is refused until that one ends, and a close ends a moment
// after it is asked for.
type fakeSessions struct {
	t    testing.TB
	live []*fakeSession
	mu   sync.Mutex
}

// fakeSession is one session the registry opened; opened is whether the
// pool has its statistics yet, which only the model reads and writes.
type fakeSession struct {
	w       want
	done    chan struct{}
	end     sync.Once
	closing bool
	ended   bool
	opened  bool
}

// closeDelay is how long a session's close takes to land at GitHub.
const closeDelay = 100 * time.Microsecond

// spawn opens w's session as the registry's spawn does. A session under
// another credential still holding the scale set fails the test: the
// registry closes every session, and waits for each, before one opens
// under a new credential.
func (f *fakeSessions) spawn(w want) *session {
	f.mu.Lock()
	defer f.mu.Unlock()
	for _, o := range f.live {
		if !o.ended && o.w.gh != w.gh && o.w.ss.Scope == w.ss.Scope && o.w.ss.ID == w.ss.ID {
			f.t.Fatalf("%v opened under a new credential while the old credential's session still held it", w.ss)
		}
	}
	fs := &fakeSession{w: w, done: make(chan struct{})}
	f.live = append(f.live, fs)
	return &session{want: w, done: fs.done, cancel: func() {
		f.mu.Lock()
		fs.closing = true
		f.mu.Unlock()
		go func() {
			time.Sleep(closeDelay)
			f.finish(fs)
		}()
	}}
}

// finish ends fs: GitHub no longer holds its claim.
func (f *fakeSessions) finish(fs *fakeSession) {
	fs.end.Do(func() {
		f.mu.Lock()
		fs.ended = true
		f.live = slices.DeleteFunc(f.live, func(o *fakeSession) bool { return o == fs })
		f.mu.Unlock()
		close(fs.done)
	})
}

// endAll ends every session, as a process that stops does.
func (f *fakeSessions) endAll() {
	f.mu.Lock()
	live := slices.Clone(f.live)
	f.mu.Unlock()
	for _, fs := range live {
		f.finish(fs)
	}
}

// usable answers the session the registry holds open for ss, nil for
// none, once GitHub lets it poll: no other session still holds the scale
// set. A closing holder's close is waited out, as a create retried past it
// succeeds.
func (f *fakeSessions) usable(ss github.ScaleSet) *fakeSession {
	f.mu.Lock()
	var mine *fakeSession
	for _, o := range f.live {
		if !o.ended && !o.closing && o.w.ss == ss {
			mine = o
		}
	}
	var closing []*fakeSession
	for _, o := range f.live {
		if o == mine || o.ended || o.w.ss.Scope != ss.Scope || o.w.ss.ID != ss.ID {
			continue
		}
		if !o.closing {
			mine = nil
		}
		closing = append(closing, o)
	}
	f.mu.Unlock()
	if mine == nil {
		return nil
	}
	for _, o := range closing {
		<-o.done
	}
	return mine
}

func (f *fakeRuns) Open(context.Context) ([]OpenJob, error) { return f.open, nil }
