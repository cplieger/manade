package images

import (
	"context"
	"encoding/json"
	"path"
	"regexp"
	"strings"
)

const (
	// runnerParts is the list that .NET keeps of the runner's parts, below the runner's
	// folder. It names the runner itself with its version.
	runnerParts = "bin/Runner.Listener.deps.json"
	runnerPart  = "Runner.Listener/"
	partsLimit  = 1 << 20
)

var runnerVersion = regexp.MustCompile(`^\d{1,6}(\.\d{1,6}){2}$`)

// runnerIn reads the version of GitHub's runner in container id, whose folder of
// diagnostics lies in the runner's own. It is "" where the image does not say it.
func (m *Manager) runnerIn(ctx context.Context, id, diagnostics string) (string, error) {
	parts, found, err := m.daemon.ReadFile(ctx, id, path.Join(path.Dir(diagnostics), runnerParts), partsLimit)
	if err != nil || !found {
		return "", err
	}
	return versionIn(parts), nil
}

// versionIn answers "" for a list that names two runners, or one in another form.
func versionIn(parts []byte) (version string) {
	var list struct {
		Libraries map[string]json.RawMessage `json:"libraries"`
	}
	if json.Unmarshal(parts, &list) != nil {
		return ""
	}
	for name := range list.Libraries {
		v, ok := strings.CutPrefix(name, runnerPart)
		if !ok {
			continue
		}
		if version != "" || !runnerVersion.MatchString(v) {
			return ""
		}
		version = v
	}
	return version
}
