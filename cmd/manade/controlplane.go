package main

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"io"
	stdlog "log"
	"log/slog"
	"net"
	"net/http"
	"os"
	"os/signal"
	"path/filepath"
	"slices"
	"sync"
	"sync/atomic"
	"syscall"
	"time"

	"github.com/cplieger/access"
	"github.com/cplieger/access/accessadmin"
	"github.com/cplieger/access/account"
	"github.com/cplieger/go/core/lifecycle"
	"github.com/cplieger/go/core/memlimit"
	"github.com/cplieger/go/core/slogx"
	"github.com/cplieger/go/health/v2"
	"github.com/cplieger/go/health/v2/probe"
	"github.com/cplieger/go/httpserver/v3"
	"github.com/cplieger/go/measure/v3"
	"github.com/cplieger/go/ownersock"
	"github.com/cplieger/go/sqlitestore"
	"github.com/cplieger/go/sqlitestore/storecmd"
	"github.com/cplieger/manade/internal/api"
	"github.com/cplieger/manade/internal/config"
	"github.com/cplieger/manade/internal/github"
	"github.com/cplieger/manade/internal/history"
	"github.com/cplieger/manade/internal/hostlink"
	"github.com/cplieger/manade/internal/obs"
	"github.com/cplieger/manade/internal/pool"
	"github.com/cplieger/manade/internal/settings"
	"github.com/cplieger/manade/internal/signin"
	"github.com/cplieger/manade/internal/status"
	"github.com/cplieger/manade/internal/store"
)

const controlPlaneUsage = "usage: manade control-plane [health]"

// runControlPlane runs `manade control-plane`, or `manade control-plane health`, its
// container healthcheck.
func runControlPlane(args []string, stderr io.Writer) int {
	if len(args) == 1 && args[0] == verbHealth {
		stdlog.SetOutput(io.Discard) // net/http writes what it read there
		return probe.CheckSetting(stderr, probe.Budget, "OPS_LISTEN_ADDR", config.OpsAddr(), "/healthz")
	}
	if len(args) != 0 {
		_, _ = fmt.Fprintln(stderr, controlPlaneUsage)
		return 2
	}
	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGTERM, os.Interrupt)
	defer stop()
	return serveControlPlane(ctx, stderr)
}

// Test seams: drainHook runs once /healthz and /readyz read draining, before
// the shutdown goes on.
var (
	listenHosts = hostlink.ListenSocket
	listenAdmin = ownersock.Listen
	listenTLS   = httpserver.Listen
	runOps      = httpserver.RunWithOps
	connect     = github.Connection
	drainHook   = func() {}
)

// storeFiles is how many files the store has: manade's own rows, and the accounts.
const storeFiles = 2

const stageStore = "store"

// notStarted writes that the program ends at stage, before it serves, and answers its exit code.
func notStarted(log *slog.Logger, stage string, err error, more ...any) int {
	log.Error("app.start.failed", append([]any{"stage", stage, "error", err}, more...)...)
	return 1
}

// serveControlPlane runs the control plane until ctx ends. The ops
// listener binds first and stops last, so /healthz and /readyz answer
// starting while the store opens and draining until the pool has shut down.
func serveControlPlane(ctx context.Context, stderr io.Writer) int {
	failed := measure.NewErrorsLogged()
	level, form := logAs(stderr, slogx.JSON, func(event string) { failed.Inc(event) })
	log := slog.Default()
	memlimit.Set(memlimit.Config{Logger: log, Beside: storeFiles * sqlitestore.MemoryPerFile})
	said := status.NewLog(log)
	hc := &cpHealth{said: said.Checks()}
	defer sayStart(ctx, log, hc)()
	cfg, err := config.LoadControlPlane()
	if err != nil {
		return notStarted(log, "env", err)
	}
	m, err := obs.New(version, log, failed)
	if err != nil {
		return notStarted(log, "figures", err)
	}
	opsCtx, stopOps := context.WithCancel(context.WithoutCancel(ctx))
	defer stopOps()
	r := &cpRun{cfg: cfg, metrics: m, health: hc, said: said, log: log, level: level, form: form}
	ops, err := httpserver.ListenOps(opsCtx, httpserver.OpsConfig{
		Metrics: m.Handler(), Healthz: hc.handler(), Readyz: hc.readyz(), Logger: log,
		Setting: "OPS_LISTEN_ADDR", Addr: cfg.OpsAddr, HostPolicy: r.monitoring,
	})
	if err != nil {
		return notStarted(log, "ops_listener", err)
	}
	var tln net.Listener
	if cfg.HostsAddr != "" {
		if tln, err = listenTLS(ctx, httpserver.ListenSetting{Name: "HOSTS_LISTEN_ADDR", Addr: cfg.HostsAddr}); err != nil {
			return notStarted(log, "host_listener", err)
		}
		// ServeTLS closes it too; a second Close is harmless.
		defer tln.Close()
	}
	runCtx, stopRun := context.WithCancel(ctx)
	defer stopRun()
	opsDone := make(chan error, 1)
	go func() {
		opsDone <- runOps(opsCtx, ops)
		stopRun()
	}()
	r.ops, r.tls = ops.Addr(), tln
	code := servePool(runCtx, r)
	stopOps()
	if err := <-opsDone; err != nil {
		log.Error("app.run.failed", "stage", "ops_listener", "error", err)
		code = 1
	}
	return code
}

// bootEvery is how often a start that goes on says so.
var bootEvery = 150 * time.Second

// sayStart writes that the control plane starts, before any wait, again while the start goes
// on, and once the first look at the hosts has ended. A store that cannot open is no start
// any more, and says so itself. The function it answers ends that.
func sayStart(ctx context.Context, log *slog.Logger, h interface{ booted() (yes, never bool) }) (stop func()) {
	lifecycle.Begin(log, appName, version)
	ctx, cancel := context.WithCancel(ctx)
	var wg sync.WaitGroup
	wg.Go(func() {
		began := time.Now()
		said := began
		tick := time.NewTicker(time.Second)
		defer tick.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-tick.C:
			}
			since := int64(time.Since(began).Seconds())
			booted, never := h.booted()
			switch {
			case never:
				return
			case booted:
				log.Info("controlplane.service.started", "version", version, "seconds", since)
				return
			case time.Since(said) >= bootEvery:
				said = time.Now()
				log.Info("controlplane.service.still_starting", "version", version, "seconds", since)
			}
		}
	})
	return func() { cancel(); wg.Wait() }
}

// cpRun is what servePool runs with.
type cpRun struct {
	cfg     *config.ControlPlane
	metrics *obs.Metrics
	health  *cpHealth
	ops     net.Addr
	// tls is the bound TLS host listener, nil with HOSTS_LISTEN_ADDR empty.
	tls net.Listener
	log *slog.Logger
	// said has the conditions as they were last looked at.
	said *health.ConditionLog
	// level is what log writes at least, and form how: info and JSON until the settings say.
	level *slog.LevelVar
	form  *slogx.FormatVar
	// named says whether a machine or a kind of job has that name, nil without a store.
	named func(string) bool
	// key is the key file as the start found it.
	key *foundKey
	// ports are the API's, once they are open.
	ports atomic.Pointer[httpserver.Ports]
}

// monitoring are the names by which a program may call the ops port, a setting of the
// sign-in. A number and localhost need none.
func (r *cpRun) monitoring() *httpserver.HostPolicy {
	if p := r.ports.Load(); p != nil {
		return p.OpsHosts()
	}
	return nil
}

// servePool holds the store's lock and runs the pool, its host listener,
// its history and its housekeeping over the open store until ctx ends.
func servePool(ctx context.Context, r *cpRun) int {
	folder := filepath.Join(r.cfg.DataDir, store.Folder)
	r.key = findKey(ctx, r.cfg.KeyPath, r.log)
	if r.key.err == nil {
		defer r.key.Close() // a second Close is harmless
	}
	var saved *copies
	way, err := signin.NewSettings(func(ctx context.Context) bool { return saved.calls.Found(ctx) }, r.key.Sealer(), r.log)
	if err != nil {
		return notStarted(r.log, "sign_in", err)
	}
	o := store.Options{Log: r.log, Build: version, KeyFile: r.cfg.KeyPath, Place: backupPlace, SignIn: way}
	saved, err = newCopies(r.cfg.DataDir, &o)
	if err != nil {
		return notStarted(r.log, "backups", err)
	}
	saved.carryOut(ctx, r.log)
	st, err := store.Open(ctx, r.cfg.DataDir, o)
	switch {
	case errors.Is(err, sqlitestore.ErrLocked):
		return notStarted(r.log, stageStore, err, "folder", folder, "detail", "another program has the store open, so this one does not start")
	case errors.Is(err, sqlitestore.ErrNotMounted):
		return notStarted(r.log, stageStore, err, "folder", r.cfg.DataDir, "detail", storecmd.Explain(appName, err))
	case err != nil && ctx.Err() != nil: // a stop says nothing about the files
		return 0
	case err != nil:
		return outage(ctx, r, folder, nil, saved, err)
	}
	saved.opened(ctx, st, r.log)
	if err := st.Fault(); err != nil {
		return outage(ctx, r, folder, st, saved, err)
	}
	return serveStore(ctx, r, st, saved)
}

// outage holds a control plane whose store cannot open, for why, until ctx ends: /healthz
// names the reason and the log the error, and the files are left as they were. The API and
// the commands on the server go on: the owner signs in and brings a backup back. st is nil
// where not even the accounts open, and then every call answers that nobody can sign in.
func outage(ctx context.Context, r *cpRun, folder string, st *store.Store, saved *copies, why error) int {
	ends := &open{}
	defer ends.giveUp(ctx, r.log)
	var secrets *settings.Secrets
	var parts []lifecycle.Part
	var keys *keyFile
	if st != nil {
		*ends = append(*ends, func(context.Context) error { return st.Close() })
		if ctx.Err() != nil { // a stop says nothing about the files
			return 0
		}
		var err error
		if keys, err = r.keys(ctx, st, saved, ends); err != nil { // whoever is signed in can still bring a backup back
			keys = unusable(r.cfg.KeyPath, "other")
		}
		secrets, parts = keys.secrets(), append(parts, watched(st))
	}
	ctx, stop := context.WithCancelCause(ctx)
	defer stop(nil)
	saved.restartBy(func() { stop(errStartAnew) }, r.log)
	var ports *apiPorts
	watch := &status.Watch{Said: r.said, Read: func(context.Context) (*status.Facts, error) {
		return ports.facts(ctx, st, keys, &status.Facts{Backups: saved.State(time.Now())}), why
	}}
	ports, err := openAPI(ctx, r, st, secrets, saved, &api.Options{Status: watch, Started: time.Now()})
	if err != nil { // the command on the server still helps, and /healthz names it
		r.log.Error("api.service.failed", "error", err)
		ports = &apiPorts{}
	}
	if st == nil {
		ports.why = why
	}
	saved.signsIn.Store(new(ports.signsIn))
	*ends = append(*ends, func(ctx context.Context) error { ports.end(ctx, r.log); return nil })
	parts = append(parts, part("status", watch.Run), part("backups", saved.note))
	if ports.ports != nil {
		parts = append(parts, lifecycle.Part{Name: "api", Run: ports.run})
	}
	if ports.serving() {
		parts = append(parts, lifecycle.Part{Name: "names", Run: st.SignIn().Follow})
	}
	said := []any{"detail", "no job starts until the store is repaired or replaced and the control plane restarts", "folder", folder, "error", why, "ops", r.ops.String(), "help", storecmd.Explain(appName, why)}
	if aln := r.admin(); aln != nil {
		*ends = append(*ends, func(context.Context) error { _ = aln.Close(); return nil }) // httpserver.Run has closed it already
		parts, said = append(parts, r.commands(st, keys, ports, aln)), append(said, "admin_socket", r.cfg.AdminSocket)
	}
	r.log.Error("store.files.open_failed", append(said, ports.where()...)...)
	r.metrics.Ready(&obs.Sources{Conditions: watch.Now})
	r.health.outage(why)
	return r.run(ctx, parts, ends)
}

// noKeyFile is the exit code of a start whose key file did not open, 0 where a stop has ended it.
func noKeyFile(ctx context.Context, log *slog.Logger) int {
	if ctx.Err() != nil {
		return 0
	}
	return notStarted(log, "key_file", errors.New("the key file did not open, and the line before says why"))
}

// watched ends the control plane once one of the files of st has stopped.
func watched(st *store.Store) lifecycle.Part {
	return lifecycle.Part{Name: "store", Last: true, Run: func(ctx context.Context) error { return storeEnds(ctx, st) }}
}

// visitor says who q comes from. Nobody asks before the ports are open.
func (r *cpRun) visitor(q *http.Request) access.ClientAddr {
	return access.ClientAddr(r.ports.Load().Visitor(q))
}

// admin opens the socket of the commands on the server, nil where it does not open.
func (r *cpRun) admin() net.Listener {
	aln, err := listenAdmin(ownersock.Config{Path: r.cfg.AdminSocket, Logger: r.log})
	if err != nil {
		r.log.Error("controlplane.admin_socket.open_failed", "detail", "the commands of manade admin do not work before the next start, and with them the code for a first setup on this server; everything else does", "socket", r.cfg.AdminSocket, "error", err)
		return nil
	}
	return aln
}

// commands answers the commands on the server over aln.
func (r *cpRun) commands(st *store.Store, keys *keyFile, ports *apiPorts, aln net.Listener) lifecycle.Part {
	c := accessadmin.Config{Program: appName, Accounts: ports.accounts, Logger: r.log}
	if st != nil {
		c.SetAddress = func(ctx context.Context, to string) (account.RulesImpact, error) {
			return st.SignIn().SetAddress(ctx, ports.accounts(), to)
		}
		c.AddProxy, c.ResetReach = st.SignIn().Reach.AddProxy, st.SignIn().Reach.Reset
	}
	if keys != nil {
		c.NewKey = func(ctx context.Context) (int, error) { return keys.newKey(ctx, st) }
	}
	adm := httpserver.New(accessadmin.Handler(c))
	adm.ConnContext = ownersock.ConnContext
	return lifecycle.Part{Name: "admin_socket", Last: true, Optional: true, Run: func(ctx context.Context) error { return httpserver.Run(ctx, adm, aln) }}
}

// keys opens the key file for st, and has ends close it.
func (r *cpRun) keys(ctx context.Context, st *store.Store, saved *copies, ends *open) (*keyFile, error) {
	keys, err := openKeys(ctx, r.key, st, r.log)
	if err != nil {
		return nil, err
	}
	*ends = append(*ends, func(context.Context) error { return keys.Close() })
	saved.keys.Store(keys)
	return keys, nil
}

// run runs parts until ctx ends, closes what ends names, and answers the code to end with.
func (r *cpRun) run(ctx context.Context, parts []lifecycle.Part, ends *open) int {
	err := lifecycle.Run(ctx, lifecycle.Config{
		Logger: r.log, Parts: parts, Close: ends.take(), Within: stopWithin,
		Drain: func() { r.health.beginDrain(); drainHook() },
	})
	if err != nil {
		r.log.Error("app.run.failed", "stage", lifecycle.Stage(err), "error", err)
		return 1
	}
	if errors.Is(context.Cause(ctx), errStartAnew) {
		return restartCode
	}
	return 0
}

// errStartAnew ends a control plane that somebody has asked to start anew.
var errStartAnew = errors.New("the control plane starts anew")

// Test seams for the end of the store's two files.
var stopped, peopleStopped = (*store.Store).Stopped, (*store.Store).PeopleStopped

// open is what the end closes, the last one first.
type open []func(context.Context) error

// take hands it over to who closes it from now on.
func (o *open) take() []func(context.Context) error {
	all := *o
	*o = nil
	return all
}

// giveUp closes what nobody has taken, for a start that fails.
func (o *open) giveUp(ctx context.Context, log *slog.Logger) {
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), stopWithin)
	defer cancel()
	for _, end := range slices.Backward(*o) {
		if err := end(ctx); err != nil {
			log.Error("controlplane.service.close_failed", "error", err)
		}
	}
}

// serveStore runs the pool and its loops over st until ctx ends or the store
// stops, and closes st.
func serveStore(ctx context.Context, r *cpRun, st *store.Store, saved *copies) int {
	ends := &open{func(context.Context) error { return st.Close() }}
	defer ends.giveUp(ctx, r.log)
	keys, err := r.keys(ctx, st, saved, ends)
	if err != nil {
		return noKeyFile(ctx, r.log)
	}
	secrets := keys.secrets()
	source, err := newFeed(r, st, secrets)
	if err != nil {
		return notStarted(r.log, "github", err, "detail", "the way to GitHub could not be built")
	}
	*ends = append(*ends, func(ctx context.Context) error { source.close(ctx); return nil })
	r.named = source.named
	first, err := source.first(ctx)
	if err != nil {
		return notStarted(r.log, "accounts", err, "detail", "manade could not work out whom it serves")
	}
	hostsSocket := cmp.Or(r.cfg.HostsSocket, hostlink.SocketPath)
	ln, err := listenHosts(hostsSocket)
	if err != nil {
		return notStarted(r.log, "hosts_socket", err, "socket", hostsSocket)
	}
	aln := r.admin()
	if aln != nil {
		// httpserver.Run closes it too; a second Close is harmless.
		defer aln.Close()
	}

	ctx, stop := context.WithCancelCause(ctx)
	defer stop(nil)
	saved.restartBy(func() { stop(errStartAnew) }, r.log)
	hosts, err := startHosts(ctx, r, st, secrets)
	if err != nil {
		return notStarted(r.log, "enrol", err)
	}
	srv := hosts.srv
	rec := history.NewRecorder(st, r.log)
	reg := pool.NewRegistry(first, &pool.Deps{
		Links: hostLinks{srv: srv, enrol: hosts.enrol}, Metrics: r.metrics, Runs: rec, Hosts: rec, Settle: source,
		Records: scaleSetRecords{st}, Routes: routeRecords{st}, Reread: source.signal, Log: r.log,
	})
	var ports *apiPorts
	watch := &status.Watch{Said: r.said, Read: func(ctx context.Context) (*status.Facts, error) {
		return factsNow(ctx, st, ports.facts(ctx, st, keys, &status.Facts{
			Backups: saved.State(time.Now()), Pool: reg.Snapshot(), ListenerDown: r.tls != nil && !hosts.serving(),
		}))
	}}
	ports, err = openAPI(ctx, r, st, secrets, saved, &api.Options{GitHub: source, Pool: poolNow{reg, source}, Joining: hosts.enrol, Status: watch, Started: time.Now()})
	if err != nil {
		return notStarted(r.log, "api", err)
	}
	saved.signsIn.Store(new(ports.signsIn))
	*ends = append(*ends, func(ctx context.Context) error { ports.end(ctx, r.log); return nil })
	keeper := history.NewHousekeeper(st, ports.whileServing(source.config.Load), r.log)
	r.metrics.Ready(&obs.Sources{Pool: reg.Snapshot, Store: st, Conditions: watch.Now, Housekeeping: keeper.Due})
	r.health.ready(&cpParts{hosts: health.SignalFunc(hosts.accepting), serving: health.SignalFunc(hosts.serving), api: health.SignalFunc(ports.serving), pool: reg.Health, recorder: rec, housekeeper: keeper, accounts: source, looks: watch})

	// The pool's shutdown removes idle runners over the host links and records their exits, so
	// what it needs for that comes last.
	parts := []lifecycle.Part{
		part("pool", reg.Run), part("status", watch.Run), part("accounts", source.run), part("housekeeping", keeper.Run), part("figures", r.metrics.RecordFigures),
		part("backups", func(ctx context.Context) { saved.Nights(ctx, saved.calls.Night) }),
		watched(st),
		{Name: "recorder", Last: true, Run: func(ctx context.Context) error { rec.Run(ctx); return nil }},
		{Name: "hosts_listener", Last: true, Run: func(ctx context.Context) error { return srv.Serve(ctx, ln) }},
	}
	if r.tls != nil {
		parts = append(parts, lifecycle.Part{Name: "hosts_tls_listener", Last: true, Run: func(ctx context.Context) error {
			failed := srv.ServeTLS(ctx, r.tls, hosts.enrol)
			hosts.tlsFailed.Store(failed != nil)
			return failed
		}})
	}
	if aln != nil {
		parts = append(parts, r.commands(st, keys, ports, aln))
	}
	if ports.ports != nil {
		parts = append(parts, lifecycle.Part{Name: "api", Run: ports.run})
	}
	if ports.serving() {
		parts = append(parts, lifecycle.Part{Name: "names", Run: st.SignIn().Follow})
	}
	source.apply = reg.Apply
	defer source.follow(ctx)()
	running := []any{"version", version, "ops", r.ops.String(), "hosts_socket", hostsSocket}
	if aln != nil {
		running = append(running, "admin_socket", r.cfg.AdminSocket)
	}
	if r.tls != nil {
		running = append(running, "hosts_listen", r.tls.Addr().String())
	}
	running = append(running, ports.where()...)
	r.log.Info("controlplane.service.ready", running...)
	ports.sayFirst(ctx, st, r.log)
	return r.run(ctx, parts, ends)
}

// stopWithin is less than the 60 seconds that the start file gives a stop. A pool that
// removes its idle runners asks each machine and GitHub, for which the usual 8 are too few.
const stopWithin = 50 * time.Second

// storeEnds returns once ctx ends, or with an error once one of the store's files has stopped.
func storeEnds(ctx context.Context, st *store.Store) error {
	select {
	case <-stopped(st):
		return errStoreStopped
	case <-peopleStopped(st):
		return errStoreStopped
	case <-ctx.Done():
		return nil
	}
}

// part is a part of the control plane that ends with its context and has no error.
func part(name string, run func(context.Context)) lifecycle.Part {
	return lifecycle.Part{Name: name, Run: func(ctx context.Context) error { run(ctx); return nil }}
}

// errStoreStopped ends a control plane that does not know whether its last save is on
// the disk.
var errStoreStopped = errors.New("nobody knows whether the last save is on the disk; a new start finds out, and running jobs go on")
