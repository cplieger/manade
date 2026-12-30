package api

import (
	"context"

	"github.com/cplieger/access"
	"github.com/cplieger/access/accesswire"
	"github.com/cplieger/go/httpwire"
	"github.com/cplieger/go/sqlitestore/backup"
	"github.com/cplieger/go/storewire/backupapi"
	"github.com/cplieger/manade/internal/signin"
)

// backupPlace is where somebody mounts other folders for the backups, such as a share.
const backupPlace = "/backups"

// NewBackups answers the calls over all, the backups that c is about. restart begins to end
// the control plane, whose next start brings back what somebody has asked for.
func NewBackups(all *backup.Backups, c *backup.Config, restart func()) (*backupapi.Calls, error) {
	return backupapi.New(backupapi.Config{
		Backups: all, Store: c.Store, Open: c.Open, Dir: c.Dir, Place: backupPlace,
		Section: backupapi.Section(), SettingsFile: c.App, // whose file has its name
		Read: scoped(access.RightView), Make: scoped(signin.RightBackups),
		// It can give a kind of job any right and serve any repository, so it is for whoever
		// may do everything.
		Restore: httpwire.Access{Class: httpwire.Session, Scope: access.RightUsers, PersonOnly: true, RecentAuth: httpwire.RecentFullSignIn, Schemes: []string{accesswire.SchemeSession}},
		Who:     who, Restart: restart, Changes: "backups",
		RestartNote: func(context.Context) (string, error) {
			return "Running jobs go on. New ones wait until manade is back, usually less than a minute.", nil
		},
		Counts: map[string]backupapi.Table{"finished_jobs": {File: c.App, Table: "runs"}},
	})
}
