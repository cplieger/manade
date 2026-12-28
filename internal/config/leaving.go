package config

import (
	"slices"

	"github.com/cplieger/go/errcode"
)

// codeRepositoryLeaving is a field that gives the jobs of a profile more, while a
// repository leaves it whose last jobs would get that too.
const codeRepositoryLeaving errcode.Code = "repository_leaving"

// WhileLeaving is what after, which takes the place of before, may not do: give the
// jobs of a profile of leaving more, or take away one of used, whose last jobs need
// its definition. leaving are the profiles a repository leaves, and used those a
// repository is served by or leaves.
func WhileLeaving(before, after *Settings, leaving, used []string) (bad errcode.FieldErrors) {
	refuse := func(path string, code errcode.Code) {
		if f := (errcode.Field{Path: path, Code: code}); !slices.Contains(bad, f) {
			bad = append(bad, f)
		}
	}
	for _, name := range used {
		_, had := before.Profiles[name]
		if _, has := after.Profiles[name]; had && !has {
			refuse(profilePath(name), codeProfileInUse)
		}
	}
	for _, name := range leaving {
		for _, path := range gives(before, after, name) {
			refuse(path, codeRepositoryLeaving)
		}
	}
	return bad
}

// gives answers the fields by which after gives the jobs of profile name more than
// before does.
func gives(before, after *Settings, name string) (paths []string) {
	was, ok := before.Profiles[name]
	now, still := after.Profiles[name]
	if !ok || !still {
		return nil
	}
	for _, host := range now.Hosts {
		h, had := before.Hosts[host]
		if !had || !slices.Contains(was.Hosts, host) {
			paths = append(paths, profilePath(name)+".hosts")
			continue
		}
		next := after.Hosts[host]
		if a, b := next.Egress.Posture(), h.Egress.Posture(); !a.NoWiderThan(&b) {
			paths = append(paths, HostPath(host)+".network.egress")
		}
	}
	for _, field := range now.beyond(&was.Container) {
		paths = append(paths, profilePath(name)+".container."+field)
	}
	return paths
}

// beyond names the fields by which a job of c has rights that one of b has not, in
// the order of the elevated-access table.
func (c *Container) beyond(b *Container) (fields []string) {
	for _, x := range []struct {
		name string
		more bool
	}{
		{"allow_privilege_escalation", c.AllowPrivilegeEscalation && !b.AllowPrivilegeEscalation},
		{"capabilities", !subset(c.Capabilities, b.Capabilities)},
		{"allow_root", c.AllowRoot && !b.AllowRoot},
		{"docker_socket", c.DockerSocket && !b.DockerSocket},
		{"privileged", c.Privileged && !b.Privileged},
		{"mounts", slices.ContainsFunc(c.Mounts, func(m Mount) bool {
			return !slices.ContainsFunc(b.Mounts, func(o Mount) bool { return o.Source == m.Source && (m.ReadOnly || !o.ReadOnly) })
		})},
	} {
		if x.more {
			fields = append(fields, x.name)
		}
	}
	return fields
}
