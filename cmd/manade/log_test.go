package main

import (
	"bytes"
	"encoding/json"
	"errors"
	"log/slog"
	"net"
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
		logTo(&out, nil)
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
