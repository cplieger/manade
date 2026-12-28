package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net"
	"os"
	"os/signal"
	"path/filepath"
	"sync"
	"syscall"

	"github.com/cplieger/go/health/v2"
	"github.com/cplieger/go/httpserver/v3"
	"github.com/cplieger/go/ownersock"
	"github.com/cplieger/go/slogx"
	"github.com/cplieger/go/sqlitestore"
	"github.com/cplieger/manade/internal/admin"
	"github.com/cplieger/manade/internal/config"
	"github.com/cplieger/manade/internal/history"
	"github.com/cplieger/manade/internal/hostcheck"
	"github.com/cplieger/manade/internal/hostlink"
	"github.com/cplieger/manade/internal/obs"
	"github.com/cplieger/manade/internal/pool"
	"github.com/cplieger/manade/internal/serving"
	"github.com/cplieger/manade/internal/store"
)

const controlPlaneUsage = "usage: manade control-plane"

// runControlPlane runs `manade control-plane`.
func runControlPlane(args []string, stderr io.Writer) int {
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
	hostsSocket = hostlink.SocketPath
	listenHosts = hostlink.ListenSocket
	listenAdmin = ownersock.Listen
	listenTLS   = httpserver.Listen
	runOps      = httpserver.RunWithOps
	drainHook   = func() {}
)

// atGitHub is what was last read of the accounts.
type atGitHub struct {
	accounts     []serving.Account
	repositories []serving.Repository
}

// firstBoot answers the only settings the control plane serves until it stores
// any, and what it knows of GitHub, which is nothing; a test seam.
var firstBoot = func() (*config.Settings, *atGitHub) { return config.Defaults(), &atGitHub{} }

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
	level.Set(cfg.LogLevel)
	if cfg.LogLevelInvalid {
		log.Warn("LOG_LEVEL is not a known level, so the control plane logs at info")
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
	code := servePool(runCtx, &cpRun{cfg: cfg, metrics: m, health: hc, ops: ops.Addr(), tls: tln, log: log})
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
}

// servePool holds the store's lock and runs the pool, its host listener,
// its history and its housekeeping over the open store until ctx ends.
func servePool(ctx context.Context, r *cpRun) int {
	folder := filepath.Join(r.cfg.DataDir, store.Folder)
	st, err := store.Open(ctx, r.cfg.DataDir, store.Options{Log: r.log, Build: version})
	switch {
	case errors.Is(err, sqlitestore.ErrLocked):
		r.log.Error("Another program has the control plane's store open", "folder", folder, "error", err)
		return 1
	case err != nil:
		return outage(ctx, r, folder, err)
	}
	code := serveStore(ctx, r, st)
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
		"folder", folder, "error", err, "ops", r.ops.String())
	r.health.outage(err)
	<-ctx.Done()
	r.health.beginDrain()
	drainHook()
	return 0
}

// stopped is (*store.Store).Stopped, a test seam.
var stopped = (*store.Store).Stopped

// serveStore runs the pool and its loops over st until ctx ends or the store
// stops.
func serveStore(ctx context.Context, r *cpRun, st *store.Store) int {
	gh, err := githubSide(&r.cfg.GitHub, r.metrics, r.log)
	if err != nil {
		r.log.Error("The control plane could not build its GitHub client", "error", err)
		return 1
	}
	set, seen := firstBoot()
	scopes, places, err := servedNow(ctx, st, set, seen)
	if err != nil {
		r.log.Error("The control plane could not work out whom it serves", "error", err)
		return 1
	}
	first, err := poolSettings(set, scopes, places, 1, gh, r.log)
	if err != nil {
		r.log.Error("The hosts' parts of the settings cannot be written", "error", err)
		return 1
	}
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
	keys := openKeys(ctx, r.cfg.KeyPath, st, r.log)
	defer closeKeys(keys, r.log)

	// The pool's shutdown removes idle runners over the host links and
	// records their exits, so the host listeners and the recorder stop only
	// once it has returned.
	poolCtx, stopPool := context.WithCancel(ctx)
	defer stopPool()
	after, stopAfter := context.WithCancel(context.WithoutCancel(ctx))
	defer stopAfter()
	hosts, err := startHosts(ctx, r, st, keys)
	if err != nil {
		r.log.Error("The control plane could not start its enrolment", "error", err)
		return 1
	}
	srv := hosts.srv
	rec := history.NewRecorder(st, r.log)
	reg := pool.NewRegistry(first, &pool.Deps{
		Links: hostLinks{srv}, Metrics: r.metrics, Runs: rec, Hosts: rec, Settle: settleLog{r.log},
		Records: scaleSetRecords{st}, Routes: routeRecords{st}, Log: r.log,
	})
	settings := func() *config.Config { return first.Config }
	keeper := history.NewHousekeeper(st, settings, r.log)
	adm := httpserver.New(admin.Handler(&admin.Options{
		CreateToken: hosts.enrol.CreateToken, HostAddress: func() string { return settings().Installation.HostAddress }, Log: r.log,
	}))
	adm.ConnContext = ownersock.ConnContext
	r.metrics.Ready(&obs.Sources{Pool: reg.Snapshot, Store: st, Housekeeping: keeper.Due})
	r.health.ready(&cpParts{store: st, hosts: health.SignalFunc(hosts.accepting), serving: health.SignalFunc(hosts.serving), pool: reg.Health, recorder: rec, housekeeper: keeper})

	var wg sync.WaitGroup
	var hostsErr, tlsErr, adminErr error
	wg.Go(func() {
		hostsErr = srv.Serve(after, ln)
		stopPool()
	})
	if r.tls != nil {
		wg.Go(func() {
			if tlsErr = srv.ServeTLS(after, r.tls, hosts.enrol); tlsErr != nil {
				hosts.tlsFailed.Store(true)
				stopPool()
			}
		})
	}
	wg.Go(func() {
		if adminErr = httpserver.Run(after, adm, aln); adminErr != nil {
			stopPool()
		}
	})
	storeStopped := false
	wg.Go(func() {
		select {
		case <-stopped(st):
			storeStopped = true
			stopPool()
		case <-after.Done():
		}
	})
	wg.Go(func() { rec.Run(after) })
	wg.Go(func() { keeper.Run(after) })
	poolDone := make(chan struct{})
	go func() {
		reg.Run(poolCtx)
		close(poolDone)
	}()
	running := []any{"version", version, "ops", r.ops.String(), "hosts_socket", hostsSocket, "admin_socket", adminSocket}
	if r.tls != nil {
		running = append(running, "hosts_listen", r.tls.Addr().String())
	}
	r.log.Info("The control plane is running", append(running, "github", gh != nil)...)
	<-poolCtx.Done()
	r.health.beginDrain()
	drainHook()
	<-poolDone
	stopAfter()
	wg.Wait()
	return stopCode(r.log, storeStopped, hostsErr, tlsErr, adminErr)
}

// stopCode answers the exit code of a control plane that has stopped, and
// logs each failure that ended it.
func stopCode(log *slog.Logger, storeStopped bool, hostsErr, tlsErr, adminErr error) int {
	code := 0
	if storeStopped {
		log.Error("The control plane ends itself, since nobody knows whether its store's last save is on the disk; a new start finds out, and running jobs go on")
		code = 1
	}
	if hostsErr != nil {
		log.Error("The control plane's hosts listener stopped on a failure", "error", hostsErr)
		code = 1
	}
	if tlsErr != nil {
		log.Error("The control plane's TLS host listener stopped on a failure", "error", tlsErr)
		code = 1
	}
	if adminErr != nil {
		log.Error("The control plane's admin socket stopped on a failure", "error", adminErr)
		code = 1
	}
	return code
}
