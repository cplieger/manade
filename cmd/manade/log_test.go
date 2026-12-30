package main

import (
	"bytes"
	"errors"
	"log/slog"
	"net"
	"os"
	"strings"
	"syscall"
	"testing"

	"github.com/cplieger/manade/internal/connerr"
)

// A line about a connection that failed says why in a sentence, and in one word for an alarm.
func TestTheLogHasAWordForTheCause(t *testing.T) {
	was := slog.Default()
	defer slog.SetDefault(was)
	var out bytes.Buffer
	logTo(&out)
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
