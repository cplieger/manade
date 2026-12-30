package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"log/slog"
	"os"
	"os/signal"
	"slices"
	"sync"
	"sync/atomic"
	"syscall"
	"time"

	"github.com/cplieger/go/core/sealed"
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

// shareWait is how long the setup waits for a share that does not answer, and ownerEach
// how often the backups ask whether manade has an owner.
var shareWait, ownerEach = 5 * time.Second, 2 * time.Second

// copies are the backups of the control plane's store, which knows neither that store nor
// the key of its secrets before they are open.
type copies struct {
	*backup.Backups
	conf  backup.Config
	look  sync.Once
	found chan bool // whether something older is there, once somebody has looked
	calls *backupapi.Calls
	// restart begins to end the control plane, nil until there is something to end.
	restart atomic.Pointer[func()]
	set     atomic.Pointer[sqlitestore.Set]
	keys    atomic.Pointer[sealed.KeyFile]
}

func newCopies(dataDir string, log *slog.Logger) (*copies, error) {
	c := &copies{found: make(chan bool, 1)}
	conf, err := store.BackupConfig(dataDir, &store.Options{Log: log, Build: version})
	if err != nil {
		return nil, err
	}
	conf.Open = c.set.Load
	conf.KeyID = func() string {
		if k := c.keys.Load(); k != nil {
			return k.Sealer().KeyIDs().Current
		}
		return ""
	}
	conf.Changed = func() { c.calls.Changed() }
	if c.Backups, err = backup.New(conf); err != nil {
		return nil, err
	}
	c.conf = conf
	c.calls, err = api.NewBackups(c.Backups, &conf, backupPlace, func() {
		if end := c.restart.Load(); end != nil {
			(*end)()
		}
	})
	return c, err
}

// older reports that something from before lies beside the store: backups, a share for them
// that is not empty or does not answer, or what a reset has replaced. Whoever sets manade
// up could bring it back. It looks once, at the first question.
func (c *copies) older(ctx context.Context) bool {
	c.look.Do(func() {
		longer := context.WithoutCancel(ctx)
		go func() {
			replaced, err := sqlitestore.Earlier(longer, c.conf.Store)
			c.found <- err != nil || len(replaced) > 0 || filled(c.conf.Dir) || filled(backupPlace)
		}()
	})
	select {
	case is := <-c.found:
		c.found <- is
		return is
	case <-time.After(shareWait):
	case <-ctx.Done():
	}
	return true
}

// filled reports that something is in dir, or that nobody can say.
func filled(dir string) bool {
	all, err := os.ReadDir(dir)
	return err != nil && !errors.Is(err, fs.ErrNotExist) ||
		slices.ContainsFunc(all, func(e fs.DirEntry) bool { return e.Name() != "lost+found" }) // which each new disk has
}

// nights makes the backup of each night from the day on which manade has an owner, which
// owned reports. Before that there is nothing to keep, and a backup would pass for an older
// one.
func (c *copies) nights(ctx context.Context, owned func(context.Context) bool) {
	each := time.NewTicker(ownerEach)
	defer each.Stop()
	for !owned(ctx) {
		select {
		case <-ctx.Done():
			return
		case <-each.C:
		}
	}
	c.Nights(ctx, c.calls.Hour)
}

// carryOut brings back what somebody has asked for while the control plane ran, before the
// store opens. Where that cannot be, the control plane goes on with the store it finds, and
// the answer to who asked says why.
func (c *copies) carryOut(ctx context.Context, log *slog.Logger) {
	switch err := c.CarryOut(ctx); {
	case err == nil:
	case ctx.Err() != nil:
		log.Info("A stop has ended what somebody asked to bring back", "error", err)
	default:
		log.Error("What somebody asked to bring back was not brought back", "error", err)
	}
}

// opened takes the open store with what is set for the backups. It also shows what became of
// a restore that a power cut ended: the log and the answer to who asked say it from now on.
func (c *copies) opened(ctx context.Context, set *sqlitestore.Set, log *slog.Logger) {
	c.set.Store(set)
	if _, _, err := c.Last(ctx); err != nil {
		log.Warn("Nobody can say whether what somebody asked to bring back was brought back", "error", err)
	}
	if err := c.calls.Apply(ctx); err != nil {
		log.Error("The settings of the backups could not be read, so the usual number of them stays", "error", err)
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
		conf, err = store.BackupConfig(cfg.DataDir, &store.Options{Log: log, Build: version})
	}
	if err != nil {
		_, _ = fmt.Fprintln(stderr, "manade store:", err)
		return storecmd.Failed
	}
	return storecmd.Run(ctx, conf, args, stdout, stderr)
}
