//go:build integration

package egress

import (
	"errors"
	"os/exec"
	"strings"
	"testing"
)

// Every rule set loads in the host image's nft, and its kernel lists it as
// Compare reads it, which testdata/readback only recorded once.
func TestCompareAcceptsALiveListing(t *testing.T) {
	const image = "ghcr.io/cplieger/manade-runner:host-dev"
	for _, sc := range scenarios() {
		t.Run(sc.name, func(t *testing.T) {
			rs := generate(t, sc.name)
			cmd := exec.CommandContext(t.Context(), "docker", "run", "--rm", "-i", "--network", "none", "--cap-add", "NET_ADMIN", "--entrypoint", "sh", image,
				"-c", "cat >/tmp/rules && nft -f /tmp/rules && nft -f /tmp/rules && nft -j list ruleset")
			cmd.Stdin = strings.NewReader(rs.NFT)
			listing, err := cmd.Output()
			if err != nil {
				stderr := ""
				if ee, ok := errors.AsType[*exec.ExitError](err); ok {
					stderr = string(ee.Stderr)
				}
				t.Fatalf("loading the rules: %v: %s", err, stderr)
			}
			if err := rs.Compare(listing); err != nil {
				t.Error(err)
			}
		})
	}
}
