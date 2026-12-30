// Package signin is who may use manade: the people, their sessions and their keys for
// programs, as access keeps and judges them.
package signin

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"net/netip"
	"time"

	"github.com/cplieger/access"
	"github.com/cplieger/access/accessdb"
	"github.com/cplieger/access/account"
	"github.com/cplieger/access/ratelimit"
	"github.com/cplieger/go/httpserver/v3"
	"github.com/cplieger/go/sqlitestore"
	"github.com/cplieger/manade/internal/settings"
)

// What a person or a key may do in manade beside what means the same in every app.
const (
	RightJobs     = "jobs"
	RightLogs     = "logs"
	RightMachines = "machines"
	RightHistory  = "history"
	RightBackups  = "backups"
)

// Rights are what a person or a key may do in manade, in the order a form shows them.
func Rights() []account.Right {
	return []account.Right{
		{Name: access.RightView},
		{Name: RightJobs, Label: "Stop jobs and pause machines", Allows: "End a job that runs, and keep a machine from taking new ones."},
		{Name: RightLogs, Label: "Read job logs", Allows: "Read what a failed job printed, which can hold what the job works with."},
		{Name: access.RightSettings},
		{Name: RightMachines, Label: "Add and remove machines", Allows: "Let a machine run jobs, set what its jobs can reach, and take it away."},
		{Name: access.RightConnections},
		{Name: access.RightCommands, Allows: "Give a kind of job the rights of the machine it runs on: its Docker, its folders, or all of it."},
		{Name: RightHistory, Label: "Delete run history", Allows: "Delete finished jobs with their logs, and set how long they are kept."},
		{Name: RightBackups, Label: "Make backups", Allows: "Have manade make a backup now, as a script does before an update. The oldest one made this way goes once there are more than are kept."},
		{Name: access.RightUsers},
		{Name: access.RightAPIKeys},
	}
}

// Options is what Open needs.
type Options struct {
	// DB is the file of the people, with Part beside access's own.
	DB      *sqlitestore.DB
	Secrets *settings.Secrets
	// Older reports that something older lies beside this manade, such as backups, which
	// whoever sets it up could bring back. Nil is nothing.
	Older func(context.Context) bool
	// Log is nil for slog.Default().
	Log *slog.Logger
}

// Service is the people of an open file.
type Service struct {
	*account.Service
	limiter *ratelimit.Limiter
}

// Open answers the people of o.DB. Close ends it.
func Open(ctx context.Context, o *Options) (*Service, error) {
	keys, err := keysOf(ctx, o.DB, o.Secrets)
	if err != nil {
		return nil, err
	}
	devices, err1 := access.NewSealer(keys.devices)
	codes, err2 := access.NewSealer(keys.codes)
	hasher, err3 := access.NewHasher(access.HasherConfig{})
	people := accessdb.New(o.DB)
	authn, err4 := access.New(account.AuthStore(people), access.Config{
		Cookie: access.CookieConfig{Name: "manade_session"}, ActivityThrottle: time.Minute, Logger: o.Log,
	})
	if e := errors.Join(err1, err2, err3, err4); e != nil {
		return nil, e
	}
	// Close ends what these two started, and not the end of ctx.
	ctx = context.WithoutCancel(ctx)
	limits := ratelimit.DefaultConfig()
	limits.Devices, limits.Logger = devices, o.Log
	limiter, err := ratelimit.New(ctx, limits)
	if err != nil {
		return nil, err
	}
	rules := account.Rules{SetupTokenRequired: codeNeeded(o.Older), KeyPrefix: "manade_"}
	s, err := account.New(ctx, account.Config{
		Store: people, Policy: account.RightsPolicy{}, Authenticator: authn, Hasher: hasher, Limiter: limiter,
		Rules: func() account.Rules { return rules }, TOTP: account.TOTPConfig{Sealer: codes, Issuer: "manade"},
		Rights: Rights(), FailureKey: keys.failures, Logger: o.Log,
	})
	if err != nil {
		return nil, errors.Join(err, limiter.Shutdown(ctx))
	}
	return &Service{Service: s, limiter: limiter}, nil
}

// codeNeeded reports that whoever sets manade up from c has to give the code a command
// on the server prints: everybody but a person at home, and they too where something older
// lies there. Jobs of others can run on this machine, so loopback is not home, and neither
// is an address of the machine's own.
func codeNeeded(older func(context.Context) bool) func(context.Context, account.Client) bool {
	return func(ctx context.Context, c account.Client) bool {
		forwarder := httpserver.NewForwarderCheck()
		home := account.Locality{Forwarder: func(a netip.Addr) bool { return a.IsLoopback() || forwarder.IsForwarder(a) }, Copy: older}
		return home.TokenRequired(ctx, c)
	}
}

// Close ends what Open started.
func (s *Service) Close(ctx context.Context) error {
	return errors.Join(s.Shutdown(ctx), s.limiter.Shutdown(ctx))
}

// Audit writes down who was refused.
func Audit(log *slog.Logger) func(*http.Request, access.AuditEvent) {
	return func(r *http.Request, e access.AuditEvent) {
		if e.Success {
			return
		}
		log.WarnContext(r.Context(), "Somebody was refused", "event", e.Kind, "reason", e.Reason, "client", e.IP, "user_id", e.UserID, "key_id", e.KeyID)
	}
}
