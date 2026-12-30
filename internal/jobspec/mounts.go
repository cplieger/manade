package jobspec

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"syscall"

	"github.com/cplieger/go/core/pathinside"
	"github.com/cplieger/manade/internal/config"
	"github.com/cplieger/manade/internal/docker"
	"github.com/cplieger/manade/internal/host/platform"
)

// errMountRefused is a bind source that, resolved in the host's filesystem,
// reaches a protected path, lies outside the host container's mounts, or
// nests with another bind source on the host one of them writable.
var errMountRefused = errors.New("jobspec: a mount source is refused")

// mounts answers p's mounts. On a host that is not open each bind source is
// resolved with every symlink followed, checked, and passed to Docker
// resolved; the checks run again before every create, because the start
// binds the path following whatever links it then holds.
func (h *Host) mounts(p *config.Profile) ([]docker.Mount, error) {
	var out []docker.Mount
	for k, m := range p.Mounts {
		if !m.Bind() {
			out = append(out, docker.Mount{Type: "volume", Source: m.Source, Target: m.Target, ReadOnly: m.ReadOnly})
			continue
		}
		src := m.Source
		if !h.host.Egress.Open {
			var err error
			if src, err = h.checkSource(p.Name, k, &m); err != nil {
				return nil, err
			}
		}
		out = append(out, docker.Mount{Type: "bind", Source: src, Target: m.Target, ReadOnly: m.ReadOnly})
	}
	return out, nil
}

// checkSource answers mount k of profile resolved, or refuses it when any
// form of it reaches a protected path, by its name or through another mount
// of the same files, when it resolves under none of the host container's
// mounts, or when it nests with another source (checkNesting).
func (h *Host) checkSource(profile string, k int, m *config.Mount) (string, error) {
	w, err := resolve(m.Source)
	if err != nil {
		return "", fmt.Errorf("%w: profile %s: mounts[%d]: the source could not be resolved", errMountRefused, profile, k)
	}
	if h.reachesProtected(&w) {
		return "", fmt.Errorf("%w: profile %s: mounts[%d]: the source reaches a path host %s protects", errMountRefused, profile, k, h.host.Name)
	}
	if _, ok := h.placeOf(w.final); ok {
		return w.final, h.checkNesting(profile, k, m, &w)
	}
	return "", fmt.Errorf("%w: profile %s: mounts[%d]: the source lies outside every mount of host %s's container; mount the path into the host service first",
		errMountRefused, profile, k, h.host.Name)
}

// reachesProtected reports a source, walked as w, whose bind would show a
// job a protected path or lie inside one. The protected paths are resolved
// at each call, as the source is.
// It cannot tell one file that two filesystems show, as mergerfs does, or a
// hard link.
func (h *Host) reachesProtected(w *walk) bool {
	shown := h.shown(w.final)
	for _, written := range h.protected {
		for _, prot := range spellings(written) {
			if slices.ContainsFunc(w.forms, func(s string) bool { return nested(prot, s) }) {
				return true
			}
			for _, at := range h.shown(prot) {
				if slices.ContainsFunc(shown, func(s place) bool { return s.dev == at.dev && nested(s.path, at.path) }) {
					return true
				}
			}
		}
	}
	return false
}

// nested reports one of a and b holding the other.
func nested(a, b string) bool {
	return pathinside.Root(a).Contains(b) || pathinside.Root(b).Contains(a)
}

// place is where a path lies whatever mount shows it: its filesystem and
// the path inside that.
type place struct{ dev, path string }

// placeOf answers where p lies by the deepest of the host container's
// mounts that holds it, false for a path under none of them.
func (h *Host) placeOf(p string) (place, bool) {
	var in *platform.Mount
	for i := range h.plat.Mounts {
		m := &h.plat.Mounts[i]
		if pathinside.Root(m.Point).Contains(p) && (in == nil || len(m.Point) > len(in.Point)) {
			in = m
		}
	}
	if in == nil {
		return place{}, false
	}
	return place{in.Dev, filepath.Join(in.Root, strings.TrimPrefix(p, in.Point))}, true
}

// shown answers every place path shows: its own, and each mount below it,
// which Docker's bind takes along.
func (h *Host) shown(path string) []place {
	var out []place
	if at, ok := h.placeOf(path); ok {
		out = append(out, at)
	}
	for i := range h.plat.Mounts {
		if m := &h.plat.Mounts[i]; m.Point != path && pathinside.Root(path).Contains(m.Point) {
			out = append(out, place{m.Dev, m.Root})
		}
	}
	return out
}

// checkNesting refuses mount k of profile, walked as mine, when a path its
// walk read lies strictly under a form of another source jobs may write, or
// when it is writable and a form of it is a strict ancestor of a path
// another source's walk reads: a job could rename or replace an entry the
// other runner's bind goes through. Every source is walked again at each
// create, and every entry a walk reads before its first one under a
// writable source is out of any job's reach, so the answer is the same
// whenever the Host was built.
func (h *Host) checkNesting(profile string, k int, m *config.Mount, mine *walk) error {
	for i := range h.binds {
		b := &h.binds[i]
		if b.Profile == profile && b.Index == k {
			continue
		}
		// A walk that fails still answers what it read, which is what
		// decides the nesting; that source's own create refuses it.
		theirs, _ := resolve(b.Mount.Source)
		if !b.Mount.ReadOnly {
			if strictlyUnder(mine.read(), theirs.forms) {
				return fmt.Errorf("%w: profile %s: mounts[%d]: the source lies under a source profile %s's jobs may write on host %s; mount the two apart",
					errMountRefused, profile, k, b.Profile, h.host.Name)
			}
		}
		if !m.ReadOnly {
			if strictlyUnder(theirs.read(), mine.forms) {
				return fmt.Errorf("%w: profile %s: mounts[%d]: the source is writable to jobs and an ancestor of a source of profile %s, on host %s; mount it read-only, or mount the two apart",
					errMountRefused, profile, k, b.Profile, h.host.Name)
			}
		}
	}
	return nil
}

// strictlyUnder reports whether a path of paths lies strictly under one of
// roots.
func strictlyUnder(paths, roots []string) bool {
	for _, p := range paths {
		for _, r := range roots {
			if p != r && pathinside.Root(r).Contains(p) {
				return true
			}
		}
	}
	return false
}

// spellings answers every path that leads to where written does, written
// first, and while the file is missing the entry that is.
func spellings(written string) []string {
	w, err := resolve(written)
	if err != nil {
		return append(w.forms, w.lookups[len(w.lookups)-1])
	}
	return w.forms
}

// maxLinks is filepath.EvalSymlinks's bound on the links one walk follows.
const maxLinks = 255

var errTooManyLinks = errors.New("too many links")

// walk is an absolute path resolved one component at a time, as
// filepath.EvalSymlinks does: final is the path it resolves to; forms are
// every spelling of it the walk went through, from as written to final;
// lookups are every entry the walk read, each link included, so a writer of
// any of their directories decides where the walk goes.
type walk struct {
	final   string
	forms   []string
	lookups []string
}

// read answers every path w read or was spelled as.
func (w *walk) read() []string { return append(slices.Clone(w.lookups), w.forms...) }

// resolve walks src. On an error it answers what the walk reached.
func resolve(src string) (walk, error) {
	w := walk{forms: []string{src}}
	dest, rest, links := "/", src, 0
	for rest != "" {
		var name string
		var more bool
		name, rest, more = strings.Cut(strings.TrimLeft(rest, "/"), "/")
		switch name {
		case "", ".":
			continue
		case "..":
			dest = filepath.Dir(dest)
			continue
		}
		dest = filepath.Join(dest, name)
		link, isLink, err := w.step(dest, more)
		switch {
		case err != nil:
			return w, err
		case !isLink:
			continue
		}
		links++
		if links > maxLinks {
			return w, errTooManyLinks
		}
		w.addJoined(dest, rest)
		if filepath.IsAbs(link) {
			dest = "/"
		} else {
			dest = filepath.Dir(dest)
		}
		if more {
			link += "/" + rest
		}
		rest = link
		w.addJoined(dest, rest)
	}
	w.final = dest
	w.addForm(dest)
	return w, nil
}

// step reads entry dest, a directory when more of the path follows, and
// answers its target when it is a link.
func (w *walk) step(dest string, more bool) (link string, isLink bool, err error) {
	w.lookups = append(w.lookups, dest)
	fi, err := os.Lstat(dest)
	switch {
	case err != nil:
		return "", false, err
	case fi.Mode()&fs.ModeSymlink == 0 && more && !fi.IsDir():
		return "", false, syscall.ENOTDIR
	case fi.Mode()&fs.ModeSymlink == 0:
		return "", false, nil
	}
	link, err = os.Readlink(dest)
	return link, err == nil, err
}

// addJoined adds rest joined onto dir as a form unless rest holds a ".."
// component: Join cleans it lexically, while the walk resolves it against
// the resolved parent, so the joined path may lie off the walk's way.
func (w *walk) addJoined(dir, rest string) {
	if !slices.Contains(strings.Split(rest, "/"), "..") {
		w.addForm(filepath.Join(dir, rest))
	}
}

func (w *walk) addForm(p string) {
	if !slices.Contains(w.forms, p) {
		w.forms = append(w.forms, p)
	}
}
