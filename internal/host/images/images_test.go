package images

import (
	"context"
	"errors"
	"net/netip"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"

	"github.com/cplieger/manade/internal/config"
	"github.com/cplieger/manade/internal/docker"
	"github.com/cplieger/manade/internal/hostapi"
)

func TestStartPullsAndChecks(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		hs := newHarness(t, internetHost(), profileOf("small", "base"), profileOf("medium", "base"))
		hs.d.serve(baseRef, shipped("sha256:a1", "base", digest(1)))
		hs.start()
		defer hs.stop()
		if got := hs.d.pullsOf(baseRef); len(got) != 1 {
			t.Errorf("pulls = %v, want one for both profiles", got)
		}
		for _, name := range []string{"small", "medium"} {
			s := hs.status(t, name)
			if !s.Ready || s.ImageID != "sha256:a1" || s.Image != baseRef || s.Digest != digest(1) || s.CheckedAt.IsZero() {
				t.Errorf("status %s = %+v, want ready on the pulled image with its digest and check time", name, s)
			}
			if id, ok := hs.forStart(name); !ok || id != "sha256:a1" {
				t.Errorf("ForStart(%s) = %q, %v; want the checked ID", name, id, ok)
			}
		}
	})
}

func TestStartServesACachedImageWithTheRegistryDown(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		hs := newHarness(t, internetHost(), profileOf("small", "base"))
		hs.d.serve(baseRef, shipped("sha256:a1", "base", digest(1)))
		_ = hs.d.PullImage(t.Context(), baseRef, "")
		hs.d.digestErr[baseRef] = errors.New("registry unreachable")
		hs.start()
		defer hs.stop()
		s := hs.status(t, "small")
		if !s.Ready || s.ImageID != "sha256:a1" {
			t.Errorf("status = %+v, want the cached image in service", s)
		}
		if !s.CheckedAt.IsZero() || s.Failure != errDigest.Error() || s.Failures != 1 {
			t.Errorf("status = %+v, want no good check and the failed ask counted", s)
		}
	})
}

func TestFailedPullBacksOff(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		hs := newHarness(t, internetHost(), profileOf("small", "base"))
		hs.d.pullErr[baseRef] = errors.New("denied")
		began := time.Now()
		hs.start()
		defer hs.stop()
		time.Sleep(20 * time.Minute)
		synctest.Wait()
		var gaps []time.Duration
		last := began
		for _, p := range hs.d.pullsOf(baseRef) {
			gaps = append(gaps, p.at.Sub(last))
			last = p.at
		}
		want := []time.Duration{0, 15 * time.Second, 30 * time.Second, time.Minute, 2 * time.Minute, 4 * time.Minute, 5 * time.Minute, 5 * time.Minute}
		if len(gaps) < len(want) || !slices.Equal(gaps[:len(want)], want) {
			t.Errorf("gaps between pulls = %v, want %v then 5m", gaps, want)
		}
		s := hs.status(t, "small")
		if s.Ready || s.Reason != hostapi.ReasonPulling || s.Failure != errPull.Error() || s.FailedAt.IsZero() {
			t.Errorf("status = %+v, want not ready, pulling, naming the failure and its time", s)
		}
		if _, ok := hs.forStart("small"); ok {
			t.Error("ForStart served a profile with no image in service")
		}
		delete(hs.d.pullErr, baseRef)
		hs.d.serve(baseRef, shipped("sha256:a1", "base", digest(1)))
		time.Sleep(5 * time.Minute)
		synctest.Wait()
		if s := hs.status(t, "small"); !s.Ready {
			t.Errorf("status = %+v, want ready once a pull succeeds", s)
		}
	})
}

// A cached image that nobody could ask the registry for since the start is asked for again
// soon, and not only at the next refresh.
func TestACachedImageIsAskedForUntilAGoodLook(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		hs := newHarness(t, internetHost(), profileOf("small", "base"))
		hs.d.serve(baseRef, shipped("sha256:a1", "base", digest(1)))
		_ = hs.d.PullImage(t.Context(), baseRef, "")
		hs.d.digestErr[baseRef] = errors.New("away")
		hs.start()
		defer hs.stop()
		time.Sleep(time.Minute)
		synctest.Wait()
		if s := hs.status(t, "small"); !s.Ready || !s.CheckedAt.IsZero() || hs.d.digestCalls() < 2 {
			t.Errorf("status = %+v after %d asks, want ready by the cached one and asked for again", s, hs.d.digestCalls())
		}
		hs.d.mu.Lock()
		delete(hs.d.digestErr, baseRef)
		hs.d.mu.Unlock()
		time.Sleep(2 * time.Minute)
		synctest.Wait()
		if s := hs.status(t, "small"); s.CheckedAt.IsZero() {
			t.Errorf("status = %+v, want a good look once the registry answers", s)
		}
	})
}

// A create refused because the daemon lost the image takes it out of
// service, and the tag is pulled and checked again at once.
func TestMissingImagePulledAgain(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		hs := newHarness(t, internetHost(), profileOf("small", "base"), profileOf("medium", "base"))
		hs.d.serve(baseRef, shipped("sha256:a1", "base", digest(1)))
		hs.start()
		defer hs.stop()
		hs.d.serve(baseRef, shipped("sha256:a2", "base", digest(2)))
		hs.d.mu.Lock()
		hs.d.pullErr[baseRef] = errors.New("registry down")
		hs.d.holdPull = make(chan struct{})
		hs.d.mu.Unlock()
		hs.d.forget("sha256:a1")
		hs.m.Missing("small", "sha256:a1")
		synctest.Wait()
		for _, name := range []string{"small", "medium"} {
			s := hs.status(t, name)
			if s.Ready || s.Reason != hostapi.ReasonImageMissing || s.Failure != failureGone || s.FailedAt.IsZero() {
				t.Errorf("status %s = %+v, want not ready, image_missing, naming the image and the time", name, s)
			}
			if _, ok := hs.forStart(name); ok {
				t.Errorf("ForStart(%s) served a missing image", name)
			}
		}
		close(hs.d.holdPull)
		synctest.Wait()
		if n := len(hs.d.pullsOf(baseRef)); n != 2 {
			t.Fatalf("pulls = %d, want the missing image pulled again at once", n)
		}
		hs.d.mu.Lock()
		delete(hs.d.pullErr, baseRef)
		hs.d.mu.Unlock()
		time.Sleep(retryFirst)
		synctest.Wait()
		if id, ok := hs.forStart("small"); !ok || id != "sha256:a2" {
			t.Errorf("ForStart = %q, %v; want the image pulled again", id, ok)
		}
	})
}

func TestMissingIgnoresAnotherID(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		hs := newHarness(t, internetHost(), profileOf("small", "base"))
		hs.d.serve(baseRef, shipped("sha256:a1", "base", digest(1)))
		hs.start()
		defer hs.stop()
		hs.m.Missing("small", "sha256:old")
		hs.m.Missing("absent", "sha256:a1")
		if s := hs.status(t, "small"); !s.Ready {
			t.Errorf("status = %+v, want a stale or foreign report ignored", s)
		}
	})
}

func TestStartChecksTheDigestBesideTheStart(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		hs := newHarness(t, internetHost(), profileOf("small", "base"))
		hs.d.serve(baseRef, shipped("sha256:a1", "base", digest(1)))
		hs.start()
		defer hs.stop()
		before := hs.d.digestCalls()
		hs.forStart("small")
		synctest.Wait()
		if n := hs.d.digestCalls() - before; n != 0 {
			t.Errorf("digest asks within a minute of the last check = %d, want 0", n)
		}
		time.Sleep(startCheck)
		hs.d.serve(baseRef, shipped("sha256:a2", "base", digest(2)))
		hs.d.mu.Lock()
		hs.d.holdDigest = make(chan struct{})
		hs.d.mu.Unlock()
		if id, ok := hs.forStart("small"); !ok || id != "sha256:a1" {
			t.Errorf("ForStart = %q, %v; want the image in service at once", id, ok)
		}
		hs.forStart("small")
		synctest.Wait()
		if id, _ := hs.forStart("small"); id != "sha256:a1" {
			t.Errorf("ForStart during a held digest ask = %q, want the image in service", id)
		}
		close(hs.d.holdDigest)
		synctest.Wait()
		if n := hs.d.digestCalls() - before; n != 1 {
			t.Errorf("digest asks = %d, want one for two starts in a minute", n)
		}
		if id, _ := hs.forStart("small"); id != "sha256:a2" {
			t.Errorf("ForStart after the digest moved = %q, want the new image", id)
		}
		if s := hs.status(t, "small"); s.Digest != digest(2) {
			t.Errorf("digest = %q, want the new one", s.Digest)
		}
	})
}

func TestIdleCheckEveryRefresh(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		hs := newHarness(t, internetHost(), profileOf("small", "base"))
		hs.d.serve(baseRef, shipped("sha256:a1", "base", digest(1)))
		hs.start()
		defer hs.stop()
		first := hs.status(t, "small").CheckedAt
		time.Sleep(time.Hour - time.Second)
		synctest.Wait()
		if n := hs.d.digestCalls(); n != 0 {
			t.Errorf("digest asks before the refresh = %d, want 0", n)
		}
		time.Sleep(time.Second)
		synctest.Wait()
		if n := hs.d.digestCalls(); n != 1 {
			t.Errorf("digest asks at the refresh = %d, want 1", n)
		}
		if got := hs.status(t, "small").CheckedAt; !got.After(first) {
			t.Errorf("checked at %v, want later than %v", got, first)
		}
	})
}

// An image says which version of GitHub's runner it holds, and one that says nothing, or
// nonsense, serves all the same.
func TestTheRunnerOfAnImage(t *testing.T) {
	// As .NET writes it, cut short.
	const parts = `{"runtimeTarget":{"name":".NETCoreApp,Version=v8.0/linux-x64"},"targets":{".NETCoreApp,Version=v8.0/linux-x64":{}},"libraries":{"Runner.Common/1.0.0":{"type":"project"},"Runner.Listener/2.339.1":{"type":"project","serviceable":false,"sha512":""}}}`
	for name, tc := range map[string]struct{ parts, want string }{
		"GitHub's own":    {parts, "2.339.1"},
		"another program": {`{"libraries":{"Other/1.2.3":{}}}`, ""},
		"no version":      {`{"libraries":{"Runner.Listener/<b>1</b>":{}}}`, ""},
		"two of them":     {`{"libraries":{"Runner.Listener/2.1.0":{},"Runner.Listener/2.339.1":{}}}`, ""},
		"no list":         {"nonsense", ""},
		"no such file":    {"", ""},
	} {
		t.Run(name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				hs := newHarness(t, internetHost(), profileOf("small", "base"), profileOf("medium", "base"))
				hs.d.serve(baseRef, shipped("sha256:a1", "base", digest(1)))
				if tc.parts != "" {
					hs.d.parts["sha256:a1"] = tc.parts
				}
				hs.start()
				defer hs.stop()
				for _, p := range []string{"small", "medium"} {
					if s := hs.status(t, p); s.Runner != tc.want || !s.Ready {
						t.Errorf("%s: %+v, want it ready with the runner %q", p, s, tc.want)
					}
				}
				if hs.d.partsReads != 1 {
					t.Errorf("read %d times, want once for both", hs.d.partsReads)
				}
			})
		})
	}
}

// A look at the runner that fails keeps no image from serving, and comes again after an
// hour, until it has worked once.
func TestTheRunnerIsLookedForAgain(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		hs := newHarness(t, internetHost(), profileOf("small", "base"))
		hs.d.serve(baseRef, shipped("sha256:a1", "base", digest(1)))
		hs.d.parts["sha256:a1"], hs.d.partsErr = `{"libraries":{"Runner.Listener/2.339.1":{}}}`, errors.New("the daemon is busy")
		hs.start()
		defer hs.stop()
		if s := hs.status(t, "small"); s.Runner != "" || !s.Ready || s.Failures != 0 {
			t.Errorf("%+v, want it ready with no word on its runner", s)
		}
		time.Sleep(2 * time.Minute)
		hs.forStart("small") // which has the image checked
		synctest.Wait()
		if hs.d.partsReads != 1 || hs.d.digestCalls() == 0 {
			t.Errorf("read %d times within minutes, want once", hs.d.partsReads)
		}
		hs.d.mu.Lock()
		hs.d.partsErr = nil
		hs.d.mu.Unlock()
		for i := range 2 {
			time.Sleep(time.Hour)
			synctest.Wait()
			if s := hs.status(t, "small"); s.Runner != "2.339.1" || hs.d.partsReads != 2 {
				t.Errorf("after %d more checks %+v, read %d times; want its runner, by the second read", i+1, s, hs.d.partsReads)
			}
		}
	})
}

// The next look comes by itself, also where the image is not due for weeks.
func TestTheNextLookAtARunnerWaitsForNoCheck(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		ref := "registry.example/team/runner@" + digest(7)
		hs := newHarness(t, internetHost(), &config.Profile{Name: "pinned", Image: ref})
		hs.cfg.Refresh = 30 * 24 * time.Hour
		r := shipped("sha256:p1", "", digest(7))
		r.img.RepoDigests, r.img.Config.Labels = []string{ref}, agentLabels()
		hs.d.serve(ref, r)
		hs.d.parts["sha256:p1"], hs.d.partsErr = `{"libraries":{"Runner.Listener/2.339.1":{}}}`, errors.New("the daemon is busy")
		hs.start()
		defer hs.stop()
		hs.d.mu.Lock()
		hs.d.partsErr = nil
		hs.d.mu.Unlock()
		time.Sleep(time.Hour)
		synctest.Wait()
		if s := hs.status(t, "pinned"); s.Runner != "2.339.1" || hs.d.partsReads != 2 {
			t.Errorf("%+v, read %d times; want its runner after an hour", s, hs.d.partsReads)
		}
	})
}

// An image serves before anybody has looked at its runner.
func TestTheLookAtARunnerHoldsNothingUp(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		hs := newHarness(t, internetHost(), profileOf("small", "base"))
		hs.d.serve(baseRef, shipped("sha256:a1", "base", digest(1)))
		hs.d.parts["sha256:a1"], hs.d.holdParts = `{"libraries":{"Runner.Listener/2.339.1":{}}}`, make(chan struct{})
		hs.start()
		defer hs.stop()
		if _, ok := hs.forStart("small"); !ok {
			t.Error("no job starts while the runner is looked for")
		}
		close(hs.d.holdParts)
		synctest.Wait()
		if s := hs.status(t, "small"); s.Runner != "2.339.1" {
			t.Errorf("%+v, want its runner", s)
		}
	})
}

func TestPinnedImageNeverAskedOfTheRegistry(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		ref := "registry.example/team/runner@" + digest(7)
		p := &config.Profile{Name: "pinned", Image: ref}
		hs := newHarness(t, internetHost(), p)
		r := shipped("sha256:p1", "", digest(7))
		r.img.RepoDigests = []string{"registry.example/team/runner@" + digest(7)}
		r.img.Config.Labels = agentLabels()
		hs.d.serve(ref, r)
		hs.start()
		defer hs.stop()
		first := hs.status(t, "pinned").CheckedAt
		time.Sleep(time.Hour)
		synctest.Wait()
		s := hs.status(t, "pinned")
		if !s.CheckedAt.After(first) || hs.d.digestCalls() != 0 {
			t.Errorf("checked at %v after %v with %d digest asks; want the inspect as the good check, no ask", s.CheckedAt, first, hs.d.digestCalls())
		}
		hs.d.forget("sha256:p1")
		time.Sleep(time.Hour)
		synctest.Wait()
		if n := len(hs.d.pullsOf(ref)); n != 2 {
			t.Errorf("pulls = %d, want the removed pinned image pulled again", n)
		}
		if s := hs.status(t, "pinned"); !s.Ready || s.ImageID != "sha256:p1" {
			t.Errorf("status = %+v, want ready again", s)
		}
	})
}

func TestCheckRefusesAnImage(t *testing.T) {
	root := shipped("sha256:r1", "base", digest(3))
	root.img.Config.User = "root"
	unlabelled := shipped("sha256:u1", "base", digest(4))
	delete(unlabelled.img.Config.Labels, docker.LabelRunnerImage)
	labelled := func(id, label, value string) remote {
		r := shipped(id, "base", digest(5))
		if value == "" {
			delete(r.img.Config.Labels, label)
		} else {
			r.img.Config.Labels[label] = value
		}
		return r
	}
	cases := []struct {
		r     remote
		name  string
		names string
	}{
		{name: "rootUser", r: root},
		{name: "noLabel", r: unlabelled, names: "manade.runner-image"},
		{name: "noJobProcess", r: labelled("sha256:k1", docker.LabelAgentJobProcess, ""), names: "manade.agent-job-process"},
		{name: "jobProcessPath", r: labelled("sha256:k2", docker.LabelAgentJobProcess, "/bin/Runner.Worker"), names: "manade.agent-job-process"},
		{name: "noDiagnostics", r: labelled("sha256:d1", docker.LabelAgentDiagnostics, ""), names: "manade.agent-diagnostics"},
		{name: "relativeDiagnostics", r: labelled("sha256:d2", docker.LabelAgentDiagnostics, "home/runner/_diag"), names: "manade.agent-diagnostics"},
		{name: "uncleanDiagnostics", r: labelled("sha256:d3", docker.LabelAgentDiagnostics, "/home/runner/../_diag"), names: "manade.agent-diagnostics"},
	}
	for _, tc := range cases {
		r := tc.r
		t.Run(tc.name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				hs := newHarness(t, internetHost(), profileOf("small", "base"))
				hs.d.serve(baseRef, shipped("sha256:a1", "base", digest(1)))
				hs.start()
				defer hs.stop()
				hs.d.serve(baseRef, r)
				time.Sleep(time.Hour)
				synctest.Wait()
				s := hs.status(t, "small")
				if !s.Ready || s.ImageID != "sha256:a1" || s.Failures != 1 || s.Failure == "" {
					t.Errorf("status = %+v, want the old image kept in service and the failure counted", s)
				}
				if !strings.Contains(s.Failure, tc.names) {
					t.Errorf("failure %q does not name %s", s.Failure, tc.names)
				}
				for _, c := range hs.d.containers {
					t.Errorf("image check container %s left behind", c.ID)
				}
			})
		})
	}
}

func TestAllowRootSkipsTheUserCheck(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		p := profileOf("root", "base")
		p.AllowRoot = true
		hs := newHarness(t, internetHost(), p)
		r := shipped("sha256:r1", "base", digest(3))
		r.img.Config.User = "root"
		hs.d.serve(baseRef, r)
		hs.start()
		defer hs.stop()
		if s := hs.status(t, "root"); !s.Ready {
			t.Errorf("status = %+v, want a root image served with allow_root", s)
		}
	})
}

// offlineHost is an internet: false host whose one allow entry covers
// 10.1.0.0/16 on TCP 5000.
func offlineHost() *config.Host {
	return &config.Host{
		Name: "lab",
		Egress: config.Egress{Allow: []config.Allow{{
			To:       config.Destination{Prefix: netip.MustParsePrefix("10.1.0.0/16")},
			Protocol: config.ProtocolTCP,
			Ports:    []config.PortRange{{First: 5000, Last: 5000}},
		}}},
	}
}

// A registry that resolved outside allow is served again at the next
// the refresh interval once its answer falls inside, with no new section.
func TestRefusedRegistryServedAgainAtRefresh(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		const ref = "registry.lan:5000/ci/runner:1"
		hs := newHarness(t, offlineHost(), &config.Profile{Name: "lab", Image: ref})
		var answer atomic.Pointer[[]netip.Addr]
		answer.Store(&[]netip.Addr{netip.MustParseAddr("192.168.5.5"), netip.MustParseAddr("10.1.2.3")})
		var lookups atomic.Int32
		hs.cfg.Lookup = func(_ context.Context, name string) ([]netip.Addr, error) {
			lookups.Add(1)
			if name != "registry.lan" {
				t.Errorf("looked up %q", name)
			}
			return *answer.Load(), nil
		}
		r := shipped("sha256:l1", "", digest(5))
		r.img.RepoDigests = []string{"registry.lan:5000/ci/runner@" + digest(5)}
		hs.d.serve(ref, r)
		hs.start()
		defer hs.stop()
		s := hs.status(t, "lab")
		if s.Ready || s.Reason != hostapi.ReasonRefused || len(hs.d.pullsOf(ref)) != 0 {
			t.Fatalf("status = %+v with %d pulls; want refused and nothing pulled", s, len(hs.d.pullsOf(ref)))
		}
		if !strings.Contains(s.Detail, "resolved to 192.168.5.5,") || strings.Contains(s.Detail, "10.1.") || strings.Contains(s.Detail, "registry.lan") {
			t.Errorf("detail %q, want the outside address alone, no inside one, allow entry or registry", s.Detail)
		}
		answer.Store(&[]netip.Addr{netip.MustParseAddr("10.1.2.3")})
		time.Sleep(time.Hour - time.Second)
		synctest.Wait()
		if s := hs.status(t, "lab"); s.Ready || lookups.Load() != 1 {
			t.Errorf("status = %+v after %d lookups; want still refused before the refresh", s, lookups.Load())
		}
		time.Sleep(time.Second)
		synctest.Wait()
		if s := hs.status(t, "lab"); !s.Ready || s.Reason != "" {
			t.Errorf("status = %+v, want served at the refresh", s)
		}
	})
}

// Without an allow entry an internet: false host reaches GitHub's names
// alone, so any other registry is refused with the reason, not looked up.
func TestAnUnlistedRegistryIsRefusedWithoutAnAllowEntry(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		const ref = "registry.example.com/ci/runner:1"
		h := offlineHost()
		h.Egress.Allow = nil
		hs := newHarness(t, h, &config.Profile{Name: "lab", Image: ref})
		hs.cfg.ByName = func(name string) bool { return name == "ghcr.io" }
		hs.cfg.Lookup = func(context.Context, string) ([]netip.Addr, error) {
			t.Error("the registry was looked up")
			return nil, nil
		}
		hs.start()
		defer hs.stop()
		s := hs.status(t, "lab")
		if s.Ready || s.Reason != hostapi.ReasonRefused || !strings.Contains(s.Detail, "add an allow entry") || strings.Contains(s.Detail, "example.com") || len(hs.d.pullsOf(ref)) != 0 {
			t.Errorf("status = %+v with %d pulls; want it refused with the way out, naming no registry", s, len(hs.d.pullsOf(ref)))
		}
	})
}

func TestReloadResolvesARefusedRegistryAtOnce(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		const ref = "registry.lan:5000/ci/runner:1"
		p := &config.Profile{Name: "lab", Image: ref}
		hs := newHarness(t, offlineHost(), p)
		answer := netip.MustParseAddr("192.168.5.5")
		hs.cfg.Lookup = func(context.Context, string) ([]netip.Addr, error) { return []netip.Addr{answer}, nil }
		r := shipped("sha256:l1", "", digest(5))
		r.img.RepoDigests = []string{"registry.lan:5000/ci/runner@" + digest(5)}
		hs.d.serve(ref, r)
		hs.start()
		defer hs.stop()
		h := offlineHost()
		h.Egress.Allow[0].To = config.Destination{Prefix: netip.MustParsePrefix("192.168.5.0/24")}
		hs.m.Reload(h, testRefresh, []*config.Profile{p})
		synctest.Wait()
		if s := hs.status(t, "lab"); !s.Ready {
			t.Errorf("status = %+v, want served at once after the reload", s)
		}
	})
}

func TestFailedLookupBacksOff(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		const ref = "registry.lan:5000/ci/runner:1"
		hs := newHarness(t, offlineHost(), &config.Profile{Name: "lab", Image: ref})
		var mu sync.Mutex
		var at []time.Time
		hs.cfg.Lookup = func(context.Context, string) ([]netip.Addr, error) {
			mu.Lock()
			defer mu.Unlock()
			at = append(at, time.Now())
			return nil, errors.New("no such host")
		}
		hs.start()
		defer hs.stop()
		time.Sleep(time.Minute)
		synctest.Wait()
		s := hs.status(t, "lab")
		if s.Reason != hostapi.ReasonPulling || s.Failure != errResolve.Error() {
			t.Errorf("status = %+v, want the failed lookup reported as a failed pull", s)
		}
		mu.Lock()
		defer mu.Unlock()
		if len(at) != 3 || at[1].Sub(at[0]) != retryFirst || at[2].Sub(at[1]) != 2*retryFirst {
			t.Errorf("lookups at %v, want the pull backoff", at)
		}
	})
}

func TestGitHubRegistryReachedByName(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		hs := newHarness(t, offlineHost(), profileOf("small", "base"))
		hs.cfg.ByName = func(name string) bool { return name == "ghcr.io" }
		hs.cfg.Lookup = func(context.Context, string) ([]netip.Addr, error) {
			t.Error("a registry in GitHub's list was resolved")
			return nil, nil
		}
		hs.d.serve(baseRef, shipped("sha256:a1", "base", digest(1)))
		hs.start()
		defer hs.stop()
		if s := hs.status(t, "small"); !s.Ready {
			t.Errorf("status = %+v, want ghcr.io pulled by name", s)
		}
	})
}

func TestReloadKeepsAnUnchangedProfile(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		small := profileOf("small", "base")
		hs := newHarness(t, internetHost(), small)
		hs.d.serve(baseRef, shipped("sha256:a1", "base", digest(1)))
		hs.d.serve(buildRef, shipped("sha256:b1", "build", digest(2)))
		hs.start()
		defer hs.stop()
		hs.d.pullErr[baseRef] = errors.New("down")
		hs.m.Reload(internetHost(), testRefresh, []*config.Profile{profileOf("small", "base"), profileOf("build", "build")})
		if id, ok := hs.forStart("small"); !ok || id != "sha256:a1" {
			t.Errorf("ForStart(small) = %q, %v; want its image kept across the reload", id, ok)
		}
		synctest.Wait()
		if s := hs.status(t, "build"); !s.Ready {
			t.Errorf("status = %+v, want the new profile brought into service", s)
		}
		if names := len(hs.m.Status()); names != 2 {
			t.Errorf("profiles = %d, want 2", names)
		}
	})
}

// A profile for another processor is not ready, and nothing is asked for it, until its
// settings say otherwise.
func TestAProfileForAnotherProcessor(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		arm := profileOf("small", "base")
		arm.Architecture = "arm64"
		hs := newHarness(t, internetHost(), arm, profileOf("build", "build"))
		hs.d.serve(baseRef, shipped("sha256:a1", "base", digest(1)))
		hs.d.serve(buildRef, shipped("sha256:b1", "build", digest(2)))
		hs.start()
		defer hs.stop()
		if s := hs.status(t, "small"); s.Ready || s.Reason != hostapi.ReasonOtherArchitecture || s.Image != baseRef || !strings.Contains(s.Detail, "arm64") {
			t.Errorf("status = %+v, want it not ready for its processor", s)
		}
		if _, ok := hs.forStart("small"); ok || !hs.m.Pull("small") {
			t.Error("a runner of it starts here, or nobody knows it")
		}
		synctest.Wait()
		if n := len(hs.d.pullsOf(baseRef)); n != 0 || !hs.status(t, "build").Ready {
			t.Errorf("its image was pulled %d times, want none, and the other profile ready", n)
		}
		mine := profileOf("small", "base")
		mine.Architecture = "amd64"
		hs.m.Reload(internetHost(), testRefresh, []*config.Profile{mine})
		synctest.Wait()
		if s := hs.status(t, "small"); !s.Ready {
			t.Errorf("status = %+v, want it ready on its own processor", s)
		}
	})
}

func TestACustomImageDeclaresItsAgent(t *testing.T) {
	const ref = "registry.example/team/runner:1"
	for name, labels := range map[string]map[string]string{"none": nil, "job process only": {docker.LabelAgentJobProcess: testAgentJob}} {
		t.Run(name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				hs := newHarness(t, internetHost(), &config.Profile{Name: "custom", Image: ref})
				r := shipped("sha256:c1", "", digest(8))
				r.img.Config.Labels = labels
				hs.d.serve(ref, r)
				hs.start()
				defer hs.stop()
				if s := hs.status(t, "custom"); s.Ready || !strings.Contains(s.Failure, "manade.agent-") {
					t.Errorf("status = %+v, want not ready, the failure naming the missing label", s)
				}
			})
		})
	}
}

func TestStartAnswersTheImagesAgent(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		hs := newHarness(t, internetHost(), profileOf("small", "base"))
		r := shipped("sha256:a1", "base", digest(1))
		r.img.Config.Labels[docker.LabelAgentDiagnostics] = "/opt/agent/logs"
		hs.d.serve(baseRef, r)
		hs.start()
		defer hs.stop()
		st, ok := hs.m.ForStart("small")
		if !ok || st.ImageID != "sha256:a1" || st.Diagnostics != "/opt/agent/logs" {
			t.Errorf("ForStart = %+v, %v; want the image with its declared agent", st, ok)
		}
		moved := shipped("sha256:a2", "base", digest(2))
		hs.d.serve(baseRef, moved)
		time.Sleep(time.Hour)
		synctest.Wait()
		if st, _ := hs.m.ForStart("small"); st.ImageID != "sha256:a2" || st.Diagnostics != testAgentDiag {
			t.Errorf("ForStart after the image moved = %+v, want the new image's agent", st)
		}
	})
}

// An image is looked for when somebody asks, also while a failed pull waits for its next
// turn.
func TestPullAsksAtOnce(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		hs := newHarness(t, internetHost(), profileOf("small", "base"))
		hs.d.pullErr[baseRef] = errors.New("denied")
		hs.start()
		defer hs.stop()
		time.Sleep(20 * time.Minute) // the next one comes after five minutes
		synctest.Wait()
		before := len(hs.d.pullsOf(baseRef))
		time.Sleep(time.Second)
		if !hs.m.Pull("small") || hs.m.Pull("nobody") {
			t.Error("want the profile that is there asked for, and no other")
		}
		synctest.Wait()
		if n := len(hs.d.pullsOf(baseRef)); n != before+1 {
			t.Errorf("%d pulls after it was asked for, want 1", n-before)
		}
	})
}
