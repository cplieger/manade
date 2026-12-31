package obs

import (
	"cmp"
	"context"
	"math"
	"slices"
	"sync/atomic"

	"github.com/cplieger/go/measure/v3"
	"github.com/cplieger/manade/internal/docker"
	"github.com/cplieger/manade/internal/hostapi"
	"github.com/cplieger/manade/internal/pool"
	"github.com/cplieger/manade/internal/status"
)

// familyIPv4 is the one family an internet: false host learns
// (hostapi.GitHubStatus).
const familyIPv4 = "ipv4"

// The section_pending kinds.
const (
	pendingDrain   = "drain"
	pendingRestart = "restart"
)

// The runners states.
const (
	stateStarting = "starting"
	stateIdle     = "idle"
	stateBusy     = "busy"
)

// descs is the read series' declarations.
type descs struct {
	booting, headWait                                                  *measure.Desc
	scopeServing, pollLast, queueRead, queueDue, orphaned              *measure.Desc
	queued, waiting, unstarted, runners                                *measure.Desc
	capCPUs, capMemory, capDisk, resCPUs, resMemory, resDisk, accept   *measure.Desc
	hostBuild, connected, serving, egressOpen, proved, probeDue        *measure.Desc
	probeFailed, probeResult, profileReady, imageChecked, imageDue     *measure.Desc
	dataFree, ownMemory, admissible, ipv6Learned, domainsAt, addresses *measure.Desc
	sectionPending, sectionRefused, sectionCurrent, waitingSection     *measure.Desc
	rulesRestored, oomKills, refused, startLatency, dockerErrors       *measure.Desc
	reconciled, reconcileDue                                           *measure.Desc
	storeSize, storeFree, writeFailures, housekeepingDue               *measure.Desc
	condition                                                          *measure.Desc
}

func newDescs() descs {
	host := []string{labelHost}
	gauge := func(name, help string, unit measure.Unit, labels ...string) *measure.Desc {
		return measure.NewGaugeDesc(name, help, unit, labels)
	}
	counter := func(name, help string, labels ...string) *measure.Desc {
		return measure.NewCounterDesc(name, help, measure.UnitCount, labels)
	}
	return descs{
		booting:      gauge("booting", "1 until the first pool generation's boot pass has run.", measure.UnitNone),
		headWait:     gauge("queue_head_wait_seconds", "How long the oldest claim on the queue has waited, 0 with none.", measure.UnitSeconds),
		scopeServing: gauge("scope_serving", "1 while the scope is served, every profile of an organization.", measure.UnitNone, labelScope),
		pollLast: gauge("poll_last_success_timestamp_seconds",
			"When the last good poll of a scale set that is served ended, 0 before the first.", measure.UnitSeconds, labelScope, labelProfile),
		queueRead: gauge("queue_read_last_success_timestamp_seconds",
			"When the last whole read of the repository scope's queued jobs ended, 0 before the first.", measure.UnitSeconds, labelScope),
		queueDue: gauge("queue_read_deadline_timestamp_seconds",
			"When the next whole read of the queued jobs of a repository that is served is due, 0 before the first.", measure.UnitSeconds, labelScope),
		orphaned: gauge("scale_sets_orphaned",
			"Scale sets the pool recorded that the current settings would not ensure.", measure.UnitCount, labelScope),
		queued: gauge("jobs_queued", "Queued jobs the last whole read listed.", measure.UnitCount, labelScope, labelProfile),
		waiting: measure.NewGaugeDesc("jobs_waiting", "Jobs waiting for a runner, by why they wait.", measure.UnitCount,
			[]string{labelScope, labelProfile, "reason"}, measure.WithValues("reason", values(pool.JobReasons)...)),
		unstarted: gauge("jobs_assigned_unstarted", "Jobs GitHub assigned that no runner has started.", measure.UnitCount, labelScope, labelProfile),
		runners: measure.NewGaugeDesc("runners", "Runners on the host by state.", measure.UnitCount, []string{labelHost, labelProfile, "state"},
			measure.WithValues("state", stateStarting, stateIdle, stateBusy)),
		capCPUs:   gauge("capacity_cpus", "The CPUs the pool funds on the host.", measure.UnitCount, host...),
		capMemory: gauge("capacity_memory_bytes", "The memory the pool funds on the host.", measure.UnitBytes, host...),
		capDisk:   gauge("capacity_disk_bytes", "The disk the pool funds on the host, where its capacity sets one.", measure.UnitBytes, host...),
		resCPUs:   gauge("reserved_cpus", "The CPUs the host's runners and slots reserve.", measure.UnitCount, host...),
		resMemory: gauge("reserved_memory_bytes", "The memory the host's runners and slots reserve.", measure.UnitBytes, host...),
		resDisk: gauge("reserved_disk_bytes",
			"The disk the host's runners and slots reserve, where its capacity sets one.", measure.UnitBytes, host...),
		accept:     gauge("host_accepting", "1 unless the host is drained.", measure.UnitNone, host...),
		hostBuild:  measure.NewInfoDesc("host_build_info", "The connected host's build version.", []string{labelHost, "version"}),
		connected:  gauge("host_connected", "1 while the host has an open connection.", measure.UnitNone, host...),
		serving:    gauge("host_serving", "1 while the host takes new jobs.", measure.UnitNone, host...),
		egressOpen: gauge("host_egress_open", "1 for a host whose egress is open.", measure.UnitNone, host...),
		proved: gauge("host_egress_proved_timestamp_seconds",
			"When the passing probe of the host's running policy passed, 0 while none holds.", measure.UnitSeconds, host...),
		probeDue: gauge("host_probe_deadline_timestamp_seconds",
			"The deadline of the host's probe in flight, 0 while none runs.", measure.UnitSeconds, host...),
		probeFailed: gauge("host_probe_failed",
			"1 while the host's last completed probe of its running policy failed and none passed since.", measure.UnitNone, host...),
		probeResult: gauge("host_probe_result", "1 for each check the host's last probe passed.", measure.UnitNone, labelHost, "check"),
		profileReady: gauge("host_profile_ready",
			"1 while the host reports the profile ready to start runners.", measure.UnitNone, labelHost, labelProfile),
		imageChecked: gauge("host_image_checked_timestamp_seconds",
			"The host's last good check of the profile's image, 0 before the first.", measure.UnitSeconds, labelHost, labelProfile),
		imageDue: gauge("host_image_check_deadline_timestamp_seconds",
			"When the host's next good check of the profile's image is due, 0 before the first.", measure.UnitSeconds, labelHost, labelProfile),
		dataFree:  gauge("host_data_free_bytes", "Free space on the host's data root.", measure.UnitBytes, host...),
		ownMemory: gauge("host_own_memory_bytes", "The host's own memory, its jobs' left out.", measure.UnitBytes, host...),
		admissible: gauge("host_admissible_memory_bytes",
			"The most the host's capacity memory may be: its memory limit less its reserve.", measure.UnitBytes, host...),
		ipv6Learned: gauge("host_ipv6_prefix_learned", "1 while the IPv6 host knows its machine's /64.", measure.UnitNone, host...),
		domainsAt: gauge("host_github_domains_timestamp_seconds",
			"When the internet: false host's GitHub domain list was read.", measure.UnitSeconds, host...),
		addresses: measure.NewGaugeDesc("host_github_addresses", "GitHub addresses the internet: false host holds, by family.",
			measure.UnitCount, []string{labelHost, "family"}, measure.WithValues("family", familyIPv4)),
		sectionPending: measure.NewGaugeDesc("host_section_pending",
			"1 while the host holds a delivered section until its runners end, by what then applies it.", measure.UnitNone,
			[]string{labelHost, "kind"}, measure.WithValues("kind", pendingDrain, pendingRestart)),
		sectionRefused: gauge("host_section_refused", "1 while the host refuses the section last delivered.", measure.UnitNone, host...),
		sectionCurrent: gauge("host_section_current",
			"1 while the host runs the section the control plane last delivered.", measure.UnitNone, host...),
		waitingSection: gauge("host_waiting_for_section",
			"1 while the host has accepted no section and refused none.", measure.UnitNone, host...),
		rulesRestored: counter("host_rules_restored_total", "Egress rule sets the host loaded again after finding them changed.", host...),
		oomKills:      counter("host_oom_kills_total", "OOM kills in the host's cgroup, its jobs' included.", host...),
		refused: measure.NewCounterDesc("host_github_addresses_refused_total",
			"GitHub addresses the internet: false host refused to add to a full set, by family.", measure.UnitCount,
			[]string{labelHost, "family"}, measure.WithValues("family", familyIPv4)),
		startLatency: measure.NewHistogramDesc("host_runner_start_seconds", "The host's daemon call latency in a runner start.",
			measure.UnitSeconds, []string{labelHost, "call"}, hostapi.LatencyBuckets),
		dockerErrors: measure.NewCounterDesc("docker_errors_total",
			"Calls that the host's own Docker did not answer, or with an error of its own, by call.", measure.UnitCount,
			[]string{labelHost, "op"}, measure.WithValues("op", docker.Ops...)),
		reconciled: gauge("reconcile_last_success_timestamp_seconds",
			"When the host's reconcile loop last ended a pass, 0 before the first.", measure.UnitSeconds, host...),
		reconcileDue: gauge("reconcile_deadline_timestamp_seconds",
			"When the host's reconcile loop is due to end its next pass, time inside host and GitHub calls left out; 0 before the first.",
			measure.UnitSeconds, host...),
		storeSize:     gauge("store_size_bytes", "The size of the files of the control plane's store.", measure.UnitBytes),
		storeFree:     gauge("store_free_bytes", "Free space on the volume that holds the control plane's store.", measure.UnitBytes),
		writeFailures: counter("store_write_failures_total", "Saves in the files of the control plane's store that the disk refused."),
		housekeepingDue: gauge("housekeeping_deadline_timestamp_seconds",
			"When the housekeeper's next finished run is due, 0 before it runs.", measure.UnitSeconds),
		condition: gauge("condition",
			"1 while manade has the problem or warning code with the thing id. GET /api/status/codes/all says what a code means, and what its id is.",
			measure.UnitNone, "code", "id"),
	}
}

func (d *descs) all() []*measure.Desc {
	return []*measure.Desc{
		d.booting, d.headWait, d.scopeServing, d.pollLast, d.queueRead, d.queueDue, d.orphaned,
		d.queued, d.waiting, d.unstarted, d.runners,
		d.capCPUs, d.capMemory, d.capDisk, d.resCPUs, d.resMemory, d.resDisk, d.accept,
		d.hostBuild, d.connected, d.serving, d.egressOpen, d.proved, d.probeDue,
		d.probeFailed, d.probeResult, d.profileReady, d.imageChecked, d.imageDue,
		d.dataFree, d.ownMemory, d.admissible, d.ipv6Learned, d.domainsAt, d.addresses,
		d.sectionPending, d.sectionRefused, d.sectionCurrent, d.waitingSection,
		d.rulesRestored, d.oomKills, d.refused, d.startLatency, d.dockerErrors,
		d.reconciled, d.reconcileDue,
		d.storeSize, d.storeFree, d.writeFailures, d.housekeepingDue, d.condition,
	}
}

// collect emits the read series from one snapshot, the store and the
// housekeeper.
func (m *Metrics) collect(ctx context.Context, e *measure.Emitter) error {
	d := &m.d
	src := m.src.Load()
	if src == nil {
		e.Emit(d.booting, 1)
		return nil
	}
	for _, c := range status.Codes.Series(src.Conditions(ctx)) {
		e.Emit(d.condition, b2f(c.Active), c.Code, c.ID)
	}
	if src.Pool == nil {
		e.Emit(d.booting, 1)
		return nil
	}
	m.emitStore(e, src)
	s := src.Pool()
	e.Emit(d.booting, b2f(!s.Booted))
	head := 0.0
	if !s.HeadSince.IsZero() {
		head = s.At.Sub(s.HeadSince).Seconds()
	}
	e.Emit(d.headWait, head)
	m.emitScopes(e, &s)
	m.emitQueue(e, &s)
	for i := range s.Hosts {
		m.emitHost(e, &s.Hosts[i])
	}
	return nil
}

func (m *Metrics) emitScopes(e *measure.Emitter, s *pool.Snapshot) {
	d := &m.d
	orphans, serving := map[string]int{}, map[string]bool{}
	for _, sc := range s.Scopes {
		orphans[sc.Name] = 0
		// An organization has a scope for each profile under one name.
		before, more := serving[sc.Name]
		serving[sc.Name] = sc.Serving && (before || !more)
	}
	for _, r := range s.Repos {
		e.Emit(d.queueRead, unixSeconds(r.ReadAt), r.Name)
		if r.Served { // else it has a condition that says why nobody reads it
			e.Emit(d.queueDue, unixSeconds(r.ReadDue), r.Name)
		}
	}
	for name, all := range serving {
		e.Emit(d.scopeServing, b2f(all), name)
	}
	for _, o := range s.Orphaned {
		orphans[cmp.Or(o.Name, o.Scope)]++
	}
	for scope, n := range orphans {
		e.Emit(d.orphaned, float64(n), scope)
	}
}

func (m *Metrics) emitQueue(e *measure.Emitter, s *pool.Snapshot) {
	d := &m.d
	for _, set := range s.Sets {
		e.Emit(d.queued, float64(set.Queued), set.Name, set.Profile)
		if set.ID != 0 {
			e.Emit(d.unstarted, float64(set.AssignedUnstarted), set.Name, set.Profile)
		}
		if set.Served {
			e.Emit(d.pollLast, unixSeconds(set.Polled), set.Name, set.Profile)
		}
	}
	type key struct {
		scope, profile string
		reason         pool.JobReason
	}
	counts, repos := map[key]int{}, map[string]string{}
	for _, set := range s.Sets {
		for _, r := range pool.JobReasons {
			counts[key{set.Name, set.Profile, r}] = 0
		}
	}
	for i := range s.Repos {
		repos[s.Repos[i].Repo] = s.Repos[i].Name
	}
	for i := range s.Waiting {
		w := &s.Waiting[i]
		counts[key{cmp.Or(w.ScaleSet.Name, repos[w.Repo]), w.Profile, w.Reason}]++ // the repository where it has no scale set
	}
	for k, n := range counts {
		e.Emit(d.waiting, float64(n), k.scope, k.profile, string(k.reason))
	}
}

// emitHost emits host v's series: the pool's verdicts and the host's
// counters, kept at their last value, always; the figures read from its
// status only while it answers, so they leave the page while it does not.
func (m *Metrics) emitHost(e *measure.Emitter, v *pool.HostView) {
	d, h := &m.d, v.Host
	runners := map[string]pool.RunnerCounts{}
	for _, p := range v.Profiles {
		runners[p] = pool.RunnerCounts{}
	}
	for _, r := range v.Runners {
		n := runners[r.Profile]
		n.Starting, n.Idle, n.Busy = n.Starting+r.Starting, n.Idle+r.Idle, n.Busy+r.Busy
		runners[r.Profile] = n
	}
	for p, n := range runners {
		e.Emit(d.runners, float64(n.Starting), h, p, stateStarting)
		e.Emit(d.runners, float64(n.Idle), h, p, stateIdle)
		e.Emit(d.runners, float64(n.Busy), h, p, stateBusy)
	}
	e.Emit(d.resCPUs, float64(v.Reserved.MilliCPUs)/1000, h)
	e.Emit(d.resMemory, float64(v.Reserved.Memory), h)
	if c := v.Capacity; c != nil {
		e.Emit(d.capCPUs, float64(c.MilliCPUs)/1000, h)
		e.Emit(d.capMemory, float64(c.Memory), h)
		if c.Disk > 0 {
			e.Emit(d.capDisk, float64(c.Disk), h)
			e.Emit(d.resDisk, float64(v.Reserved.Disk), h)
		}
	}
	e.Emit(d.accept, b2f(v.Accepting), h)
	e.Emit(d.connected, b2f(v.Connected), h)
	e.Emit(d.serving, b2f(v.Serving), h)
	e.Emit(d.egressOpen, b2f(v.EgressOpen), h)
	e.Emit(d.proved, unixSeconds(v.ProvedAt), h)
	e.Emit(d.probeDue, unixSeconds(v.ProbeUntil), h)
	e.Emit(d.probeFailed, b2f(v.ProbeFailed), h)
	e.Emit(d.reconciled, unixSeconds(v.Reconciled), h)
	e.Emit(d.reconcileDue, unixSeconds(v.ReconcileDue), h)
	if v.Seen != nil {
		m.emitCounters(e, h, v.Seen)
	}
	if v.Status != nil {
		m.emitStatus(e, v)
	}
}

// emitCounters emits host h's cumulative counts from st, the last status
// any pass read. A counter dropped while its host does not answer would
// come back with no earlier sample in the window, and increase() would
// miss a rise during the gap.
func (m *Metrics) emitCounters(e *measure.Emitter, h string, st *hostapi.Status) {
	d := &m.d
	e.Emit(d.rulesRestored, float64(st.Rules.Restored), h)
	if st.OOM.Kills != nil {
		e.Emit(d.oomKills, float64(*st.OOM.Kills), h)
	}
	if gh := st.GitHub; gh != nil {
		e.Emit(d.refused, float64(gh.Refused), h, familyIPv4)
	}
	for _, c := range st.DockerErrors {
		if slices.Contains(docker.Ops, c.Call) { // a newer host can have one more
			e.Emit(d.dockerErrors, float64(c.Count), h, c.Call)
		}
	}
	for _, c := range st.StartLatency {
		buckets := make([]uint64, len(c.Buckets))
		for i, b := range c.Buckets {
			buckets[i] = b.Uint64()
		}
		e.EmitHistogram(d.startLatency, buckets, c.Count.Uint64(), c.Sum, h, c.Call)
	}
}

func (m *Metrics) emitStatus(e *measure.Emitter, v *pool.HostView) {
	d, h, st := &m.d, v.Host, v.Status
	e.Emit(d.hostBuild, 1, h, st.Version)
	e.Emit(d.dataFree, float64(st.Data.Free), h)
	e.Emit(d.ownMemory, float64(st.Memory.Own), h)
	e.Emit(d.admissible, float64(st.Memory.Admissible), h)
	if st.IPv6 != nil {
		e.Emit(d.ipv6Learned, b2f(st.IPv6.Prefix.IsValid()), h)
	}
	if gh := st.GitHub; gh != nil {
		e.Emit(d.domainsAt, unixSeconds(gh.DomainsAt), h)
		e.Emit(d.addresses, float64(gh.Addresses), h, familyIPv4)
	}
	state := st.Section.State
	e.Emit(d.sectionCurrent, b2f(v.Current), h)
	e.Emit(d.sectionRefused, b2f(state == hostapi.SectionRefused), h)
	e.Emit(d.sectionPending, b2f(state == hostapi.SectionEgressPending), h, pendingDrain)
	e.Emit(d.sectionPending, b2f(state == hostapi.SectionRestartPending), h, pendingRestart)
	e.Emit(d.waitingSection, b2f(state == hostapi.SectionWaiting), h)
	for i := range st.Profiles {
		ps := &st.Profiles[i]
		if !slices.Contains(v.Profiles, ps.Name) || ps.Reason == hostapi.ReasonOtherArchitecture {
			continue
		}
		e.Emit(d.profileReady, b2f(ps.Ready), h, ps.Name)
		if ps.Reason.Lasting() { // its image would be late there for ever
			continue
		}
		e.Emit(d.imageChecked, unixSeconds(ps.CheckedAt), h, ps.Name)
		due := 0.0
		if !ps.CheckedAt.IsZero() {
			due = unixSeconds(ps.CheckedAt.Add(v.ImageRefresh))
		}
		e.Emit(d.imageDue, due, h, ps.Name)
	}
	if v.Probe != nil {
		for _, c := range v.Probe.Checks {
			e.Emit(d.probeResult, b2f(c.Pass), h, c.Name)
		}
	}
}

// emitStore emits the store's series and the housekeeping deadline. A
// failing read leaves its series off the page, warned once while it fails.
func (m *Metrics) emitStore(e *measure.Emitter, src *Sources) {
	d := &m.d
	files, err := src.Store.Files(context.Background())
	size, free, failed := int64(0), int64(math.MaxInt64), uint64(0)
	for _, f := range files {
		size, free, failed = size+f.Bytes, min(free, f.DiskBytes), failed+f.Failed
	}
	if m.readOK(&m.spaceFailing, err) {
		e.Emit(d.storeSize, float64(size))
		e.Emit(d.storeFree, float64(free))
	}
	e.Emit(d.writeFailures, float64(failed))
	e.Emit(d.housekeepingDue, unixSeconds(src.Housekeeping()))
}

// readOK reports err nil, warning once when the read starts failing.
func (m *Metrics) readOK(failing *atomic.Bool, err error) bool {
	if err != nil {
		if !failing.Swap(true) {
			m.log.Warn("store.size.read_failed", "detail", "the figures for the size of the store and the free space are absent until a read succeeds", "error", err)
		}
		return false
	}
	failing.Store(false)
	return true
}
