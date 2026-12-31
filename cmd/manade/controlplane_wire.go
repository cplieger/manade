package main

import (
	"context"
	"log/slog"
	"slices"
	"time"

	"github.com/cplieger/manade/internal/config"
	"github.com/cplieger/manade/internal/enrol"
	"github.com/cplieger/manade/internal/github"
	"github.com/cplieger/manade/internal/hostapi"
	"github.com/cplieger/manade/internal/hostlink"
	"github.com/cplieger/manade/internal/pool"
	"github.com/cplieger/manade/internal/settings"
	"github.com/cplieger/manade/internal/status"
	"github.com/cplieger/manade/internal/store"
)

// stops names the profiles that run nowhere and the hosts that get no settings.
type stops struct{ profiles, hosts map[string]bool }

// stoppedBy answers what the findings against st stop, and logs each of them. A host
// judges its settings itself, but cannot know that a field of them was lost: with a
// block list gone its jobs would reach more than somebody chose.
func stoppedBy(st *settings.State, log *slog.Logger) (out stops) {
	out = stops{profiles: map[string]bool{}, hosts: map[string]bool{}}
	found := config.Check(st.Settings, nil)
	for i := range st.Lost {
		f, told := &st.Lost[i], false
		// What a rule has against a field that was lost follows from that.
		found = slices.DeleteFunc(found, func(other config.Finding) bool { return other.Path == f.Path })
		for name := range st.Settings.Hosts {
			if f.OfHost(name) {
				log.Error("settings.host.unreadable", "detail", "the host takes no job until somebody saves the setting that this version cannot read", "host", name, "finding", f.String())
				out.hosts[name], told = true, true
			}
		}
		if !told {
			found = append(found, *f)
		}
	}
	for i := range found {
		switch f := &found[i]; {
		case f.Stops != "":
			log.Error("settings.profile.invalid", "detail", "the profile runs nowhere until its settings are repaired", "profile", f.Stops, "finding", f.String())
			out.profiles[f.Stops] = true
		case f.StopsHost():
			log.Error("settings.host.invalid", "detail", "the host takes no job until its settings are repaired", "finding", f.String())
		default:
			log.Warn("settings.value.outside", "detail", "the setting is outside what this version takes, so somebody should look at it", "finding", f.String())
		}
	}
	return out
}

// poolSettings answers set as the pool reads it, for a pool that serves at, with
// the part of each host. No profile of stopped is in any of it, and a host of it has
// no part, without which it takes no job.
func poolSettings(set *config.Settings, at *served, stopped stops) (*pool.Settings, error) {
	cfg := set.Config(at.scopes, at.repos)
	cfg.Profiles = slices.DeleteFunc(cfg.Profiles, func(p config.Profile) bool { return stopped.profiles[p.Name] })
	sections := make(map[string]pool.Section, len(cfg.Hosts))
	for i := range cfg.Hosts {
		if stopped.hosts[cfg.Hosts[i].Name] {
			continue
		}
		part, err := cfg.Part(&cfg.Hosts[i])
		if err != nil {
			return nil, err
		}
		sec := hostapi.Section{Revision: hostapi.Revision(at.revision), Settings: part} //nolint:gosec // G115: revisions count from 1
		hash, err := sec.Hash()
		if err != nil {
			return nil, err
		}
		sections[cfg.Hosts[i].Name] = pool.Section{Hash: hash, Body: sec}
	}
	return &pool.Settings{Config: cfg, Sides: at.sides, Sections: sections, Out: at.out, Revision: at.revision, Unconfirmed: !at.confirmed}, nil
}

// hostLinks answers the pool each connected host's API.
type hostLinks struct {
	srv   *hostlink.Server
	enrol *enrol.Enrol
}

// letGoWait bounds the wait for a host's name, which an enrolment under it holds.
const letGoWait = 10 * time.Second

func (h hostLinks) LetGo(ctx context.Context, name string) {
	ctx, cancel := context.WithTimeout(ctx, letGoWait)
	defer cancel()
	h.enrol.LetGo(ctx, name)
}

// factsNow is f with what the store knows, and f alone with an error.
func factsNow(ctx context.Context, st *store.Store, f *status.Facts) (*status.Facts, error) {
	known, err := st.Overview(ctx)
	if err != nil {
		return f, err
	}
	f.Known, f.Reach = &known, st.Reach()
	f.Reach["backups"] = f.Backups.Reach
	f.Files, _ = st.Files(ctx) // of a file that cannot be asked it has what is known, and names the rest
	return f, nil
}

// poolNow is the pool as the API sees it.
type poolNow struct {
	*pool.Registry
	feed *feed
}

// Running is false until the first settings have been tried, which asks GitHub.
func (p poolNow) Running(ctx context.Context) bool { return p.feed.runs(ctx) && p.Snapshot().Booted }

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
		out[i] = github.ScaleSet{Scope: rec.Scope, Profile: rec.Profile, ID: rec.ID, Group: rec.Group}
	}
	return out, nil
}

func (r scaleSetRecords) RecordScaleSets(ctx context.Context, sets []github.ScaleSet, at time.Time) error {
	recs := make([]store.ScaleSet, len(sets))
	for i, ss := range sets {
		recs[i] = store.ScaleSet{EnsuredAt: at, Scope: ss.Scope, Profile: ss.Profile, ID: ss.ID, Group: ss.Group}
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
