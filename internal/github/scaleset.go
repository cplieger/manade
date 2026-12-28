package github

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/actions/scaleset"
	"github.com/cplieger/forgeapi/v3"
	"github.com/cplieger/forgeapi/v3/creds"
	"github.com/cplieger/go/textsafe"
	"github.com/cplieger/manade/internal/config"
	"github.com/cplieger/manade/internal/hostapi"
)

// defaultGroupID is a repository's one runner group, Default, which the
// actions service numbers 1, as ARC's controller assumes:
// https://github.com/actions/actions-runner-controller/blob/master/controllers/actions.github.com/autoscalingrunnerset_controller.go
const defaultGroupID = 1

// ScaleSet is one profile's scale set in one scope. GitHub numbers scale
// sets per scope, so ID alone names none.
type ScaleSet struct {
	// Scope is the scope's Key, and Name its name, for people alone.
	Scope, Name string
	Profile     string
	ID          int
}

// JIT is a new runner's registration: its one-time config, a credential
// nothing may log, and its registration ID.
type JIT struct {
	Config   string
	RunnerID int64
}

// jitConfigEnv is the variable GitHub's runner reads its one-time config
// from.
const jitConfigEnv = "ACTIONS_RUNNER_INPUT_JITCONFIG"

// Agent is the host start of j's runner: its one-time config as the one
// secret variable.
func (j JIT) Agent() hostapi.Agent {
	return hostapi.Agent{Env: []hostapi.EnvVar{{Name: jitConfigEnv, Value: j.Config, Secret: true}}}
}

// ErrRunnerBusy reports a runner GitHub refused to remove because it holds
// a job.
var ErrRunnerBusy = errors.New("github: the runner is running a job")

// ScaleSets is one credential's scale set side: an actions/scaleset client
// per scope for Ensure, JIT and RemoveRunner, made on the scope's first use;
// each Listen builds its own. Every call names its
// scope, so it serves every settings revision under that credential. Its
// methods are safe for concurrent use. Ensure, JIT and RemoveRunner keep
// scaleset's retries, which wait out GitHub's Retry-After up to 4 times; a
// wait that would pass ctx's deadline ends the call with GitHub's refusal
// instead, so give each call one.
type ScaleSets struct {
	rest  *REST
	key   *creds.AppKey
	hc    *http.Client
	now   func() time.Time
	byKey map[string]*scopeClient
	gh    *Key
	info  scaleset.SystemInfo
	web   string
	mu    sync.Mutex
}

// scopeClient is one scope's client, nil until its first use under the name and
// the installation of scope, the scope's settings as the last call named them.
type scopeClient struct {
	c     *scaleset.Client
	scope config.Scope
	mu    sync.Mutex
}

// NewScaleSets builds the scale set side under gh's credential over tr;
// version is manade's, sent in its user agent. It sends nothing.
func NewScaleSets(gh *Key, tr http.RoundTripper, r *REST, version string) *ScaleSets {
	return newScaleSets(gh, tr, r, version, "https://github.com")
}

func newScaleSets(gh *Key, tr http.RoundTripper, r *REST, version, web string) *ScaleSets {
	return &ScaleSets{
		rest: r, key: gh.App, now: time.Now, byKey: map[string]*scopeClient{}, gh: gh, web: web,
		// scaleset keeps its own retries above the client, and raises the
		// timeout for its long poll.
		hc:   &http.Client{Transport: tr, Timeout: 3 * requestTimeout},
		info: scaleset.SystemInfo{System: "manade", Version: version, Subsystem: "pool"},
	}
}

// scope answers the client of sc's key under sc's settings.
func (s *ScaleSets) scope(sc *config.Scope) *scopeClient {
	s.mu.Lock()
	c := s.byKey[sc.Key]
	if c == nil {
		c = &scopeClient{}
		s.byKey[sc.Key] = c
	}
	s.mu.Unlock()
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.scope.Name != sc.Name || c.scope.InstallationID != sc.InstallationID {
		c.c = nil
	}
	c.scope = *sc
	return c
}

// client answers sc's client, built the first time.
func (s *ScaleSets) client(ctx context.Context, sc *scopeClient) (*scaleset.Client, error) {
	sc.mu.Lock()
	defer sc.mu.Unlock()
	if sc.c == nil {
		c, err := s.build(ctx, &sc.scope)
		if err != nil {
			return nil, err
		}
		sc.c = c
	}
	return sc.c, nil
}

// build makes a client for scope. It sends nothing to GitHub but what a token's
// source sends.
func (s *ScaleSets) build(ctx context.Context, scope *config.Scope) (*scaleset.Client, error) {
	u := s.web + "/" + scope.Name
	opts := []scaleset.HTTPOption{scaleset.WithHTTPClient(s.hc), scaleset.WithLogger(s.rest.log)}
	var c *scaleset.Client
	var err error
	if s.key == nil {
		var token string
		if token, err = s.gh.Token.Token(ctx); err == nil {
			c, err = scaleset.NewClientWithPersonalAccessToken(scaleset.NewClientWithPersonalAccessTokenConfig{
				GitHubConfigURL: u, PersonalAccessToken: token, SystemInfo: s.info,
			}, opts...)
		}
	} else {
		c, err = scaleset.NewClientWithJWTProvider(scaleset.ClientWithJWTProviderConfig{
			GitHubConfigURL: u, InstallationID: scope.InstallationID, SystemInfo: s.info,
		}, scaleset.JWTProviderFunc(func(ctx context.Context) (string, error) {
			j, jerr := s.key.JWT(ctx)
			return j.Reveal(), jerr
		}), opts...)
	}
	if err != nil {
		return nil, failed("scale set client for "+scope.Name, err)
	}
	return c, nil
}

// Ensure finds or creates the scale set of each profile of cfg that serves
// scope, named for the profile with that name as its only label and runner
// updates off, and updates one that differs. It never deletes one: the
// scale sets in the scope's runner group cfg does not name are logged and
// counted as orphans. A failed call is counted as a scale set error.
func (s *ScaleSets) Ensure(ctx context.Context, cfg *config.Config, scope *config.Scope) ([]ScaleSet, error) {
	c, err := s.client(ctx, s.scope(scope))
	if err != nil {
		return nil, err
	}
	out, err := s.ensure(ctx, c, cfg, scope)
	if err != nil {
		s.rest.failure(ctx, opScaleSet)
		return nil, failed("scale sets of "+scope.Name, err)
	}
	return out, nil
}

func (s *ScaleSets) ensure(ctx context.Context, c *scaleset.Client, cfg *config.Config, scope *config.Scope) ([]ScaleSet, error) {
	group := defaultGroupID
	if scope.Kind != config.ScopeRepo {
		g, err := c.GetRunnerGroupByName(ctx, scope.RunnerGroup)
		if err != nil {
			return nil, err
		}
		group = g.ID
	}
	all, err := c.ListRunnerScaleSets(ctx, group)
	if err != nil {
		return nil, err
	}
	var out []ScaleSet
	for i := range cfg.Profiles {
		p := &cfg.Profiles[i]
		if !scope.Serves(p.Name) {
			continue
		}
		want := scaleset.RunnerScaleSet{
			Name: p.Name, RunnerGroupID: group, Labels: []scaleset.Label{{Name: p.Name, Type: "System"}},
			RunnerSetting: scaleset.RunnerSetting{DisableUpdate: true},
		}
		var got *scaleset.RunnerScaleSet
		if at := slices.IndexFunc(all, func(set scaleset.RunnerScaleSet) bool { return set.Name == p.Name }); at >= 0 {
			found := all[at]
			got, all = &found, slices.Delete(all, at, at+1)
		}
		switch {
		case got == nil:
			got, err = c.CreateRunnerScaleSet(ctx, &want)
		case !got.RunnerSetting.DisableUpdate || len(got.Labels) != 1 || got.Labels[0].Name != p.Name:
			got, err = c.UpdateRunnerScaleSet(ctx, got.ID, &want)
		}
		if err != nil {
			return nil, err
		}
		out = append(out, ScaleSet{Scope: scope.Key, Name: scope.Name, Profile: p.Name, ID: got.ID})
	}
	for i := range all {
		set := &all[i]
		s.rest.log.Warn("A scale set the config does not name is left in place; delete it by hand if no workflow uses it",
			"scope", scope.Name, "scale_set", textsafe.SanitizeSingleLineBounded(set.Name, 64), "id", set.ID)
	}
	return out, nil
}

// Exists reports whether GitHub still has ss, a scale set of scope: false
// once GitHub answers not found for its ID or names another scale set by
// it. Any other failure is an error, counted as a scale set error.
func (s *ScaleSets) Exists(ctx context.Context, scope *config.Scope, ss ScaleSet) (bool, error) {
	c, err := s.client(ctx, s.scope(scope))
	if err != nil {
		return false, err
	}
	got, err := c.GetRunnerScaleSetByID(ctx, ss.ID)
	switch {
	case errors.Is(err, scaleset.NotFoundError):
		return false, nil
	case err != nil:
		s.rest.failure(ctx, opScaleSet)
		return false, failed("scale set "+strconv.Itoa(ss.ID)+" of "+scope.Name, err)
	}
	return got != nil && got.Name == ss.Profile, nil
}

// JIT registers runner name in ss, a scale set of scope. A failure is
// counted as a jit error.
func (s *ScaleSets) JIT(ctx context.Context, scope *config.Scope, ss ScaleSet, name string) (JIT, error) {
	c, err := s.client(ctx, s.scope(scope))
	if err != nil {
		return JIT{}, err
	}
	j, err := c.GenerateJitRunnerConfig(ctx, &scaleset.RunnerScaleSetJitRunnerSetting{Name: name}, ss.ID)
	if err == nil && (j == nil || j.Runner == nil || j.EncodedJITConfig == "") {
		err = errors.New("the answer carries no runner or config")
	}
	if err != nil {
		s.rest.failure(ctx, opJIT)
		return JIT{}, failed("JIT config in "+scope.Name, err)
	}
	return JIT{Config: j.EncodedJITConfig, RunnerID: int64(j.Runner.ID)}, nil
}

// RemoveRunner deletes registration id from scope; one already gone counts
// as removed. It answers ErrRunnerBusy while the runner holds a job, and any
// other failure, counted as a scale set error, keeps the container.
func (s *ScaleSets) RemoveRunner(ctx context.Context, scope *config.Scope, id int64) error {
	c, err := s.client(ctx, s.scope(scope))
	if err != nil {
		return err
	}
	switch err := c.RemoveRunner(ctx, id); {
	case err == nil, errors.Is(err, scaleset.NotFoundError), errors.Is(err, scaleset.RunnerNotFoundError):
		return nil
	case errors.Is(err, scaleset.JobStillRunningError):
		return ErrRunnerBusy
	default:
		s.rest.failure(ctx, opScaleSet)
		return failed("removing a runner in "+scope.Name, err)
	}
}

// failed is a scaleset error at the package edge: what, then a class read
// from the error, never its text, which scaleset v0.5.0 builds from
// GitHub's answer body
// (https://github.com/actions/scaleset/blob/v0.5.0/errors.go#L223-L244).
// No scaleset type is left to match. A forgeapi error stays matchable,
// its text being the library's own, and so does a context error, wrapped
// as the bare sentinel.
func failed(what string, err error) error {
	if fe, ok := errors.AsType[*forgeapi.Error](err); ok {
		return fmt.Errorf("github: %s: %w", what, fe)
	}
	for _, c := range []error{context.Canceled, context.DeadlineExceeded} {
		if errors.Is(err, c) {
			return fmt.Errorf("github: %s: %w", what, c)
		}
	}
	return fmt.Errorf("github: %s: %s", what, classOf(err))
}

// classOf names a scaleset error by what it types or numbers: a rate
// limit, an answered status, no answer, or an answer that did not decode.
func classOf(err error) string {
	if rl, ok := errors.AsType[*scaleset.RateLimitError](err); ok {
		return rl.Kind.String() + " rate limit, status " + strconv.Itoa(rl.StatusCode)
	}
	if status := statusOf(err); status != 0 {
		return "status " + strconv.Itoa(status)
	}
	if _, ok := errors.AsType[*url.Error](err); ok {
		return "no answer"
	}
	if _, ok := errors.AsType[*json.SyntaxError](err); ok {
		return "an answer that did not decode"
	}
	if _, ok := errors.AsType[*json.UnmarshalTypeError](err); ok {
		return "an answer that did not decode"
	}
	return "no status"
}

// statusOf reads the HTTP status scaleset v0.5.0 writes first in an
// answered request's error text, `(status="403 Forbidden"`, since it types
// only some statuses
// (https://github.com/actions/scaleset/blob/v0.5.0/errors.go#L190); 0 where
// the text carries none.
func statusOf(err error) int {
	_, rest, found := strings.Cut(err.Error(), `(status="`)
	if !found || len(rest) < 3 {
		return 0
	}
	status, perr := strconv.Atoi(rest[:3])
	if perr != nil || status < 100 || status > 599 {
		return 0
	}
	return status
}
