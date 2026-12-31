package api

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"reflect"
	"slices"
	"strconv"
	"strings"

	"github.com/cplieger/access"
	"github.com/cplieger/go/core/errcode"
	"github.com/cplieger/go/httpwire"
	"github.com/cplieger/manade/internal/codes"
	"github.com/cplieger/manade/internal/config"
	"github.com/cplieger/manade/internal/pool"
	"github.com/cplieger/manade/internal/serving"
	"github.com/cplieger/manade/internal/signin"
	"github.com/cplieger/manade/internal/store"
	"github.com/cplieger/manade/internal/wire"
)

type (
	repositoryCall     = httpwire.Call[wire.RepositoryParams, httpwire.None, httpwire.None, httpwire.None]
	repositoryListCall = httpwire.Call[httpwire.None, wire.RepositoriesQuery, httpwire.None, httpwire.None]
	repositoryRows     = wire.Rows[wire.RepositoryView]
)

func repositories(o *Options) ([]httpwire.Endpoint, []httpwire.Binding) {
	params, view := reflect.TypeFor[wire.RepositoryParams](), reflect.TypeFor[wire.RepositoryView]()
	const one = "/repositories/{id}"
	rows := []httpwire.Endpoint{
		{
			Name: "repositories.list", Method: http.MethodGet, Path: "/repositories", Access: scoped(access.RightView), List: true, Searches: []string{fieldName}, Changes: []string{listRepositories},
			Summary: "List the repositories", Description: "Answers each repository by name: every one that a key for GitHub reaches, and those that are served or still leaving though none reaches them any more. Each says whether manade runs its jobs, with which kinds of job, and what stands in the way.",
			Query: reflect.TypeFor[wire.RepositoriesQuery](), Response: reflect.TypeFor[repositoryRows](),
		},
		{
			Name: "repositories.get", Method: http.MethodGet, Path: one, Access: scoped(access.RightView), Changes: []string{listRepositories},
			Summary: "Read a repository", Description: "Answers one repository, by GitHub's number of it, as repositories.list does.",
			Params: params, Response: view, Codes: []errcode.Code{codes.RepositoryNotFound},
		},
		{
			Name: "repositories.save", Method: http.MethodPut, Path: one, Access: scoped(access.RightSettings), IfMatch: true,
			Summary: "Save a repository", Description: "Saves whether manade runs the jobs of a repository, its usual kind of job, and whether manade keeps the runner variable. A repository that is no longer served gets no new job here. Its last ones end by themselves, and until then it stands under leaving. While its account has all_repositories (accounts.save), it goes on being served.",
			Params: params, Request: reflect.TypeFor[wire.SaveRepository](), Response: view, Codes: saves(codes.RepositoryNotFound),
		},
		{
			Name: "repositories.save_many", Method: http.MethodPost, Path: "/repositories/save-many", Access: scoped(access.RightSettings), MaxBody: 256 << 10,
			Summary: "Save several repositories", Description: "Does what repositories.save does with each of them, all together or not at all, and answers them as they are then, in the order they were sent. Where somebody has saved one of them since it was read, nothing is saved, and the refusal names the tag of each of those with the code row_stale. Its fields begin with the place of the row, from 0, such as items\\[3\\].value.default_profile for the fourth.",
			Query: reflect.TypeFor[wire.SaveManyQuery](), Request: reflect.TypeFor[wire.SaveRepositories](), Response: reflect.TypeFor[wire.SavedRepositories](), Codes: saves(httpwire.CodeStaleVersion, codeRowStale),
		},
		{
			Name: "repositories.stop_now", Method: http.MethodPost, Path: one + "/stop-now", Access: scoped(signin.RightJobs), Status: http.StatusAccepted,
			Summary: "End the last jobs of a repository", Description: "Ends the jobs of a repository on the kinds of job that it leaves, so that it is gone there at once. GitHub calls them failed. Those on a kind that goes on serving it run on. The answer comes at once, and leaving in repositories.get says how many are left. Without such jobs it changes nothing.",
			Params: params, Response: view, Codes: []errcode.Code{codes.RepositoryNotFound, codes.PoolBehind},
		},
	}
	for i := range rows {
		rows[i].Owners = entryOwners()
	}
	return rows, []httpwire.Binding{
		httpwire.Bind("repositories.list", func(ctx context.Context, c repositoryListCall) (repositoryRows, error) {
			all, err := repositoryViews(ctx, o)
			if err != nil {
				return repositoryRows{}, err
			}
			q := &c.Query
			served := make([]string, len(q.Served))
			for i, yes := range q.Served {
				served[i] = strconv.FormatBool(yes)
			}
			all, counts := narrowed(all, func(r *repository) bool { return q.Q.Finds(r.Name) }, []filter[repository]{
				{name: byAccount, want: texts(q.Account), of: func(r *repository) string { return r.Account }},
				{name: "served", want: served, of: func(r *repository) string { return strconv.FormatBool(r.Value.Served || r.ByAccount) }},
			}, q.Counts)
			rows, err := offered(ctx, c, "repositories.list", all, (*repository).place, q.Offers, (*repository).offer, func(r *repository) wire.RepositoryView { return r.RepositoryView })
			return repositoryRows{List: rows, Counted: counts}, err
		}),
		httpwire.Bind("repositories.get", func(ctx context.Context, c repositoryCall) (wire.RepositoryView, error) {
			return repositoryView(ctx, o, c.Params.ID)
		}),
		httpwire.Bind("repositories.save", func(ctx context.Context, c httpwire.Call[wire.RepositoryParams, httpwire.None, wire.SaveRepository, httpwire.None]) (wire.RepositoryView, error) {
			return saveRepository(ctx, o, c.Params.ID, c.IfMatch, &c.Body.Value)
		}),
		httpwire.Bind("repositories.save_many", func(ctx context.Context, c httpwire.Call[httpwire.None, wire.SaveManyQuery, wire.SaveRepositories, httpwire.None]) (wire.SavedRepositories, error) {
			return saveRepositories(ctx, o, c.Body.Items, c.Query.Offers)
		}),
		httpwire.Bind("repositories.stop_now", func(ctx context.Context, c repositoryCall) (wire.RepositoryView, error) {
			r, err := repositoryAt(ctx, o, c.Params.ID)
			if err != nil {
				return wire.RepositoryView{}, err
			}
			if err := stopAll(ctx, o, repositoryEntry(config.RepositoryKey(int64(c.Params.ID))), func() int { return o.Pool.StopLeaving(r.key) }); err != nil {
				return wire.RepositoryView{}, err
			}
			return repositoryView(ctx, o, c.Params.ID)
		}),
	}
}

func saveRepository(ctx context.Context, o *Options, id wire.GitHubID, tag string, v *wire.RepositorySettings) (wire.RepositoryView, error) {
	key := config.RepositoryKey(int64(id))
	err := saveEntry(ctx, o, &store.EntryEdit{Entry: repositoryEntry(key), Whole: true, Tag: tag}, func(set *config.Settings) error {
		setRepository(set, key, v)
		return nil
	})
	if err != nil && (v.Served || !isMissing(err)) {
		return wire.RepositoryView{}, err
	}
	r, err := repositoryView(ctx, o, id)
	if isMissing(err) && !v.Served {
		left := nothingLeft(id)
		err = left.offer(ctx)
		return left.RepositoryView, err
	}
	return r, err
}

func setRepository(set *config.Settings, key string, v *wire.RepositorySettings) {
	if !v.Served {
		delete(set.Repositories, key)
		return
	}
	if set.Repositories == nil {
		set.Repositories = map[string]config.Repository{}
	}
	set.Repositories[key] = config.Repository{DefaultProfile: v.DefaultProfile, WriteVariable: v.WriteVariable}
}

// nothingLeft is a repository that no key reaches and that is served no more.
func nothingLeft(id wire.GitHubID) *repository {
	return &repository{ID: id, Running: true, State: wire.RepositoryState{Profiles: []string{}, Leaving: []wire.Leaving{}}}
}

// entriesOf are the entries of items, and the place of each. No repository may stand there
// twice.
func entriesOf(items []wire.RepositoryItem) (rows []store.EntryTag, at map[store.Entry]int, err error) {
	at = map[store.Entry]int{}
	var twice []errcode.Field
	for i := range items {
		entry := repositoryEntry(config.RepositoryKey(int64(items[i].ID)))
		if _, there := at[entry]; there {
			twice = append(twice, errcode.Field{Path: fmt.Sprintf("items[%d].id", i), Code: errcode.FieldDuplicate})
		}
		rows, at[entry] = append(rows, store.EntryTag{Entry: entry, Tag: items[i].Tag}), i
	}
	if len(twice) > 0 {
		return nil, nil, &httpwire.Error{Code: httpwire.CodeInvalidBody, Message: "a repository stands there twice", Fields: twice}
	}
	return rows, at, nil
}

// saveRepositories is repositories.save_many.
func saveRepositories(ctx context.Context, o *Options, items []wire.RepositoryItem, offers bool) (out wire.SavedRepositories, err error) {
	rows, at, err := entriesOf(items)
	if err != nil {
		return out, err
	}
	err = o.Store.EditEntries(ctx, actor(ctx), rows, func(set *config.Settings) error {
		for i := range items {
			setRepository(set, config.RepositoryKey(int64(items[i].ID)), &items[i].Value)
		}
		return nil
	})
	if err != nil {
		return out, refusedRows(err, at)
	}
	o.Pool.Running(ctx)
	all, err := repositoryViews(ctx, o)
	if err != nil {
		return out, err
	}
	out.Items = make([]wire.RepositoryView, len(items))
	for i := range items {
		r := nothingLeft(items[i].ID)
		if k := slices.IndexFunc(all, func(r repository) bool { return r.ID == items[i].ID }); k >= 0 {
			r = &all[k]
		}
		if offers {
			if err := r.offer(ctx); err != nil {
				return out, err
			}
		}
		out.Items[i] = r.RepositoryView
	}
	return out, nil
}

func isMissing(err error) bool {
	e, ok := errors.AsType[*httpwire.Error](err)
	return ok && (e.Code == codes.RepositoryNotFound || e.Code == codes.AccountNotFound)
}

func repositoryEntry(key string) store.Entry { return store.Entry(config.RepositoryPath(key)) }

// repository is a repository, with the pool's key of it and how many jobs it has on the
// kinds that it leaves.
type repository struct {
	key string
	wire.RepositoryView
	running int
}

func (r *repository) place() string { return fmt.Sprintf("%s %020d", r.Name, r.ID) }

func (r *repository) offer(ctx context.Context) (err error) {
	r.Offers, err = httpwire.OffersOf(ctx, wire.RepositoryOffers{StopNow: offerOf(offeredIf(r.running > 0))})
	return err
}

func repositoryView(ctx context.Context, o *Options, id wire.GitHubID) (wire.RepositoryView, error) {
	r, err := repositoryAt(ctx, o, id)
	if err == nil {
		err = r.offer(ctx)
	}
	return r.RepositoryView, err
}

func repositoryAt(ctx context.Context, o *Options, id wire.GitHubID) (*repository, error) {
	all, err := repositoryViews(ctx, o)
	if err != nil {
		return &repository{}, err
	}
	i := slices.IndexFunc(all, func(r repository) bool { return r.ID == id })
	if i < 0 {
		return &repository{}, missing(repositoryEntry(config.RepositoryKey(int64(id))))
	}
	return &all[i], nil
}

func repositoryViews(ctx context.Context, o *Options) ([]repository, error) {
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
	out := make([]repository, 0, len(all))
	for _, id := range all {
		key := config.RepositoryKey(id)
		set, served := known.Settings.Settings.Repositories[key]
		v := repository{
			ID: wire.GitHubID(id), Name: names[id], Tag: known.Tags[repositoryEntry(key)], Invalid: unread(&known, repositoryEntry(key)), Running: snap.Revision == known.Settings.Revision,
			Value: wire.RepositorySettings{Served: served, DefaultProfile: set.DefaultProfile, WriteVariable: set.WriteVariable},
			State: wire.RepositoryState{Profiles: []string{}, Leaving: []wire.Leaving{}},
		}
		if r := reached[id]; r != nil {
			v.Reached, v.Private, v.Account, v.AccountID = true, r.Private, accountIn(v.Name), wire.GitHubID(r.Account)
			if _, all := known.Settings.Settings.Accounts[config.AccountKey(r.Account)]; all && r.Private && !r.Archived {
				v.ByAccount = true
			}
			v.Archived = r.Archived
		}
		uses(&v, &known, &snap)
		out = append(out, v)
	}
	return saw(o, listRepositories, out), nil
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

// uses fills v with the kinds of job that it uses and leaves.
func uses(v *repository, o *store.Overview, snap *pool.Snapshot) {
	s, id := &v.State, int64(v.ID)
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
			st := &snap.Stops[i]
			l.Jobs, l.Running = count(st.Queued+st.Assigned), count(st.Running)
			v.key, v.running = st.Repo, v.running+st.Running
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
