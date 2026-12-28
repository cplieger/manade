package config

import (
	"slices"

	"github.com/cplieger/go/pathinside"
)

// fixedProtected are the paths in every host's container that hand a job
// the host's daemon, its channel to the control plane, the domain list
// its next start trusts, the supervisor's temporary files or the kernel's
// interfaces.
var fixedProtected = []string{
	"/run/docker.sock", "/var/run/docker.sock", "/run/docker", "/var/lib/docker",
	"/run/manade", "/tmp", "/proc", "/sys", "/dev",
}

// Protected answers the paths in a host's container that no job on a host that
// is not open may reach. s is the host itself, nil on the control plane, which
// cannot know the ones its environment names: those that hold its secrets or
// lead to its control plane.
func (s *Self) Protected() []string {
	out := slices.Clone(fixedProtected)
	if s == nil {
		return out
	}
	for _, own := range []string{s.RegistryAuth.File, s.JoinTokenFile, s.ControlPlane.Socket} {
		if own != "" {
			out = append(out, own)
		}
	}
	return out
}

// bindSource is a folder of a host that profile mounts from the list at list.
type bindSource struct {
	profile, at, list, source string
	readOnly                  bool
}

// nesting refuses on pl a source jobs may write that is a strict ancestor of
// another one there, in one profile or two: a job could rename or replace the
// directory another runner binds. Equal sources pass, and so does a writable
// source under another, since a job cannot rename its own mount's root.
func (f *findings) nesting(pl *placement) {
	for _, a := range pl.binds {
		under := slices.IndexFunc(pl.binds, func(b bindSource) bool {
			return a.source != b.source && pathinside.Root(a.source).Contains(b.source)
		})
		if a.readOnly || under < 0 || slices.ContainsFunc(f.all, func(x Finding) bool { return x.Path == a.at && x.Code == codeWritableAbove }) {
			continue
		}
		b := pl.binds[under]
		f.stop(a.profile, a.at, codeWritableAbove, a.list, b.list, profilePath(a.profile)+".hosts", profilePath(b.profile)+".hosts", pl.at+".egress.open")
	}
}

// BindSource is folder mount Index of profile Profile.
type BindSource struct {
	Profile string
	Mount   Mount
	Index   int
}

// BindSources answers the folders of the host that the profiles it serves
// mount, in the config's profile and mount order.
func (c *Config) BindSources(host string) []BindSource {
	var out []BindSource
	for i := range c.Profiles {
		pr := &c.Profiles[i]
		if !slices.Contains(pr.Hosts, host) {
			continue
		}
		for k, m := range pr.Mounts {
			if m.Bind() {
				out = append(out, BindSource{Profile: pr.Name, Mount: m, Index: k})
			}
		}
	}
	return out
}
