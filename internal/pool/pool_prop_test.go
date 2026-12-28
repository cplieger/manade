package pool

import (
	"fmt"
	"math/rand/v2"
	"slices"
	"testing"
	"time"

	"github.com/cplieger/manade/internal/config"
)

// No job is ever stuck: whatever boots, budgets, assignments, exits,
// restarts of either role, unreachable, disconnected and full hosts,
// enrolled hosts' connections closed at a renewal, at NotAfter or in the
// middle of a call, Join again and Reset the CA until the machine re-joins,
// refused starts, vanished images, failed ensures, scale sets GitHub
// dropped and settings changes came before, once the faults end and the budget frees, no assignment
// waits beside room for its runner, and every job runs. GitHub never
// cancels an assignment but to reassign it.

// randomWorld decodes a config and its scale sets: up to three hosts and
// three profiles, each profile on some of the hosts in some order and
// fitting each of them, and two to four scale sets.
func randomWorld(t testing.TB, in *bytesIn) *world {
	var hosts []hostSpec
	for i := range 1 + in.n(3) {
		hosts = append(hosts, hostSpec{name: fmt.Sprintf("h%d", i), cpus: int64(2 + in.n(8)), mem: int64(4 + in.n(28)), max: []int{0, 0, 0, 2, 4}[in.n(5)]})
	}
	var profiles []profileSpec
	for i := range 1 + in.n(3) {
		p := profileSpec{name: fmt.Sprintf("p%d", i), max: []int{0, 0, 0, 1, 3}[in.n(5)]}
		for _, k := range rand.New(rand.NewPCG(uint64(in.n(256)), 0)).Perm(len(hosts))[:1+in.n(len(hosts))] {
			p.hosts = append(p.hosts, hosts[k].name)
		}
		cpus, mem := int64(1<<20), int64(1<<20)
		for _, name := range p.hosts {
			h := hosts[slices.IndexFunc(hosts, func(h hostSpec) bool { return h.name == name })]
			cpus, mem = min(cpus, h.cpus), min(mem, h.mem)
		}
		p.cpus, p.mem = 1+int64(in.n(int(cpus))), 1+int64(in.n(int(mem)))
		profiles = append(profiles, p)
	}
	cfg := testConfig(hosts, profiles)
	cfg.Pool.HeadReserve = config.MillisOf(time.Duration(in.n(4)) * time.Minute)
	var sets []setSpec
	for i := range 2 + in.n(3) {
		sets = append(sets, setSpec{scope: fmt.Sprintf("acme/r%d", i), profile: profiles[in.n(len(profiles))].name})
	}
	return newWorld(t, cfg, sets...)
}

// step runs one choice: GitHub's, a host's, the pool's or the clock's.
func (w *world) step(in *bytesIn) {
	s := w.sets[in.n(len(w.sets))]
	h := in.n(len(w.hosts))
	switch in.n(16) {
	case 0, 1:
		w.queue(s, 1+in.n(3))
		w.sweep()
	case 2, 3:
		if !s.inFlight {
			w.sweep()
			w.begin(s)
		}
	case 4, 5:
		if s.inFlight {
			w.answer(s, in.n(5))
		}
	case 6, 7:
		w.retire()
		w.starts()
		w.takeJobs()
	case 8:
		for _, name := range w.names() {
			if r := w.runs[name]; r.alive && r.job != nil && r.set == s {
				w.finish(r)
				break
			}
		}
	case 9:
		w.cancel(s)
	case 10:
		w.reach(h, !w.hosts[h].reachable)
	case 11:
		// A proof that fails or holds again, an image that vanished or
		// was pulled again, a data volume that filled.
		mh := &w.hosts[h]
		switch in.n(3) {
		case 0:
			mh.serving = !mh.serving
		case 1:
			p := in.n(len(mh.ready))
			mh.ready[p] = !mh.ready[p] && slices.Contains(w.cfg.Profiles[p].Hosts, w.cfg.Hosts[h].Name)
		default:
			clear(mh.ready)
		}
		w.gates()
	case 12:
		w.hosts[h].refuse = !w.hosts[h].refuse
	case 13:
		if in.n(2) == 0 {
			w.crash(h)
		} else {
			w.stop(h)
		}
	case 14:
		if in.n(3) == 0 {
			w.boot()
		}
	case 15:
		w.advance(time.Duration(in.n(120)) * time.Second)
	}
}

// propCases is how many scenarios the plain test run covers.
var propCases = 10000

func FuzzPool_noJobIsStuck(f *testing.F) {
	r := rand.New(rand.NewPCG(5, 6))
	for range propCases {
		b := make([]byte, 200)
		for i := range b {
			b[i] = byte(r.Uint32())
		}
		f.Add(b)
	}
	f.Fuzz(func(t *testing.T, data []byte) {
		in := bytesIn(data)
		w := randomWorld(t, &in)
		for len(in) > 0 {
			w.step(&in)
		}
		total := 0
		for _, s := range w.sets {
			total += s.jobs()
		}
		w.drain(8 + 2*total)
	})
}

func TestBootFundsEveryAssignmentOnceTheBudgetFrees(t *testing.T) {
	t.Parallel()
	// Revision 5's deployment on 2026-11-13: a restart left assignments
	// past the budget unfunded, GitHub kept them assigned while the scale
	// set kept polling, and one job never got a runner.
	cfg := testConfig([]hostSpec{{name: "default", cpus: 8, mem: 32}}, []profileSpec{{name: "default", hosts: []string{"default"}, cpus: 2, mem: 4}})
	w := newWorld(t, cfg, setSpec{scope: "acme/app", profile: "default"}, setSpec{scope: "acme/lib", profile: "default"})
	app, lib := w.sets[0], w.sets[1]
	w.queue(app, 2)
	w.cycle(app)
	w.queue(lib, 6)
	lib.assigned, lib.queue = lib.queue, nil
	w.boot()
	w.starts()
	w.takeJobs()
	if got := hostsOf(w, lib)["default"]; got != 2 {
		t.Fatalf("lib runs %d at boot, want the 2 the budget covers beside app's 2", got)
	}
	for _, name := range w.names() {
		if r := w.runs[name]; r.alive && r.set == app {
			w.finish(r)
		}
	}
	w.starts()
	w.takeJobs()
	if got := hostsOf(w, lib)["default"]; got != 4 {
		t.Errorf("lib runs %d once app's runners end, want 4", got)
	}
	w.drain(10)
}

// startCases is how many scenarios the start-path property covers: each
// runs the pool's own start path, so it costs more than a ledger case.
var startCases = 2000

// randomRig decodes hosts, profiles and scopes as randomWorld does, over
// a rig whose log is discarded, each host local or enrolled.
func randomRig(t testing.TB, in *bytesIn) *smodel {
	var hosts []hostSpec
	for i := range 1 + in.n(3) {
		hosts = append(hosts, hostSpec{name: fmt.Sprintf("h%d", i), cpus: int64(2 + in.n(8)), mem: int64(4 + in.n(28)), max: []int{0, 0, 0, 2, 4}[in.n(5)]})
	}
	var profiles []profileSpec
	for i := range 1 + in.n(2) {
		p := profileSpec{name: fmt.Sprintf("p%d", i), max: []int{0, 0, 0, 1, 3}[in.n(5)]}
		for _, k := range rand.New(rand.NewPCG(uint64(in.n(256)), 0)).Perm(len(hosts))[:1+in.n(len(hosts))] {
			p.hosts = append(p.hosts, hosts[k].name)
		}
		cpus, mem := int64(1<<20), int64(1<<20)
		for _, name := range p.hosts {
			h := hosts[slices.IndexFunc(hosts, func(h hostSpec) bool { return h.name == name })]
			cpus, mem = min(cpus, h.cpus), min(mem, h.mem)
		}
		p.cpus, p.mem = 1+int64(in.n(int(cpus))), 1+int64(in.n(int(mem)))
		profiles = append(profiles, p)
	}
	var scopes []string
	for i := range 1 + in.n(2) {
		scopes = append(scopes, fmt.Sprintf("acme/r%d", i))
	}
	cfg := poolConfig(hosts, profiles, scopes...)
	cfg.Pool.HeadReserve = config.MillisOf(time.Duration(in.n(4)) * time.Minute)
	m := newModel(quietRig(t, cfg))
	for _, h := range m.r.hosts {
		h.enrolled = in.n(2) == 0
	}
	return m
}

func FuzzPool_noJobIsStuckThroughTheStartPath(f *testing.F) {
	r := rand.New(rand.NewPCG(7, 8))
	for range startCases {
		b := make([]byte, 160)
		for i := range b {
			b[i] = byte(r.Uint32())
		}
		f.Add(b)
	}
	f.Fuzz(func(t *testing.T, data []byte) {
		in := bytesIn(data)
		m := randomRig(t, &in)
		for len(in) > 0 {
			m.step(&in)
		}
		total := 0
		for _, s := range m.sets {
			total += s.jobs()
		}
		// A profile capped at one runner runs its jobs one after another,
		// three passes each in the model: the poll that assigns the job,
		// the poll whose statistics predate its runner's end (the model
		// sends Started and Completed a poll late), and the visibility
		// read its 1-minute proof needs again after 60 s of 30-s passes.
		m.drain(8 + 3*total)
	})
}

// An old job gets its turn though the jobs of others never end: neither the room
// of a host nor the cap of a profile goes to the same scale set again and again.
func TestAnOldJobGetsItsTurnBesideEndlessNewOnes(t *testing.T) {
	t.Parallel()
	r := rand.New(rand.NewPCG(5, 6))
	for c := range 400 {
		b := make([]byte, 200)
		for i := range b {
			b[i] = byte(r.Uint32())
		}
		in := bytesIn(b)
		w := randomWorld(t, &in)
		for len(in) > 0 {
			w.step(&in)
		}
		w.heal()
		w.advance(skipMax + lostFor)
		mark, old := w.now, 0
		for _, s := range w.sets {
			old += s.jobs()
		}
		pass := 0
		for ; w.jobsFrom(mark) > 0; pass++ {
			if pass > 12+4*old {
				t.Fatalf("case %d: after %d passes %d of %d old jobs still wait", c, pass, w.jobsFrom(mark), old)
			}
			w.endless()
		}
	}
}

// jobsFrom counts the jobs from mark or before that no runner took.
func (w *world) jobsFrom(mark time.Time) int {
	n := 0
	for _, s := range w.sets {
		for _, j := range slices.Concat(s.queue, s.assigned) {
			if !j.created.After(mark) {
				n++
			}
		}
	}
	return n
}

// endless is a pass in which every scale set has new jobs, each running job
// ends, and GitHub tells of each start while the job runs.
func (w *world) endless() {
	w.advance(time.Second)
	for _, s := range w.sets {
		if len(s.queue) < 3 {
			w.queue(s, 3)
		}
	}
	w.sweep()
	for _, s := range w.sets {
		w.cycle(s)
	}
	for _, s := range w.sets {
		w.deliver(s)
		w.begin(s)
	}
	w.advance(30 * time.Second)
	for _, name := range w.names() {
		switch r := w.runs[name]; {
		case r.alive && r.job != nil:
			w.finish(r)
		case r.alive && w.now.Sub(r.started) >= idleFor:
			w.exit(r)
		}
	}
	for _, s := range w.sets {
		w.answer(s, len(s.queue))
	}
	w.retire()
	w.starts()
	w.takeJobs()
}
