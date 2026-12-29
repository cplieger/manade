package pool

import (
	"context"
	"sync"
	"time"

	"github.com/cplieger/manade/internal/github"
	"github.com/cplieger/manade/internal/hostapi"
)

// Runs takes what the run history records of each job. Its
// methods are safe for concurrent use.
type Runs interface {
	// Job takes one job message of scale set ss; host holds the message's
	// runner, empty when no record holds it. An assignment carries the
	// reason its job waited under longest while queued, empty when no pass
	// or read saw it waiting. It returns at once.
	Job(ss github.ScaleSet, host string, e *github.Event, waited JobReason)
	// Exited takes a runner's end, which may write before it returns.
	Exited(ctx context.Context, x *RunnerExit)
	// Listed takes the first runner list host answered in this process,
	// which may write before it returns.
	Listed(ctx context.Context, host string, runners []string)
	// Open answers the jobs whose end nobody has seen, the oldest first, as a process
	// before this one left them.
	Open(ctx context.Context) ([]OpenJob, error)
}

// OpenJob is a job that GitHub has assigned, with its runner where it has one.
type OpenJob struct {
	Queued time.Time
	// ID is as an Event's, and Scope the name of its scope then.
	ID, Scope, Profile, Runner string
	Repository, Name           string
	RunID                      int64
}

// before is what a process before this one knew of the jobs that GitHub sends no message
// of again.
type before struct {
	// waiting are those with no runner, by the name of their scope and their profile.
	waiting map[setKey][]OpenJob
	// repository is whose job each runner has.
	repository map[string]string
	mu         sync.Mutex
}

func (b *before) read(jobs []OpenJob) {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.waiting, b.repository = map[setKey][]OpenJob{}, map[string]string{}
	for i := range jobs {
		if j := &jobs[i]; j.Runner != "" {
			b.repository[j.Runner] = j.Repository
		} else {
			at := setKey{j.Scope, j.Profile}
			b.waiting[at] = append(b.waiting[at], *j)
		}
	}
}

// take answers the waiting jobs of ss, once.
func (b *before) take(ss github.ScaleSet) []OpenJob {
	b.mu.Lock()
	defer b.mu.Unlock()
	at := setKey{ss.Name, ss.Profile}
	jobs := b.waiting[at]
	delete(b.waiting, at)
	return jobs
}

func (b *before) of(runner string) string {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.repository[runner]
}

// RunnerExit is how a runner that may have held a job ended. Log and Diag
// are an unclean exit's log tail and _diag tar as its host answered them,
// nil when the host held no container or answered none; Usage is what the
// host reported the runner used, nil when it reported none.
type RunnerExit struct {
	At     time.Time
	Code   *int
	Usage  *hostapi.Usage
	Host   string
	Runner string
	Reason ExitReason
	Log    []byte
	Diag   []byte
	// Blocked are names that the host refused while the runner ran.
	Blocked []string
}

// unclean reports whether an exit keeps the runner's evidence.
func unclean(reason ExitReason) bool {
	return reason == ExitFailed || reason == ExitOOM || reason == ExitLost
}

// evidence is an exited runner's code and usage and, for an unclean exit,
// its log tail and _diag tar.
type evidence struct {
	code      *int
	usage     *hostapi.Usage
	log, diag []byte
	blocked   []string
}
