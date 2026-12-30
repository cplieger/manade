package images

import (
	"context"
	"encoding/json"
	"path"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/cplieger/manade/internal/docker"
)

const (
	// runnerParts is the list that .NET keeps of the runner's parts, below the runner's
	// folder. It names the runner itself with its version.
	runnerParts = "bin/Runner.Listener.deps.json"
	runnerPart  = "Runner.Listener/"
	partsLimit  = 1 << 20
	// lookAgain is how long after a look at an image that failed the next one comes.
	lookAgain = time.Hour
)

var runnerVersion = regexp.MustCompile(`^\d{1,6}(\.\d{1,6}){2}$`)

// noteRunner reads the version of GitHub's runner in img for those of profiles, which it
// keeps, that img serves. They start jobs meanwhile, and a look that fails takes nothing from them.
func (m *Manager) noteRunner(ctx context.Context, img *docker.Image, profiles []*profile) {
	m.mu.Lock()
	var diagnostics string
	due := slices.DeleteFunc(profiles, func(p *profile) bool {
		if p.id != img.ID || p.agent.looked || time.Now().Before(p.agent.again) {
			return true
		}
		diagnostics = p.agent.diagnostics
		return false
	})
	m.mu.Unlock()
	if len(due) == 0 {
		return
	}
	version, err := m.runnerIn(ctx, img, diagnostics)
	switch {
	case ctx.Err() != nil:
		return
	case err != nil:
		m.log.Warn("image.runner_version.read_failed", "detail", "it is read again in an hour", "id", img.ID, "error", err)
	case version == "":
		m.log.Info("image.runner_version.missing", "detail", "the image does not say which version of GitHub's runner it has, so nobody hears when GitHub takes that no more", "id", img.ID)
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	for _, p := range due {
		if p.id == img.ID {
			p.agent.runner, p.agent.looked, p.agent.again = version, err == nil, time.Now().Add(lookAgain)
		}
	}
}

// runnerIn reads the version of GitHub's runner in img, whose folder of diagnostics lies
// in the runner's own. It is "" where the image does not say it.
func (m *Manager) runnerIn(ctx context.Context, img *docker.Image, diagnostics string) (version string, err error) {
	err = m.open(ctx, img, func(id string) error {
		parts, found, fault := m.daemon.ReadFile(ctx, id, path.Join(path.Dir(diagnostics), runnerParts), partsLimit)
		if fault == nil && found {
			version = versionIn(parts)
		}
		return fault
	})
	return version, err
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
