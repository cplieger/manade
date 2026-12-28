package config

import (
	"slices"
	"strings"
	"testing"
)

// mounting answers a change that has profile p mount each of sources, one with
// a colon and ro read-only.
func mounting(sources ...string) func(h *Host, p *Profile) {
	return func(_ *Host, p *Profile) { p.Mounts = mounts(sources...) }
}

func mounts(sources ...string) []Mount {
	out := make([]Mount, len(sources))
	for i, s := range sources {
		src, ro := strings.CutSuffix(s, ":ro")
		out[i] = Mount{Source: src, Target: "/m" + string(rune('a'+i)), ReadOnly: ro}
	}
	return out
}

func TestAHostsOwnFolders(t *testing.T) {
	t.Parallel()
	const refused = "p! profiles[p].container.mounts[0].source: protected_path"
	for _, own := range []string{
		"/run/docker.sock", "/var/run/docker.sock", "/run/docker", "/var/lib/docker", "/run/manade", "/tmp", "/proc", "/sys", "/dev",
	} {
		for _, source := range []string{own, own + "/x", own[:strings.LastIndex(own, "/")+1]} {
			if source = strings.TrimSuffix(source, "/"); source == "" {
				source = "/"
			}
			checkFindings(t, Check(changed(mounting(source+":ro")), nil), refused)
		}
	}
	runRules(t, map[string]ruleCase{
		"names that only begin alike": {mounting("/var/lib/docker2", "/devices", "/tmpfiles", "/configs"), ""},
		"a volume":                    {mounting("docker"), ""},
		"a target is not the host's":  {func(_ *Host, p *Profile) { p.Mounts = []Mount{{Source: "/srv/cache", Target: "/var/lib/docker"}} }, ""},
		"another's own file":          {mounting("/registry/auth.json"), ""},
	})
}

func TestWritableFoldersAboveOthers(t *testing.T) {
	t.Parallel()
	const above = "p! profiles[p].container.mounts[0].source: writable_above"
	two := func(hostsOfQ, ofP, ofQ []string) *Settings {
		s := changed(mounting(ofP...))
		s.Hosts["g"] = s.Hosts["h"]
		q := s.Profiles["p"]
		q.Hosts, q.Mounts = hostsOfQ, mounts(ofQ...)
		s.Profiles["q"] = q
		return s
	}
	h, g := []string{"h"}, []string{"g"}
	for name, tc := range map[string]struct {
		s    *Settings
		want string
	}{
		"in one profile":      {changed(mounting("/srv/data", "/srv/data/a:ro")), above},
		"in two":              {two(h, []string{"/srv"}, []string{"/srv/data:ro"}), above},
		"on another host":     {two(g, []string{"/srv"}, []string{"/srv/data"}), ""},
		"only for reading":    {two(h, []string{"/srv:ro"}, []string{"/srv/data"}), ""},
		"the same folder":     {two(h, []string{"/srv/data"}, []string{"/srv/data"}), ""},
		"a name begins alike": {two(h, []string{"/srv/data"}, []string{"/srv/database"}), ""},
		"on an open host": {changed(func(h *Host, p *Profile) {
			h.Egress = Egress{Open: true, Internet: true}
			p.Mounts = mounts("/srv", "/srv/data")
		}), ""},
		"on two hosts, told once": {func() *Settings {
			s := two(g, nil, nil)
			p := s.Profiles["p"]
			p.Hosts, p.Mounts = []string{"h", "g"}, mounts("/srv", "/srv/data")
			s.Profiles["p"] = p
			return s
		}(), above},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			checkFindings(t, Check(tc.s, nil), tc.want)
		})
	}
}

func TestBindSources(t *testing.T) {
	t.Parallel()
	of := func(name string, hosts []string, m ...Mount) Profile {
		return Profile{Name: name, Hosts: hosts, Mounts: m}
	}
	a, b := Mount{Source: "/srv/a", Target: "/a", ReadOnly: true}, Mount{Source: "/srv/b", Target: "/b"}
	cfg := &Config{Profiles: []Profile{
		of("p", []string{"h"}, Mount{Source: "cache", Target: "/c"}, a, b), of("q", []string{"g"}, a), of("r", []string{"g", "h"}, b),
	}}
	want := []BindSource{{Profile: "p", Index: 1, Mount: a}, {Profile: "p", Index: 2, Mount: b}, {Profile: "r", Index: 0, Mount: b}}
	if got := cfg.BindSources("h"); !slices.Equal(got, want) {
		t.Errorf("BindSources(h) = %+v, want %+v", got, want)
	}
	if got := cfg.BindSources("none"); len(got) != 0 {
		t.Errorf("BindSources(none) = %+v, want none", got)
	}
}
