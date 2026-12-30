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
	"sync"
	"sync/atomic"
	"syscall"
	"time"

	"github.com/cplieger/access/accessadmin"
	"github.com/cplieger/go/core/slogx"
	"github.com/cplieger/go/health/v2"
	"github.com/cplieger/go/health/v2/probe"
	"github.com/cplieger/go/httpserver/v3"
	"github.com/cplieger/go/ownersock"
	"github.com/cplieger/go/sqlitestore"
	"github.com/cplieger/go/sqlitestore/storecmd"
	"github.com/cplieger/manade/internal/admin"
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
		return probe.CheckSetting(stderr, probe.DefaultTimeout, "OPS_LISTEN_ADDR", config.OpsAddr(), "/healthz")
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
	level := slogx.Setup(slogx.Options{Output: stderr})
	log := slog.Default()
	cfg, err := config.LoadControlPlane()
	if err != nil {
		log.Error("The control plane's environment does not validate", "error", err)
		return 1
	}
	m, err := obs.New(version, log)
	if err != nil {
		log.Error("The control plane's metrics did not register", "error", err)
		return 1
	}
	hc := &cpHealth{}
	opsCtx, stopOps := context.WithCancel(context.WithoutCancel(ctx))
	defer stopOps()
	ops, err := httpserver.ListenOps(opsCtx, httpserver.OpsConfig{
		Metrics: m.Handler(), Healthz: hc.handler(), Readyz: hc.readyz(), Logger: log,
		Setting: "OPS_LISTEN_ADDR", Addr: cfg.OpsAddr, HostPolicy: hostcheck.New(cfg.AllowedHosts, log).Policy,
	})
	if err != nil {
		log.Error("The control plane could not open its ops listener", "error", err)
		return 1
	}
	var tln net.Listener
	if cfg.HostsAddr != "" {
		if tln, err = listenTLS(ctx, httpserver.ListenSetting{Name: "HOSTS_LISTEN_ADDR", Addr: cfg.HostsAddr}); err != nil {
			log.Error("The control plane could not open its TLS host listener", "error", err)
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
		log.Error("The control plane's ops listener stopped on a failure", "error", err)
		code = 1
	}
	return code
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
		r.log.Error("The control plane could not prepare its backups", "error", err)
		return 1
	}
	saved.carryOut(ctx, r.log)
	st, err := store.Open(ctx, r.cfg.DataDir, store.Options{Log: r.log, Build: version})
	switch {
	case errors.Is(err, sqlitestore.ErrLocked):
		r.log.Error("Another program has the control plane's store open", "folder", folder, "error", err)
		return 1
	case errors.Is(err, sqlitestore.ErrNotMounted):
		r.log.Error("The control plane does not start without its data folder", "folder", r.cfg.DataDir, "help", storecmd.Explain("manade", err))
		return 1
	case err != nil && ctx.Err() != nil: // a stop says nothing about the files
		return 0
	case err != nil:
		return outage(ctx, r, folder, err)
	}
	saved.opened(ctx, st, r.log)
	code := serveStore(ctx, r, st, saved)
	if err := st.Close(); err != nil {
		r.log.Error("The control plane's store did not close cleanly", "folder", folder, "error", err)
		return 1
	}
	return code
}

// outage holds a control plane whose store cannot open, for err, until ctx
// ends: /healthz names the reason, the log the error, and the files are left
// as they were.
func outage(ctx context.Context, r *cpRun, folder string, err error) int {
	r.log.Error("The control plane's store cannot open, so the control plane serves nothing until the store is repaired or replaced and it restarts",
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
		r.log.Error("The control plane could not build its way to GitHub", "error", err)
		return 1
	}
	defer source.close(ctx)
	first, err := source.first(ctx)
	if err != nil {
		r.log.Error("The control plane could not work out whom it serves", "error", err)
		return 1
	}
	hostsSocket, adminSocket := cmp.Or(r.cfg.HostsSocket, hostlink.SocketPath), cmp.Or(r.cfg.AdminSocket, admin.SocketPath)
	ln, err := listenHosts(hostsSocket)
	if err != nil {
		r.log.Error("The control plane could not listen for its hosts", "socket", hostsSocket, "error", err)
		return 1
	}
	aln, err := listenAdmin(ownersock.Config{Path: adminSocket, Logger: r.log})
	if err != nil {
		r.log.Error("The control plane could not open its admin socket", "socket", adminSocket, "error", err)
		return 1
	}
	// httpserver.Run closes it too; a second Close is harmless.
	defer aln.Close()

	// The pool's shutdown removes idle runners over the host links and
	// records their exits, so the host listeners and the recorder stop only
	// once it has returned.
	poolCtx, stopPool := context.WithCancel(ctx)
	defer stopPool()
	saved.restart.Store(new(func() {
		r.log.Info("The control plane ends, and its next start brings back what somebody has asked for")
		stopPool()
	}))
	after, stopAfter := context.WithCancel(context.WithoutCancel(ctx))
	defer stopAfter()
	hosts, err := startHosts(ctx, r, st, secrets)
	if err != nil {
		r.log.Error("The control plane could not start its enrolment", "error", err)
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
		r.log.Error("The control plane could not open its API", "error", err)
		return 1
	}
	defer ports.end(ctx, r.log)
	keeper := history.NewHousekeeper(st, source.config.Load, r.log)
	onServer := http.NewServeMux()
	onServer.Handle("/", admin.Handler(&admin.Options{
		CreateToken: hosts.enrol.CreateToken, HostAddress: func() string { return source.config.Load().Installation.HostAddress }, Log: r.log,
	}))
	onServer.Handle(accessadmin.Path, accessadmin.Handler(accessadmin.Config{Program: "manade", Accounts: ports.accounts, Logger: r.log}))
	adm := httpserver.New(onServer)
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
	run.start("admin socket", func() error { return httpserver.Run(after, adm, aln) })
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
	run.start("backups", func() error { saved.Nights(poolCtx, saved.calls.Hour); return nil })
	run.start("housekeeping", func() error { keeper.Run(after); return nil })
	source.apply = reg.Apply
	defer source.follow(poolCtx)()
	run.start("reading of the accounts", func() error { source.run(poolCtx); return nil })
	poolDone := make(chan struct{})
	go func() {
		reg.Run(poolCtx)
		close(poolDone)
	}()
	running := []any{"version", version, "ops", r.ops.String(), "hosts_socket", hostsSocket, "admin_socket", adminSocket}
	if r.tls != nil {
		running = append(running, "hosts_listen", r.tls.Addr().String())
	}
	running = append(running, ports.where()...)
	r.log.Info("The control plane is running", running...)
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
			l.log.Error("The control plane's "+what+" stopped on a failure", "error", err)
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
			l.log.Error("A part of the control plane did not end, so it ends without that", "part", what, "after", endWait)
			return true
		})
		return 1
	}
	if l.failed.Load() {
		return 1
	}
	return 0
}
