package platform

import (
	"context"
	"fmt"
)

// osRelease is the release `uname -r` prints (uname(2)'s release field).
const osRelease = "/proc/sys/kernel/osrelease"

// CheckKernel refuses a kernel under r without nf_tables, which run's
// `nft list tables` probes, or without CFS bandwidth control in the host's
// cgroup, naming the kernel's release and the first feature it lacks. It
// writes nothing, so it runs before any rule loads or daemon starts.
func CheckKernel(ctx context.Context, run Command, r Root) error {
	lacks := ""
	if _, err := run(ctx, nil, "nft", "list", "tables"); err != nil {
		lacks = "nf_tables"
	} else {
		cg, err := Read(r)
		if err != nil {
			return err
		}
		if !cg.Quota {
			lacks = "CFS bandwidth control"
		}
	}
	if lacks == "" {
		return nil
	}
	rel, err := r.read(osRelease)
	if err != nil {
		return err
	}
	return fmt.Errorf("manade-host: kernel %s lacks %s: this host needs a kernel with nftables and CFS bandwidth control", rel, lacks)
}
