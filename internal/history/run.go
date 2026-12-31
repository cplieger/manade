package history

import (
	"cmp"
	"slices"
	"time"

	"github.com/cplieger/go/core/textsafe"
	"github.com/cplieger/go/core/urlform"
	"github.com/cplieger/manade/internal/github"
	"github.com/cplieger/manade/internal/hostapi"
	"github.com/cplieger/manade/internal/pool"
	"github.com/cplieger/manade/internal/store"
)

// The results a run row records; GitHub's text beside other.
const (
	resultSucceeded = "succeeded"
	resultFailed    = "failed"
	resultCancelled = "cancelled"
	resultOther     = "other"
)

// result answers GitHub's JobCompleted result as a run's result and, for
// one outside the set, GitHub's text.
func result(raw string) (res, text string) {
	switch urlform.FoldHostASCII(raw) {
	case "succeeded":
		return resultSucceeded, ""
	case "failed":
		return resultFailed, ""
	case "canceled", "cancelled":
		return resultCancelled, ""
	}
	return resultOther, textsafe.SanitizeSingleLineBounded(raw, 32)
}

// reassignment reports GitHub's reassignment cancel, which ends no run:
// canceled with no runner and no finish time.
func reassignment(e *github.Event) bool {
	return e.Kind == github.Completed && e.Runner == "" && e.Finished.IsZero() && urlform.EqualASCIIFold(e.Result, "canceled")
}

// job writes job message m to its run row. An assignment's reason replaces
// the row's: the pool's latest covers every wait before it.
func job(h *store.HistoryTx, m *jobMsg) error {
	e, at := &m.e, m.at
	r, found, err := h.RunOfJob(e.ID)
	if err != nil {
		return err
	}
	if reassignment(e) {
		if found && r.Runner == "" && r.EndedAt.IsZero() {
			return h.DeleteRun(r.ID)
		}
		return nil
	}
	if !found {
		r = store.Run{Key: e.ID, SeenAt: at, Scope: m.ss.Name, Profile: m.ss.Profile}
	}
	describe(&r, e)
	if m.waited != "" {
		r.WaitReason = string(m.waited)
	}
	if e.Runner != "" {
		if err := bind(h, &r, e.Runner, m.host); err != nil {
			return err
		}
	}
	times(&r, e, at)
	return h.PutRun(&r)
}

// times takes e's start, once r has a runner, and a completion's result
// and finish, with the wait and duration they give.
func times(r *store.Run, e *github.Event, at time.Time) {
	if r.StartedAt.IsZero() && r.Runner != "" && !e.RunnerAssigned.IsZero() {
		r.StartedAt = e.RunnerAssigned
	}
	if !r.StartedAt.IsZero() && !r.QueuedAt.IsZero() { // which can be known later
		r.WaitMS = max(0, r.StartedAt.Sub(r.QueuedAt).Milliseconds())
	}
	if e.Kind == github.Completed && r.Result == "" {
		r.Result, r.ResultText = result(e.Result)
		r.FinishedAt = cmp.Or(e.Finished, at)
		end(r, r.FinishedAt)
	}
	took(r)
}

// took is how long r ran, until its job finished or its runner was gone, whichever came
// first: GitHub calls a job whose runner went only finished once it has missed it. When a
// lost runner went nobody knows.
func took(r *store.Run) {
	until := r.FinishedAt
	if x := r.ExitedAt; !x.IsZero() && r.Exit != string(pool.ExitLost) && (until.IsZero() || x.Before(until)) {
		until = x
	}
	if !r.StartedAt.IsZero() && !until.IsZero() {
		r.DurationMS = max(0, until.Sub(r.StartedAt).Milliseconds())
	}
}

// describe fills r's job from e's base wherever r has none: every job
// message carries it.
func describe(r *store.Run, e *github.Event) {
	fill := func(dst *string, src string, n int) {
		if *dst == "" {
			*dst = textsafe.SanitizeSingleLineBounded(src, n)
		}
	}
	fill(&r.Repository, e.Repository, 201)
	fill(&r.WorkflowRef, e.WorkflowRef, 512)
	fill(&r.Job, e.Name, 256)
	fill(&r.Event, e.Trigger, 64)
	if r.RunID == 0 {
		r.RunID = e.RunID
	}
	if r.QueuedAt.IsZero() {
		r.QueuedAt = e.Queued
	}
	if r.AssignedAt.IsZero() {
		r.AssignedAt = e.Assigned
	}
}

// bind names runner as the one that took r, on host when known, and
// takes the exit kept for it. A runner another run holds stays there.
func bind(h *store.HistoryTx, r *store.Run, runner, host string) error {
	if r.Host == "" {
		r.Host = host
	}
	if r.Runner != "" {
		return nil
	}
	runner = textsafe.SanitizeSingleLineBounded(runner, 64)
	if other, held, err := h.RunOfRunner(runner); err != nil || (held && other.ID != r.ID) {
		return err
	}
	r.Runner = runner
	x, kept, err := h.Exit(runner)
	if err != nil || !kept {
		return err
	}
	if err := h.DeleteExit(runner); err != nil {
		return err
	}
	return exit(h, r, &x)
}

// exit records x as r's exit, with its evidence; a run keeps its first.
func exit(h *store.HistoryTx, r *store.Run, x *store.Exit) error {
	if r.Exit != "" {
		return nil
	}
	r.Exit, r.ExitCode, r.ExitedAt, r.Usage, r.Image = x.Reason, x.Code, x.At, x.Usage, x.Image
	if r.Host == "" {
		r.Host = x.Host
	}
	end(r, x.At)
	took(r)
	if x.Log == "" && x.Diag == nil && len(x.Blocked) == 0 {
		return nil
	}
	if err := h.PutRun(r); err != nil {
		return err
	}
	return h.PutBlob(r.ID, &store.Blob{StoredAt: x.At, Log: x.Log, Diag: x.Diag, Blocked: x.Blocked})
}

// end ends r at at, unless it has ended.
func end(r *store.Run, at time.Time) {
	if r.EndedAt.IsZero() {
		r.EndedAt = at
	}
}

// exited writes x to the run of its runner, or keeps it until a job
// message names the runner.
func exited(h *store.HistoryTx, x *pool.RunnerExit) error {
	kept := store.Exit{At: x.At, Code: x.Code, Usage: usage(x.Usage), Host: x.Host, Runner: x.Runner, Image: textsafe.SanitizeSingleLineBounded(x.Image, 128), Reason: string(x.Reason), Diag: x.Diag, Blocked: names(x.Blocked)}
	if x.Log != nil {
		kept.Log = logTail(x.Log)
	}
	r, found, err := h.RunOfRunner(x.Runner)
	if err != nil {
		return err
	}
	if !found {
		return h.PutExit(&kept)
	}
	if r.Exit != "" {
		return nil
	}
	if err := exit(h, &r, &kept); err != nil {
		return err
	}
	return h.PutRun(&r)
}

// names are the last of those that a host sent, each on one line.
func names(sent []string) []string {
	out := make([]string, 0, hostapi.MaxBlocked)
	for _, n := range sent[max(0, len(sent)-hostapi.MaxBlocked):] {
		if n = textsafe.SanitizeSingleLineBounded(n, 253); n != "" {
			out = append(out, n)
		}
	}
	return out
}

// usage is a host's usage report as a run keeps it, nil for none.
func usage(u *hostapi.Usage) *store.Usage {
	if u == nil {
		return nil
	}
	return &store.Usage{CPUMS: int64(u.CPU), RanMS: int64(u.Ran), PeakMemory: int64(u.PeakMemory)}
}

// listed closes as lost every open run of host whose runner runners does
// not hold, at at.
func listed(h *store.HistoryTx, host string, runners []string, at time.Time) error {
	open, err := h.OpenRuns(host)
	if err != nil {
		return err
	}
	for i := range open {
		r := &open[i]
		if slices.Contains(runners, r.Runner) {
			continue
		}
		if err := exit(h, r, &store.Exit{At: at, Host: host, Reason: string(pool.ExitLost)}); err != nil {
			return err
		}
		if err := h.PutRun(r); err != nil {
			return err
		}
	}
	return nil
}
