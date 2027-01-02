package main

import (
	"context"
	"fmt"
	"io"
	"log/slog"
	"os"
	"os/signal"
	"sync/atomic"
	"syscall"
	"time"

	"github.com/cplieger/go/core/sealed"
	"github.com/cplieger/go/health/v2"
	"github.com/cplieger/go/sqlitestore"
	"github.com/cplieger/go/sqlitestore/backup"
	"github.com/cplieger/go/sqlitestore/storecmd"
	"github.com/cplieger/go/storewire/backupapi"
	"github.com/cplieger/manade/internal/api"
	"github.com/cplieger/manade/internal/config"
	"github.com/cplieger/manade/internal/store"
)

// backupPlace is where somebody mounts other folders for the backups, such as a share.
var backupPlace = "/backups"

// copies are the backups of the control plane's store, which knows neither that store nor
// the key of its secrets before they are open.
type copies struct {
	*backup.Backups
	// conf is what Backups was made of.
	conf  backup.Config
	calls *backupapi.Calls
	// restart begins to end the control plane, nil until there is something to end.
	restart atomic.Pointer[func()]
	st      atomic.Pointer[store.Store]
	keys    atomic.Pointer[keyFile]
	// signsIn says that somebody can sign in, nil until the API has been tried.
	signsIn atomic.Pointer[func() bool]
}

func newCopies(dataDir string, o *store.Options) (*copies, error) {
	c := &copies{}
	conf, err := store.BackupConfig(dataDir, o)
	if err != nil {
		return nil, err
	}
	conf.Open = func() *sqlitestore.Set {
		if st := c.st.Load(); st != nil {
			return st.Set()
		}
		return nil
	}
	conf.KeyID = func() string {
		if k := c.keys.Load(); k != nil {
			return k.sealer().KeyIDs().Current
		}
		return ""
	}
	conf.Changed = func() { c.calls.Changed() }
	conf.KeepAll = c.nobodySignsIn
	conf.KeyGone = func() bool {
		k := c.keys.Load()
		return k != nil && k.wrong().Code == health.KeyFileGone().Name
	}
	if c.Backups, err = backup.New(conf); err != nil {
		return nil, err
	}
	c.conf = conf
	c.calls, err = api.NewBackups(c.Backups, &conf, &api.BackupsOn{
		Place: backupPlace, Log: o.Log,
		Restart: func() {
			if end := c.restart.Load(); end != nil {
				(*end)()
			}
		},
		Zone: func() *time.Location {
			zone, e := c.st.Load().Zone(context.Background())
			if e != nil {
				return time.Local // a store that cannot be read is said elsewhere
			}
			return zone
		},
		Note: func(ctx context.Context, by *store.Actor, act, subject string) error {
			return c.st.Load().NoteAsked(ctx, by, act, subject)
		},
	})
	return c, err
}

// noteEvery is how often note looks again, for a disk that was full.
const noteEvery = 10 * time.Minute

// note writes down until ctx ends whether anybody can sign in, and makes no backup: the night
// after the repair then removes none. Next needs an hour for that, which nobody can read from
// a store that does not open, so it is asked of other Backups, and State reports no night as
// late that there was not.
func (c *copies) note(ctx context.Context) {
	look, err := backup.New(c.conf)
	if err != nil { // newCopies has made one of the same
		<-ctx.Done()
		return
	}
	for ctx.Err() == nil {
		look.Next(ctx, time.Now(), 0)
		select {
		case <-ctx.Done():
		case <-time.After(noteEvery):
		}
	}
}

// nobodySignsIn reports that nobody can look at the backups and take one back: the API is
// closed, nobody has set manade up, or the key of the second factors is missing.
func (c *copies) nobodySignsIn() bool {
	signsIn, k := c.signsIn.Load(), c.keys.Load()
	return signsIn == nil || !(*signsIn)() || k != nil && k.away.Code != ""
}

// carryOut brings back what somebody has asked for while the control plane ran, before the
// store opens. Where that cannot be, the control plane goes on with the store it finds, and
// the answer to who asked says why.
func (c *copies) carryOut(ctx context.Context, log *slog.Logger) {
	switch err := c.CarryOut(ctx); {
	case err == nil:
	case ctx.Err() != nil:
		log.Info("backup.restore.stopped", "detail", "a stop has ended what somebody asked to bring back", "error", err)
	default:
		log.Error("backup.restore.failed", "detail", "what somebody asked to bring back was not brought back", "error", err)
	}
}

// restartBy has a restart that somebody asks for end the control plane by stop.
func (c *copies) restartBy(stop func(), log *slog.Logger) {
	c.restart.Store(new(func() {
		log.Info("controlplane.service.restarting", "detail", "somebody has asked to bring something back, which the next start tries")
		stop()
	}))
}

// opened takes the open store with what is set for the backups. It also shows what became of
// a restore that a power cut ended: the log and the answer to who asked say it from now on.
func (c *copies) opened(ctx context.Context, st *store.Store, log *slog.Logger) {
	c.st.Store(st)
	if _, _, err := c.Last(ctx); err != nil {
		log.Warn("backup.restore.unknown", "detail", "nobody can say whether what somebody asked to bring back was brought back", "error", err)
	}
	if st.Fault() != nil {
		return
	}
	if err := api.Begin(ctx, st, c.calls); err != nil {
		log.Error("settings.confirmation.failed", "detail", "nobody can say whether somebody has confirmed the settings", "error", err)
	}
	if set, err := st.Settings(ctx); err == nil && len(set.Unconfirmed) > 0 {
		log.Warn("settings.confirmation.awaited", "detail", "status.get says what waits until somebody has looked at the settings and called settings.confirm", "no_job_starts", set.Held)
	}
	if err := c.calls.Apply(ctx); err != nil {
		log.Error("backup.settings.read_failed", "detail", "the usual number of backups stays", "error", err)
	}
}

// runStore is `manade store`: the commands for the day on which the control plane does not
// start, or should go back to a backup.
func runStore(args []string, stdout, stderr io.Writer) int {
	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGTERM, os.Interrupt)
	defer stop()
	cfg, err := config.LoadControlPlane()
	var conf backup.Config
	if err == nil { // the command itself says what it does, and the log only what it cannot
		log := slog.New(slog.NewTextHandler(stderr, &slog.HandlerOptions{Level: slog.LevelWarn}))
		conf, err = store.BackupConfig(cfg.DataDir, &store.Options{Log: log, Build: version, KeyFile: cfg.KeyPath, Place: backupPlace})
		conf.KeyGone = func() bool { // whoever stops a running manade then loses its key
			_, e := sealed.OpenKeyFileReadOnly(ctx, cfg.KeyPath)
			return e != nil
		}
	}
	if err != nil {
		_, _ = fmt.Fprintln(stderr, "manade store:", err)
		return storecmd.Failed
	}
	return storecmd.Run(ctx, conf, args, stdout, stderr)
}
