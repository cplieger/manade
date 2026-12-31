package api

import (
	"context"
	"fmt"
	"math"
	"net/http"
	"reflect"
	"time"

	"github.com/cplieger/access"
	"github.com/cplieger/go/core/errcode"
	"github.com/cplieger/go/httpwire"
	"github.com/cplieger/go/storewire"
	"github.com/cplieger/go/storewire/settingsapi"
	"github.com/cplieger/manade/internal/codes"
	"github.com/cplieger/manade/internal/config"
	"github.com/cplieger/manade/internal/pool"
	"github.com/cplieger/manade/internal/stats"
	"github.com/cplieger/manade/internal/store"
	"github.com/cplieger/manade/internal/wire"
)

func counted(o *Options) ([]httpwire.Endpoint, []httpwire.Binding) {
	owners, unknown := []*httpwire.Owner{storewire.Owner()}, []errcode.Code{codes.ZoneUnknown}
	return []httpwire.Endpoint{
		{
			Name: "stats.days", Method: http.MethodGet, Path: "/stats/days", Access: scoped(access.RightView), Owners: owners, Changes: []string{store.ListRuns, listToday},
			Summary: "Count the finished jobs day by day", Description: "Answers four charts of the last days: how many jobs ended and how long they ran, told apart by result, repository, kind of job or machine, and how long a job waited and ran. The last day is today, which is not over yet. The history keeps a job as long as the settings say, so an older day is empty.",
			Query: reflect.TypeFor[wire.DaysQuery](), Response: reflect.TypeFor[wire.DayStats](), Codes: unknown,
		},
		{
			Name: "stats.jobs", Method: http.MethodGet, Path: "/stats/jobs", Access: scoped(access.RightView), Owners: owners, List: true, Searches: searchedJobs, Changes: []string{store.ListRuns, listToday, listProfiles},
			Summary: "Count the finished jobs of each job", Description: "Answers each job of a workflow, the one that took the most time first: how often it ran and failed, how long it waited and ran, and what it used of the memory and the processors that its kind has. Memory is the highest of a look every second, and processors an average of each run, which says nothing on a short rush. A repository that was renamed is two. The order is that of the moment, so a job can change its place between two pages.",
			Query: reflect.TypeFor[wire.JobStatsQuery](), Response: reflect.TypeFor[wire.Rows[wire.JobStats]](), Codes: unknown,
		},
	}, []httpwire.Binding{
		httpwire.Bind("stats.days", func(ctx context.Context, c httpwire.Call[httpwire.None, wire.DaysQuery, httpwire.None, httpwire.None]) (out wire.DayStats, err error) {
			w, err := window(ctx, o, &c.Query.Counted)
			if err != nil {
				return out, err
			}
			days := stats.NewDays(w, splits[c.Query.By])
			err = each(ctx, o, &c.Query.Counted, nil, w, days.Add)
			if err != nil {
				return out, err
			}
			f, err := days.Frames()
			return wire.DayStats{Jobs: f.Jobs, RunnerTime: f.RunnerTime, Waited: f.Waited, Ran: f.Ran}, err
		}),
		httpwire.Bind("stats.jobs", func(ctx context.Context, c httpwire.Call[httpwire.None, wire.JobStatsQuery, httpwire.None, httpwire.None]) (none wire.Rows[wire.JobStats], err error) {
			w, err := window(ctx, o, &c.Query.Counted)
			if err != nil {
				return none, err
			}
			known, err := o.Store.Overview(ctx)
			if err != nil {
				return none, err
			}
			jobs, counts, err := jobsOf(ctx, o, &c.Query, w)
			if err != nil {
				return none, err
			}
			rows, err := offered(ctx, c, "stats.jobs", jobs.All(), jobPlace, false, nil, func(j *stats.Job) wire.JobStats {
				p := known.Settings.Settings.Profiles[j.Profile]
				return jobStats(j, &p)
			})
			return wire.Rows[wire.JobStats]{List: rows, Counted: counts}, err
		}),
	}
}

// splits is what each SplitBy says of a run, by result where none is asked for.
var splits = map[wire.SplitBy]func(*store.Run) string{
	"": result, "result": result,
	byRepository: func(r *store.Run) string { return r.Repository },
	byProfile:    func(r *store.Run) string { return r.Profile },
	byHost:       func(r *store.Run) string { return r.Host },
}

func result(r *store.Run) string { return string(resultOf(r)) }

func window(ctx context.Context, o *Options, q *wire.Counted) (*stats.Window, error) {
	zone, err := settingsapi.TimeZone(q.Zone).Location()
	switch {
	case q.Zone == "":
		if zone, err = o.Store.Zone(ctx); err != nil {
			return nil, err
		}
	case err != nil:
		return nil, &httpwire.Error{Code: codes.ZoneUnknown, Message: "there is no time zone of this name"}
	}
	days := int(q.Days)
	if days == 0 {
		days = 30
	}
	return stats.NewWindow(time.Now(), zone, days), nil
}

func each(ctx context.Context, o *Options, q *wire.Counted, pieces []string, w *stats.Window, add func(*store.Run)) error {
	return o.Store.EachRun(ctx, &store.RunsQuery{
		Accounts: texts(q.Account), Repositories: texts(q.Repository), Profiles: texts(q.Profile), Hosts: texts(q.Host), Pieces: pieces, From: w.From(),
	}, add)
}

// jobsOf counts the runs that q asks for, each to its job, and where q asks for that the
// jobs behind the filters.
func jobsOf(ctx context.Context, o *Options, q *wire.JobStatsQuery, w *stats.Window) (jobs stats.Jobs, counts httpwire.Counted, err error) {
	jobs = stats.Jobs{}
	add := func(r *store.Run) { jobs.Add(r, string(pool.ExitOOM)) }
	if !q.Counts {
		return jobs, counts, each(ctx, o, &q.Counted, q.Q.Pieces(), w, add)
	}
	s := newSieve([]filter[store.Run]{
		{name: byAccount, want: texts(q.Account), of: func(r *store.Run) string { return accountIn(r.Repository) }},
		{name: byRepository, want: texts(q.Repository), of: splits[byRepository]},
		{name: byProfile, want: texts(q.Profile), of: splits[byProfile]},
		{name: byHost, want: texts(q.Host), of: splits[byHost]},
	})
	type counted struct {
		filter, value string
		job           stats.JobKey
	}
	seen := map[counted]bool{}
	s.first = func(r *store.Run, filter, value string) bool {
		at := counted{filter, value, stats.KeyOf(r)}
		was := seen[at]
		seen[at] = true
		return !was
	}
	err = each(ctx, o, &wire.Counted{}, q.Q.Pieces(), w, func(r *store.Run) {
		if s.takes(r) {
			add(r)
		}
	})
	return jobs, s.counts(), err
}

// jobPlace is j's place in the list: what took the most time comes first.
func jobPlace(j *stats.Job) string {
	return fmt.Sprintf("%019d\x00%s\x00%s\x00%s\x00%s", math.MaxInt64-j.RunnerMS, j.Repository, j.Workflow, j.Job, j.Profile)
}

func jobStats(j *stats.Job, p *config.Profile) wire.JobStats {
	times := func(s stats.Spread) *wire.Times {
		if s == (stats.Spread{}) {
			return nil
		}
		return &wire.Times{Median: config.Millis(s.Median), P95: config.Millis(s.P95)}
	}
	out := wire.JobStats{
		Repository: j.Repository, Workflow: j.Workflow, Job: j.Job, Profile: j.Profile, Runs: j.Runs, Failed: j.Failed, OutOfMemory: j.OutOfMemory,
		RunnerTime: config.Millis(j.RunnerMS), Waited: times(j.Waited), Ran: times(j.Ran),
	}
	if j.Measured > 0 || j.MilliCPUs.P95 > 0 {
		out.Used = &wire.JobUsage{
			Measured: j.Measured, Memory: config.Amount(j.Memory.P95), MostMemory: config.Amount(j.MostMemory), OfMemory: p.Memory,
			Processors: config.Amount(j.MilliCPUs.P95), OfProcessors: p.MilliCPUs,
		}
	}
	return out
}
