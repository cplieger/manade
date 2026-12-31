package host

import (
	"context"
	"runtime"
	"sync"
	"time"

	"github.com/cplieger/manade/internal/config"
	"github.com/cplieger/manade/internal/docker"
	"github.com/cplieger/manade/internal/host/platform"
	"github.com/cplieger/manade/internal/hostapi"
	"github.com/cplieger/manade/internal/jobspec"
)

// backend serves the host API from the supervisor.
type backend struct {
	s *supervisor
}

var _ hostapi.Backend = (*backend)(nil)

// up answers why the host cannot serve a request yet, nil once it is up.
func (b *backend) up() error {
	switch b.s.phase.Load() {
	case phaseWaiting:
		return hostapi.ErrWaitingForSection
	case phaseBooting:
		return hostapi.ErrStarting
	}
	return nil
}

func (b *backend) Status(ctx context.Context) hostapi.Status { return b.s.status(ctx) }

func (b *backend) LaunchRunner(ctx context.Context, req *hostapi.RunnerRequest) (hostapi.Runner, error) {
	if err := b.up(); err != nil {
		return hostapi.Runner{}, err
	}
	return b.s.runners.accept(ctx, req)
}

func (b *backend) Runners(ctx context.Context) ([]hostapi.Runner, error) {
	if err := b.up(); err != nil {
		return nil, err
	}
	return b.s.runners.list(ctx)
}

func (b *backend) DeleteRunner(ctx context.Context, name string, diag bool) ([]byte, error) {
	if err := b.up(); err != nil {
		return nil, err
	}
	return b.s.runners.remove(ctx, name, diag)
}

func (b *backend) Logs(ctx context.Context, name string, tail int) ([]byte, error) {
	if err := b.up(); err != nil {
		return nil, err
	}
	return b.s.runners.logs(ctx, name, tail)
}

func (b *backend) Subscribe(ctx context.Context) (<-chan hostapi.Runner, error) {
	if err := b.up(); err != nil {
		return nil, err
	}
	return b.s.runners.subscribe(ctx), nil
}

func (b *backend) PullImage(profile string) error {
	if err := b.up(); err != nil {
		return err
	}
	if !b.s.images.Pull(profile) {
		return hostapi.ErrUnknownProfile
	}
	return nil
}

func (b *backend) Probe(ctx context.Context) (hostapi.ProbeReport, error) {
	if err := b.up(); err != nil {
		return hostapi.ProbeReport{}, err
	}
	return b.s.prober.Run(ctx)
}

func (b *backend) ProbeDeadline() time.Duration {
	if b.up() != nil {
		return 0
	}
	return b.s.prober.Deadline()
}

func (b *backend) DeliverSection(ctx context.Context, sec *hostapi.Section) (hostapi.SectionAnswer, error) {
	return b.s.deliver(ctx, sec)
}

func (b *backend) Restarting() <-chan struct{} { return b.s.restarting }

// The daemon calls whose latency a runner start reports.
var latencyCalls = []string{"create", "start"}

// latencies holds one histogram per call in latencyCalls, and how often each call of
// docker.Ops failed.
type latencies struct {
	h      map[string]*hostapi.CallLatency
	failed map[string]hostapi.Count
	mu     sync.Mutex
}

func newLatencies() *latencies {
	l := &latencies{h: map[string]*hostapi.CallLatency{}, failed: map[string]hostapi.Count{}}
	for _, c := range latencyCalls {
		l.h[c] = &hostapi.CallLatency{Call: c, Buckets: make([]hostapi.Count, len(hostapi.LatencyBuckets))}
	}
	return l
}

// observe is the daemon client's observer: it counts each create and start
// call's latency, and each call that failed.
func (l *latencies) observe(op string, took time.Duration, failed bool) {
	l.mu.Lock()
	defer l.mu.Unlock()
	if failed {
		l.failed[op]++
	}
	h, ok := l.h[op]
	if !ok {
		return
	}
	sec := took.Seconds()
	for i, b := range hostapi.LatencyBuckets {
		if sec <= b {
			h.Buckets[i]++
		}
	}
	h.Count++
	h.Sum += sec
}

// errors answers how often each call failed, all of them from the first on.
func (l *latencies) errors() []hostapi.CallErrors {
	l.mu.Lock()
	defer l.mu.Unlock()
	out := make([]hostapi.CallErrors, len(docker.Ops))
	for i, op := range docker.Ops {
		out[i] = hostapi.CallErrors{Call: op, Count: l.failed[op]}
	}
	return out
}

func (l *latencies) snapshot() []hostapi.CallLatency {
	l.mu.Lock()
	defer l.mu.Unlock()
	out := make([]hostapi.CallLatency, 0, len(latencyCalls))
	for _, c := range latencyCalls {
		h := *l.h[c]
		h.Buckets = append([]hostapi.Count(nil), h.Buckets...)
		out = append(out, h)
	}
	return out
}

// status is the host's account of itself, its cgroup and data volume read
// afresh; a host not up yet answers its version and section alone.
func (s *supervisor) status(ctx context.Context) hostapi.Status {
	if s.phase.Load() != phaseUp {
		return hostapi.Status{Version: s.opts.Version, Architecture: runtime.GOARCH, Section: s.sectionStatus(), Link: s.linkStatus(), Ceiling: ceilingStatus(&s.self.Ceiling)}
	}
	sv := s.served.Load()
	h := s.host()
	n := s.net
	st := hostapi.Status{
		Version: s.opts.Version, Architecture: runtime.GOARCH, PolicyHash: n.policyHash(h), PolicyNarrowedFrom: n.narrowedFrom(h), Section: s.sectionStatus(), Link: s.linkStatus(), Ceiling: ceilingStatus(&s.self.Ceiling),
		Daemon:            hostapi.DaemonStatus{Version: s.info.ServerVersion, StorageDriver: s.info.Driver},
		Rules:             hostapi.RulesStatus{Restored: hostapi.CountOf(s.restored.Load()), RawOff: n.Kernel.RawOff},
		DNS:               hostapi.DNSStatus{Configured: h.DNS, Original: n.Original.Addrs, OriginalUnknown: n.Original.Unknown},
		Profiles:          s.runners.profileStatus(),
		StartLatency:      s.lat.snapshot(),
		DockerErrors:      s.lat.errors(),
		Outward:           s.outward,
		OwnAddress:        n.ownStatus(),
		IPv6:              n.iPv6Status(),
		GitHub:            n.gitHubStatus(),
		ProbeDeadline:     hostapi.MillisOf(s.prober.Deadline()),
		ProbeRunningUntil: s.prober.RunningUntil(),
	}
	if u, err := platform.DataUsage(dataRoot); err == nil {
		st.Data = hostapi.DataStatus{Size: hostapi.BytesOf(u.Size), Free: hostapi.BytesOf(u.Free)}
	} else {
		s.log.Warn("host.disk_usage.read_failed", "error", err)
	}
	cg, err := platform.Read(platform.System)
	if err != nil {
		s.log.Warn("host.cgroup.read_failed", "error", err)
		return st
	}
	st.Limits = hostapi.HostLimits{
		CPUSet: cg.CPUSet, MilliCPUs: hostapi.Quantity(cg.MilliCPUs), Memory: hostapi.Bytes(cg.Memory), PIDs: hostapi.Quantity(cg.PIDs), Disk: s.plat.Disk, Unenforced: unenforced(&s.plat),
	}
	st.Memory = memoryStatus(cg, sv.Profiles)
	st.OOM = s.oomStatus(ctx, cg)
	return st
}

func unenforced(p *jobspec.Platform) (out []hostapi.Limit) {
	if !p.PIDs {
		out = append(out, hostapi.LimitPIDs)
	}
	if !p.Swap {
		out = append(out, hostapi.LimitSwap)
	}
	return out
}

// oomStatus is the host's OOM kill total across its restarts, or why the
// kernel gives none.
func (s *supervisor) oomStatus(ctx context.Context, cg *platform.Cgroup) hostapi.OOMStatus {
	st := hostapi.OOMStatus{SubtreeWide: cg.SubtreeWide, Absent: cg.OOMAbsent}
	if !cg.OOMCounted {
		return st
	}
	total, err := s.oom.Observe(ctx, cg.OOMKills)
	if err != nil {
		s.log.Warn("host.oom_total.save_failed", "detail", "the next status saves it", "error", err)
	}
	kills := hostapi.CountOf(total)
	st.Kills = &kills
	return st
}

// linkStatus is the host's channel as its link reports it.
func (s *supervisor) linkStatus() hostapi.LinkStatus {
	if s.link == nil {
		return hostapi.LinkStatus{}
	}
	return s.link.status()
}

func ceilingStatus(c *config.Ceiling) hostapi.Ceiling {
	return hostapi.Ceiling{
		AllowPrivate: c.Private, Block: c.Block, Warnings: c.Warnings,
		AllowOpen: c.Open, AllowInternet: !c.NoInternet, AllowIPv6: c.IPv6,
	}
}
