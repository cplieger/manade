package api

import (
	"cmp"
	"context"
	"log/slog"
	"time"

	"github.com/cplieger/access"
	"github.com/cplieger/go/sqlitestore/backup"
	"github.com/cplieger/go/storewire/backupapi"
	"github.com/cplieger/manade/internal/store"
)

// BackupsOn is what the calls over the backups work with.
type BackupsOn struct {
	// Place is where the folders are that somebody can choose for them.
	Place string
	// Restart begins to end the control plane, whose next start brings back what somebody
	// has asked for.
	Restart func()
	// Zone is the time zone that somebody has set.
	Zone func() *time.Location
	// Note writes down who asks for act on subject, before it is done.
	Note func(ctx context.Context, by *store.Actor, act, subject string) error
	Log  *slog.Logger
}

// NewBackups answers the calls over all, the backups that c is about.
func NewBackups(all *backup.Backups, c *backup.Config, on *BackupsOn) (*backupapi.Calls, error) {
	return backupapi.New(backupapi.Config{
		Backups: all, Store: c.Store, Open: c.Open, Dir: c.Dir, Place: on.Place,
		Section: backupapi.Section(), SettingsFile: c.App, // whose file has its name
		Read: scoped(access.RightView), Make: scoped(access.RightSettings),
		// A folder of somebody else's choice is a way to get at the backups, or to have none.
		Settings: byPerson(access.RightSettings),
		// It can give a kind of job any right and serve any repository, so it is for
		// the owner alone.
		Restore: byPerson(access.RightSettings),
		Who:     who, Zone: on.Zone, Restart: on.Restart, Changes: "backups",
		Before: func(ctx context.Context, a backupapi.Act) error {
			by := actor(ctx)
			if err := on.Note(ctx, by, "backup_"+string(a.Does), string(cmp.Or(a.Run, a.State, backupapi.Name(a.Folder)))); err != nil {
				// A store that takes no line is one that somebody wants a backup for.
				on.Log.ErrorContext(ctx, "journal.backup_act.save_failed", "does", a.Does, "by", by.Name, "error", err)
			}
			return nil
		},
		RestartNote: func(context.Context) (string, error) {
			return "Running jobs go on. New ones wait until manade is back, usually less than a minute.", nil
		},
	})
}
