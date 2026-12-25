package config

import (
	"slices"
	"strings"
	"testing"

	"github.com/cplieger/go/errcode"
)

const (
	holdsSource = "is writable to jobs and holds another bind source on a host whose egress is not open; mount it read-only, or mount the sources apart"
	underSource = "lies under a bind source jobs may write on a host whose egress is not open; mount each source above it read-only, or mount it apart"
)

// The protected paths of a host that is not open, checked on the host itself
// with MANADE_REGISTRY_AUTH_FILE /registry/auth.json.
var protectedPaths = []string{
	"/run/docker.sock", "/var/run/docker.sock", "/run/docker", "/var/lib/docker",
	"/run/manade", "/registry/auth.json", "/tmp", "/proc", "/sys", "/dev",
}

func mountDoc(lines, mounts string) string {
	return oneHost(lines, ", mounts: ["+mounts+"]")
}

// onHost is host h's own environment: its credentials file, on a machine
// that lets its section open its egress.
func onHost() *Self {
	return &Self{Name: "h", RegistryAuth: RegistryAuth{File: "/registry/auth.json"}, Ceiling: Ceiling{Open: true}}
}

// mountSection is host h's section, holding lines, with one profile p
// holding mounts.
func mountSection(lines, mounts string) []byte {
	host := "  h: {}\n"
	if lines != "" {
		host = "  h:\n" + lines
	}
	return doc("hosts:\n" + host + "profiles:\n  p: {mounts: [" + mounts + "]}\n")
}

func TestProtectedPaths(t *testing.T) {
	t.Parallel()
	for _, prot := range protectedPaths {
		parent := prot[:strings.LastIndex(prot, "/")]
		if parent == "" {
			parent = "/"
		}
		for _, tc := range []struct{ name, source string }{
			{"equal", prot},
			{"under", prot + "/x"},
			{"ancestor", parent},
		} {
			t.Run(strings.ReplaceAll(prot, "/", "_")+"_"+tc.name, func(t *testing.T) {
				t.Parallel()
				mount := "{bind: " + tc.source + ", target: /m, read_only: true}"
				_, err := sectionFixture(onHost(), mountSection("", mount))
				wantErr(t, err, `profiles[p].mounts[0].bind: reaches `, `which this host protects; mount another path, or give the profile an open host`)
			})
		}
	}
}

func TestProtectedSocket(t *testing.T) {
	t.Parallel()
	self := func() *Self {
		return &Self{Name: "h", ControlPlane: ControlPlaneAddr{Socket: "/srv/cp/hosts.sock"}}
	}
	for name, source := range map[string]string{"socket": "/srv/cp/hosts.sock", "itsDirectory": "/srv/cp", "anAncestor": "/srv"} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			_, err := sectionFixture(self(), mountSection("", "{bind: "+source+", target: /m, read_only: true}"))
			wantErr(t, err, "profiles[p].mounts[0].bind: reaches MANADE_CONTROL_PLANE, which this host protects")
		})
	}
	t.Run("aSibling", func(t *testing.T) {
		t.Parallel()
		if _, err := sectionFixture(self(), mountSection("", "{bind: /srv/data, target: /m, read_only: true}")); err != nil {
			t.Errorf("a source beside the socket's directory = %v, want it accepted", err)
		}
	})
}

func TestProtectedPathsAccepted(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct{ name, lines, mounts string }{
		{"siblingPrefixes", "", "{bind: /var/lib/docker2, target: /a}, {bind: /devices, target: /b}, {bind: /tmpfiles, target: /c}, {bind: /configs, target: /d}"},
		{"siblingOfTheFile", "", "{bind: /registry/other, target: /a}"},
		{"volumeNamedLikeAPath", "", "{volume: docker, target: /var/lib/docker}"},
		{"targetIsNotChecked", "", "{bind: /srv/cache, target: /var/lib/docker}"},
		{"openHost", "    egress: {open: true}\n", "{bind: /var/run/docker.sock, target: /var/run/docker.sock}, {bind: /config, target: /c}"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			if _, err := sectionFixture(onHost(), mountSection(tc.lines, tc.mounts)); err != nil {
				t.Fatalf("err = %v", err)
			}
		})
	}
}

// A host checks its own credentials file; the control plane, which cannot
// see it, checks the fixed paths alone.
func TestProtectedOwnPaths(t *testing.T) {
	t.Parallel()
	t.Run("hostsOwn", func(t *testing.T) {
		t.Parallel()
		_, err := sectionFixture(onHost(), mountSection("", "{bind: /registry/auth.json, target: /a}"))
		wantErr(t, err, `profiles[p].mounts[0].bind: reaches MANADE_REGISTRY_AUTH_FILE`)
	})
	t.Run("elsewhereNoOwnPaths", func(t *testing.T) {
		t.Parallel()
		if err := buildDoc(&Config{}, mountDoc("", "{bind: /registry/auth.json, target: /a}, {bind: /tls, target: /c}")); err != nil {
			t.Fatalf("err = %v", err)
		}
	})
}

func TestMountNesting(t *testing.T) {
	t.Parallel()
	twoProfiles := func(hostsQ, mountsP, mountsQ string) string {
		return scopes + `hosts:
  h: {capacity: {cpus: 2, memory: 4GiB}}
  g: {capacity: {cpus: 2, memory: 4GiB}}
profiles:
  p: {hosts: [h], access: ['github:501'], mounts: [` + mountsP + `]}
  q: {hosts: [` + hostsQ + `], access: ['github:501'], mounts: [` + mountsQ + `]}
`
	}
	t.Run("oneProfile", func(t *testing.T) {
		t.Parallel()
		y := oneHost("", ", mounts: [{bind: /srv/data/a, target: /a, read_only: true}, {bind: /srv/data, target: /d}]")
		wantRefusals(t, buildDoc(&Config{}, y),
			fieldRefusal{"profiles[p].mounts[1].bind", errcode.FieldMalformed, holdsSource, nil},
			fieldRefusal{"profiles[p].mounts[0].bind", errcode.FieldMalformed, underSource, nil})
	})
	t.Run("twoProfiles", func(t *testing.T) {
		t.Parallel()
		y := twoProfiles("h", "{bind: /srv, target: /s}", "{bind: /srv/data, target: /d, read_only: true}")
		wantRefusals(t, buildDoc(&Config{}, y),
			fieldRefusal{"profiles[p].mounts[0].bind", errcode.FieldMalformed, holdsSource, nil},
			fieldRefusal{"profiles[q].mounts[0].bind", errcode.FieldMalformed, underSource, nil})
	})
	t.Run("underOneAndHoldingAnother", func(t *testing.T) {
		t.Parallel()
		y := oneHost("", ", mounts: [{bind: /srv, target: /s}, {bind: /srv/data, target: /d}, {bind: /srv/data/x, target: /x, read_only: true}]")
		wantRefusals(t, buildDoc(&Config{}, y),
			fieldRefusal{"profiles[p].mounts[0].bind", errcode.FieldMalformed, holdsSource, nil},
			fieldRefusal{"profiles[p].mounts[1].bind", errcode.FieldMalformed, underSource, nil},
			fieldRefusal{"profiles[p].mounts[2].bind", errcode.FieldMalformed, underSource, nil},
			fieldRefusal{"profiles[p].mounts[1].bind", errcode.FieldMalformed, holdsSource, nil})
	})
	t.Run("aSection", func(t *testing.T) {
		t.Parallel()
		_, err := sectionFixture(onHost(), mountSection("", "{bind: /srv, target: /s}, {bind: /srv/data, target: /d, read_only: true}"))
		wantRefusals(t, err,
			fieldRefusal{"profiles[p].mounts[0].bind", errcode.FieldMalformed, holdsSource, nil},
			fieldRefusal{"profiles[p].mounts[1].bind", errcode.FieldMalformed, underSource, nil})
	})
	t.Run("aSharedHostAtTwoPositions", func(t *testing.T) {
		t.Parallel()
		y := scopes + `hosts:
  h: {capacity: {cpus: 2, memory: 4GiB}}
  g: {capacity: {cpus: 2, memory: 4GiB}}
profiles:
  p: {hosts: [h, g], access: ['github:501'], mounts: [{bind: /srv, target: /s}]}
  q: {hosts: [g], access: ['github:501'], mounts: [{bind: /srv/data, target: /d, read_only: true}]}
`
		wantRefusals(t, buildDoc(&Config{}, y),
			fieldRefusal{"profiles[p].mounts[0].bind", errcode.FieldMalformed, holdsSource, nil},
			fieldRefusal{"profiles[q].mounts[0].bind", errcode.FieldMalformed, underSource, nil})
	})
	t.Run("twoOtherProfilesAtOneIndex", func(t *testing.T) {
		t.Parallel()
		y := scopes + `hosts:
  h: {capacity: {cpus: 2, memory: 4GiB}}
profiles:
  p: {hosts: [h], access: ['github:501'], mounts: [{bind: /srv, target: /s}]}
  q: {hosts: [h], access: ['github:501'], mounts: [{bind: /srv/q, target: /q, read_only: true}]}
  r: {hosts: [h], access: ['github:501'], mounts: [{bind: /srv/r, target: /r, read_only: true}]}
`
		wantRefusals(t, buildDoc(&Config{}, y),
			fieldRefusal{"profiles[p].mounts[0].bind", errcode.FieldMalformed, holdsSource, nil},
			fieldRefusal{"profiles[q].mounts[0].bind", errcode.FieldMalformed, underSource, nil},
			fieldRefusal{"profiles[r].mounts[0].bind", errcode.FieldMalformed, underSource, nil})
	})
	for _, tc := range []struct{ name, hostsQ, p, q string }{
		{"otherHost", "g", "{bind: /srv, target: /s}", "{bind: /srv/data, target: /d}"},
		{"readOnlyAncestor", "h", "{bind: /srv, target: /s, read_only: true}", "{bind: /srv/data, target: /d}"},
		{"equalWritable", "h", "{bind: /srv/data, target: /s}", "{bind: /srv/data, target: /d}"},
		{"siblingPrefix", "h", "{bind: /srv/data, target: /s}", "{bind: /srv/database, target: /d}"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			if err := buildDoc(&Config{}, twoProfiles(tc.hostsQ, tc.p, tc.q)); err != nil {
				t.Fatalf("err = %v", err)
			}
		})
	}
	t.Run("openHost", func(t *testing.T) {
		t.Parallel()
		doc := oneHost("    egress: {open: true}\n", ", mounts: [{bind: /srv, target: /s}, {bind: /srv/data, target: /d}]")
		if err := buildDoc(&Config{}, doc); err != nil {
			t.Fatalf("err = %v", err)
		}
	})
	t.Run("reportedOnceOnTwoHosts", func(t *testing.T) {
		t.Parallel()
		y := scopes + `hosts:
  h: {capacity: {cpus: 2, memory: 4GiB}}
  g: {capacity: {cpus: 2, memory: 4GiB}}
profiles:
  p: {hosts: [h, g], access: ['github:501'], mounts: [{bind: /srv, target: /s}, {bind: /srv/data, target: /d}]}
`
		wantRefusals(t, buildDoc(&Config{}, y),
			fieldRefusal{"profiles[p].mounts[0].bind", errcode.FieldMalformed, holdsSource, nil},
			fieldRefusal{"profiles[p].mounts[1].bind", errcode.FieldMalformed, underSource, nil})
	})
}

func TestBindSources(t *testing.T) {
	t.Parallel()
	cfg := &Config{Profiles: []Profile{
		{Name: "p", Hosts: []string{"h"}, Mounts: []Mount{
			{Source: "cache", Target: "/c"},
			{Source: "/srv/a", Target: "/a", Bind: true, ReadOnly: true},
			{Source: "/srv/b", Target: "/b", Bind: true},
		}},
		{Name: "q", Hosts: []string{"g"}, Mounts: []Mount{{Source: "/srv/q", Target: "/q", Bind: true}}},
		{Name: "r", Hosts: []string{"g", "h"}, Mounts: []Mount{{Source: "/srv/r", Target: "/r", Bind: true}}},
	}}
	want := []BindSource{
		{Profile: "p", Index: 1, Mount: Mount{Source: "/srv/a", Target: "/a", Bind: true, ReadOnly: true}},
		{Profile: "p", Index: 2, Mount: Mount{Source: "/srv/b", Target: "/b", Bind: true}},
		{Profile: "r", Index: 0, Mount: Mount{Source: "/srv/r", Target: "/r", Bind: true}},
	}
	if got := cfg.BindSources("h"); !slices.Equal(got, want) {
		t.Errorf("BindSources(h) = %+v, want %+v", got, want)
	}
	if got := cfg.BindSources("none"); len(got) != 0 {
		t.Errorf("BindSources(none) = %+v, want none", got)
	}
}
