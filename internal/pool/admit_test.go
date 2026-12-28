package pool

import (
	"errors"
	"slices"
	"strings"
	"testing"

	"github.com/cplieger/manade/internal/config"
	"github.com/cplieger/manade/internal/hostapi"
)

// status is a host whose cgroup gives 8 CPUs by quota and 8 GiB, of which
// a 384 MiB reserve leaves 7808 MiB to jobs, on a 100 GiB data volume.
func status() *hostapi.Status {
	return &hostapi.Status{
		Limits: hostapi.HostLimits{MilliCPUs: 8000, Memory: 8 << 30},
		Memory: hostapi.MemoryStatus{Limit: 8 << 30, Admissible: 8<<30 - 384<<20, Reserve: 384 << 20},
		Data:   hostapi.DataStatus{Size: 100 << 30},
	}
}

func TestAdmit(t *testing.T) {
	t.Parallel()
	host := func(c config.Room) *config.Host { return &config.Host{Name: "nas", Room: &c} }
	fits := config.Room{MilliCPUs: 8000, Memory: 8<<30 - 384<<20, Disk: 100 << 30}
	t.Run("withinEveryLimit", func(t *testing.T) {
		t.Parallel()
		if err := admit(host(fits), status()); err != nil {
			t.Errorf("admit = %v, want nil", err)
		}
	})
	for _, tc := range []struct {
		name string
		edit func(c *config.Room, st *hostapi.Status)
		want []string
	}{
		{
			"cpusAboveTheLimit", func(c *config.Room, _ *hostapi.Status) { c.MilliCPUs = 8500 },
			[]string{"hosts[nas].room.milli_cpus 8.5 is more than the host's CPU limit 8"},
		},
		{
			"memoryEqualToTheCgroupLimit", func(c *config.Room, _ *hostapi.Status) { c.Memory = 8 << 30 },
			[]string{"hosts[nas].room.memory_bytes 8589934592 bytes is more than the 8187281408 bytes jobs may use", "memory limit of 8589934592 bytes less its reserve of 402653184 bytes"},
		},
		{
			"noMemoryLimit", func(_ *config.Room, st *hostapi.Status) { st.Memory = hostapi.MemoryStatus{Reserve: 384 << 20} },
			[]string{"has no memory limit, which admits no job memory", "reserve of 402653184 bytes"},
		},
		{
			"diskAboveTheVolume", func(c *config.Room, _ *hostapi.Status) { c.Disk = 101 << 30 },
			[]string{"hosts[nas].room.disk_bytes 108447924224 bytes is more than the host's data volume holds (107374182400 bytes)"},
		},
		{
			"everyRefusalAtOnce", func(c *config.Room, _ *hostapi.Status) { c.MilliCPUs, c.Memory = 9000, 9<<30 },
			[]string{"room.milli_cpus 9", "room.memory_bytes 9663676416 bytes"},
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			c, st := fits, status()
			tc.edit(&c, st)
			err := admit(host(c), st)
			if !errors.Is(err, errCapacity) {
				t.Fatalf("admit = %v, want errCapacity", err)
			}
			for _, w := range tc.want {
				if !strings.Contains(err.Error(), w) {
					t.Errorf("admit = %q, want it to contain %q", err, w)
				}
			}
		})
	}
}

// A room with a number no version takes holds no job, where no room at all is
// all the host reports.
func TestARoomOfNothingHoldsNoJob(t *testing.T) {
	t.Parallel()
	fits := func(room *config.Room) bool {
		cfg := testConfig([]hostSpec{{name: "nas", cpus: 8, mem: 32}}, []profileSpec{{name: "small", hosts: []string{"nas"}, cpus: 1, mem: 1, disk: 1}})
		cfg.Hosts[0].Room = room
		l := openLedger(cfg)
		_, ok := l.fit(0, l.free(), nil)
		return ok
	}
	if !fits(&config.Room{MilliCPUs: 1000, Memory: gib}) {
		t.Fatal("a room as large as the job holds none")
	}
	for name, room := range map[string]config.Room{
		"no processors": {Memory: gib}, "no memory": {MilliCPUs: 1000},
		"less than no disk": {MilliCPUs: 1000, Memory: gib, Disk: -1}, "fewer than no runners": {MilliCPUs: 1000, Memory: gib, MaxRunners: -1},
	} {
		if fits(&room) {
			t.Errorf("%s: the host takes a job", name)
		}
	}
}

func TestReadiness(t *testing.T) {
	t.Parallel()
	cfg := testConfig([]hostSpec{{name: "nas", cpus: 2, mem: 3}, {name: "default", cpus: 8, mem: 24}},
		[]profileSpec{{name: "ready", hosts: []string{"nas"}}, {name: "pulling", hosts: []string{"nas"}}, {name: "refused", hosts: []string{"nas"}}, {name: "elsewhere", hosts: []string{"default"}}})
	st := &hostapi.Status{Profiles: []hostapi.ProfileStatus{
		{Name: "ready", Ready: true}, {Name: "pulling", Reason: hostapi.ReasonPulling}, {Name: "elsewhere", Ready: true},
	}}
	if got := readiness(cfg, "nas", st); !slices.Equal(got, []bool{true, false, false, false}) {
		t.Errorf("readiness = %v, want ready alone: pulling is not ready, refused is absent and elsewhere does not list nas", got)
	}
}
