package images

import (
	"context"
	"encoding/json"
	"path"
	"regexp"
	"strings"

	"github.com/cplieger/manade/internal/docker"
)

const (
	// runnerParts is the list that .NET keeps of the runner's parts, below the runner's
	// folder. It names the runner itself with its version.
	runnerParts = "bin/Runner.Listener.deps.json"
	runnerPart  = "Runner.Listener/"
	partsLimit  = 1 << 20
)

var runnerVersion = regexp.MustCompile(`^\d{1,6}(\.\d{1,6}){2}$`)

// runnerCheck is what an image says of GitHub's runner, read once for every profile.
type runnerCheck struct {
	err     error
	version string
}

// runnerOf reads the version of GitHub's runner in img, whose folder of diagnostics lies
// in the runner's own. An image that does not say it is as good as any other.
func (m *Manager) runnerOf(ctx context.Context, img *docker.Image, diagnostics string) *runnerCheck {
	var r runnerCheck
	r.err = m.open(ctx, img, func(id string) error {
		b, found, err := m.daemon.ReadFile(ctx, id, path.Join(path.Dir(diagnostics), runnerParts), partsLimit)
		if err != nil || !found {
			return err
		}
		r.version = versionIn(b)
		return nil
	})
	if r.err != nil && ctx.Err() == nil {
		m.log.Warn("The version of GitHub's runner in an image could not be read, so nobody hears when it is too old", "id", img.ID, "error", r.err)
	}
	return &r
}

func versionIn(parts []byte) string {
	var list struct {
		Libraries map[string]json.RawMessage `json:"libraries"`
	}
	if json.Unmarshal(parts, &list) != nil {
		return ""
	}
	for name := range list.Libraries {
		if v, ok := strings.CutPrefix(name, runnerPart); ok && runnerVersion.MatchString(v) {
			return v
		}
	}
	return ""
}
