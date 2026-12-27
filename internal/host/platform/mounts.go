package platform

import (
	"fmt"
	"slices"
	"strconv"
	"strings"
)

// Mount is one line of /proc/self/mountinfo.
type Mount struct {
	// Dev names the filesystem: major:minor, or the address of an NFS
	// mount's server.
	Dev string
	// Root is the path of the filesystem, on an NFS mount of the server,
	// mounted at Point.
	Root  string
	Point string
	// Super are the filesystem's options, after the " - " separator, never
	// the mount's own.
	Super  string
	FSType string
}

// hasSuper reports whether opt is among m's filesystem options.
func (m *Mount) hasSuper(opt string) bool { return hasOption(m.Super, opt) }

func hasOption(opts, opt string) bool { return slices.Contains(strings.Split(opts, ","), opt) }

// Mountinfo reads /proc/self/mountinfo under r.
func Mountinfo(r Root) ([]Mount, error) {
	s, err := r.read("/proc/self/mountinfo")
	if err != nil {
		return nil, err
	}
	return parseMountinfo(s)
}

// parseMountinfo parses the format of proc(5): six fields, optional fields
// ended by "-", then the filesystem type, the source and the super options.
func parseMountinfo(s string) ([]Mount, error) {
	var out []Mount
	for n, line := range strings.Split(s, "\n") {
		if line == "" {
			continue
		}
		f := strings.Fields(line)
		sep := slices.Index(f, "-")
		if sep < 6 || len(f) < sep+4 {
			return nil, fmt.Errorf("mountinfo line %d: not the proc(5) format", n+1)
		}
		m := Mount{Dev: f[2], Root: unescape(f[3]), Point: unescape(f[4]), FSType: f[sep+1], Super: f[sep+3]}
		if m.FSType == "nfs" || m.FSType == "nfs4" {
			m.byServer(unescape(f[sep+2]))
		}
		out = append(out, m)
	}
	return out, nil
}

// byServer names NFS mount m by what its source shows. The kernel gives every
// NFS mount the root "/" and the path in the source alone (nfs_show_path,
// fs/nfs/super.c). The source names the server as it was mounted, the addr
// option by its address.
func (m *Mount) byServer(source string) {
	server, path, ok := strings.Cut(source, ":/")
	if !ok {
		return
	}
	m.Dev, m.Root = server, "/"+path
	for opt := range strings.SplitSeq(m.Super, ",") {
		if addr, ok := strings.CutPrefix(opt, "addr="); ok {
			m.Dev = addr
		}
	}
}

// unescape undoes the kernel's octal escapes of space, tab, newline and
// backslash in a mountinfo path (fs/proc_namespace.c, mangle).
func unescape(s string) string {
	if !strings.Contains(s, `\`) {
		return s
	}
	var b strings.Builder
	for i := 0; i < len(s); i++ {
		if s[i] == '\\' && i+4 <= len(s) {
			if v, err := strconv.ParseUint(s[i+1:i+4], 8, 8); err == nil {
				b.WriteByte(byte(v))
				i += 3
				continue
			}
		}
		b.WriteByte(s[i])
	}
	return b.String()
}

// containerFiles are the files Docker bind-mounts into every container,
// which a profile mount source may never lie under.
var containerFiles = []string{"/etc/resolv.conf", "/etc/hosts", "/etc/hostname"}

// StartMounts answers the mounts the user's compose file gave the host
// container: every one in ms but the root filesystem and Docker's
// per-container files, and of two at one point the later, which covers the
// other. It holds only when ms was read before the host made any mount of
// its own, since mountinfo cannot tell the two apart.
func StartMounts(ms []Mount) []Mount {
	var out []Mount
	for i := range ms {
		m := ms[i]
		if m.Point == "/" || slices.Contains(containerFiles, m.Point) {
			continue
		}
		if k := slices.IndexFunc(out, func(o Mount) bool { return o.Point == m.Point }); k >= 0 {
			out[k] = m
			continue
		}
		out = append(out, m)
	}
	return out
}
