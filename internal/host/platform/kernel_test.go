package platform

import (
	"maps"
	"slices"
	"strings"
	"testing"
)

const release = "4.4.302+"

// withoutCPUMax answers layout with every cpu.max removed: a cgroup v2
// kernel without CFS bandwidth control.
func withoutCPUMax(layout map[string]string) map[string]string {
	out := maps.Clone(layout)
	maps.DeleteFunc(out, func(p, _ string) bool { return strings.HasSuffix(p, "/cpu.max") })
	return out
}

func TestCheckKernel(t *testing.T) {
	const remedy = ": this host needs a kernel with nftables and CFS bandwidth control"
	cases := map[string]struct {
		layout map[string]string
		nft    bool
		noRej  bool
		want   string
	}{
		"nftablesAndCFSv2":     {layout: v2Layout(), nft: true},
		"nftablesAndCFSv1":     {layout: with(v1Layout(), map[string]string{"/sys/fs/cgroup/cpu/cpu.cfs_quota_us": "-1\n", "/sys/fs/cgroup/cpu/cpu.cfs_period_us": "100000\n"}), nft: true},
		"noNFTables":           {layout: v2Layout(), want: "manade-host: kernel " + release + " lacks nf_tables" + remedy + " (refused: " + nftList + ")"},
		"noReject":             {layout: v2Layout(), nft: true, noRej: true, want: "manade-host: kernel " + release + " lacks nf_tables reject (nft_reject_inet)" + remedy + " (refused: " + nftCheck + ")"},
		"noCFSv1":              {layout: v1Layout(), nft: true, want: "manade-host: kernel " + release + " lacks CFS bandwidth control" + remedy},
		"noCFSv2":              {layout: withoutCPUMax(v2Layout()), nft: true, want: "manade-host: kernel " + release + " lacks CFS bandwidth control" + remedy},
		"neitherNamesNFTables": {layout: v1Layout(), want: "manade-host: kernel " + release + " lacks nf_tables" + remedy + " (refused: " + nftList + ")"},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			f := &fakeKernel{ok: map[string]bool{nftList: tc.nft, nftCheck: !tc.noRej}}
			r := tree(t, with(tc.layout, map[string]string{"/proc/sys/kernel/osrelease": release + "\n"}))
			err := CheckKernel(t.Context(), f.run, r)
			got := ""
			if err != nil {
				got = err.Error()
			}
			if got != tc.want {
				t.Errorf("CheckKernel = %q, want %q", got, tc.want)
			}
			want := []string{nftList}
			if tc.nft {
				want = append(want, nftCheck)
			}
			if !slices.Equal(f.ran, want) {
				t.Errorf("ran %q, want only %q", f.ran, want)
			}
		})
	}
}
