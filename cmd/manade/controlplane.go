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
	"os"
	"os/signal"
	"path/filepath"
	"sync"
	"sync/atomic"
	"syscall"
	"time"

	"github.com/cplieger/access/accessadmin"
	"github.com/cplieger/go/core/lifecycle"
	"github.com/cplieger/go/health/v2"
	"github.com/cplieger/go/health/v2/probe"
	"github.com/cplieger/go/httpserver/v3"
	"github.com/cplieger/go/ownersock"
	"github.com/cplieger/go/sqlitestore"
	"github.com/cplieger/go/sqlitestore/storecmd"
	"github.com/cplieger/manade/internal/api"
	"github.com/cplieger/manade/internal/config"
	"github.com/cplieger/manade/internal/github"
	"github.com/cplieger/manade/internal/history"
	"github.com/cplieger/manade/internal/hostcheck"
	"github.com/cplieger/manade/internal/hostlink"
	"github.com/cplieger/manade/internal/obs"
	"github.com/cplieger/manade/internal/pool"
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
	listenAPI   = httpserver.ListenTLS
	listenPlain = httpserver.Listen
	runOps      = httpserver.RunWithOps
	connect     = github.Connection
	drainHook   = func() {}
)

// serveControlPlane runs the control plane until ctx ends. The ops
// listener binds first and stops last, so /healthz and /readyz answer
// starting while the store opens and draining until the pool has shut down.
func serveControlPlane(ctx context.Context, stderr io.Writer) int {
	level := logTo(stderr)
	log := slog.Default()
	hc := &cpHealth{}
	defer sayStart(ctx, log, hc)()
	cfg, err := config.LoadControlPlane()
	if err != nil {
		log.Error("controlplane.env.invalid", "error", err)
		return 1
	}
	m, err := obs.New(version, log)
	if err != nil {
		log.Error("controlplane.metrics.failed", "error", err)
		return 1
	}
	opsCtx, stopOps := context.WithCancel(context.WithoutCancel(ctx))
	defer stopOps()
	ops, err := httpserver.ListenOps(opsCtx, httpserver.OpsConfig{
		Metrics: m.Handler(), Healthz: hc.handler(), Readyz: hc.readyz(), Logger: log,
		Setting: "OPS_LISTEN_ADDR", Addr: cfg.OpsAddr, HostPolicy: hostcheck.New(cfg.AllowedHosts, log).Policy,
	})
	if err != nil {
		log.Error("controlplane.ops_listener.open_failed", "error", err)
		return 1
	}
	var tln net.Listener
	if cfg.HostsAddr != "" {
		if tln, err = listenTLS(ctx, httpserver.ListenSetting{Name: "HOSTS_LISTEN_ADDR", Addr: cfg.HostsAddr}); err != nil {
			log.Error("controlplane.host_listener.open_failed", "error", err)
			return 1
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
	code := servePool(runCtx, &cpRun{cfg: cfg, metrics: m, health: hc, ops: ops.Addr(), tls: tln, log: log, level: level})
	stopOps()
	if err := <-opsDone; err != nil {
		log.Error("controlplane.ops_listener.failed", "error", err)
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
	lifecycle.Begin(log, "manade", version)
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
	// level is what log writes at least, info until the settings say.
	level *slog.LevelVar
}

// servePool holds the store's lock and runs the pool, its host listener,
// its history and its housekeeping over the open store until ctx ends.
func servePool(ctx context.Context, r *cpRun) int {
	folder := filepath.Join(r.cfg.DataDir, store.Folder)
	saved, err := newCopies(r.cfg.DataDir, r.log)
	if err != nil {
		r.log.Error("backup.setup.failed", "error", err)
		return 1
	}
	saved.carryOut(ctx, r.log)
	st, err := store.Open(ctx, r.cfg.DataDir, store.Options{Log: r.log, Build: version})
	switch {
	case errors.Is(err, sqlitestore.ErrLocked):
		r.log.Error("store.files.in_use", "detail", "another program has the store open, so this one does not start", "folder", folder, "error", err)
		return 1
	case errors.Is(err, sqlitestore.ErrNotMounted):
		r.log.Error("store.folder.not_mounted", "folder", r.cfg.DataDir, "detail", storecmd.Explain("manade", err))
		return 1
	case err != nil && ctx.Err() != nil: // a stop says nothing about the files
		return 0
	case err != nil:
		return outage(ctx, r, folder, err)
	}
	saved.opened(ctx, st, r.log)
	code := serveStore(ctx, r, st, saved)
	if err := st.Close(); err != nil {
		r.log.Error("store.files.close_failed", "folder", folder, "error", err)
		return 1
	}
	return code
}

// outage holds a control plane whose store cannot open, for err, until ctx
// ends: /healthz names the reason, the log the error, and the files are left
// as they were.
func outage(ctx context.Context, r *cpRun, folder string, err error) int {
	r.log.Error("store.files.open_failed", "detail", "nothing is served until the store is repaired or replaced and the control plane restarts",
		"folder", folder, "error", err, "ops", r.ops.String(), "help", storecmd.Explain("manade", err))
	r.health.outage(err)
	<-ctx.Done()
	r.health.beginDrain()
	drainHook()
	return 0
}

// Test seams for the end of the store's two files.
var stopped, peopleStopped = (*store.Store).Stopped, (*store.Store).PeopleStopped

// serveStore runs the pool and its loops over st until ctx ends or the store
// stops.
func serveStore(ctx context.Context, r *cpRun, st *store.Store, saved *copies) int {
	keys := openKeys(ctx, r.cfg.KeyPath, st, r.log)
	defer closeKeys(keys, r.log)
	saved.keys.Store(keys)
	secrets := secretsOf(keys)
	source, err := newFeed(r, st, secrets)
	if err != nil {
		r.log.Error("controlplane.github.failed", "detail", "the way to GitHub could not be built", "error", err)
		return 1
	}
	defer source.close(ctx)
	first, err := source.first(ctx)
	if err != nil {
		r.log.Error("controlplane.accounts.failed", "detail", "manade could not work out whom it serves", "error", err)
		return 1
	}
	hostsSocket, adminSocket := cmp.Or(r.cfg.HostsSocket, hostlink.SocketPath), r.cfg.AdminSocket
	ln, err := listenHosts(hostsSocket)
	if err != nil {
		r.log.Error("controlplane.hosts_socket.open_failed", "socket", hostsSocket, "error", err)
		return 1
	}
	aln, err := listenAdmin(ownersock.Config{Path: adminSocket, Logger: r.log})
	if err != nil {
		r.log.Error("controlplane.admin_socket.open_failed", "detail", "the commands of manade admin do not work before the next start, and with them the code for a first setup on this server; everything else does", "socket", adminSocket, "error", err)
	} else {
		// httpserver.Run closes it too; a second Close is harmless.
		defer aln.Close()
	}

	// The pool's shutdown removes idle runners over the host links and
	// records their exits, so the host listeners and the recorder stop only
	// once it has returned.
	poolCtx, stopPool := context.WithCancel(ctx)
	defer stopPool()
	saved.restart.Store(new(func() {
		r.log.Info("controlplane.service.restarting", "detail", "somebody has asked to bring something back, which the next start tries")
		stopPool()
	}))
	after, stopAfter := context.WithCancel(context.WithoutCancel(ctx))
	defer stopAfter()
	hosts, err := startHosts(ctx, r, st, secrets)
	if err != nil {
		r.log.Error("enrol.service.failed", "error", err)
		return 1
	}
	srv := hosts.srv
	rec := history.NewRecorder(st, r.log)
	reg := pool.NewRegistry(first, &pool.Deps{
		Links: hostLinks{srv: srv, enrol: hosts.enrol}, Metrics: r.metrics, Runs: rec, Hosts: rec, Settle: source,
		Records: scaleSetRecords{st}, Routes: routeRecords{st}, Reread: source.signal, Log: r.log,
	})
	var ports *apiPorts
	watch := &status.Watch{Read: func(ctx context.Context) (*status.Facts, error) {
		return factsNow(ctx, st, &status.Facts{
			Certs: ports.facts(), Backups: saved.State(time.Now()), Pool: reg.Snapshot(), ListenerDown: r.tls != nil && !hosts.serving(), APIClosed: !ports.serving(),
		})
	}}
	ports, err = openAPI(ctx, r, st, secrets, saved, &api.Options{GitHub: source, Pool: poolNow{reg, source}, Joining: hosts.enrol, Status: watch, Started: time.Now()})
	if err != nil {
		r.log.Error("api.service.failed", "error", err)
		return 1
	}
	defer ports.end(ctx, r.log)
	keeper := history.NewHousekeeper(st, ports.whileServing(source.config.Load), r.log)
	adm := httpserver.New(accessadmin.Handler(accessadmin.Config{Program: "manade", Accounts: ports.accounts, Logger: r.log}))
	adm.ConnContext = ownersock.ConnContext
	r.metrics.Ready(&obs.Sources{Pool: reg.Snapshot, Store: st, Conditions: watch.All, Housekeeping: keeper.Due})
	r.health.ready(&cpParts{store: st, hosts: health.SignalFunc(hosts.accepting), serving: health.SignalFunc(hosts.serving), api: health.SignalFunc(ports.serving), pool: reg.Health, recorder: rec, housekeeper: keeper, accounts: source})

	run := loops{stop: stopPool, log: r.log}
	run.start("hosts listener", func() error {
		defer stopPool()
		return srv.Serve(after, ln)
	})
	if r.tls != nil {
		run.start("TLS host listener", func() error {
			err := srv.ServeTLS(after, r.tls, hosts.enrol)
			hosts.tlsFailed.Store(err != nil)
			return err
		})
	}
	if aln != nil {
		run.start("admin socket", func() error { return httpserver.Run(after, adm, aln) })
	}
	run.start("API", func() error { return ports.run(poolCtx) })
	run.start("store", func() error {
		select {
		case <-stopped(st):
			return errStoreStopped
		case <-peopleStopped(st):
			return errStoreStopped
		case <-after.Done():
			return nil
		}
	})
	run.start("status", func() error { watch.Run(poolCtx); return nil })
	run.start("recorder", func() error { rec.Run(after); return nil })
	run.start("backups", func() error { saved.Nights(poolCtx, saved.calls.Night); return nil })
	run.start("housekeeping", func() error { keeper.Run(after); return nil })
	source.apply = reg.Apply
	defer source.follow(poolCtx)()
	run.start("reading of the accounts", func() error { source.run(poolCtx); return nil })
	poolDone := make(chan struct{})
	go func() {
		reg.Run(poolCtx)
		close(poolDone)
	}()
	running := []any{"version", version, "ops", r.ops.String(), "hosts_socket", hostsSocket}
	if aln != nil {
		running = append(running, "admin_socket", adminSocket)
	}
	if r.tls != nil {
		running = append(running, "hosts_listen", r.tls.Addr().String())
	}
	running = append(running, ports.where()...)
	r.log.Info("controlplane.service.ready", running...)
	<-poolCtx.Done()
	r.health.beginDrain()
	drainHook()
	<-poolDone
	stopAfter()
	return run.wait()
}

// errStoreStopped ends a control plane that does not know whether its last save is on
// the disk.
var errStoreStopped = errors.New("nobody knows whether the last save is on the disk; a new start finds out, and running jobs go on")

// loops are what a control plane runs beside its pool. One that fails stops all.
type loops struct {
	stop   func()
	log    *slog.Logger
	wg     sync.WaitGroup
	open   sync.Map // the names of those that run
	failed atomic.Bool
}

func (l *loops) start(what string, run func() error) {
	l.open.Store(what, true)
	l.wg.Go(func() {
		defer l.open.Delete(what)
		if err := run(); err != nil {
			l.log.Error("controlplane.part.failed", "part", what, "error", err)
			l.failed.Store(true)
			l.stop()
		}
	})
}

// endWait is how long the end waits for a loop, such as the backups on a share that does
// not answer. Nobody else ends a control plane that ends by itself to bring a backup back.
var endWait = time.Minute

// wait answers the exit code once every loop has ended, or after endWait.
func (l *loops) wait() int {
	done := make(chan struct{})
	go func() {
		l.wg.Wait()
		close(done)
	}()
	select {
	case <-done:
	case <-time.After(endWait):
		l.open.Range(func(what, _ any) bool {
			l.log.Error("controlplane.part.not_ended", "detail", "the control plane ends without waiting for it any longer", "part", what, "after", endWait)
			return true
		})
		return 1
	}
	if l.failed.Load() {
		return 1
	}
	return 0
}
