//go:build integration

package hostit

import (
	"os"
	"os/exec"
	"strings"
	"testing"
)

// The two rule sets of docs/firewall.md load as a reader pastes them, each
// in a network namespace of its own. Docker makes the DOCKER-USER chain
// that the iptables set adds to.
func TestTheFirewallPagesRulesLoad(t *testing.T) {
	needImage(t, baked("host"))
	page, err := os.ReadFile("../../docs/firewall.md")
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct{ name, fence, first, run string }{
		{"iptables", "sh", "iptables -N MANADE-JOBS", "iptables -N DOCKER-USER; sh -eux"},
		{"nftables", "text", "table inet manade", "nft -f -"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			_, rest, ok := strings.Cut(string(page), "\n## The "+tc.name+" backend\n")
			_, rest, ok2 := strings.Cut(rest, "```"+tc.fence+"\n")
			rules, _, ok3 := strings.Cut(rest, "```\n")
			if !ok || !ok2 || !ok3 || !strings.Contains(rules, tc.first) {
				t.Fatalf("docs/firewall.md holds no %s rules", tc.name)
			}
			cmd := exec.CommandContext(t.Context(), "docker", "run", "--rm", "-i", "--privileged", "--network", "none", "--entrypoint", "sh", baked("host"), "-c", tc.run)
			cmd.Stdin = strings.NewReader(rules)
			if out, err := cmd.CombinedOutput(); err != nil {
				t.Errorf("loading them: %v: %s", err, out)
			}
		})
	}
}
