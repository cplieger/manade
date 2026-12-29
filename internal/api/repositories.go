package api

import (
	"cmp"
	"context"
	"errors"
	"net/http"
	"reflect"
	"slices"
	"strconv"
	"strings"

	"github.com/cplieger/access"
	"github.com/cplieger/go/errcode"
	"github.com/cplieger/go/httpwire"
	"github.com/cplieger/manade/internal/codes"
	"github.com/cplieger/manade/internal/config"
	"github.com/cplieger/manade/internal/pool"
	"github.com/cplieger/manade/internal/serving"
	"github.com/cplieger/manade/internal/store"
	"github.com/cplieger/manade/internal/wire"
)

type (
	repositoryCall     = httpwire.Call[wire.RepositoryParams, httpwire.None, httpwire.None, httpwire.None]
	repositoryListCall = httpwire.Call[httpwire.None, wire.RepositoriesQuery, httpwire.None, httpwire.None]
)

func repositories(o *Options) ([]httpwire.Endpoint, []httpwire.Binding) {
	params, view := reflect.TypeFor[wire.RepositoryParams](), reflect.TypeFor[wire.RepositoryView]()
	const one = "/repositories/{id}"
	rows := []httpwire.Endpoint{
		{
			Name: "repositories.list", Method: http.MethodGet, Path: "/repositories", Access: scoped(access.RightView), List: true,
			Summary: "List the repositories", Description: "Answers each repository by name: every one that a key for GitHub reaches, and those that are served or still leaving though none reaches them any more. Each says whether manade runs its jobs, with which kinds of job, and what stands in the way.",
			Query: reflect.TypeFor[wire.RepositoriesQuery](), Response: reflect.TypeFor[httpwire.List[wire.RepositoryView]](),
		},
		{
			Name: "repositories.get", Method: http.MethodGet, Path: one, Access: scoped(access.RightView),
			Summary: "Read a repository", Description: "Answers one repository, by GitHub's number of it, as repositories.list does.",
			Params: params, Response: view, Codes: []errcode.Code{codes.RepositoryNotFound},
		},
		{
			Name: "repositories.save", Method: http.MethodPut, Path: one, Access: scoped(access.RightSettings), IfMatch: true,
			Summary: "Save a repository", Description: "Saves whether manade runs the jobs of a repository, its usual kind of job, and whether manade keeps the runner variable. A repository that is no longer served gets no new job here. Its last ones end by themselves, and until then it stands under leaving.",
			Params: params, Request: reflect.TypeFor[wire.SaveRepository](), Response: view, Codes: saves(codes.RepositoryNotFound),
		},
	}
	for i := range rows {
		rows[i].Owners = entryOwners()
	}
	return rows, []httpwire.Binding{
		httpwire.Bind("repositories.list", func(ctx context.Context, c repositoryListCall) (httpwire.List[wire.RepositoryView], error) {
			all, err := repositoryViews(ctx, o)
			if err != nil {
				return httpwire.List[wire.RepositoryView]{}, err
			}
			return page(c, "repositories.list", all)
		}),
		httpwire.Bind("repositories.get", func(ctx context.Context, c repositoryCall) (wire.RepositoryView, error) {
			return repositoryView(ctx, o, c.Params.ID)
		}),
		httpwire.Bind("repositories.save", func(ctx context.Context, c httpwire.Call[wire.RepositoryParams, httpwire.None, wire.SaveRepository, httpwire.None]) (wire.RepositoryView, error) {
			return saveRepository(ctx, o, c.Params.ID, c.IfMatch, &c.Body.Value)
		}),
	}
}

func saveRepository(ctx context.Context, o *Options, id wire.GitHubID, tag string, v *wire.RepositorySettings) (wire.RepositoryView, error) {
	key := config.RepositoryKey(int64(id))
	err := saveEntry(ctx, o, &store.EntryEdit{Entry: repositoryEntry(key), Whole: true, Tag: tag}, func(set *config.Settings) error {
		if !v.Served {
			delete(set.Repositories, key)
			return nil
		}
		if set.Repositories == nil {
			set.Repositories = map[string]config.Repository{}
		}
		set.Repositories[key] = config.Repository{DefaultProfile: v.DefaultProfile, WriteVariable: v.WriteVariable}
		return nil
	})
	if err != nil && (v.Served || !isMissing(err)) {
		return wire.RepositoryView{}, err
	}
	r, err := repositoryView(ctx, o, id)
	if isMissing(err) && !v.Served { // no key reaches it, so nothing of it is left
		return wire.RepositoryView{ID: id, Running: true, State: wire.RepositoryState{Profiles: []string{}, Leaving: []wire.Leaving{}}}, nil
	}
	return r, err
}

func isMissing(err error) bool {
	e, ok := errors.AsType[*httpwire.Error](err)
	return ok && e.Code == codes.RepositoryNotFound
}

func repositoryEntry(key string) store.Entry { return store.Entry(config.RepositoryPath(key)) }

func repositoryView(ctx context.Context, o *Options, id wire.GitHubID) (wire.RepositoryView, error) {
	all, err := repositoryViews(ctx, o)
	if err != nil {
		return wire.RepositoryView{}, err
	}
	i := slices.IndexFunc(all, func(r wire.RepositoryView) bool { return r.ID == id })
	if i < 0 {
		return wire.RepositoryView{}, missing(repositoryEntry(config.RepositoryKey(int64(id))))
	}
	return all[i], nil
}

func repositoryViews(ctx context.Context, o *Options) ([]wire.RepositoryView, error) {
	known, err := o.Store.Overview(ctx)
	if err != nil {
		return nil, err
	}
	snap, names := o.Pool.Snapshot(), namesOf(&known)
	reached := map[int64]*serving.Repository{}
	for i := range known.Repositories {
		reached[known.Repositories[i].ID] = &known.Repositories[i]
	}
	all := everyRepository(&known)
	out := make([]wire.RepositoryView, 0, len(all))
	for _, id := range all {
		key := config.RepositoryKey(id)
		set, served := known.Settings.Settings.Repositories[key]
		v := wire.RepositoryView{
			ID: wire.GitHubID(id), Name: names[id], Tag: known.Tags[repositoryEntry(key)], Invalid: unread(&known, repositoryEntry(key)), Running: snap.Revision == known.Settings.Revision,
			Value: wire.RepositorySettings{Served: served, DefaultProfile: set.DefaultProfile, WriteVariable: set.WriteVariable},
			State: wire.RepositoryState{Profiles: []string{}, Leaving: []wire.Leaving{}},
		}
		if r := reached[id]; r != nil {
			v.Reached, v.Private = true, r.Private
		}
		uses(&v.State, &known, &snap, id)
		out = append(out, v)
	}
	slices.SortStableFunc(out, func(a, b wire.RepositoryView) int {
		return cmp.Or(strings.Compare(a.Name, b.Name), cmp.Compare(a.ID, b.ID))
	})
	return out, nil
}

// everyRepository is the number of each one that a key reaches, that the settings name
// or that is still leaving.
func everyRepository(o *store.Overview) (ids []int64) {
	for i := range o.Repositories {
		ids = append(ids, o.Repositories[i].ID)
	}
	for key := range o.Settings.Settings.Repositories {
		_, number, _ := strings.Cut(key, ":")
		if id, err := strconv.ParseInt(number, 10, 64); err == nil {
			ids = append(ids, id)
		}
	}
	for _, r := range o.Serves {
		ids = append(ids, r.Repository)
	}
	slices.Sort(ids)
	return slices.Compact(ids)
}

// uses fills s with the kinds of job that repository id uses and leaves.
func uses(s *wire.RepositoryState, o *store.Overview, snap *pool.Snapshot, id int64) {
	for _, r := range o.Serves {
		if r.Repository != id {
			continue
		}
		if r.Leaving.IsZero() {
			s.Profiles = append(s.Profiles, r.Profile)
			continue
		}
		l, key := wire.Leaving{Profile: r.Profile, Since: r.Leaving, Ended: !r.Out.IsZero()}, serving.RepoKey(r.Account, id)
		if i := slices.IndexFunc(snap.Stops, func(st pool.Stop) bool { return st.Repo == key && st.Profile == r.Profile }); i >= 0 {
			l.Jobs = int32(min(snap.Stops[i].Queued+snap.Stops[i].Assigned, 1<<31-1)) //nolint:gosec // G115: bounded here
		}
		s.Leaving = append(s.Leaving, l)
	}
	i := slices.IndexFunc(snap.Repos, func(r pool.RepoStatus) bool { return strings.HasSuffix(r.Repo, "/"+strconv.FormatInt(id, 10)) })
	if i < 0 {
		return
	}
	r := &snap.Repos[i]
	if s.ReadAt = r.ReadAt; r.Route.State != "" {
		s.Variable = &wire.Variable{Name: r.Route.Variable, Value: r.Route.Value, State: wire.VariableState(r.Route.State)}
	}
}
