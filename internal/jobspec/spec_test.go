package jobspec

import (
	"encoding/json"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"syscall"
	"testing"

	"github.com/cplieger/manade/internal/config"
	"github.com/cplieger/manade/internal/docker"
	"github.com/cplieger/manade/internal/host/platform"
)

// testHost is host nas of a config file in root/config, its container's one
// mount at root/data, its registry credentials at root/secrets. Every host protects /tmp, where t.TempDir puts root,
// so the test drops that one entry; TestNewHostProtects covers the list.
func testHost(t *testing.T, open bool, plat Platform) (h *Host, root string) {
	t.Helper()
	root = t.TempDir()
	for _, d := range []string{"config", "data", "secrets"} {
		if err := os.Mkdir(filepath.Join(root, d), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	return hostAt(root, open, plat), root
}

// hostAt is testHost's host in root, serving profiles.
func hostAt(root string, open bool, plat Platform, profiles ...config.Profile) *Host {
	cfg := &config.Config{
		Self:     &config.Self{Name: "nas", RegistryAuth: config.RegistryAuth{File: filepath.Join(root, "secrets")}},
		Profiles: profiles,
	}
	hc := &config.Host{Name: "nas", Egress: config.Egress{Internet: true, Open: open}}
	if plat.Network == "" {
		plat.Network = "manade"
	}
	plat.Mounts = append(plat.Mounts, platform.Mount{Dev: "8:1", Root: "/tank/data", Point: filepath.Join(root, "data")})
	h := NewHost(cfg, hc, &plat)
	h.protected = slices.DeleteFunc(h.protected, func(p string) bool { return p == "/tmp" })
	return h
}

func profile() *config.Profile {
	return &config.Profile{
		Name:  "small",
		Image: "base", Command: []string{"/home/runner/run.sh"}, MilliCPUs: 2000, Memory: 4 << 30, PIDs: 4096, Capabilities: []string{"NET_ADMIN"},
	}
}

// The word for Docker's own capabilities is this program's: Docker takes their names.
func TestDockersOwnCapabilitiesGoByName(t *testing.T) {
	h, _ := testHost(t, false, Platform{})
	p := profile()
	p.Capabilities = []string{"docker-default", "NET_ADMIN", "CHOWN"}
	req, err := h.Runner(p, runner())
	if err != nil {
		t.Fatal(err)
	}
	want := []string{"AUDIT_WRITE", "CHOWN", "DAC_OVERRIDE", "FOWNER", "FSETID", "KILL", "MKNOD", "NET_ADMIN", "NET_BIND_SERVICE", "NET_RAW", "SETFCAP", "SETGID", "SETPCAP", "SETUID", "SYS_CHROOT"}
	if got := req.HostConfig.CapAdd; !slices.Equal(got, want) {
		t.Errorf("Docker is asked for %q, want %q", got, want)
	}
}

func runner() *Runner {
	return &Runner{
		Scope: "acme/app", Name: "manade-small-0123456789ab", ImageID: "sha256:abc", ID: 42,
		Env: []string{"AGENT_TOKEN=start-secret", "AGENT_MODE=a=b"}, Diagnostics: "/opt/agent/diag",
	}
}

func TestRunnerQuota(t *testing.T) {
	t.Run("a quota host sets a CFS quota", func(t *testing.T) {
		h, _ := testHost(t, false, Platform{PIDs: true, Swap: true})
		req, err := h.Runner(profile(), runner())
		if err != nil {
			t.Fatal(err)
		}
		hc := req.HostConfig
		if hc.NanoCPUs != 2_000_000_000 || hc.Memory != 4<<30 || hc.MemorySwap != 4<<30 || hc.PidsLimit == nil || *hc.PidsLimit != 4096 {
			t.Errorf("limits = %+v", hc)
		}
	})
	t.Run("a kernel without pids or swap accounting gets no pids limit and unlimited swap", func(t *testing.T) {
		h, _ := testHost(t, false, Platform{})
		req, err := h.Runner(profile(), runner())
		if err != nil {
			t.Fatal(err)
		}
		if hc := req.HostConfig; hc.PidsLimit != nil || hc.MemorySwap != -1 || hc.Memory != 4<<30 {
			t.Errorf("limits = %+v, want no pids limit, the memory limit and MemorySwap -1", hc)
		}
	})
}

func TestCheck(t *testing.T) {
	cases := map[string]struct {
		edit func(*config.Profile)
		want string
		plat Platform
	}{
		"disk off XFS pquota":     {edit: func(p *config.Profile) { p.Disk = 10 << 30 }, want: "XFS"},
		"swap without accounting": {edit: func(p *config.Profile) { p.Swap = 1 << 30 }, want: "swap"},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			h, _ := testHost(t, false, tc.plat)
			p := profile()
			tc.edit(p)
			err := h.Check(p)
			if !errors.Is(err, errUnenforceable) || !strings.Contains(err.Error(), tc.want) || !strings.Contains(err.Error(), "profile small on host nas") {
				t.Errorf("Check = %v, want %q naming the profile and host", err, tc.want)
			}
		})
	}
	t.Run("what the host enforces passes", func(t *testing.T) {
		h, _ := testHost(t, false, Platform{Disk: true, Swap: true})
		p := profile()
		p.Disk, p.Swap = 10<<30, 1<<30
		if err := h.Check(p); err != nil {
			t.Errorf("Check = %v", err)
		}
		req, err := h.Runner(p, &Runner{ImageID: "sha256:abc"})
		if err != nil || req.HostConfig.StorageOpt["size"] != "10737418240" || req.HostConfig.MemorySwap != 5<<30 {
			t.Errorf("Runner = %+v, %v", req, err)
		}
	})
}

func TestRunnerRequest(t *testing.T) {
	h, _ := testHost(t, false, Platform{SocketGID: 991})
	p := profile()
	p.Tmpfs = []config.Tmpfs{{Path: "/scratch", Size: 1 << 30}}
	req, err := h.Runner(p, runner())
	if err != nil {
		t.Fatal(err)
	}
	want := map[string]string{
		LabelScope: "acme/app", LabelProfile: "small", LabelRunner: "manade-small-0123456789ab", LabelRunnerID: "42",
		"manade.agent-diagnostics": "/opt/agent/diag",
	}
	for k, v := range want {
		if req.Labels[k] != v {
			t.Errorf("label %s = %q, want %q", k, req.Labels[k], v)
		}
	}
	hc := req.HostConfig
	if req.Image != "sha256:abc" || !slices.Equal(req.Env, []string{"AGENT_TOKEN=start-secret", "AGENT_MODE=a=b"}) || !slices.Equal(req.Entrypoint, p.Command) {
		t.Errorf("request = %+v", req)
	}
	if hc.NetworkMode != "manade" || !slices.Equal(hc.CapDrop, []string{"ALL"}) || !slices.Equal(hc.CapAdd, []string{"NET_ADMIN"}) ||
		!slices.Equal(hc.SecurityOpt, []string{"no-new-privileges:true"}) || hc.Tmpfs["/scratch"] != "size=1073741824,exec" || hc.Privileged {
		t.Errorf("host config = %+v", hc)
	}
	t.Run("host-socket gets its host's daemon socket and group", func(t *testing.T) {
		h, _ := testHost(t, true, Platform{SocketGID: 991})
		p := profile()
		p.DockerSocket = true
		req, err := h.Runner(p, runner())
		if err != nil {
			t.Fatal(err)
		}
		if !slices.Contains(req.HostConfig.Mounts, docker.Mount{Type: "bind", Source: "/run/docker.sock", Target: "/var/run/docker.sock"}) ||
			!slices.Equal(req.HostConfig.GroupAdd, []string{"991"}) {
			t.Errorf("mounts %+v groups %v", req.HostConfig.Mounts, req.HostConfig.GroupAdd)
		}
	})
}

func TestRunnerDockerVolume(t *testing.T) {
	h, _ := testHost(t, true, Platform{})
	dk := profile()
	dk.Image = config.ShippedDocker
	t.Run("the docker image gets its volume at /var/lib/docker", func(t *testing.T) {
		r := runner()
		r.DockerVolume = "vol1"
		req, err := h.Runner(dk, r)
		if err != nil {
			t.Fatal(err)
		}
		if !slices.Contains(req.HostConfig.Mounts, docker.Mount{Type: "volume", Source: "vol1", Target: "/var/lib/docker"}) {
			t.Errorf("mounts = %+v", req.HostConfig.Mounts)
		}
	})
	t.Run("the docker image without a volume is refused", func(t *testing.T) {
		if _, err := h.Runner(dk, runner()); err == nil {
			t.Error("a docker-image runner was built without its volume")
		}
	})
	t.Run("a volume for another image is refused", func(t *testing.T) {
		r := runner()
		r.DockerVolume = "vol1"
		if _, err := h.Runner(profile(), r); err == nil {
			t.Error("a base runner was given a /var/lib/docker volume")
		}
	})
}

func TestRunnerMounts(t *testing.T) {
	bind := func(src string) *config.Profile {
		p := profile()
		p.Mounts = []config.Mount{{Source: src, Target: "/cache"}, {Source: "named", Target: "/named"}}
		return p
	}
	t.Run("a source under a mount is accepted and passed resolved", func(t *testing.T) {
		h, root := testHost(t, false, Platform{})
		real := filepath.Join(root, "data", "cache")
		if err := os.Mkdir(real, 0o755); err != nil {
			t.Fatal(err)
		}
		link := filepath.Join(root, "data", "link")
		if err := os.Symlink(real, link); err != nil {
			t.Fatal(err)
		}
		req, err := h.Runner(bind(link), runner())
		if err != nil {
			t.Fatal(err)
		}
		want := []docker.Mount{{Type: "bind", Source: real, Target: "/cache"}, {Type: "volume", Source: "named", Target: "/named"}}
		if !slices.Equal(req.HostConfig.Mounts, want) {
			t.Errorf("mounts = %+v, want %+v", req.HostConfig.Mounts, want)
		}
	})
	refused := map[string]func(root string) string{
		"a source on the image's own filesystem": func(string) string { return "/usr/local/bin" },
		"/etc/resolv.conf":                       func(string) string { return "/etc/resolv.conf" },
		"the config directory":                   func(root string) string { return filepath.Join(root, "config") },
		"an ancestor of the credentials":         func(root string) string { return root },
		"a missing source":                       func(root string) string { return filepath.Join(root, "data", "absent") },
	}
	for name, src := range refused {
		t.Run(name+" is refused", func(t *testing.T) {
			h, root := testHost(t, false, Platform{})
			_, err := h.Runner(bind(src(root)), runner())
			if !errors.Is(err, errMountRefused) || !strings.Contains(err.Error(), "profile small") {
				t.Errorf("Runner = %v, want the mount refused naming the profile", err)
			}
		})
	}
	t.Run("/tmp is refused on every host", func(t *testing.T) {
		cfg := &config.Config{}
		h := NewHost(cfg, &config.Host{Name: "nas"}, &Platform{Mounts: []platform.Mount{{Dev: "8:1", Root: "/", Point: "/"}}})
		if _, err := h.Runner(bind("/tmp"), runner()); !errors.Is(err, errMountRefused) || !strings.Contains(err.Error(), "reaches a path host nas protects") || strings.Contains(err.Error(), "/tmp") {
			t.Errorf("Runner = %v", err)
		}
	})
	t.Run("a source swapped for a link to a protected path refuses the next create", func(t *testing.T) {
		h, root := testHost(t, false, Platform{})
		src := filepath.Join(root, "data", "cache")
		if err := os.Mkdir(src, 0o755); err != nil {
			t.Fatal(err)
		}
		if _, err := h.Runner(bind(src), runner()); err != nil {
			t.Fatalf("first create: %v", err)
		}
		if err := os.Remove(src); err != nil {
			t.Fatal(err)
		}
		if err := os.Symlink(filepath.Join(root, "secrets"), src); err != nil {
			t.Fatal(err)
		}
		if _, err := h.Runner(bind(src), runner()); !errors.Is(err, errMountRefused) || !strings.Contains(err.Error(), "reaches a path host nas protects") || strings.Contains(err.Error(), root) {
			t.Errorf("second create = %v, want the link refused, naming no path", err)
		}
	})
	t.Run("inside a mount that holds a protected path", func(t *testing.T) {
		h, root := testHost(t, false, Platform{})
		h.plat.Mounts = append(h.plat.Mounts, platform.Mount{Dev: "8:1", Root: "/tank", Point: root})
		link := filepath.Join(root, "data", "to-secrets")
		if err := os.Symlink(filepath.Join(root, "secrets"), link); err != nil {
			t.Fatal(err)
		}
		for name, src := range map[string]string{"an ancestor of the credentials": root, "a link to the credentials": link} {
			if _, err := h.Runner(bind(src), runner()); !errors.Is(err, errMountRefused) || !strings.Contains(err.Error(), "reaches a path host nas protects") || strings.Contains(err.Error(), root) {
				t.Errorf("%s: Runner = %v, want it refused as protected", name, err)
			}
		}
	})
	t.Run("a credentials file that comes to lie under a source refuses the next create", func(t *testing.T) {
		h, root := testHost(t, false, Platform{})
		h.protected = []string{filepath.Join(root, "auth.json")}
		src := filepath.Join(root, "data")
		if _, err := h.Runner(bind(src), runner()); err != nil {
			t.Fatalf("before the file is there: %v", err)
		}
		if err := os.WriteFile(filepath.Join(src, "auth.json"), []byte("{}"), 0o600); err != nil {
			t.Fatal(err)
		}
		if err := os.Symlink(filepath.Join(src, "auth.json"), h.protected[0]); err != nil {
			t.Fatal(err)
		}
		if _, err := h.Runner(bind(src), runner()); !errors.Is(err, errMountRefused) || !strings.Contains(err.Error(), "reaches a path host nas protects") {
			t.Errorf("Runner = %v, want the source refused once the file links into it", err)
		}
	})
	t.Run("a credentials link whose file is still to come", func(t *testing.T) {
		h, root := testHost(t, false, Platform{})
		src := filepath.Join(root, "data")
		for name, target := range map[string]string{"absolute": filepath.Join(src, "keys", "auth.json"), "by a parent": "../" + filepath.Base(root) + "/data/auth.json"} {
			h.protected = []string{filepath.Join(root, name)}
			if err := os.Symlink(target, h.protected[0]); err != nil {
				t.Fatal(err)
			}
			if _, err := h.Runner(bind(src), runner()); !errors.Is(err, errMountRefused) || !strings.Contains(err.Error(), "reaches a path host nas protects") {
				t.Errorf("%s: Runner = %v, want the source refused before the file is there", name, err)
			}
		}
	})
	t.Run("a mount below a protected folder", func(t *testing.T) {
		h, root := testHost(t, false, Platform{Mounts: []platform.Mount{
			{Dev: "8:9", Root: "/", Point: "/var/lib/docker"},
			{Dev: "8:1", Root: "/tank/data/state", Point: "/var/lib/docker/manade"},
		}})
		if _, err := h.Runner(bind(filepath.Join(root, "data")), runner()); !errors.Is(err, errMountRefused) || !strings.Contains(err.Error(), "reaches a path host nas protects") {
			t.Errorf("Runner = %v, want the source of the state refused", err)
		}
	})
	t.Run("the same files through another mount", func(t *testing.T) {
		// data shows /tank/data of 8:1, sub a mount of its own below it.
		for name, tc := range map[string]struct {
			secret platform.Mount
			refuse bool
		}{
			"the file inside the source":           {platform.Mount{Dev: "8:1", Root: "/tank/data/keys/auth.json"}, true},
			"the source inside the folder":         {platform.Mount{Dev: "8:1", Root: "/tank"}, true},
			"the file inside a mount below":        {platform.Mount{Dev: "8:2", Root: "/pool/keys/auth.json"}, true},
			"a sibling of the source":              {platform.Mount{Dev: "8:1", Root: "/tank/data2/auth.json"}, false},
			"the same path on another filesystem":  {platform.Mount{Dev: "8:3", Root: "/tank/data/keys/auth.json"}, false},
			"beside what the mount below it shows": {platform.Mount{Dev: "8:2", Root: "/pool2/auth.json"}, false},
		} {
			t.Run(name, func(t *testing.T) {
				tc.secret.Point = "/run/secrets/registry"
				h, root := testHost(t, false, Platform{Mounts: []platform.Mount{tc.secret}})
				h.protected = []string{tc.secret.Point}
				src := filepath.Join(root, "data")
				h.plat.Mounts = append(h.plat.Mounts, platform.Mount{Dev: "8:2", Root: "/pool", Point: filepath.Join(src, "sub")})
				_, err := h.Runner(bind(src), runner())
				if refused := errors.Is(err, errMountRefused); refused != tc.refuse || !refused && err != nil {
					t.Errorf("Runner = %v, want refused %v", err, tc.refuse)
				}
			})
		}
	})
	t.Run("an open host binds a source as written", func(t *testing.T) {
		h, _ := testHost(t, true, Platform{})
		req, err := h.Runner(bind("/usr/local/bin"), runner())
		if err != nil || req.HostConfig.Mounts[0].Source != "/usr/local/bin" {
			t.Errorf("Runner = %+v, %v", req, err)
		}
	})
}

func TestRunnerMountNesting(t *testing.T) {
	// serve builds host nas in root serving profiles small (binding src
	// read-only, or writable) and big (binding other, writable when
	// otherWritable), and answers it with small.
	serve := func(root, src string, writable bool, other string, otherWritable bool) (*Host, *config.Profile) {
		small := profile()
		small.Hosts = []string{"nas"}
		small.Mounts = []config.Mount{{Source: src, Target: "/cache", ReadOnly: !writable}}
		big := profile()
		big.Name, big.Hosts = "big", []string{"nas"}
		big.Mounts = []config.Mount{{Source: other, Target: "/work", ReadOnly: !otherWritable}}
		return hostAt(root, false, Platform{}, *small, *big), small
	}
	mkdirs := func(t *testing.T, dirs ...string) {
		t.Helper()
		for _, d := range dirs {
			if err := os.MkdirAll(d, 0o755); err != nil {
				t.Fatal(err)
			}
		}
	}
	// linkInto makes root/data/link to root/data/work/x and
	// root/data/elsewhere, and answers work and x.
	linkInto := func(t *testing.T, root string) (work, x, link string) {
		t.Helper()
		work = filepath.Join(root, "data", "work")
		x = filepath.Join(work, "x")
		mkdirs(t, x, filepath.Join(root, "data", "elsewhere"))
		link = filepath.Join(root, "data", "link")
		if err := os.Symlink(x, link); err != nil {
			t.Fatal(err)
		}
		return work, x, link
	}
	// swap is a job on work replacing x with a link out of its mount.
	swap := func(t *testing.T, root, x string) {
		t.Helper()
		if err := os.Remove(x); err != nil {
			t.Fatal(err)
		}
		if err := os.Symlink(filepath.Join(root, "data", "elsewhere"), x); err != nil {
			t.Fatal(err)
		}
	}
	t.Run("a link into another profile's writable source is refused, after a swap too", func(t *testing.T) {
		_, root := testHost(t, false, Platform{})
		work, x, link := linkInto(t, root)
		h, small := serve(root, link, false, work, true)
		_, err := h.Runner(small, runner())
		if !errors.Is(err, errMountRefused) || !strings.Contains(err.Error(), "profile small") || !strings.Contains(err.Error(), "profile big's jobs may write") {
			t.Fatalf("Runner = %v, want the source refused naming both profiles", err)
		}
		swap(t, root, x)
		if _, err := h.Runner(small, runner()); !errors.Is(err, errMountRefused) {
			t.Errorf("Runner after the swap = %v, want refused", err)
		}
	})
	t.Run("a link into another profile's writable source swapped before the host was built is refused", func(t *testing.T) {
		_, root := testHost(t, false, Platform{})
		work, x, link := linkInto(t, root)
		swap(t, root, x)
		h, small := serve(root, link, false, work, true)
		if _, err := h.Runner(small, runner()); !errors.Is(err, errMountRefused) || !strings.Contains(err.Error(), "profile big's jobs may write") {
			t.Errorf("Runner = %v, want refused", err)
		}
	})
	t.Run("a writable source another's link goes through is refused after a swap", func(t *testing.T) {
		_, root := testHost(t, false, Platform{})
		work, x, link := linkInto(t, root)
		h, small := serve(root, work, true, link, false)
		swap(t, root, x)
		_, err := h.Runner(small, runner())
		if !errors.Is(err, errMountRefused) || !strings.Contains(err.Error(), "writable to jobs and an ancestor of a source of profile big") || strings.Contains(err.Error(), x) {
			t.Errorf("Runner = %v, want refused for the link it holds", err)
		}
	})
	// dotLink makes work/x and other, and a link lk whose raw target goes
	// down through work/x and back up by "..", so only its lookups hold x.
	dotLink := func(t *testing.T, root string) (work, lk string) {
		t.Helper()
		work = filepath.Join(root, "data", "work")
		mkdirs(t, filepath.Join(work, "x"), filepath.Join(root, "data", "other"))
		lk = filepath.Join(root, "data", "lk")
		if err := os.Symlink(work+"/x/../../other", lk); err != nil {
			t.Fatal(err)
		}
		return work, lk
	}
	t.Run("a link going through another profile's writable source by .. is refused", func(t *testing.T) {
		_, root := testHost(t, false, Platform{})
		work, lk := dotLink(t, root)
		h, small := serve(root, lk, false, work, true)
		if _, err := h.Runner(small, runner()); !errors.Is(err, errMountRefused) || !strings.Contains(err.Error(), "profile big's jobs may write") {
			t.Errorf("Runner = %v, want refused for the entry it reads under work", err)
		}
	})
	t.Run("a writable source another's link goes through by .. is refused", func(t *testing.T) {
		_, root := testHost(t, false, Platform{})
		work, lk := dotLink(t, root)
		h, small := serve(root, work, true, lk, false)
		if _, err := h.Runner(small, runner()); !errors.Is(err, errMountRefused) || !strings.Contains(err.Error(), "writable to jobs and an ancestor of") {
			t.Errorf("Runner = %v, want refused for the entry the link reads under it", err)
		}
	})
	t.Run("a writable link to an ancestor of another source is refused", func(t *testing.T) {
		_, root := testHost(t, false, Platform{})
		parent := filepath.Join(root, "data", "parent")
		mkdirs(t, filepath.Join(parent, "child"))
		link := filepath.Join(root, "data", "up")
		if err := os.Symlink(parent, link); err != nil {
			t.Fatal(err)
		}
		h, small := serve(root, link, true, filepath.Join(parent, "child"), false)
		_, err := h.Runner(small, runner())
		if !errors.Is(err, errMountRefused) || !strings.Contains(err.Error(), "writable to jobs and an ancestor of") || !strings.Contains(err.Error(), "profile big") {
			t.Errorf("Runner = %v, want the source refused naming both profiles", err)
		}
	})
	t.Run("siblings reached through one link pass", func(t *testing.T) {
		_, root := testHost(t, false, Platform{})
		x := filepath.Join(root, "data", "x")
		mkdirs(t, filepath.Join(x, "b"), filepath.Join(x, "c"))
		via := filepath.Join(root, "data", "via")
		if err := os.Symlink(x, via); err != nil {
			t.Fatal(err)
		}
		h, small := serve(root, filepath.Join(via, "b"), true, filepath.Join(via, "c"), false)
		if _, err := h.Runner(small, runner()); err != nil {
			t.Errorf("Runner = %v, want a writable via/b and a via/c apart", err)
		}
	})
	t.Run("sources apart, equal, or nested read-only pass", func(t *testing.T) {
		_, root := testHost(t, false, Platform{})
		a, b := filepath.Join(root, "data", "a"), filepath.Join(root, "data", "b")
		mkdirs(t, filepath.Join(a, "sub"), b)
		for name, tc := range map[string]struct {
			src, other    string
			writable, own bool
		}{
			"apart, both writable":  {src: a, other: b, writable: true, own: true},
			"equal, both writable":  {src: a, other: a, writable: true, own: true},
			"nested, both readonly": {src: filepath.Join(a, "sub"), other: a},
		} {
			h, small := serve(root, tc.src, tc.writable, tc.other, tc.own)
			if _, err := h.Runner(small, runner()); err != nil {
				t.Errorf("%s: Runner = %v", name, err)
			}
		}
	})
}

func TestResolve(t *testing.T) {
	root := t.TempDir()
	real := filepath.Join(root, "real")
	if err := os.MkdirAll(filepath.Join(real, "sub"), 0o755); err != nil {
		t.Fatal(err)
	}
	for link, to := range map[string]string{"abs": real, "rel": "real", "chain": "rel/sub", "loop": "loop", "file": "f"} {
		if err := os.Symlink(to, filepath.Join(root, link)); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.WriteFile(filepath.Join(root, "f"), nil, 0o644); err != nil {
		t.Fatal(err)
	}
	for _, src := range []string{"abs", "rel", "chain", "abs/sub/../sub", "real/./sub"} {
		t.Run(src, func(t *testing.T) {
			p := filepath.Join(root, src)
			if strings.Contains(src, "..") {
				p = root + "/" + src
			}
			want, err := filepath.EvalSymlinks(p)
			if err != nil {
				t.Fatal(err)
			}
			w, err := resolve(p)
			if err != nil || w.final != want || !slices.Contains(w.forms, want) || w.forms[0] != p {
				t.Errorf("resolve = %+v, %v, want final %s as EvalSymlinks", w, err, want)
			}
		})
	}
	t.Run("a chain's forms are its spellings and its lookups hold each link", func(t *testing.T) {
		w, err := resolve(filepath.Join(root, "chain"))
		if err != nil {
			t.Fatal(err)
		}
		want := []string{filepath.Join(root, "chain"), filepath.Join(root, "rel/sub"), filepath.Join(root, "real/sub")}
		if !slices.Equal(w.forms, want) {
			t.Errorf("forms = %v, want %v", w.forms, want)
		}
		for _, l := range []string{filepath.Join(root, "chain"), filepath.Join(root, "rel"), filepath.Join(root, "real"), filepath.Join(root, "real/sub")} {
			if !slices.Contains(w.lookups, l) {
				t.Errorf("lookups %v lack %s", w.lookups, l)
			}
		}
	})
	t.Run("a link inside the path is no form of it", func(t *testing.T) {
		w, err := resolve(filepath.Join(root, "abs", "sub"))
		if err != nil {
			t.Fatal(err)
		}
		if slices.Contains(w.forms, filepath.Join(root, "abs")) {
			t.Errorf("forms = %v hold the link abs, an ancestor", w.forms)
		}
	})
	t.Run("a link through .. after a link records no lexically cleaned form", func(t *testing.T) {
		dir := t.TempDir()
		far := filepath.Join(dir, "far", "away")
		if err := os.MkdirAll(far, 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.Mkdir(filepath.Join(dir, "far", "z"), 0o755); err != nil {
			t.Fatal(err)
		}
		data := filepath.Join(dir, "data")
		if err := os.Mkdir(data, 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.Symlink(far, filepath.Join(data, "l2")); err != nil {
			t.Fatal(err)
		}
		if err := os.Symlink("l2/../z", filepath.Join(data, "src")); err != nil {
			t.Fatal(err)
		}
		w, err := resolve(filepath.Join(data, "src"))
		if err != nil {
			t.Fatal(err)
		}
		if want := filepath.Join(dir, "far", "z"); w.final != want {
			t.Errorf("final = %s, want %s", w.final, want)
		}
		if slices.Contains(w.forms, filepath.Join(data, "z")) {
			t.Errorf("forms = %v hold %s, a path the walk never went through", w.forms, filepath.Join(data, "z"))
		}
	})
	// A file followed by .. fails as EvalSymlinks does, though the kernel
	// is never asked to look under it.
	for src, want := range map[string]error{"loop": errTooManyLinks, "file/x": syscall.ENOTDIR, "f/..": syscall.ENOTDIR, "absent": fs.ErrNotExist} {
		t.Run(src+" fails", func(t *testing.T) {
			if _, err := resolve(root + "/" + src); !errors.Is(err, want) {
				t.Errorf("resolve = %v, want %v", err, want)
			}
		})
	}
}

func TestNewHostProtects(t *testing.T) {
	root := t.TempDir()
	real := filepath.Join(root, "real-auth.json")
	if err := os.WriteFile(real, []byte("{}"), 0o600); err != nil {
		t.Fatal(err)
	}
	link := filepath.Join(root, "auth.json")
	if err := os.Symlink(real, link); err != nil {
		t.Fatal(err)
	}
	sock := filepath.Join(root, "cp", "hosts.sock")
	cfg := &config.Config{Self: &config.Self{Name: "nas", RegistryAuth: config.RegistryAuth{File: link}, ControlPlane: config.ControlPlaneAddr{Socket: sock}}}
	h := NewHost(cfg, &config.Host{Name: "nas"}, &Platform{})
	for _, want := range []string{link, real, sock, "/run/docker.sock", "/var/lib/docker", "/run/manade", "/tmp", "/proc", "/sys", "/dev"} {
		if !h.reachesProtected(&walk{final: want, forms: []string{want}}) {
			t.Errorf("%s is not protected", want)
		}
	}
}

// A runner's container is made under its own cgroup parent, named after
// the runner, which outlives the container so its usage can be read after
// it exits; the Engine API names the field CgroupParent.
func TestRunnerHasItsOwnCgroup(t *testing.T) {
	h, _ := testHost(t, false, Platform{})
	req, err := h.Runner(profile(), runner())
	if err != nil {
		t.Fatal(err)
	}
	b, err := json.Marshal(req.HostConfig)
	if err != nil {
		t.Fatal(err)
	}
	if want := `"CgroupParent":"/manade-runners/manade-small-0123456789ab"`; !strings.Contains(string(b), want) {
		t.Errorf("host config = %s, want %s", b, want)
	}
	if hc := h.Probe(&Probe{Run: "run-1", ImageID: "sha256:probe"}).HostConfig; hc.CgroupParent != "" {
		t.Errorf("a probe's cgroup parent = %q, want the daemon's default", hc.CgroupParent)
	}
}

func TestProbe(t *testing.T) {
	h, _ := testHost(t, false, Platform{PIDs: true, Swap: true})
	probe := h.Probe(&Probe{Run: "run-1", ImageID: "sha256:probe", Command: []string{"/manade", "probe"}, Stdin: true})
	hc := probe.HostConfig
	if probe.Image != "sha256:probe" || probe.User != "65534:65534" || probe.Labels[LabelProbe] != "run-1" || !probe.OpenStdin || !probe.StdinOnce || !probe.AttachStdin || !probe.AttachStdout {
		t.Errorf("probe = %+v", probe)
	}
	if hc.Memory != 32<<20 || hc.MemorySwap != 32<<20 || hc.NetworkMode != "manade" || len(hc.Mounts) != 0 || len(hc.CapAdd) != 0 || len(hc.CapDrop) != 0 || hc.Privileged || hc.PidsLimit == nil {
		t.Errorf("probe host config = %+v, want a job's shape with Docker's default capabilities", hc)
	}
	listener := h.Probe(&Probe{Run: "run-1", ImageID: "sha256:probe", Command: []string{"/manade", "probe", "listen"}})
	if listener.OpenStdin || listener.StdinOnce || listener.AttachStdin || listener.Labels[LabelProbe] != "run-1" {
		t.Errorf("listener = %+v", listener)
	}
	t.Run("a kernel without swap accounting gets unlimited swap", func(t *testing.T) {
		h, _ := testHost(t, false, Platform{})
		hc := h.Probe(&Probe{Run: "run-2", ImageID: "sha256:probe"}).HostConfig
		if hc.Memory != 32<<20 || hc.MemorySwap != -1 {
			t.Errorf("probe memory = %d, swap = %d, want 32 MiB and -1", hc.Memory, hc.MemorySwap)
		}
	})
}

func TestImageCheck(t *testing.T) {
	const id = "sha256:b3492d593e717af76e71e25dff4bb82d4fb35be4269f377cc2f4f40bd29b7c73"
	req := ImageCheck(id)
	if req.Image != id || req.Labels[LabelImageCheck] != id {
		t.Errorf("image, labels = %q, %v; want the checked ID and its label", req.Image, req.Labels)
	}
	if req.HostConfig.NetworkMode != "none" {
		t.Errorf("NetworkMode = %q, want none", req.HostConfig.NetworkMode)
	}
	if len(req.Entrypoint) != 1 || req.Env != nil || req.User != "" || req.HostConfig.Mounts != nil {
		t.Errorf("request = %+v; want one fixed entrypoint and nothing else", req)
	}
}
