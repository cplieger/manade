package host

import (
	"log/slog"
	"sync"
	"time"

	"github.com/cplieger/manade/internal/host/platform"
	"github.com/cplieger/manade/internal/hostapi"
)

// usageCgroups is the runners' own cgroups a runner's usage is read from.
type usageCgroups interface {
	WorkingSet(name string) (int64, bool, error)
	Ended(name string) (platform.RunnerEnd, bool, error)
	Remove(name string) error
	Names() ([]string, error)
}

var _ usageCgroups = (*platform.RunnerCgroups)(nil)

// sampleEvery is how often each running runner's working set is read; a
// var so tests can shorten it.
var sampleEvery = time.Second

// meter keeps each running runner's highest sampled working set and reads
// an ended one's usage. Its methods are safe for concurrent use.
type meter struct {
	cg  usageCgroups
	log *slog.Logger
	// peaks is each sampled runner's highest working set; warned names the
	// runners whose cgroup failed a read or a removal, warned of once.
	peaks  map[string]int64
	warned map[warning]bool
	mu     sync.Mutex
}

// warning is one runner's failure of one kind.
type warning struct{ name, what string }

func newMeter(cg usageCgroups, log *slog.Logger) *meter {
	return &meter{cg: cg, log: log, peaks: map[string]int64{}, warned: map[warning]bool{}}
}

// sample reads the working set of each runner of names.
func (m *meter) sample(names []string) {
	for _, n := range names {
		ws, found, err := m.cg.WorkingSet(n)
		if err != nil {
			if m.first(n, "memory") {
				m.log.Warn("runner.memory.read_failed", "detail", "its peak may miss what it used meanwhile", "runner", n, "error", err)
			}
			continue
		}
		if !found {
			continue
		}
		m.mu.Lock()
		if p, ok := m.peaks[n]; !ok || ws > p {
			m.peaks[n] = ws
		}
		m.mu.Unlock()
	}
}

// ended answers the usage of c, an ended container that ran, nil when its
// runner has no cgroup to read. The watermark counts page cache, so it
// stands in for the samples only where it is the answer: an OOM kill,
// whose need reached the limit, or a runner never sampled.
func (m *meter) ended(c *hostapi.Container) *hostapi.Usage {
	e, found, err := m.cg.Ended(c.Name)
	if err != nil {
		if m.first(c.Name, "usage") {
			m.log.Warn("runner.usage.read_failed", "detail", "its run records no usage", "runner", c.Name, "error", err)
		}
		return nil
	}
	if !found {
		return nil
	}
	m.mu.Lock()
	peak, sampled := m.peaks[c.Name]
	m.mu.Unlock()
	if (c.OOMKilled || !sampled) && e.Watermark > 0 {
		peak = e.Watermark
	}
	return &hostapi.Usage{CPU: hostapi.MillisOf(e.CPU), Ran: hostapi.MillisOf(c.FinishedAt.Sub(c.StartedAt)), PeakMemory: hostapi.Bytes(peak)}
}

// forget removes runner name's cgroup and its samples; a cgroup left is
// the next sweep's.
func (m *meter) forget(name string) {
	m.mu.Lock()
	delete(m.peaks, name)
	m.mu.Unlock()
	m.remove(name)
}

// sweep removes the cgroup of each runner held does not report.
func (m *meter) sweep(held func(name string) bool) {
	names, err := m.cg.Names()
	if err != nil {
		if m.first("", "list") {
			m.log.Warn("runner.cgroups.list_failed", "detail", "none left over is removed", "error", err)
		}
		return
	}
	for _, n := range names {
		if !held(n) {
			m.forget(n)
		}
	}
}

func (m *meter) remove(name string) {
	if err := m.cg.Remove(name); err != nil {
		if m.first(name, "removal") {
			m.log.Warn("runner.cgroup.remove_failed", "detail", "each list tries again", "runner", name, "error", err)
		}
		return
	}
	m.mu.Lock()
	for w := range m.warned {
		if w.name == name {
			delete(m.warned, w)
		}
	}
	m.mu.Unlock()
}

// first reports that what has not failed for runner name since the last removal of its
// cgroup.
func (m *meter) first(name, what string) bool {
	w := warning{name: name, what: what}
	m.mu.Lock()
	defer m.mu.Unlock()
	seen := m.warned[w]
	m.warned[w] = true
	return !seen
}
