package main

import (
	"bytes"
	"log/slog"
	"strings"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"
)

// A start says that it begins and with which version, that it goes on while it does, and
// that it has ended, so that a log alone tells a start that hangs.
func TestAStartSaysHowFarItIs(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		var out bytes.Buffer
		var booted atomic.Bool
		stop := sayStart(t.Context(), slog.New(slog.NewTextHandler(&out, nil)), booted.Load)
		time.Sleep(6*time.Minute + time.Second/2)
		booted.Store(true)
		time.Sleep(time.Hour)
		stop()
		var got []string
		for line := range strings.Lines(out.String()) {
			_, said, _ := strings.Cut(strings.TrimSpace(line), "msg=")
			got = append(got, strings.Replace(said, "version="+version, "version=V", 1))
		}
		want := []string{
			"controlplane.service.starting version=V",
			"controlplane.service.still_starting version=V seconds=150",
			"controlplane.service.still_starting version=V seconds=300",
			"controlplane.service.started version=V seconds=361",
		}
		if strings.Join(got, "\n") != strings.Join(want, "\n") {
			t.Errorf("the log says\n%s\nwant\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
		}
	})
}
