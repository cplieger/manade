package pool

import (
	"slices"
	"testing"
	"time"

	"github.com/cplieger/manade/internal/config"
	"github.com/cplieger/manade/internal/github"
)

const (
	orgAPI = "orga/api"
	orgCLI = "orga/cli"
)

// twoRepos is an organization with two repositories, whose jobs of small run in
// one scale set.
func twoRepos() *config.Config {
	return poolConfig([]hostSpec{{name: "default", cpus: 8, mem: 32}},
		[]profileSpec{{name: "small", hosts: []string{"default"}, cpus: 2, mem: 4}}, orgAPI, orgCLI)
}

func (r *rig) shared() *book { return r.book("orga/small", "small") }

// queued hands the pool one read of both repositories, each job by its run.
func (r *rig) queued(qs ...github.Queue) {
	for i := range qs {
		for k := range qs[i].Jobs {
			j := &qs[i].Jobs[k]
			j.Repo, j.Name, j.Profile = qs[i].Repo, "job", "small"
		}
	}
	r.p.queued(r.now, qs)
}

func runsOf(ago time.Duration, now time.Time, runs ...int64) []github.QueuedJob {
	var out []github.QueuedJob
	for _, run := range runs {
		out = append(out, github.QueuedJob{RunID: run, Created: now.Add(-ago)})
	}
	return out
}

func TestTheJobsOfAnOrganizationsRepositoriesAreReadAndRanked(t *testing.T) {
	t.Parallel()
	r := quietRig(t, twoRepos())
	r.queued(github.Queue{Repo: orgAPI, Complete: true, Jobs: runsOf(time.Minute, r.now, 1)}, github.Queue{Repo: orgCLI, Complete: true, Jobs: runsOf(time.Hour, r.now, 2)})
	snap := r.reg.Snapshot()
	var got []string
	for _, w := range snap.Waiting {
		got = append(got, w.Repo)
	}
	if !slices.Equal(got, []string{orgCLI, orgAPI}) {
		t.Errorf("waiting jobs of %v, want both, the older first", got)
	}
	if n := r.reg.Capacity(r.shared().ss, r.now); n != 3 {
		t.Errorf("capacity %d, want both jobs and a free place", n)
	}

	r.queued(github.Queue{Repo: orgAPI}, github.Queue{Repo: orgCLI, Complete: true, Jobs: runsOf(time.Hour, r.now, 2)})
	r.poll(r.shared(), github.Stats{})
	if n := r.reg.Capacity(r.shared().ss, r.now); n != 2 {
		t.Errorf("capacity %d with one repository that cannot be read, want the other's job and a free place: its own job can have run since", n)
	}
	r.queued(github.Queue{Repo: orgAPI}, github.Queue{Repo: orgCLI})
	r.poll(r.shared(), github.Stats{})
	if n := r.reg.Capacity(r.shared().ss, r.now); n != 0 {
		t.Errorf("capacity %d with no repository read whole, want 0", n)
	}
}

// Two free places nobody took say nothing of a job that came later, from
// another repository or the same.
func TestAJobIsNotCalledUnassignableForWhatWasBeforeIt(t *testing.T) {
	t.Parallel()
	ly := newLayout()
	first := github.QueuedJob{RunID: 1, Name: "job", Profile: "default", Created: ly.at.Add(-time.Hour)}
	ly.l.reread(ly.app, []github.QueuedJob{first}, ly.at)
	for range 2 {
		start := ly.at
		ly.capacity(ly.app)
		ly.advance(countedPoll)
		ly.polled(ly.app, start, nil)
	}
	late := github.QueuedJob{RunID: 2, Name: "job", Profile: "default", Created: ly.at.Add(-time.Second)}
	marked := ly.l.reread(ly.app, []github.QueuedJob{first, late}, ly.at)
	if len(marked) != 1 || marked[0].job.RunID != 1 {
		t.Errorf("marked %+v, want the job that waited through both polls alone", marked)
	}
}

func TestEachRepositoryOfAnOrganizationHasItsVariable(t *testing.T) {
	t.Parallel()
	r := quietRig(t, twoRepos())
	r.gh.takeOps()
	r.commit(func(cfg *config.Config) { turnOff(cfg, orgCLI) })
	if got := r.gh.takeOps(); !slices.Equal(got, []string{"delete orga/cli MANADE_RUNNER"}) {
		t.Errorf("variable writes %q, want the delete of the one that leaves", got)
	}
}

// Two repositories share a scale set, whose counts say nothing of whose jobs
// they are. The one that leaves waits for its own jobs, for those nobody can
// tell, and for no other's.
func TestARepositoryLeavesOnceItsOwnJobsHaveRun(t *testing.T) {
	t.Parallel()
	started := func(run int64, repo, runner string) github.Event {
		return github.Event{Kind: github.Started, Runner: runner, Name: "job", RunID: run, Repository: "the " + repo}
	}
	leave := func(t *testing.T) *rig {
		r := quietRig(t, twoRepos())
		r.commit(func(cfg *config.Config) { turnOff(cfg, orgCLI) })
		return r
	}
	for name, tc := range map[string]struct {
		arrange  func(r *rig)
		others   []int64
		assigned int
		ended    bool
	}{
		"nothing left": {func(r *rig) { r.poll(r.shared(), github.Stats{}) }, nil, 0, true},
		"another's job waits for its runner": {func(r *rig) {
			r.poll(r.shared(), github.Stats{Assigned: 1}, github.Event{Kind: github.Assigned, Name: "job", RunID: 1, Repository: "THE orga/api"})
		}, []int64{1}, 0, true},
		"another's job runs": {func(r *rig) {
			r.assign(r.shared(), 1, 0)
			r.poll(r.shared(), github.Stats{Assigned: 1, Running: 1}, started(1, orgAPI, r.hosts[0].running()[0]))
		}, nil, 0, true},
		"its own job runs": {func(r *rig) {
			r.assign(r.shared(), 1, 0)
			r.poll(r.shared(), github.Stats{Assigned: 1, Running: 1}, started(1, orgCLI, r.hosts[0].running()[0]))
		}, nil, 1, false},
		"a job from before a restart": {func(r *rig) { r.poll(r.shared(), github.Stats{Assigned: 1, Running: 1}) }, nil, 1, false},
		"a job of a name nobody knows": {func(r *rig) {
			r.poll(r.shared(), github.Stats{Assigned: 1}, github.Event{Kind: github.Assigned, Name: "job", RunID: 1, Repository: "orga/renamed"})
		}, []int64{1}, 1, false},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			r := leave(t)
			tc.arrange(r)
			snap := r.reg.Snapshot()
			if st := stopOf(t, &snap, orgCLI, "small"); st.Ended {
				t.Errorf("stop %+v ended before a read of its queue", st)
			}
			last := r.shared().asg.stats
			r.queued(github.Queue{Repo: orgAPI, Complete: true, Jobs: runsOf(time.Minute, r.now, tc.others...)}, github.Queue{Repo: orgCLI, Complete: true})
			snap = r.reg.Snapshot()
			if st := stopOf(t, &snap, orgCLI, "small"); st.Ended {
				t.Errorf("stop %+v ended before a poll that counts what started during the read", st)
			}
			r.now = r.now.Add(time.Second)
			r.poll(r.shared(), last)
			snap = r.reg.Snapshot()
			if st := stopOf(t, &snap, orgCLI, "small"); st.Assigned != tc.assigned || st.Ended != tc.ended {
				t.Errorf("stop %+v, want %d assigned, ended %v", st, tc.assigned, tc.ended)
			}
		})
	}
	t.Run("one of its jobs no read listed yet", func(t *testing.T) {
		t.Parallel()
		r := leave(t)
		// GitHub counts one job that waits; the other's in the read was
		// assigned since.
		r.poll(r.shared(), github.Stats{Available: 1, Assigned: 1}, github.Event{Kind: github.Assigned, Name: "job", RunID: 1, Repository: "the " + orgAPI})
		r.queued(github.Queue{Repo: orgAPI, Complete: true, Jobs: runsOf(time.Minute, r.now, 1)}, github.Queue{Repo: orgCLI, Complete: true})
		r.now = r.now.Add(time.Second)
		r.poll(r.shared(), github.Stats{Available: 1, Assigned: 1})
		snap := r.reg.Snapshot()
		if st := stopOf(t, &snap, orgCLI, "small"); st.Queued != 1 || st.Ended {
			t.Errorf("stop %+v, want the job nobody can place counted for it", st)
		}
	})
	t.Run("its own job waits in the queue", func(t *testing.T) {
		t.Parallel()
		r := leave(t)
		r.poll(r.shared(), github.Stats{})
		r.queued(github.Queue{Repo: orgAPI, Complete: true, Jobs: runsOf(time.Minute, r.now, 1)}, github.Queue{Repo: orgCLI, Complete: true, Jobs: runsOf(time.Minute, r.now, 2)})
		snap := r.reg.Snapshot()
		if st := stopOf(t, &snap, orgCLI, "small"); st.Queued != 1 || st.Ended || len(st.Jobs) != 1 || st.Jobs[0].RunID != 2 {
			t.Errorf("stop %+v, want its one job queued", st)
		}
	})
}
