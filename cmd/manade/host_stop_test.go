package main

import (
	"log/slog"
	"os"
	"syscall"
	"testing"
	"testing/synctest"
)

func TestTheFirstSignalFinishesAndTheSecondStops(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		signals := make(chan os.Signal, 2)
		ctx, finish := stopping(signals, slog.New(slog.DiscardHandler))
		told := func() bool {
			synctest.Wait()
			select {
			case <-finish:
				return true
			default:
				return false
			}
		}
		if told() || ctx.Err() != nil {
			t.Error("told to stop before any signal")
		}
		signals <- syscall.SIGTERM
		if !told() || ctx.Err() != nil {
			t.Errorf("after one signal: finish %v, stop %v; want it to finish alone", told(), ctx.Err())
		}
		signals <- syscall.SIGTERM
		synctest.Wait()
		if ctx.Err() == nil {
			t.Error("a second signal did not stop the host")
		}
	})
}
