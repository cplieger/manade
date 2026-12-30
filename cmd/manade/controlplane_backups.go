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

	"github.com/cplieger/go/core/sealed"
	"github.com/cplieger/go/sqlitestore"
	"github.com/cplieger/go/sqlitestore/backup"
	"github.com/cplieger/go/sqlitestore/storecmd"
	"github.com/cplieger/manade/internal/config"
	"github.com/cplieger/manade/internal/store"
)

// backupHour is when the nightly backup is made, by the clock of the container (TZ).
const backupHour = 2

// copies are the backups of the control plane's store, which knows neither that store nor
// the key of its secrets before they are open.
type copies struct {
	*backup.Backups
	set  atomic.Pointer[sqlitestore.Set]
	keys atomic.Pointer[sealed.KeyFile]
}

func newCopies(dataDir string, log *slog.Logger) (*copies, error) {
	c := &copies{}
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
	c.Backups, err = backup.New(conf)
	return c, err
}

// carryOut brings back what somebody has asked for while the control plane ran, before the
// store opens. Where that cannot be, the store is as it was, and the answer to who asked
// says why.
func (c *copies) carryOut(ctx context.Context, log *slog.Logger) {
	if err := c.CarryOut(ctx); err != nil {
		log.Error("What somebody asked to bring back was not brought back, so the store is as it was", "error", err)
	}
}

// runStore is `manade store`: the commands for the day on which the control plane does not
// start, or should go back to a backup.
func runStore(args []string, stdout, stderr io.Writer) int {
	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGTERM, os.Interrupt)
	defer stop()
	cfg, err := config.LoadControlPlane()
	var conf backup.Config
	if err == nil { // the command says itself what happens, so nothing goes to the log
		conf, err = store.BackupConfig(cfg.DataDir, &store.Options{Log: slog.New(slog.DiscardHandler), Build: version})
	}
	if err != nil {
		_, _ = fmt.Fprintln(stderr, "manade store:", err)
		return storecmd.Failed
	}
	return storecmd.Run(ctx, conf, args, stdout, stderr)
}
