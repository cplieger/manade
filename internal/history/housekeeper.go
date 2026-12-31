package history

import (
	"cmp"
	"context"
	"errors"
	"log/slog"
	"sync/atomic"
	"time"

	"github.com/cplieger/go/scheduler/v3"
	"github.com/cplieger/manade/internal/config"
	"github.com/cplieger/manade/internal/store"
)

// Retention the settings do not decide.
const (
	keepEvery = time.Hour
	exitsFor  = 24 * time.Hour
	// brokenRunners is how many runners that broke before they had a job stay of each
	// machine: one that breaks again and again leaves up to 8 MiB each time.
	brokenRunners = 20
	// queuedFor is as long as GitHub lets a job wait before it ends it.
	queuedFor      = 24 * time.Hour
	hostsFor       = 30 * 24 * time.Hour
	joinsFor       = 24 * time.Hour
	journalMaxRows = 20000
)

// keepLease is how long the housekeeper may go without a finished run
// before it reads unhealthy: two of its hourly runs.
const keepLease = 2 * keepEvery

// Housekeeper applies the history's retention.
type Housekeeper struct {
	st       *store.Store
	settings func() *config.Config
	log      *slog.Logger
	now      func() time.Time
	// since is when Run began or the last run finished, in Unix
	// nanoseconds, 0 before Run.
	since atomic.Int64
}

// NewHousekeeper answers a housekeeper of st under the settings settings
// answers at each run, nil for one that keeps everything; log is slog.Default() when nil.
func NewHousekeeper(st *store.Store, settings func() *config.Config, log *slog.Logger) *Housekeeper {
	return &Housekeeper{st: st, settings: settings, log: cmp.Or(log, slog.Default()), now: time.Now}
}

// Run keeps the store at once and every hour until ctx ends.
func (k *Housekeeper) Run(ctx context.Context) {
	k.since.Store(k.now().UnixNano())
	scheduler.RunLoop(ctx, k.run, scheduler.LoopOptions{Cadence: scheduler.Scheduled(keepEvery)})
}

// Due answers when a finished run is due: keepLease after Run began or the
// last run finished, zero before Run.
func (k *Housekeeper) Due() time.Time {
	since := k.since.Load()
	if since == 0 {
		return time.Time{}
	}
	return time.Unix(0, since).Add(keepLease)
}

// Healthy reports false once Due has passed.
func (k *Housekeeper) Healthy() bool {
	due := k.Due()
	return due.IsZero() || !k.now().After(due)
}

func (k *Housekeeper) run(ctx context.Context) {
	cfg := k.settings()
	if cfg == nil {
		k.since.Store(k.now().UnixNano())
		k.log.Info("history.housekeeping.skipped", "detail", "nobody can sign in, so nothing goes by its age")
		return
	}
	k.log.Info("history.housekeeping.started")
	if err := k.keep(ctx, cfg, k.now()); err != nil {
		switch {
		case errors.Is(err, store.ErrClosed):
			k.log.Info("history.housekeeping.skipped", "detail", "the store is not open, so it runs again in an hour")
		case ctx.Err() == nil:
			k.log.Warn("history.housekeeping.failed", "detail", "it runs again in an hour", "error", err)
		}
		return
	}
	k.since.Store(k.now().UnixNano())
	k.log.Info("history.housekeeping.finished")
}

// keep applies the retention at now: runs, evidence, kept exits, host events,
// probes, join codes and journal rows past their time go, and the hosts the settings no
// longer hold are forgotten.
func (k *Housekeeper) keep(ctx context.Context, cfg *config.Config, now time.Time) error {
	held := make([]string, len(cfg.Hosts))
	for i := range cfg.Hosts {
		held[i] = cfg.Hosts[i].Name
	}
	return k.st.Retain(ctx, &store.Retention{
		Runs: before(now, cfg.History.Runs), Evidence: before(now, cfg.History.Evidence), Broken: brokenRunners, Exits: now.Add(-exitsFor), Never: now.Add(-queuedFor),
		Hosts: now.Add(-hostsFor), Joins: now.Add(-joinsFor), Journal: before(now, cfg.History.Journal), JournalRows: journalMaxRows, Held: held,
	})
}

// before is the time whose older rows go after d. None goes for fewer days than
// one, which nobody can have meant.
func before(now time.Time, d config.Days) time.Time {
	if d < 1 {
		return time.Time{}
	}
	return now.Add(-d.Duration())
}
