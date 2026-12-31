package config

import (
	"maps"
	"slices"

	"github.com/cplieger/go/core/errcode"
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
			refuse(ProfilePath(name), codeProfileInUse)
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
	for _, host := range slices.Sorted(maps.Keys(after.Hosts)) {
		h, had := before.Hosts[host]
		next := after.Hosts[host]
		a, b := next.Egress.Posture(), h.Egress.Posture()
		switch {
		case !now.On(host):
		case !had && slices.Contains(was.Hosts, every): // it has the hosts to come too
			if !noWider(&a, before.Hosts) {
				paths = append(paths, HostPath(host)+".network.egress")
			}
		case !had, !was.On(host):
			paths = append(paths, ProfilePath(name)+".hosts")
		case !a.NoWiderThan(&b):
			paths = append(paths, HostPath(host)+".network.egress")
		}
	}
	for _, field := range now.beyond(&was.Container) {
		paths = append(paths, ProfilePath(name)+".container."+field)
	}
	return paths
}

// noWider reports that a job reaches no more with p than on one of hosts, or than with
// no network at all.
func noWider(p *Posture, hosts map[string]Host) bool {
	return p.NoWiderThan(&Posture{}) || slices.ContainsFunc(slices.Collect(maps.Values(hosts)), func(h Host) bool {
		q := h.Egress.Posture()
		return p.NoWiderThan(&q)
	})
}

// beyond names the fields by which a job of c has rights that one of b has not, in
// the order of the elevated-access table.
func (c *Container) beyond(b *Container) (fields []string) {
	for _, x := range c.rights(b) {
		if x.more {
			fields = append(fields, x.name)
		}
	}
	return fields
}

// right is a field that can give a job more than the usual, and whether it does.
type right struct {
	name string
	more bool
}

// rights answers each such field of c, held against b.
func (c *Container) rights(b *Container) []right {
	return []right{
		{"allow_privilege_escalation", c.AllowPrivilegeEscalation && !b.AllowPrivilegeEscalation},
		{"capabilities", !subset(c.Capabilities, b.Capabilities)},
		{"allow_root", c.AllowRoot && !b.AllowRoot},
		{"docker_socket", c.DockerSocket && !b.DockerSocket},
		{"privileged", c.Privileged && !b.Privileged},
		{"mounts", slices.ContainsFunc(c.Mounts, func(m Mount) bool {
			return !slices.ContainsFunc(b.Mounts, func(o Mount) bool { return o.Source == m.Source && (m.ReadOnly || !o.ReadOnly) })
		})},
	}
}
