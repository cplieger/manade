package platform

import (
	"context"
	"fmt"
)

// osRelease is the release `uname -r` prints (uname(2)'s release field).
const osRelease = "/proc/sys/kernel/osrelease"

// rejectRule is a table with a reject, which a kernel can lack although it
// has nf_tables.
const rejectRule = "table inet manade-check { chain c { type filter hook forward priority 0; reject with icmpx admin-prohibited; }; }\n"

// CheckKernel refuses a kernel under r without nf_tables, which run's
// `nft list tables` probes, without its reject statement, which nft's check
// mode tries, or without CFS bandwidth control in the host's cgroup, naming
// the kernel's release and the first feature it lacks. It loads no
// rule, so it runs before any rule loads or daemon starts.
func CheckKernel(ctx context.Context, run Command, r Root) error {
	lacks, cause := "", ""
	if _, err := run(ctx, nil, "nft", "list", "tables"); err != nil {
		lacks, cause = "nf_tables", " ("+err.Error()+")"
	} else if _, err := run(ctx, []byte(rejectRule), "nft", "-c", "-f", "-"); err != nil {
		lacks, cause = "nf_tables reject (nft_reject_inet)", " ("+err.Error()+")"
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
	return fmt.Errorf("manade-host: kernel %s lacks %s: this host needs a kernel with nftables and CFS bandwidth control%s", rel, lacks, cause)
}
