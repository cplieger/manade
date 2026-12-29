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
	"github.com/cplieger/go/storewire"
	"github.com/cplieger/manade/internal/codes"
	"github.com/cplieger/manade/internal/pool"
	"github.com/cplieger/manade/internal/signin"
	"github.com/cplieger/manade/internal/store"
	"github.com/cplieger/manade/internal/wire"
)

type (
	jobCall     = httpwire.Call[wire.JobParams, httpwire.None, httpwire.None, httpwire.None]
	jobListCall = httpwire.Call[httpwire.None, wire.JobsQuery, httpwire.None, httpwire.None]
)

func jobs(o *Options) ([]httpwire.Endpoint, []httpwire.Binding) {
	params, view, owners := reflect.TypeFor[wire.JobParams](), reflect.TypeFor[wire.JobView](), []*httpwire.Owner{storewire.Owner()}
	return []httpwire.Endpoint{
		{
			Name: "jobs.list", Method: http.MethodGet, Path: "/jobs", Access: scoped(access.RightView), Owners: owners, List: true,
			Summary: "List the jobs that run or wait", Description: "Answers each job that runs or waits, those that run first and then the oldest, and why each waits. Only the repositories that are served are read, so the jobs of another one are not there: repositories.list says which are served, and when the waiting jobs of each were read.",
			Query: reflect.TypeFor[wire.JobsQuery](), Response: reflect.TypeFor[httpwire.List[wire.JobView]](),
		},
		{
			Name: "jobs.get", Method: http.MethodGet, Path: "/jobs/{id}", Access: scoped(access.RightView), Owners: owners,
			Summary: "Read a job that runs or waits", Description: "Answers one job as jobs.list does. One that has ended is in runs.get under the same number.",
			Params: params, Response: view, Codes: []errcode.Code{codes.JobNotFound},
		},
		{
			Name: "jobs.stop", Method: http.MethodPost, Path: "/jobs/{id}/stop", Access: scoped(signin.RightJobs), Owners: owners, Status: http.StatusAccepted,
			Summary: "End a job", Description: "Ends a job that runs. The answer comes at once, with the job in the state ending, and runs.get has it once it has ended. A repeat changes nothing. A job that has no runner yet is cancelled at GitHub.",
			Params: params, Response: view, Codes: []errcode.Code{codes.JobNotFound, codes.JobNotStarted, codes.JobOutOfReach},
		},
	}, []httpwire.Binding{
		httpwire.Bind("jobs.list", func(ctx context.Context, c jobListCall) (httpwire.List[wire.JobView], error) {
			all, err := openJobs(ctx, o)
			if err != nil {
				return httpwire.List[wire.JobView]{}, err
			}
			q := &c.Query
			all = slices.DeleteFunc(all, func(j job) bool {
				return !asked(q.Repository, j.Repository) || !asked(q.Profile, j.Profile) || !asked(q.Host, j.Host) || !asked(q.State, string(j.State))
			})
			rows, err := page(c, "jobs.list", all)
			out := httpwire.List[wire.JobView]{Items: make([]wire.JobView, len(rows.Items)), NextCursor: rows.NextCursor, PrevCursor: rows.PrevCursor, Offset: rows.Offset, Total: rows.Total}
			for i := range rows.Items {
				j := &rows.Items[i]
				if q.Offers && err == nil {
					err = j.offer(ctx)
				}
				out.Items[i] = j.JobView
			}
			return out, err
		}),
		httpwire.Bind("jobs.get", func(ctx context.Context, c jobCall) (wire.JobView, error) {
			j, err := openJob(ctx, o, c.Params.ID)
			if err == nil {
				err = j.offer(ctx)
			}
			return j.JobView, err
		}),
		httpwire.Bind("jobs.stop", func(ctx context.Context, c jobCall) (wire.JobView, error) { return stopJob(ctx, o, c.Params.ID) }),
	}
}

// asked reports that a list narrowed to want has a row with got. An empty want narrows
// nothing.
func asked[T ~string](want T, got string) bool { return want == "" || string(want) == got }

// job is a job that runs or waits, and whether the pool can end it.
type job struct {
	wire.JobView
	held bool
}

func (j *job) offer(ctx context.Context) (err error) {
	j.Offers, err = httpwire.OffersOf(ctx, wire.JobOffers{Stop: httpwire.OfferOf(j.stoppable())})
	return err
}

// stoppable is the rule of jobs.stop.
func (j *job) stoppable() (httpwire.None, error) {
	var err error
	switch {
	case j.State == wire.JobEnding:
		err = httpwire.ErrNotOffered
	case j.State == wire.JobWaiting:
		err = &httpwire.Error{Code: codes.JobNotStarted, Message: "the job has no runner yet"}
	case !j.held:
		err = &httpwire.Error{Code: codes.JobOutOfReach, Message: "the machine of this job does not answer"}
	}
	return httpwire.None{}, err
}

var errNoJob = &httpwire.Error{Code: codes.JobNotFound, Message: "no job of this number runs or waits"}

func stopJob(ctx context.Context, o *Options, id wire.RunID) (wire.JobView, error) {
	j, err := openJob(ctx, o, id)
	if err != nil {
		return wire.JobView{}, err
	}
	switch _, err := j.stoppable(); {
	case errors.Is(err, httpwire.ErrNotOffered):
	case err != nil:
		return wire.JobView{}, err
	default:
		if err := o.Store.Note(ctx, actor(ctx), store.ActJobStopped, j.Repository, map[string]string{
			"job": j.Job, "id": strconv.FormatInt(int64(j.ID), 10), "profile": j.Profile, "host": j.Host,
		}); err != nil {
			return wire.JobView{}, err
		}
		if !o.Pool.Stop(j.Runner) {
			return wire.JobView{}, errNoJob // it has ended since
		}
		j.State = wire.JobEnding
	}
	return j.JobView, j.offer(ctx)
}

func openJob(ctx context.Context, o *Options, id wire.RunID) (*job, error) {
	all, err := openJobs(ctx, o)
	if err != nil {
		return &job{}, err
	}
	i := slices.IndexFunc(all, func(j job) bool { return j.ID == id })
	if i < 0 {
		return &job{}, errNoJob
	}
	return &all[i], nil
}

// openJobs are the jobs that run and those that wait. It asks the store before the pool:
// a job that gets its runner in between is then one that waits for no reason any more,
// and never missing.
func openJobs(ctx context.Context, o *Options) ([]job, error) {
	open, err := o.Store.OpenRuns(ctx)
	if err != nil {
		return nil, err
	}
	snap := o.Pool.Snapshot()
	out := make([]job, 0, len(open)+len(snap.Waiting))
	for i := range open {
		out = append(out, openRun(&open[i], &snap))
	}
	for i := range snap.Waiting {
		w := &snap.Waiting[i]
		out = append(out, job{JobView: wire.JobView{
			QueuedAt: w.Created, State: wire.JobWaiting, Repository: nameOfPlace(&snap, w.Repo), Job: w.Name, Profile: w.Profile,
			WorkflowRun: wire.RunID(w.RunID), Waits: waitOf(w),
		}})
	}
	slices.SortStableFunc(out, func(a, b job) int {
		waits := func(j *job) int { return len(strings.TrimPrefix(string(j.State), string(wire.JobWaiting))) }
		return cmp.Or(cmp.Compare(waits(&b), waits(&a)), a.QueuedAt.Compare(b.QueuedAt), strings.Compare(a.Job, b.Job))
	})
	return out, nil
}

// openRun is r as snap sees it. One that GitHub has given to manade and that has no
// runner yet takes its reason from those of snap, which name no job.
func openRun(r *store.Run, snap *pool.Snapshot) job {
	j := job{JobView: wire.JobView{
		QueuedAt: r.QueuedAt, StartedAt: r.StartedAt, State: wire.JobRunning, Repository: r.Repository, Job: r.Job, Workflow: r.WorkflowRef, Event: r.Event,
		Profile: r.Profile, Host: r.Host, Runner: r.Runner, ID: wire.RunID(r.ID), WorkflowRun: wire.RunID(r.RunID), //nolint:gosec // G115: GitHub counts them from 1
	}}
	if r.Runner == "" {
		j.State, j.Waits = wire.JobWaiting, &wire.JobWait{Reason: wire.WaitReason(pool.JobStarting)}
		if i := slices.IndexFunc(snap.Waiting, func(w pool.Waiting) bool {
			return w.Assigned && w.ScaleSet.Name == r.Scope && w.Profile == r.Profile
		}); i >= 0 {
			j.Waits = waitOf(&snap.Waiting[i])
			snap.Waiting = slices.Delete(snap.Waiting, i, i+1)
		}
		return j
	}
	i, held := slices.BinarySearchFunc(snap.Busy, r.Runner, func(b pool.BusyRunner, name string) int { return strings.Compare(b.Name, name) })
	if j.held = held; held && snap.Busy[i].Ending {
		j.State = wire.JobEnding
	}
	return j
}

// nameOfPlace is what people call the repository with key.
func nameOfPlace(snap *pool.Snapshot, key string) string {
	i := slices.IndexFunc(snap.Repos, func(r pool.RepoStatus) bool { return r.Repo == key })
	if i < 0 {
		return ""
	}
	return snap.Repos[i].Name
}

func waitOf(w *pool.Waiting) *wire.JobWait {
	out := &wire.JobWait{Reason: wire.WaitReason(w.Reason), Detail: w.Detail, HeldBy: w.HeldBy, Runners: count(w.Runners), Limit: count(w.Limit)}
	for _, h := range w.Hosts {
		out.Hosts = append(out.Hosts, wire.HostWait{Host: h.Host, Reason: wire.HostWaitReason(h.Reason), Detail: h.Detail, Runners: count(h.Runners), Limit: count(h.Limit)})
	}
	return out
}

// count is n for the wire.
func count(n int) int32 { return int32(min(n, 1<<31-1)) } //nolint:gosec // G115: bounded here
