package api

import (
	"cmp"
	"context"
	"encoding/binary"
	"fmt"
	"maps"
	"net/http"
	"reflect"
	"slices"
	"strconv"
	"time"

	"github.com/cplieger/access"
	"github.com/cplieger/go/core/errcode"
	"github.com/cplieger/go/httpwire"
	"github.com/cplieger/go/storewire"
	"github.com/cplieger/manade/internal/codes"
	"github.com/cplieger/manade/internal/config"
	"github.com/cplieger/manade/internal/signin"
	"github.com/cplieger/manade/internal/store"
	"github.com/cplieger/manade/internal/wire"
)

type (
	runCall     = httpwire.Call[wire.RunParams, httpwire.None, httpwire.None, httpwire.None]
	runsCall    = httpwire.Call[httpwire.None, wire.RunsQuery, httpwire.None, httpwire.None]
	journalCall = httpwire.Call[httpwire.None, wire.JournalQuery, httpwire.None, httpwire.None]
)

func runs(o *Options) ([]httpwire.Endpoint, []httpwire.Binding) {
	params, unknown := reflect.TypeFor[wire.RunParams](), []errcode.Code{codes.RunUnknown}
	const one = "/runs/{id}"
	rows := []httpwire.Endpoint{
		{
			Name: "runs.list", Method: http.MethodGet, Path: "/runs", Access: scoped(access.RightView), List: true, Searches: searchedJobs, Changes: []string{store.ListRuns},
			Summary: "List the finished jobs", Description: "Answers the jobs that have ended, newest first: where each ran, how it ended, how long it waited and for what.",
			Query: reflect.TypeFor[wire.RunsQuery](), Response: reflect.TypeFor[wire.Rows[wire.RunView]](),
		},
		{
			Name: "runs.get", Method: http.MethodGet, Path: one, Access: scoped(access.RightView), Changes: []string{store.ListRuns},
			Summary: "Read a finished job", Description: "Answers one job as runs.list does, with the sizes of what a failed one left.",
			Params: params, Response: reflect.TypeFor[wire.RunView](), Codes: unknown,
		},
		{
			Name: "runs.log", Method: http.MethodGet, Path: one + "/log", Access: scoped(signin.RightLogs), Kind: httpwire.Raw, ContentTypes: []string{"text/plain"},
			Summary: "Read the end of a failed job's log", Description: "Answers the last part of what the runner of a failed job wrote, as plain text. It can hold what the job printed, so it asks for the right logs.",
			Params: params, Codes: unknown,
		},
		{
			Name: "runs.diagnostics", Method: http.MethodGet, Path: one + "/diagnostics", Access: scoped(signin.RightLogs), Kind: httpwire.Raw, ContentTypes: []string{tarType},
			Summary: "Read what GitHub's runner wrote about a failed job", Description: "Answers the runner's own diagnostics folder as a tar file.",
			Params: params, Codes: unknown,
		},
		{
			Name: "runs.blocked", Method: http.MethodGet, Path: one + "/blocked", Access: scoped(signin.RightLogs), Changes: []string{store.ListRuns},
			Summary: "List the names that a job was kept from", Description: "Answers the names that a job's machine refused while it ran, since that machine has no internet. To let such jobs reach one, open the internet for the machine, or its address in the machine's network. The machine does not know which of its jobs asked for a name, so it can be that of another one that ran beside it. A job chooses the names, so it asks for the right logs.",
			Params: params, Response: reflect.TypeFor[wire.BlockedNames](), Codes: unknown,
		},
		{
			Name: "runs.clear", Method: http.MethodPost, Path: "/runs/clear", Access: confirmed(signin.RightHistory),
			Summary: "Delete finished jobs", Description: "Deletes the jobs that ended before a time, with what they left, and answers how many they were. They do not come back. A repeat deletes those that ended before that time and were not there yet.",
			Request: reflect.TypeFor[wire.ClearRuns](), Response: reflect.TypeFor[wire.RunsCleared](),
		},
		{
			Name: "journal.list", Method: http.MethodGet, Path: "/journal", Access: scoped(access.RightView), List: true, Searches: []string{"subject", "by"}, Changes: []string{store.ListJournal},
			Summary: "List who did what", Description: "Answers the acts on manade, newest first: each save of the settings, each act on a machine or a key for GitHub, and what manade did by itself. The fact change of settings_saved is the id of the line in settings.changes that names the fields.",
			Query: reflect.TypeFor[wire.JournalQuery](), Response: reflect.TypeFor[wire.Rows[wire.JournalLine]](),
		},
	}
	for i := range rows {
		rows[i].Owners = []*httpwire.Owner{storewire.Owner()}
	}
	return rows, []httpwire.Binding{
		bind(o, "runs.list", func(ctx context.Context, c runsCall) (wire.Rows[wire.RunView], error) {
			q := &store.RunsQuery{
				Accounts: texts(c.Query.Account), Repositories: texts(c.Query.Repository), Profiles: texts(c.Query.Profile), Hosts: texts(c.Query.Host),
				Results: texts(c.Query.Result), Pieces: c.Query.Q.Pieces(), From: c.Query.EndedFrom, To: c.Query.EndedTo,
			}
			return listed(c, "runs.list", (*store.Run).Place, runView, func(from *store.Place, backward bool) (store.Listed[store.Run], error) {
				return o.Store.Runs(ctx, q, from, backward, c.Limit+1, c.Query.Counts)
			})
		}),
		bind(o, "runs.get", func(ctx context.Context, c runCall) (wire.RunView, error) {
			r, left, found, err := o.Store.Run(ctx, uint64(c.Params.ID)) //nolint:gosec // G115: at least 1
			if err != nil || !found || r.EndedAt.IsZero() {
				return wire.RunView{}, cmp.Or(err, error(errNoRun))
			}
			v := runView(&r)
			if left != (store.Left{}) {
				v.Left = &wire.RunLeft{Log: config.Amount(left.Log), Diagnostics: config.Amount(left.Diagnostics), Blocked: count(left.Blocked)}
			}
			return v, nil
		}),
		httpwire.BindProducer("runs.log", evidence(o, logFile)),
		httpwire.BindProducer("runs.diagnostics", evidence(o, diagnosticsFile)),
		bind(o, "runs.blocked", func(ctx context.Context, c runCall) (wire.BlockedNames, error) {
			left, found, err := o.Store.Evidence(ctx, uint64(c.Params.ID)) //nolint:gosec // G115: at least 1
			if err != nil || !found || len(left.Blocked) == 0 {
				return wire.BlockedNames{}, cmp.Or(err, error(errNoRun))
			}
			return wire.BlockedNames{Names: left.Blocked}, nil
		}),
		bind(o, "runs.clear", func(ctx context.Context, c httpwire.Call[httpwire.None, httpwire.None, wire.ClearRuns, httpwire.None]) (wire.RunsCleared, error) {
			n, err := o.Store.ClearRuns(ctx, actor(ctx), c.Body.Before)
			return wire.RunsCleared{Runs: config.Amount(n)}, err
		}),
		bind(o, "journal.list", func(ctx context.Context, c journalCall) (wire.Rows[wire.JournalLine], error) {
			q := &store.JournalQuery{Actions: texts(c.Query.Action), Subjects: texts(c.Query.Subject), Kinds: texts(c.Query.By), Pieces: c.Query.Q.Pieces()}
			return listed(c, "journal.list", (*store.JournalEntry).Place, journalLine, func(from *store.Place, backward bool) (store.Listed[store.JournalEntry], error) {
				return o.Store.Journal(ctx, q, from, backward, c.Limit+1, c.Query.Counts)
			})
		}),
	}
}

var errNoRun = &httpwire.Error{Code: codes.RunUnknown, Message: "there is no finished job of this number"}

const tarType = "application/x-tar"

// leftFile is one part of what a runner left, as a file to save: a job chose its bytes, so
// no browser may show them as anything else.
type leftFile struct {
	of          func(*store.Blob) []byte
	contentType string
	name        string
}

var (
	logFile         = leftFile{func(b *store.Blob) []byte { return []byte(b.Log) }, "text/plain; charset=utf-8", "log.txt"}
	diagnosticsFile = leftFile{func(b *store.Blob) []byte { return b.Diag }, tarType, "diagnostics.tar"}
)

func (f *leftFile) send(w http.ResponseWriter, whose string, b []byte) error {
	h := w.Header()
	h.Set("Content-Type", f.contentType)
	h.Set("Content-Disposition", fmt.Sprintf(`attachment; filename="%s-%s"`, whose, f.name))
	h.Set("Content-Length", strconv.Itoa(len(b)))
	_, err := w.Write(b)
	return err
}

// evidence answers one part of what a failed job left.
func evidence(o *Options, part leftFile) func(http.ResponseWriter, *http.Request, runCall) error {
	return func(w http.ResponseWriter, r *http.Request, c runCall) error {
		left, found, err := o.Store.Evidence(r.Context(), uint64(c.Params.ID)) //nolint:gosec // G115: at least 1
		if err != nil {
			return err
		}
		if b := part.of(&left); found && len(b) > 0 {
			return part.send(w, "job-"+strconv.FormatInt(int64(c.Params.ID), 10), b)
		}
		return errNoRun
	}
}

// listed is a page of a list that read reads newest first, one row more than the page
// has. Its marker is the place of a row, so a row that comes or goes moves no other to
// another page.
func listed[T, V, P, Q, B, H any](c httpwire.Call[P, Q, B, H], row string, place func(*T) store.Place, view func(*T) V, read func(*store.Place, bool) (store.Listed[T], error)) (out wire.Rows[V], err error) {
	pos, backward, err := c.OpenCursor([]byte(row))
	if err != nil {
		return out, err
	}
	var from *store.Place
	if len(pos) == 16 {
		from = &store.Place{At: time.UnixMilli(int64(binary.BigEndian.Uint64(pos))), ID: int64(binary.BigEndian.Uint64(pos[8:]))} //nolint:gosec // G115: this function sealed it
	}
	got, err := onePage(read, from, backward, c.Limit)
	if err != nil {
		return out, err
	}
	for _, name := range slices.Sorted(maps.Keys(got.Counts)) {
		out.Count(name, got.Counts[name])
	}
	rows := got.Rows
	out.Items, out.Offset, out.Total = make([]V, len(rows)), got.Before, got.Total
	for i := range rows {
		out.Items[i] = view(&rows[i])
	}
	if len(rows) == 0 {
		if from != nil && got.Total > 0 { // what came after has gone since
			out.Offset = out.Total
			out.PrevCursor, err = c.SealPrev(marker(store.Place{At: from.At, ID: from.ID - 1}))
		}
		return out, err
	}
	if out.Offset+int64(len(rows)) < out.Total {
		if out.NextCursor, err = c.SealNext(marker(place(&rows[len(rows)-1]))); err != nil {
			return out, err
		}
	}
	if out.Offset > 0 {
		out.PrevCursor, err = c.SealPrev(marker(place(&rows[0])))
	}
	return out, err
}

// onePage reads at most limit rows after from, or before it: read answers one more where
// there are more.
func onePage[T any](read func(*store.Place, bool) (store.Listed[T], error), from *store.Place, backward bool, limit int) (store.Listed[T], error) {
	got, err := read(from, backward)
	if err == nil && backward && len(got.Rows) <= limit { // the first page where fewer come before
		backward = false
		got, err = read(nil, false)
	}
	switch more := len(got.Rows) > limit; {
	case more && backward:
		got.Rows, got.Before = got.Rows[1:], got.Before+1
	case more:
		got.Rows = got.Rows[:limit]
	}
	return got, err
}

// marker is at as listed reads it back.
func marker(at store.Place) []byte {
	return binary.BigEndian.AppendUint64(binary.BigEndian.AppendUint64(nil, uint64(at.At.UnixMilli())), uint64(at.ID)) //nolint:gosec // G115: read back by listed
}

// resultOf is GitHub's verdict on r, unknown where it gave none.
func resultOf(r *store.Run) wire.RunResult { return wire.RunResult(cmp.Or(r.Result, "unknown")) }

func runView(r *store.Run) wire.RunView {
	v := wire.RunView{
		ID: wire.RunID(r.ID), WorkflowRun: wire.RunID(r.RunID), QueuedAt: r.QueuedAt, StartedAt: r.StartedAt, EndedAt: r.EndedAt, //nolint:gosec // G115: GitHub counts them from 1
		Repository: r.Repository, Workflow: r.WorkflowRef, Event: r.Event, Job: r.Job, Profile: r.Profile, Host: r.Host, Runner: r.Runner, Image: r.Image,
		Result: resultOf(r), ResultText: r.ResultText, Exit: r.Exit, WaitReason: r.WaitReason,
		Waited: config.Millis(r.WaitMS), Ran: config.Millis(r.DurationMS),
	}
	if r.ExitCode != nil {
		v.ExitCode = new(int32(*r.ExitCode)) //nolint:gosec // G115: a process's exit code
	}
	if r.Usage != nil {
		v.Used = &wire.RunUsage{Processor: config.Amount(r.Usage.CPUMS), Memory: config.Amount(r.Usage.PeakMemory)}
	}
	return v
}

func journalLine(e *store.JournalEntry) wire.JournalLine {
	facts := e.Facts
	if facts == nil {
		facts = map[string]string{}
	}
	return wire.JournalLine{
		ID: wire.RunID(e.ID), At: e.At, By: wire.Doer{Kind: wire.DoerKind(e.Actor.Kind), Name: cmp.Or(e.Actor.Name, e.Actor.ID)},
		Action: e.Action, Subject: e.Subject, Outcome: e.Outcome, Facts: facts,
	}
}
