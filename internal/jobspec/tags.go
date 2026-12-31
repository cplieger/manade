package jobspec

import (
	"regexp"

	"github.com/cplieger/manade/internal/config"
)

// The packages of the images manade ships, one for each: what a profile calls base is
// published as RunnerImages + "base".
const (
	RunnerImages = "ghcr.io/escarcelle/manade-runner-"
	HostImage    = "ghcr.io/escarcelle/manade-host"
)

// stableRe is a release without a prerelease, and its major.
var stableRe = regexp.MustCompile(`^(v\d{1,6})\.\d{1,6}\.\d{1,6}$`)

// ImageRef is the reference profile p's image is pulled by on a host built
// at version: the one it names, or a shipped image's newest of the host's major,
// so a host never follows a job image of a contract it cannot run. Every build that is
// no stable release follows the newest test version.
func ImageRef(p *config.Profile, version string) string {
	if !p.Shipped() {
		return p.Image
	}
	tag := "dev"
	if m := stableRe.FindStringSubmatch(version); m != nil {
		tag = m[1]
	}
	return RunnerImages + p.Image + ":" + tag
}
