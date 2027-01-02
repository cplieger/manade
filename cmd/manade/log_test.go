package main

import (
	"bytes"
	"encoding/json"
	"errors"
	"log/slog"
	"net"
	"net/http"
	"os"
	"strings"
	"syscall"
	"testing"

	"github.com/cplieger/go/core/slogx"
	"github.com/cplieger/manade/internal/connerr"
)

// A log is JSON unless somebody asks for text, and a word that is neither is told.
func TestTheFormOfTheLog(t *testing.T) {
	was := slog.Default()
	defer slog.SetDefault(was)
	for format, want := range map[string][]string{
		"":     {`"msg":"test"`},
		"json": {`"msg":"test"`},
		"text": {"msg=test"},
		"yaml": {`"msg":"settings.value.refused"`, `"msg":"test"`},
	} {
		t.Setenv("LOG_FORMAT", format)
		var out bytes.Buffer
		logHost(&out)
		slog.Info("test")
		lines := strings.Split(strings.TrimSpace(out.String()), "\n")
		if len(lines) != len(want) {
			t.Errorf("LOG_FORMAT=%s writes %q, want a line for each of %q", format, lines, want)
			continue
		}
		for i, line := range lines {
			if !strings.Contains(line, want[i]) || format != "text" && !json.Valid([]byte(line)) {
				t.Errorf("LOG_FORMAT=%s writes %q, want %q", format, line, want[i])
			}
		}
	}
}

// The control plane logs JSON from its first line on, whatever the start file says.
func TestTheControlPlaneLogsJSON(t *testing.T) {
	was := slog.Default()
	defer slog.SetDefault(was)
	t.Setenv("LOG_FORMAT", "text")
	t.Setenv("DATA_DIR", "no absolute path")
	var out bytes.Buffer
	if code := serveControlPlane(t.Context(), &out); code != 1 || strings.Count(out.String(), "\n") < 2 {
		t.Fatalf("serveControlPlane = %d, want 1 with a line for the start and one for its end; log:\n%s", code, &out)
	}
	for line := range strings.Lines(out.String()) {
		if !json.Valid([]byte(line)) {
			t.Errorf("the line is %q, want JSON", line)
		}
	}
}

// A line about a connection that failed says why in a sentence, and in one word for an alarm.
func TestTheLogHasAWordForTheCause(t *testing.T) {
	was := slog.Default()
	defer slog.SetDefault(was)
	var out bytes.Buffer
	logAs(&out, slogx.Text, nil)
	refused := &net.OpError{Op: "dial", Net: "tcp", Err: os.NewSyscallError("connect", syscall.ECONNREFUSED)}
	slog.Warn("test", "error", connerr.Wrap("dialing the control plane", refused))
	if got := out.String(); !strings.Contains(got, `error="dialing the control plane: Nothing answers at the server's address and port."`) || !strings.Contains(got, "cause=refused") {
		t.Errorf("the line is %s, want the sentence and cause=refused", got)
	}
	out.Reset()
	slog.Warn("test", "error", errors.New("the disk is full"))
	if got := out.String(); strings.Contains(got, "cause=") {
		t.Errorf("the line is %s, want no cause where none is known", got)
	}
}

// A line about a request shows the name of a machine, and not what somebody has typed in its
// place, which can be a key.
func TestTheLogShowsNoKeyInAnAddress(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("DATA_DIR", dir)
	useSocket(t)
	out, stop := startControlPlane(t)
	defer stop()
	code, _ := onTheServer(t, out, "setup-token")
	program := setUp(t, out, dir, code)
	program.call(t, http.MethodGet, "/api/hosts/default", nil)
	program.call(t, http.MethodGet, "/api/hosts/made-up", nil)
	waitFor(t, "the machine's name", out, "path=/api/hosts/default ")
	waitFor(t, "the route in place of a name that is none", out, "path=/api/hosts/{name} ")
	if strings.Contains(out.String(), "/api/hosts/made-up") {
		t.Error("the log shows a name that no machine has")
	}
}
