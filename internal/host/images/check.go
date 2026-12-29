package images

import (
	"cmp"
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"path"
	"slices"
	"strings"
	"time"

	"github.com/cplieger/manade/internal/config"
	"github.com/cplieger/manade/internal/docker"
	"github.com/cplieger/manade/internal/jobspec"
)

// cleanupTimeout bounds the removal of an image check's container, which
// runs even after the check's context ended.
const cleanupTimeout = docker.CallTimeout

// The failures of bringing an image into service. None quotes the image's
// reference, its registry or the daemon's text.
var (
	// errNotCached is a pull that succeeded with the reference still
	// missing from the daemon's cache.
	errNotCached   = errors.New("the pulled image is not in the daemon's cache")
	errDigest      = errors.New("the registry did not answer the image's digest")
	errPull        = errors.New("the image did not pull")
	errJobProcess  = errors.New("the image's " + docker.LabelAgentJobProcess + " label is not a bare process name")
	errDiagnostics = errors.New("the image's " + docker.LabelAgentDiagnostics + " label is not an absolute clean path")
	errUser        = errors.New("the image's user does not resolve through its own passwd and group files")
	errOutcome     = errors.New("the create's outcome is unknown")
)

// check brings r's current image into service: resolve a registry an
// internet: false host must check, then inspect the cache, ask a tag's
// digest, pull what is missing or moved, and check what is new.
func (m *Manager) check(ctx context.Context, r *ref) {
	served, err := m.resolve(ctx, r)
	if err == nil && served {
		err = m.bring(ctx, r)
	}
	defer m.kick()
	m.mu.Lock()
	defer m.mu.Unlock()
	r.busy = false
	if ctx.Err() != nil {
		return
	}
	now := time.Now()
	if err != nil {
		class := failureOf(err)
		m.log.Warn("Bringing a profile's image into service failed, so any image already checked stays in service",
			"profiles", profileNames(r), "failure", class)
		for _, p := range r.profiles {
			p.fail(now, class)
		}
	}
	if slices.ContainsFunc(r.profiles, func(p *profile) bool { return p.id == "" || p.checkedAt.IsZero() }) && r.refused == nil {
		r.wait = min(max(2*r.wait, retryFirst), retryMax)
		r.retry = now.Add(r.wait)
	} else {
		r.wait = 0
	}
}

// bring is check's daemon work. A pinned reference is only inspected, its
// good check; a tag found in the cache has its digest asked, and only a
// moved digest pulls. A cached image whose ask fails stays the one served.
// Its error is a failure of every profile of r; admit records its own.
func (m *Manager) bring(ctx context.Context, r *ref) error {
	m.mu.Lock()
	r.checked = time.Now()
	m.mu.Unlock()
	img, found, err := m.daemon.InspectImage(ctx, r.name)
	if err != nil {
		return err
	}
	if !found {
		m.gone(r)
		if img, err = m.pull(ctx, r); err != nil {
			return err
		}
		m.admit(ctx, r, &img, true)
		return nil
	}
	if !r.pinned {
		var digest string
		auth, err := m.auth(ctx, r.name)
		if err == nil {
			digest, err = m.daemon.Digest(ctx, r.name, auth)
		}
		if err != nil {
			m.admit(ctx, r, &img, false)
			return fmt.Errorf("%w: %w", errDigest, err)
		}
		if digestOf(r.name, &img) != digest {
			if img, err = m.pull(ctx, r); err != nil {
				return err
			}
		}
	}
	m.admit(ctx, r, &img, true)
	return nil
}

// gone takes r's images out of service when the daemon no longer holds the
// reference, as Missing does for a create.
func (m *Manager) gone(r *ref) {
	m.mu.Lock()
	defer m.mu.Unlock()
	now := time.Now()
	for _, p := range r.profiles {
		if p.id != "" {
			p.id, p.digest, p.missing, p.agent = "", "", true, agent{}
			p.fail(now, failureGone)
			m.log.Warn("A profile's image is gone from the host's daemon, so it is pulled again", "profile", p.cfg.Name)
		}
	}
}

// pull pulls r, records it as the host's, and inspects what it pulled.
func (m *Manager) pull(ctx context.Context, r *ref) (docker.Image, error) {
	auth, err := m.auth(ctx, r.name)
	if err != nil {
		return docker.Image{}, err
	}
	if err = m.daemon.PullImage(ctx, r.name, auth); err != nil {
		return docker.Image{}, fmt.Errorf("%w: %w", errPull, err)
	}
	m.rec.add(ctx, r.name, m.log)
	img, found, err := m.daemon.InspectImage(ctx, r.name)
	if err == nil && !found {
		err = errNotCached
	}
	if err != nil {
		return docker.Image{}, fmt.Errorf("%w: %w", errPull, err)
	}
	return img, nil
}

// admit puts img in service for each profile of r it passes and, when good
// (the tag's digest was asked, or a pinned image found), records a good
// check for each profile it serves. A profile it fails keeps the image it
// had, and the failure is recorded on it.
func (m *Manager) admit(ctx context.Context, r *ref, img *docker.Image, good bool) {
	m.mu.Lock()
	m.checking[img.ID]++
	profiles := slices.Clone(r.profiles)
	m.mu.Unlock()
	defer func() {
		m.mu.Lock()
		m.checking[img.ID]--
		if m.checking[img.ID] == 0 {
			delete(m.checking, img.ID)
		}
		m.mu.Unlock()
	}()
	n := news{img: img, digest: digestOf(r.name, img), good: good}
	for _, p := range profiles {
		m.admitTo(ctx, p, &n)
	}
}

// news is an image that a check has brought, and what was read of it for the first of
// its profiles.
type news struct {
	img    *docker.Image
	runner *runnerCheck
	digest string
	user   userCheck
	good   bool
}

func (m *Manager) admitTo(ctx context.Context, p *profile, n *news) {
	m.mu.Lock()
	isNew, unread := p.id != n.img.ID, p.agent.unread
	m.mu.Unlock()
	ag, err := m.checkFor(ctx, p.cfg, n.img, isNew, &n.user)
	if err == nil && (isNew || unread) {
		if n.runner == nil {
			n.runner = m.runnerOf(ctx, n.img, ag.diagnostics)
		}
		ag.runner, ag.unread = n.runner.version, n.runner.err != nil
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	if err != nil {
		class := failureOf(err)
		p.fail(time.Now(), class)
		m.log.Warn("A profile's image failed its check, so the image already in service stays", "profile", p.cfg.Name, "id", n.img.ID, "failure", class)
		return
	}
	p.digest = n.digest
	if isNew || unread {
		p.agent = ag
	}
	if isNew {
		p.id, p.missing = n.img.ID, false
		m.log.Info("A profile's image is in service", "profile", p.cfg.Name, "id", n.img.ID)
	}
	if n.good {
		p.checkedAt = time.Now()
	}
}

// userCheck is an image's user check, run once for every profile it serves
// that needs one.
type userCheck struct {
	err  error
	done bool
}

// checkFor checks img for profile cfg, answering the agent it declares; the
// user check runs only for an image new to the profile.
func (m *Manager) checkFor(ctx context.Context, cfg *config.Profile, img *docker.Image, isNew bool, user *userCheck) (agent, error) {
	ag, err := agentOf(img)
	if err == nil {
		err = shippedLabel(cfg, img)
	}
	if err == nil && isNew && jobspec.NeedsUserCheck(cfg) {
		if !user.done {
			user.done, user.err = true, m.checkUser(ctx, img)
		}
		err = user.err
	}
	return ag, err
}

// errNotShipped is a shipped image's reference serving an image without its
// label: not a job image this host's contract was built for.
var errNotShipped = errors.New("the image lacks its manade.runner-image label")

func shippedLabel(p *config.Profile, img *docker.Image) error {
	if p.Shipped() && img.Config.Labels[docker.LabelRunnerImage] != p.Image {
		return errNotShipped
	}
	return nil
}

// agent is the runner agent an image declares in its labels.
type agent struct {
	diagnostics string
	// runner is the version of GitHub's runner, "" where the image does not say it, and
	// unread that nobody could look.
	runner string
	unread bool
}

// agentOf reads img's agent, refusing an image that does not declare where
// its diagnostics are and which process runs only during a job.
func agentOf(img *docker.Image) (agent, error) {
	a := agent{diagnostics: img.Config.Labels[docker.LabelAgentDiagnostics]}
	if p := img.Config.Labels[docker.LabelAgentJobProcess]; p == "" || strings.Contains(p, "/") {
		return agent{}, errJobProcess
	}
	if !path.IsAbs(a.diagnostics) || path.Clean(a.diagnostics) != a.diagnostics {
		return agent{}, errDiagnostics
	}
	return a, nil
}

// checkUser resolves img's user through its own passwd and group files,
// read from a container created from it and never started.
func (m *Manager) checkUser(ctx context.Context, img *docker.Image) error {
	var f jobspec.Files
	err := m.open(ctx, img, func(id string) (err error) {
		var other error
		f.Passwd, _, err = m.daemon.ReadFile(ctx, id, jobspec.PasswdPath, jobspec.UserFileLimit)
		f.Group, _, other = m.daemon.ReadFile(ctx, id, jobspec.GroupPath, jobspec.UserFileLimit)
		return errors.Join(err, other)
	})
	if err == nil {
		err = jobspec.CheckUser(img.Config.User, f)
	}
	if err != nil {
		return fmt.Errorf("%w: %w", errUser, err)
	}
	return nil
}

// open has read read the files of img, in a container created from it and never started.
func (m *Manager) open(ctx context.Context, img *docker.Image, read func(id string) error) error {
	res := m.daemon.Create(ctx, "manade-image-check-"+randHex(), jobspec.ImageCheck(img.ID))
	if res.ID != "" {
		defer m.removeQuietly(ctx, res.ID)
	}
	if res.Outcome != docker.Done {
		return fmt.Errorf("creating the check's container: %w", cmp.Or(res.Err, errOutcome))
	}
	if err := read(res.ID); err != nil {
		return fmt.Errorf("reading its files: %w", err)
	}
	return nil
}

// removeQuietly removes an image check's container; one it leaves is the
// tidy pass's.
func (m *Manager) removeQuietly(ctx context.Context, id string) {
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), cleanupTimeout)
	defer cancel()
	if err := m.daemon.RemoveOwned(ctx, id); err != nil {
		m.log.Warn("Removing an image check's container failed, so the tidy pass removes it", "container", id, "err", err)
	}
}

func randHex() string {
	b := make([]byte, 8)
	_, _ = rand.Read(b) // crypto/rand.Read never fails
	return hex.EncodeToString(b)
}
