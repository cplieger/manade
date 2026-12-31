package api

import (
	"cmp"
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"net/http"
	"reflect"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/cplieger/access"
	"github.com/cplieger/go/core/errcode"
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
	jobRows     = wire.Rows[wire.JobView]
)

func jobs(o *Options) ([]httpwire.Endpoint, []httpwire.Binding) {
	params, view, owners := reflect.TypeFor[wire.JobParams](), reflect.TypeFor[wire.JobView](), []*httpwire.Owner{storewire.Owner()}
	return []httpwire.Endpoint{
		{
			Name: "jobs.list", Method: http.MethodGet, Path: "/jobs", Access: scoped(access.RightView), Owners: owners, List: true, Searches: searchedJobs, Changes: []string{listJobs},
			Summary: "List the jobs that run or wait", Description: "Answers each job that runs or waits, those that run first and then the oldest, and why each waits. Only the repositories that are served are read, so the jobs of another one are not there: repositories.list says which are served, and when the waiting jobs of each were read.",
			Query: reflect.TypeFor[wire.JobsQuery](), Response: reflect.TypeFor[jobRows](),
		},
		{
			Name: "jobs.get", Method: http.MethodGet, Path: "/jobs/{id}", Access: scoped(access.RightView), Owners: owners, Changes: []string{listJobs},
			Summary: "Read a job that runs or waits", Description: "Answers one job as jobs.list does. One that has ended is in runs.get under the same number. One that GitHub takes back from manade and gives again, since no runner came for it within minutes, has another number then.",
			Params: params, Response: view, Codes: []errcode.Code{codes.JobUnknown},
		},
		{
			Name: "jobs.cancel", Method: http.MethodPost, Path: "/jobs/{id}/cancel", Access: scoped(signin.RightJobs), Owners: owners, Status: http.StatusAccepted,
			Summary: "End a job", Description: "Ends a job that runs. The answer comes at once, with the job in the state ending, and runs.get has it once it has ended, with the exit stopped. GitHub calls it failed. A repeat changes nothing. manade does not end a job that has no runner yet, so cancel that one at GitHub.",
			Params: params, Response: view, Codes: []errcode.Code{codes.JobUnknown, codes.JobNotStarted, codes.JobOutOfReach},
		},
	}, []httpwire.Binding{
		httpwire.Bind("jobs.list", func(ctx context.Context, c jobListCall) (jobRows, error) {
			all, err := openJobs(ctx, o)
			if err != nil {
				return jobRows{}, err
			}
			q := &c.Query
			all, counts := narrowed(all, func(j *job) bool { return q.Q.Finds(j.Repository, j.Job, j.Workflow) }, []filter[job]{
				{name: byAccount, want: texts(q.Account), of: func(j *job) string { return accountIn(j.Repository) }},
				{name: byRepository, want: texts(q.Repository), of: func(j *job) string { return j.Repository }},
				{name: byProfile, want: texts(q.Profile), of: func(j *job) string { return j.Profile }},
				{name: byHost, want: texts(q.Host), of: func(j *job) string { return j.Host }},
				{name: "state", want: texts(q.State), of: func(j *job) string { return string(j.State) }},
			}, q.Counts)
			rows, err := offered(ctx, c, "jobs.list", all, (*job).place, q.Offers, (*job).offer, func(j *job) wire.JobView { return j.JobView })
			return jobRows{List: rows, Counted: counts}, err
		}),
		httpwire.Bind("jobs.get", func(ctx context.Context, c jobCall) (wire.JobView, error) {
			j, err := openJob(ctx, o, c.Params.ID)
			if err == nil {
				err = j.offer(ctx)
			}
			return j.JobView, err
		}),
		httpwire.Bind("jobs.cancel", func(ctx context.Context, c jobCall) (wire.JobView, error) { return cancelJob(ctx, o, c.Params.ID) }),
	}
}

// job is a job that runs or waits, and whether the pool can end it.
type job struct {
	wire.JobView
	// nth tells jobs apart that GitHub does not: of one name, run and time.
	nth  int
	held bool
}

// place sorts those that run first, then the oldest.
func (j *job) place() string {
	rank := 0
	if j.State == wire.JobQueued {
		rank = 1
	}
	name := sha256.Sum256([]byte(j.Repository + "\x00" + j.Job)) // which can be long
	return fmt.Sprintf("%d %020d %020d %020d %x %05d", rank, max(0, j.QueuedAt.UnixMilli()), j.ID, j.WorkflowRun, name[:8], j.nth)
}

func (j *job) offer(ctx context.Context) (err error) {
	j.Offers, err = httpwire.OffersOf(ctx, wire.JobOffers{Cancel: offerOf(j.cancellable())})
	return err
}

// cancellable is the rule of jobs.cancel.
func (j *job) cancellable() error {
	switch {
	case j.State == wire.JobEnding:
		return httpwire.ErrNotOffered
	case j.State == wire.JobQueued:
		return &httpwire.Error{Code: codes.JobNotStarted, Message: "the job has no runner yet"}
	case !j.held:
		return &httpwire.Error{Code: codes.JobOutOfReach, Message: "the machine of this job does not answer"}
	}
	return nil
}

var errNoJob = &httpwire.Error{Code: codes.JobUnknown, Message: "no job of this number runs or waits"}

func cancelJob(ctx context.Context, o *Options, id wire.RunID) (wire.JobView, error) {
	j, err := openJob(ctx, o, id)
	if err != nil {
		return wire.JobView{}, err
	}
	switch err := j.cancellable(); {
	case errors.Is(err, httpwire.ErrNotOffered):
	case err != nil:
		return wire.JobView{}, err
	default:
		runs, first := o.Pool.Stop(j.Runner)
		if !runs {
			return wire.JobView{}, errNoJob // it has ended since
		}
		if first {
			if err := o.Store.Note(ctx, actor(ctx), store.ActJobCancelled, j.Repository, map[string]string{
				"job": j.Job, "id": strconv.FormatInt(int64(j.ID), 10), "profile": j.Profile, "host": j.Host,
			}); err != nil {
				return wire.JobView{}, err
			}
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
		if j, there := openRun(&open[i], &snap); there {
			out = append(out, j)
		}
	}
	for i := range snap.Waiting {
		w := &snap.Waiting[i]
		out = append(out, job{
			QueuedAt: w.Created, State: wire.JobQueued, Repository: repositoryOf(&snap, w), Job: w.Name, Profile: w.Profile,
			WorkflowRun: wire.RunID(w.RunID), Waits: waitOf(w),
		})
	}
	same := map[string]int{}
	for i := range out {
		p := out[i].place()
		out[i].nth = same[p]
		same[p]++
	}
	return saw(o, listJobs, out), nil
}

// lingers is how long a job without a runner is shown that the pool does not count: its
// runner has just come, and the store was read before.
const lingers = 2 * time.Minute

// openRun is r as snap sees it, and false for one that GitHub has given to nobody any
// more. One that GitHub has given to manade and that has no runner yet takes its reason
// from those of snap, which name no job.
func openRun(r *store.Run, snap *pool.Snapshot) (job, bool) {
	j := job{JobView: wire.JobView{
		QueuedAt: r.QueuedAt, StartedAt: r.StartedAt, State: wire.JobRunning, Repository: r.Repository, Job: r.Job, Workflow: r.WorkflowRef, Event: r.Event,
		Profile: r.Profile, Host: r.Host, Runner: r.Runner, ID: wire.RunID(r.ID), WorkflowRun: wire.RunID(r.RunID), //nolint:gosec // G115: GitHub counts them from 1
	}}
	if r.Runner == "" {
		j.State, j.Waits = wire.JobQueued, &wire.JobWait{Reason: wire.WaitReason(pool.JobStarting)}
		if i := slices.IndexFunc(snap.Waiting, func(w pool.Waiting) bool {
			return w.Assigned && w.ScaleSet.Name == r.Scope && w.Profile == r.Profile
		}); i >= 0 {
			j.Waits = waitOf(&snap.Waiting[i])
			snap.Waiting = slices.Delete(snap.Waiting, i, i+1)
			return j, true
		}
		return j, time.Since(r.SeenAt) < lingers || !asksGitHub(snap, r)
	}
	if i, found := slices.BinarySearchFunc(snap.Busy, r.Runner, func(b pool.BusyRunner, name string) int { return strings.Compare(b.Name, name) }); found {
		if j.held = snap.Busy[i].Endable; snap.Busy[i].Ending {
			j.State = wire.JobEnding
		}
	}
	return j, true
}

// asksGitHub reports that the pool has heard from GitHub how many jobs the scale set of r
// has.
func asksGitHub(snap *pool.Snapshot, r *store.Run) bool {
	i := slices.IndexFunc(snap.Sets, func(s pool.SetCounts) bool { return s.Name == r.Scope && s.Profile == r.Profile })
	return snap.Booted && (i < 0 || !snap.Sets[i].Polled.IsZero())
}

// repositoryOf is what people call the repository of w. GitHub names none for a job that
// it has just given to an organization's scale set.
func repositoryOf(snap *pool.Snapshot, w *pool.Waiting) string {
	key := cmp.Or(w.Repo, w.Scope)
	i := slices.IndexFunc(snap.Repos, func(r pool.RepoStatus) bool { return r.Repo == key })
	if i < 0 {
		return ""
	}
	return snap.Repos[i].Name
}

func waitOf(w *pool.Waiting) *wire.JobWait {
	out := &wire.JobWait{Reason: wire.WaitReason(w.Reason), Detail: w.Detail, HeldBy: w.HeldBy, Labels: w.Labels, Runners: count(w.Runners), Limit: count(w.Limit)}
	for _, h := range w.Hosts {
		out.Hosts = append(out.Hosts, wire.HostWait{Host: h.Host, Reason: wire.HostWaitReason(h.Reason), Detail: h.Detail, Runners: count(h.Runners), Limit: count(h.Limit)})
	}
	return out
}

// count is n for the wire.
func count(n int) int32 { return int32(min(n, 1<<31-1)) } //nolint:gosec // G115: bounded here
