package pool

import (
	"context"
	"slices"
	"testing"
	"time"

	"github.com/cplieger/manade/internal/config"
	"github.com/cplieger/manade/internal/hostapi"
)

// A host's state reaches the history once a pass judged it and again at
// each change, never while it holds, a new revision included: proving
// until its first proof, ready, disconnected, ready again on the same
// proof, draining.
func TestAHostsStateIsHandedOverAtEachChange(t *testing.T) {
	t.Parallel()
	r := quietRig(t, oneHost())
	r.pass()
	r.apply(cloneConfig(r.cfg))
	r.pass()
	want := []string{"proving", "ready"}
	if got := r.hostLog.statesOf("default"); !slices.Equal(got, want) {
		t.Fatalf("states = %v, want %v", got, want)
	}
	since := r.view("default").StateSince
	r.now = r.now.Add(time.Minute)
	r.pass()
	if got := r.view("default").StateSince; got != since || since.IsZero() {
		t.Errorf("ready since %v and then %v, want one time", since, got)
	}
	r.hosts[0].set(func(f *fakeHost) { f.disconnected = true })
	r.pass()
	if got := r.view("default").StateSince; got != r.now {
		t.Errorf("disconnected since %v, want %v", got, r.now)
	}
	r.hosts[0].set(func(f *fakeHost) { f.disconnected = false })
	r.pass()
	drained(r, "default", false)
	r.pass()
	want = append(want, "disconnected", "ready", "draining")
	if got := r.hostLog.statesOf("default"); !slices.Equal(got, want) {
		t.Errorf("states = %v, want %v", got, want)
	}
	if r.hostLog.statuses["default"] == 0 {
		t.Error("no status reached the history")
	}
}

// A state that names its cause carries it: the failed proof's check, and
// the section state of a host that does not run the section delivered.
func TestAHostsStateCarriesItsDetail(t *testing.T) {
	t.Parallel()
	t.Run("unproved", func(t *testing.T) {
		t.Parallel()
		r := quietRig(t, oneHost())
		r.hosts[0].set(func(f *fakeHost) {
			f.probe = func(context.Context) (hostapi.ProbeReport, error) {
				return hostapi.ProbeReport{Checks: []hostapi.ProbeCheck{{Name: "job-gateway", Leg: "job", Target: "172.18.0.1:7464", Required: true, Reason: "connected"}}}, nil
			}
		})
		r.restart()
		r.pass()
		got := r.hostLog.statesOf("default")
		if want := "unproved/check_not_passed"; len(got) == 0 || got[len(got)-1] != want {
			t.Errorf("states = %v, want the last %q", got, want)
		}
	})
	t.Run("settingsNotApplied", func(t *testing.T) {
		t.Parallel()
		r := quietRig(t, oneHost())
		r.hosts[0].set(func(f *fakeHost) { f.delivery = hostapi.ErrApplying })
		r.apply(cloneConfig(r.cfg), "default")
		r.pass()
		got := r.hostLog.statesOf("default")
		if want := "settings_not_applied/" + string(hostapi.SectionWaiting); len(got) == 0 || got[len(got)-1] != want {
			t.Errorf("states = %v, want the last %q", got, want)
		}
	})
}

// A host the settings drop ends its track with a gap.
func TestARemovedHostEndsItsTrackWithAGap(t *testing.T) {
	t.Parallel()
	r := quietRig(t, poolConfig(twoHosts()))
	r.pass()
	cfg := cloneConfig(r.cfg)
	cfg.Hosts = cfg.Hosts[:1]
	for i := range cfg.Profiles {
		cfg.Profiles[i].Hosts = []string{"default"}
	}
	r.apply(cfg)
	r.pass()
	got := r.hostLog.statesOf("nas")
	if len(got) == 0 || got[len(got)-1] != "/"+DetailHostRemoved {
		t.Errorf("nas's states = %v, want a gap with %q last", got, DetailHostRemoved)
	}
	if got := r.hostLog.statesOf("default"); slices.Contains(got, "/"+DetailHostRemoved) {
		t.Errorf("the kept host's states = %v, want no gap", got)
	}
}

// A host the settings drop ends its jobs first: one that waits for a job goes, one
// that has one finishes, and nothing new begins. Then the host goes too. One that
// does not answer goes at once.
func TestARemovedHostEndsItsJobs(t *testing.T) {
	t.Parallel()
	setup := func(t *testing.T) (r *rig, without *config.Config) {
		specs, profiles := twoHosts()
		r = quietRig(t, poolConfig(specs, profiles, app))
		r.busy(r.small())
		r.assign(r.small(), 2, 1)
		r.pass()
		if n := len(r.hosts[1].running()); n != 2 {
			t.Fatalf("%d runners on nas, want one at work and one waiting", n)
		}
		without = cloneConfig(r.cfg)
		without.Hosts = without.Hosts[:1]
		for i := range without.Profiles {
			without.Profiles[i].Hosts = []string{"default"}
		}
		return r, without
	}
	hosts := func(r *rig) (names []string) {
		for _, h := range r.reg.Snapshot().Hosts {
			names = append(names, h.Host)
		}
		return names
	}
	t.Run("at work", func(t *testing.T) {
		t.Parallel()
		r, cfg := setup(t)
		r.apply(cfg)
		r.pass()
		left := r.hosts[1].running()
		if len(left) != 1 || !slices.Equal(hosts(r), []string{"default", "nas"}) || r.view("nas").Accepting || r.hosts[1].letGo {
			t.Fatalf("%d runners on nas, hosts %v; want the one at work, and nas to take nothing", len(left), hosts(r))
		}
		r.hosts[1].exit(left[0], 0)
		r.pass()
		select {
		case <-r.reg.changed:
		default:
			t.Fatal("the last job has ended and nobody builds the pool anew")
		}
		s, _ := r.reg.take()
		r.install(s)
		if got := hosts(r); !slices.Equal(got, []string{"default"}) || !r.hosts[1].letGo || r.hosts[0].letGo {
			t.Errorf("hosts %v once its last job has ended, let go %v; want nas gone, and let go alone", got, r.hosts[1].letGo)
		}
		if got := r.hostLog.statesOf("nas"); len(got) == 0 || got[len(got)-1] != "/"+DetailHostRemoved {
			t.Errorf("nas's states = %v, want its end last", got)
		}
	})
	for name, first := range map[string]bool{"added again meanwhile": true, "added again in the same step": false} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			r, without := setup(t)
			with := cloneConfig(r.cfg)
			if first {
				r.apply(without)
				r.pass()
			}
			r.identity = map[string]string{"nas": "another"}
			r.apply(with)
			if nas := r.view("nas"); !r.hosts[1].letGo || nas.Connected || nas.Serving || len(nas.Runners) > 0 && nas.Runners[0].Busy > 0 || r.hosts[0].letGo {
				t.Errorf("nas %+v, let go %v; want the old one let go, and nothing of it in the new one", nas, r.hosts[1].letGo)
			}
		})
	}
	t.Run("made anew meanwhile", func(t *testing.T) {
		t.Parallel()
		r, cfg := setup(t)
		r.apply(cfg)
		r.hosts[1].set(func(f *fakeHost) { f.notUp = hostapi.ErrWaitingForSection })
		r.pass()
		s, _ := r.reg.take()
		if s == nil {
			t.Fatal("a host with no settings waits for some that never come")
		}
		r.install(s)
		if got := hosts(r); !slices.Equal(got, []string{"default"}) {
			t.Errorf("hosts %v, want one that has lost what ran on it gone", got)
		}
	})
	t.Run("dead", func(t *testing.T) {
		t.Parallel()
		r, cfg := setup(t)
		r.hosts[1].set(func(f *fakeHost) { f.down = true })
		r.pass()
		r.apply(cfg)
		if got := hosts(r); !slices.Equal(got, []string{"default"}) {
			t.Errorf("hosts %v, want a host that does not answer gone at once", got)
		}
	})
}

// Each proof that completes reaches the history with its report and
// verdict, a failed request with no report.
func TestEachProofReachesTheHistory(t *testing.T) {
	t.Parallel()
	r := quietRig(t, oneHost())
	r.hosts[0].set(func(f *fakeHost) {
		f.probe = func(context.Context) (hostapi.ProbeReport, error) {
			return hostapi.ProbeReport{}, hostapi.ErrProbeTimeout
		}
	})
	wake(r.p.hosts[0].want)
	r.prove()
	r.hostLog.mu.Lock()
	defer r.hostLog.mu.Unlock()
	ps := r.hostLog.proofs
	if len(ps) != 2 {
		t.Fatalf("proofs = %+v, want the boot's and the failed request", ps)
	}
	if ps[0].rep == nil || !ps[0].rep.Proven || ps[0].failure != "" {
		t.Errorf("first proof = %+v, want its passing report", ps[0])
	}
	if ps[1].rep != nil || ps[1].failure == "" || ps[1].host != "default" {
		t.Errorf("second proof = %+v, want no report and the request's failure", ps[1])
	}
}
