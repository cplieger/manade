package api

import (
	"cmp"
	"context"
	"log/slog"

	"github.com/cplieger/access"
	"github.com/cplieger/access/accesswire"
	"github.com/cplieger/go/httpwire"
	"github.com/cplieger/go/sqlitestore/backup"
	"github.com/cplieger/go/storewire/backupapi"
	"github.com/cplieger/manade/internal/signin"
	"github.com/cplieger/manade/internal/store"
)

// BackupsOn is what the calls over the backups work with.
type BackupsOn struct {
	// Place is where the folders are that somebody can choose for them.
	Place string
	// Restart begins to end the control plane, whose next start brings back what somebody
	// has asked for.
	Restart func()
	// Note writes down who asks for act on subject, before it is done.
	Note func(ctx context.Context, by *store.Actor, act, subject string) error
	Log  *slog.Logger
}

// NewBackups answers the calls over all, the backups that c is about.
func NewBackups(all *backup.Backups, c *backup.Config, on *BackupsOn) (*backupapi.Calls, error) {
	return backupapi.New(backupapi.Config{
		Backups: all, Store: c.Store, Open: c.Open, Dir: c.Dir, Place: on.Place,
		Section: backupapi.Section(), SettingsFile: c.App, // whose file has its name
		Read: scoped(access.RightView), Make: scoped(signin.RightBackups),
		// It can give a kind of job any right and serve any repository, so it is for whoever
		// may do everything.
		Restore: httpwire.Access{Class: httpwire.Session, Scope: access.RightUsers, PersonOnly: true, RecentAuth: httpwire.RecentFullSignIn, Schemes: []string{accesswire.SchemeSession}},
		Who:     who, Restart: on.Restart, Changes: "backups",
		Before: func(ctx context.Context, a backupapi.Act) error {
			by := actor(ctx)
			if err := on.Note(ctx, by, "backup_"+string(a.Does), string(cmp.Or(a.Run, a.State, backupapi.Name(a.Folder)))); err != nil {
				// A store that takes no line is one that somebody wants a backup for.
				on.Log.ErrorContext(ctx, "What somebody does with the backups could not be written down", "does", a.Does, "by", by.Name, "error", err)
			}
			return nil
		},
		RestartNote: func(context.Context) (string, error) {
			return "Running jobs go on. New ones wait until manade is back, usually less than a minute.", nil
		},
	})
}
