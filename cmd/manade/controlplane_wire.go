package main

import (
	"context"
	"log/slog"
	"slices"
	"time"

	"github.com/cplieger/manade/internal/config"
	"github.com/cplieger/manade/internal/github"
	"github.com/cplieger/manade/internal/hostapi"
	"github.com/cplieger/manade/internal/hostlink"
	"github.com/cplieger/manade/internal/obs"
	"github.com/cplieger/manade/internal/pool"
	"github.com/cplieger/manade/internal/serving"
	"github.com/cplieger/manade/internal/store"
)

// githubSide is the pool's GitHub side under the environment's credential,
// nil with none, which serves no scope.
func githubSide(gh *config.GitHub, m *obs.Metrics, log *slog.Logger) (*pool.GitHub, error) {
	if !gh.Set() {
		return nil, nil
	}
	tr, err := github.NewTransport(gh.Proxy)
	if err != nil {
		return nil, err
	}
	rest, err := github.NewREST(gh, tr, m, log)
	if err != nil {
		return nil, err
	}
	return &pool.GitHub{ScaleSets: github.NewScaleSets(gh, tr, rest, version), REST: rest, Sweep: github.NewSweep(rest)}, nil
}

// served is what the pool serves at GitHub.
type served struct {
	places *serving.Places
	scopes []config.Scope
	repos  []config.Repo
}

// servedNow works out whose jobs the pool runs under set, by what was last read at
// GitHub, and keeps it.
func servedNow(ctx context.Context, st *store.Store, set *config.Settings, seen *atGitHub) (*served, error) {
	before, err := st.Serves(ctx)
	if err != nil {
		return nil, err
	}
	rows := serving.Next(before, set, seen.repositories, time.Now().UTC().Truncate(time.Millisecond))
	if !slices.Equal(rows, before) {
		if err := st.SaveServes(ctx, rows); err != nil {
			return nil, err
		}
	}
	places := serving.NewPlaces(seen.accounts, seen.repositories, set.Pool.Name)
	scopes, repos := places.Serve(rows, set)
	return &served{scopes: scopes, repos: repos, places: places}, nil
}

// poolSettings answers settings set as the pool reads them, for a pool that
// serves at, with the part of each host. A profile a rule stops is in
// none of it; each finding is logged.
func poolSettings(set *config.Settings, at *served, revision uint64, gh *pool.GitHub, log *slog.Logger) (*pool.Settings, error) {
	cfg := set.Config(at.scopes, at.repos)
	for _, f := range config.Check(set, nil) {
		switch {
		case f.Stops != "":
			log.Error("A profile runs nowhere until its settings are repaired", "profile", f.Stops, "finding", f.String())
			cfg.Profiles = slices.DeleteFunc(cfg.Profiles, func(p config.Profile) bool { return p.Name == f.Stops })
		case f.StopsHost():
			log.Error("A host takes no job until its settings are repaired", "finding", f.String())
		default:
			log.Warn("A setting is outside what this version takes, so somebody should look at it", "finding", f.String())
		}
	}
	sections := make(map[string]pool.Section, len(cfg.Hosts))
	for i := range cfg.Hosts {
		part, err := cfg.Part(&cfg.Hosts[i])
		if err != nil {
			return nil, err
		}
		sec := hostapi.Section{Revision: hostapi.Revision(revision), Settings: part} //nolint:gosec // G115: revisions count from 1
		hash, err := sec.Hash()
		if err != nil {
			return nil, err
		}
		sections[cfg.Hosts[i].Name] = pool.Section{Hash: hash, Body: sec}
	}
	return &pool.Settings{Config: cfg, GitHub: gh, Sections: sections, Place: at.places.Scope, Revision: revision}, nil
}

// hostLinks answers the pool each connected host's API.
type hostLinks struct{ srv *hostlink.Server }

var _ pool.Links = hostLinks{}

func (h hostLinks) Host(name string) (pool.HostAPI, bool) {
	l, ok := h.srv.Link(name)
	if !ok {
		// A nil *hostapi.Client in the interface would not be nil.
		return nil, false
	}
	return l.API, true
}

// scaleSetRecords is the store's scale-set records as the pool reads them.
type scaleSetRecords struct{ st *store.Store }

func (r scaleSetRecords) ScaleSets(ctx context.Context) ([]github.ScaleSet, error) {
	recs, err := r.st.ScaleSets(ctx)
	if err != nil {
		return nil, err
	}
	out := make([]github.ScaleSet, len(recs))
	for i, rec := range recs {
		out[i] = github.ScaleSet{Scope: rec.Scope, Profile: rec.Profile, ID: rec.ID}
	}
	return out, nil
}

func (r scaleSetRecords) RecordScaleSets(ctx context.Context, sets []github.ScaleSet, at time.Time) error {
	recs := make([]store.ScaleSet, len(sets))
	for i, ss := range sets {
		recs[i] = store.ScaleSet{EnsuredAt: at, Scope: ss.Scope, Profile: ss.Profile, ID: ss.ID}
	}
	return r.st.RecordScaleSets(ctx, recs)
}

func (r scaleSetRecords) DropScaleSet(ctx context.Context, ss github.ScaleSet, at time.Time) error {
	return r.st.DropScaleSet(ctx, store.ScaleSet{Scope: ss.Scope, Profile: ss.Profile, ID: ss.ID}, at)
}

// routeRecords is the store's route records as the pool reads them.
type routeRecords struct{ st *store.Store }

func (r routeRecords) Routes(ctx context.Context) ([]pool.Route, error) {
	recs, err := r.st.Routes(ctx)
	if err != nil {
		return nil, err
	}
	out := make([]pool.Route, len(recs))
	for i, rec := range recs {
		out[i] = pool.Route{Repo: rec.Repo, Variable: rec.Variable, Value: rec.Value}
	}
	return out, nil
}

func (r routeRecords) RecordRoute(ctx context.Context, rt pool.Route, at time.Time) error {
	return r.st.RecordRoute(ctx, &store.Route{WrittenAt: at, Repo: rt.Repo, Variable: rt.Variable, Value: rt.Value})
}

// settleLog logs each stop the pool read as ended: with no settings store
// yet, nothing can write the stop off, so the pool keeps it.
type settleLog struct{ log *slog.Logger }

func (s settleLog) Settle(rev uint64, ended []pool.Stop) {
	for _, st := range ended {
		s.log.Info("A repository that leaves a profile has no queued or assigned job of it left", "revision", rev, "repository", st.Name, "profile", st.Profile)
	}
}
