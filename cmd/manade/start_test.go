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

// started is how far a start of a test is.
type started struct{ yes, never atomic.Bool }

func (s *started) booted() (yes, never bool) { return s.yes.Load(), s.never.Load() }

// A store that cannot open is no start that goes on.
func TestAStartThatFailedSaysNoMore(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		var out bytes.Buffer
		var s started
		stop := sayStart(t.Context(), slog.New(slog.NewTextHandler(&out, nil)), &s)
		s.never.Store(true)
		time.Sleep(time.Hour)
		stop()
		if got := out.String(); strings.Count(got, "\n") != 1 || !strings.Contains(got, "controlplane.service.starting") {
			t.Errorf("the log says\n%s\nwant its first line alone", got)
		}
	})
}

// A start says that it begins and with which version, that it goes on while it does, and
// that it has ended, so that a log alone tells a start that hangs.
func TestAStartSaysHowFarItIs(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		var out bytes.Buffer
		var booted started
		stop := sayStart(t.Context(), slog.New(slog.NewTextHandler(&out, nil)), &booted)
		time.Sleep(6*time.Minute + time.Second/2)
		booted.yes.Store(true)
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
