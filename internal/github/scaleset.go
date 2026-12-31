package github

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"maps"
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
	"github.com/cplieger/forgeapi/v3/github/actions"
	"github.com/cplieger/go/core/textsafe"
	"github.com/cplieger/go/core/urlform"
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
	// ID is GitHub's number, 0 for one whose group alone is made.
	ID int
	// Group is the number of its runner group, 0 for the repository's own.
	Group int64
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
	// told holds, by place, the scale sets of others that the log has named last, and looked
	// when the other groups of an organization were looked through for them.
	told   map[string]string
	looked map[string]time.Time
	mu     sync.Mutex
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
		rest: r, key: gh.App, now: time.Now, byKey: map[string]*scopeClient{}, gh: gh, web: web, told: map[string]string{}, looked: map[string]time.Time{},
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

// Ensure finds each scale set of cfg that serves at by its number, or makes it,
// named for the profile with that name as its only label and runner updates off,
// and puts right one that differs; at an organization its runner group first. save
// takes each as soon as it is made, and nothing more is made where it fails. It
// touches none manade did not make: one with
// the name of a profile's is taken, which leaves that profile out. A failed call
// is counted as a scale set error.
func (s *ScaleSets) Ensure(ctx context.Context, cfg *config.Config, at *Stand, save func(ScaleSet) error) (sets []ScaleSet, taken map[string]Taken, err error) {
	c, err := s.client(ctx, s.scope(at.Scope))
	if err != nil {
		return nil, nil, err
	}
	if sets, taken, err = s.ensure(ctx, c, cfg, at, save); err != nil {
		s.rest.failure(ctx, opScaleSet)
		return nil, nil, failed("scale sets of "+at.Scope.Name, err)
	}
	return sets, taken, nil
}

func (s *ScaleSets) ensure(ctx context.Context, c *scaleset.Client, cfg *config.Config, at *Stand, save func(ScaleSet) error) (sets []ScaleSet, taken map[string]Taken, err error) {
	if at.Scope.Kind != config.ScopeOrg {
		return s.putAll(ctx, c, cfg, at, defaultGroupID, save)
	}
	profile := at.Scope.Profiles[0]
	ss, other, err := s.grouped(ctx, at, save)
	switch {
	case err != nil:
		return nil, nil, err
	case other != nil:
		return nil, map[string]Taken{profile: *other}, nil
	}
	with := *at
	with.Made = map[string]ScaleSet{profile: ss}
	return s.putAll(ctx, c, cfg, &with, int(ss.Group), save)
}

// lookAgain is how often the other groups of an organization are looked through.
const lookAgain = time.Hour

// LookAround names the scale sets in the other runner groups of an organization that take
// the jobs of its scopes, all, too, once an hour. GitHub gives a job to any of them, and one
// that an older version has left has nobody behind it.
func (s *ScaleSets) LookAround(ctx context.Context, all []*Stand) {
	at, now := &all[0].Scope.Place, s.now()
	s.mu.Lock()
	due := now.Sub(s.looked[at.Name]) >= lookAgain
	if due {
		s.looked[at.Name] = now
	}
	s.mu.Unlock()
	if !due {
		return
	}
	ctx, cancel := context.WithTimeout(ctx, requestTimeout)
	defer cancel()
	names, err := s.sameElsewhere(ctx, all)
	if err != nil {
		s.rest.failure(ctx, opScaleSet)
		return
	}
	s.name(at.Name, names)
}

func (s *ScaleSets) sameElsewhere(ctx context.Context, all []*Stand) (names []string, err error) {
	at := &all[0].Scope.Place
	c, err := s.client(ctx, s.scope(all[0].Scope))
	if err != nil {
		return nil, err
	}
	gh, err := s.rest.auth.forge(ctx, at)
	if err != nil {
		return nil, err
	}
	groups, err := groupsOf(ctx, gh, at.Owner)
	if err != nil {
		return nil, err
	}
	for i := range groups {
		g := &groups[i]
		if open, err := reaches(ctx, gh, at.Owner, g, all); err != nil {
			return nil, err
		} else if !open {
			continue
		}
		sets, err := c.ListRunnerScaleSets(ctx, int(g.ID))
		if err != nil {
			return nil, err
		}
		for j := range sets {
			if slices.ContainsFunc(all, func(at *Stand) bool { return takes(&sets[j], at.Scope.Profiles[0]) }) {
				names = append(names, g.Name+"/"+sets[j].Name)
			}
		}
	}
	return names, nil
}

// owns reports that manade made the runner group number for at.
func (at *Stand) owns(number int64) bool {
	for _, ss := range at.Made {
		if ss.Group == number {
			return true
		}
	}
	return false
}

// reaches reports that a job of one of the repositories of all can go to group g, which is
// none of manade's own.
func reaches(ctx context.Context, c *forgeapi.Client, org string, g *actions.RunnerGroup, all []*Stand) (bool, error) {
	if slices.ContainsFunc(all, func(at *Stand) bool { return at.owns(g.ID) }) {
		return false, nil
	}
	if g.Visibility != actions.VisibilitySelected {
		return true, nil
	}
	repos, err := groupRepos(ctx, c, org, g.ID)
	return slices.ContainsFunc(repos, func(r forgeapi.Repository) bool {
		return slices.ContainsFunc(all, func(at *Stand) bool { return slices.Contains(at.Repos, r.ForgeID) })
	}), err
}

// takes reports that a job for name can go to set.
func takes(set *scaleset.RunnerScaleSet, name string) bool {
	return urlform.EqualASCIIFold(set.Name, name) || slices.ContainsFunc(set.Labels, func(l scaleset.Label) bool { return urlform.EqualASCIIFold(l.Name, name) })
}

// putAll finds or makes the scale set of each profile that serves at, in group.
func (s *ScaleSets) putAll(ctx context.Context, c *scaleset.Client, cfg *config.Config, at *Stand, group int, save func(ScaleSet) error) (sets []ScaleSet, taken map[string]Taken, err error) {
	all, err := c.ListRunnerScaleSets(ctx, group)
	if err != nil {
		return nil, nil, err
	}
	taken = map[string]Taken{}
	for i := range cfg.Profiles {
		p := cfg.Profiles[i].Name
		if !at.Scope.Serves(p) {
			continue
		}
		ss, other, err := put(ctx, c, all, group, at.Made[p], p)
		if other != nil {
			taken[p] = *other
			continue
		}
		ss.Scope, ss.Name, ss.Profile = at.Scope.Key, at.Scope.Name, p
		if err == nil && ss.ID != at.Made[p].ID {
			err = save(ss)
		}
		if err != nil {
			return nil, nil, err
		}
		sets = append(sets, ss)
	}
	if at.Scope.Kind != config.ScopeOrg { // there it has a group of its own
		s.strangers(at, all, sets, taken)
	}
	return sets, taken, nil
}

// strangers counts those of all that manade did not make and that are not among taken,
// such as what an older version has left under a name that nobody uses any more, and
// names them once: nobody else would, and only a person knows whether a workflow still
// asks for them.
func (s *ScaleSets) strangers(at *Stand, all []scaleset.RunnerScaleSet, ours []ScaleSet, taken map[string]Taken) {
	known := map[int64]bool{}
	for _, ss := range slices.AppendSeq(slices.Clone(ours), maps.Values(at.Made)) {
		known[int64(ss.ID)] = true
	}
	for _, t := range taken {
		known[t.ID] = true
	}
	var names []string
	for i := range all {
		if !known[int64(all[i].ID)] {
			names = append(names, all[i].Name)
		}
	}
	s.name(at.Scope.Name, names)
}

// name counts the scale sets of others at place, and names them where they are others than
// before.
func (s *ScaleSets) name(place string, names []string) {
	for i := range names {
		names[i] = textsafe.SanitizeSingleLineBounded(names[i], 128)
	}
	slices.Sort(names)
	said := strings.Join(names, " ")
	s.rest.rec.Foreign(place, len(names))
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.told[place] != said {
		s.told[place] = said
		if said != "" {
			s.rest.log.Warn("github.scale_set.foreign", "detail", "manade did not make them and works with none of them; delete them at GitHub if no workflow asks for them", "scope", place, "scale_sets", said)
		}
	}
}

// grouped answers what manade made at the organization at with the number of its
// runner group, which it finds or makes.
func (s *ScaleSets) grouped(ctx context.Context, at *Stand, save func(ScaleSet) error) (ScaleSet, *Taken, error) {
	ss := at.Made[at.Scope.Profiles[0]]
	number, other, err := s.rest.putGroup(ctx, at, ss.Group)
	if err != nil || other != nil || number == ss.Group {
		return ss, other, err
	}
	ss.Scope, ss.Name, ss.Profile, ss.Group = at.Scope.Key, at.Scope.Name, at.Scope.Profiles[0], number
	return ss, nil, save(ss)
}

// put finds the scale set named name by the number of made among all of group's,
// and puts it right, or makes it.
func put(ctx context.Context, c *scaleset.Client, all []scaleset.RunnerScaleSet, group int, made ScaleSet, name string) (ScaleSet, *Taken, error) {
	want := scaleset.RunnerScaleSet{
		Name: name, RunnerGroupID: group, Labels: []scaleset.Label{{Name: name, Type: "System"}},
		RunnerSetting: scaleset.RunnerSetting{DisableUpdate: true},
	}
	other := slices.IndexFunc(all, func(set scaleset.RunnerScaleSet) bool {
		return set.ID != made.ID && urlform.EqualASCIIFold(set.Name, name)
	})
	if i := slices.IndexFunc(all, func(set scaleset.RunnerScaleSet) bool { return made.ID != 0 && set.ID == made.ID && named(&set, name) }); i >= 0 {
		var err error
		if other >= 0 { // ours works as well under the name it has
			want.Name = all[i].Name
		}
		if all[i].Name != want.Name || !all[i].RunnerSetting.DisableUpdate {
			_, err = c.UpdateRunnerScaleSet(ctx, made.ID, &want)
		}
		return made, nil, err
	}
	if made.ID != 0 {
		// It can stand in another group, where it would draw jobs nobody serves, or have
		// other labels, which GitHub never changes.
		found, err := still(ctx, c, made.ID)
		if found {
			err = c.DeleteRunnerScaleSet(ctx, made.ID)
		}
		if err != nil {
			return ScaleSet{}, nil, err
		}
	}
	if other >= 0 {
		return ScaleSet{}, &Taken{ID: int64(all[other].ID), Name: all[other].Name}, nil
	}
	ctx, cancel := making(ctx)
	defer cancel()
	got, err := c.CreateRunnerScaleSet(ctx, &want)
	if err != nil {
		return ScaleSet{}, nil, err
	}
	made.ID = got.ID
	return made, nil, nil
}

// named reports that set takes the jobs for name and no others, as far as GitHub says.
func named(set *scaleset.RunnerScaleSet, name string) bool {
	return len(set.Labels) == 0 || len(set.Labels) == 1 && urlform.EqualASCIIFold(set.Labels[0].Name, name)
}

// Delete deletes ss, which manade made at scope, and then its runner group, where it
// has one that no other scale set stands in. What is gone already counts as deleted.
// A failure is counted as a scale set error, and [ErrHasJobs] is none.
func (s *ScaleSets) Delete(ctx context.Context, scope *config.Scope, ss ScaleSet) error {
	err := s.renamed(ctx, scope)
	if err == nil {
		err = s.remove(ctx, scope, ss)
		switch {
		case errors.Is(err, ErrHasJobs):
			return ErrHasJobs
		case err != nil:
			err = failed("deleting scale set "+strconv.Itoa(ss.ID)+" of "+scope.Name, err)
		}
	}
	if err != nil {
		s.rest.failure(ctx, opScaleSet)
	}
	return err
}

// ErrHasJobs is a scale set that GitHub has given jobs, which would wait for good if it were
// deleted. GitHub takes one back that nobody starts and gives it to another scale set of the
// name, or cancels it after a day.
var ErrHasJobs = errors.New("jobs wait at the scale set")

// renamed answers an error where scope's name can be another repository's or
// organization's now, at which a scale set's number would be one of that.
func (s *ScaleSets) renamed(ctx context.Context, scope *config.Scope) error {
	if scope.Kind == config.ScopeOrg {
		id, err := s.rest.organization(ctx, scope)
		if err == nil && id != scope.Account {
			err = errRenamed
		}
		return err
	}
	_, name, err := s.rest.repository(ctx, scope)
	if err == nil && !urlform.EqualASCIIFold(name, scope.Name) {
		err = errRenamed
	}
	return err
}

func (s *ScaleSets) remove(ctx context.Context, scope *config.Scope, ss ScaleSet) error {
	c, err := s.client(ctx, s.scope(scope))
	if err != nil {
		return err
	}
	if ss.ID != 0 {
		var set *scaleset.RunnerScaleSet
		set, err = setAt(ctx, c, ss.ID)
		switch {
		case set == nil:
		case set.Statistics == nil || set.Statistics.TotalAssignedJobs > 0: // GitHub has always said it so far
			err = ErrHasJobs
		default:
			err = c.DeleteRunnerScaleSet(ctx, ss.ID)
		}
		if err != nil {
			return err
		}
	}
	if ss.Group == 0 {
		return nil
	}
	others, err := c.ListRunnerScaleSets(ctx, int(ss.Group))
	if err != nil || len(others) > 0 {
		return err
	}
	forge, err := s.rest.auth.forge(ctx, &scope.Place)
	if err != nil {
		return err
	}
	return actions.DeleteRunnerGroup(ctx, forge, scope.Owner, ss.Group)
}

// still reports whether GitHub has scale set id. For a deleted one it answers not
// found, or 200 with nothing in it.
func still(ctx context.Context, c *scaleset.Client, id int) (bool, error) {
	got, err := setAt(ctx, c, id)
	return got != nil, err
}

// setAt is scale set id at GitHub, nil for one that is not there.
func setAt(ctx context.Context, c *scaleset.Client, id int) (*scaleset.RunnerScaleSet, error) {
	got, err := c.GetRunnerScaleSetByID(ctx, id)
	if errors.Is(err, scaleset.NotFoundError) || errors.Is(err, io.EOF) || got != nil && got.ID != id {
		return nil, nil
	}
	return got, err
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
