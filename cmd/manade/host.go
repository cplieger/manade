package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"os"
	"os/signal"
	"syscall"

	"github.com/cplieger/go/core/slogx"
	"github.com/cplieger/go/health/v2"
	"github.com/cplieger/manade/internal/config"
	"github.com/cplieger/manade/internal/host"
)

const hostUsage = "usage: manade host [health]"

// runHost runs `manade host`, the runner host's supervisor, or `manade host
// health`, its container healthcheck.
func runHost(args []string, stderr io.Writer) int {
	switch {
	case len(args) == 0:
		return serveHost(stderr)
	case len(args) == 1 && args[0] == verbHealth:
		health.RunProbe(host.HealthMarker, health.WithMaxAge(host.HealthLease.Duration()))
		return 0
	}
	_, _ = fmt.Fprintln(stderr, hostUsage)
	return 2
}

// restartCode is the exit of a host that restarts:
// non-zero, so on-failure restarts it too (EX_TEMPFAIL, sysexits.h).
const restartCode = 75

func serveHost(stderr io.Writer) int {
	level := slogx.Setup(slogx.Options{Output: stderr})
	log := slog.Default()
	self, err := config.LoadSelf()
	if err != nil {
		log.Error("The runner host's environment does not validate", "error", err)
		return 1
	}
	level.Set(self.LogLevel)
	if self.LogLevelInvalid {
		log.Warn("LOG_LEVEL is not a known level, so the host logs at info")
	}
	for _, w := range self.Ceiling.Warnings {
		log.Warn("The host reads a ceiling variable as its narrower reach", "detail", w)
	}
	log.Info("The runner host is starting", "host", self.Name, "version", version)
	signals := make(chan os.Signal, 2)
	signal.Notify(signals, syscall.SIGTERM, os.Interrupt)
	defer signal.Stop(signals)
	ctx, finish := stopping(signals, log)
	err = host.Run(ctx, self, &host.Options{
		Log: log, Version: version, Finish: finish,
		Health: health.NewStatus(health.WithMarker(host.HealthMarker), health.WithLogger(log)),
	})
	return hostExit(log, err)
}

// stopping answers a channel closed at the first of signals, which lets the
// running jobs finish, and a context that ends at the second.
func stopping(signals <-chan os.Signal, log *slog.Logger) (ctx context.Context, finish <-chan struct{}) {
	ctx, cancel := context.WithCancel(context.Background())
	first := make(chan struct{})
	go func() {
		<-signals
		close(first)
		<-signals
		log.Warn("The runner host was told to stop a second time, which ends the jobs still running")
		cancel()
	}()
	return ctx, first
}

// hostExit is the exit code of a host whose Run answered err.
func hostExit(log *slog.Logger, err error) int {
	switch {
	case errors.Is(err, host.ErrRestart):
		log.Info("The runner host exits to restart", "code", restartCode)
		return restartCode
	case err != nil:
		log.Error("The runner host stopped on a failure", "error", err)
		return 1
	}
	return 0
}
