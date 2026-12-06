package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/signal"
	"strings"
	"syscall"
	"time"

	"github.com/cplieger/go/ownersock"
	"github.com/cplieger/go/textsafe"
	"github.com/cplieger/manade/internal/admin"
)

const adminUsage = "usage: manade admin host-token <name> [--copy-settings-from <host>]"

// adminSocket is the admin socket both the control plane and `manade admin`
// use; a test seam.
var adminSocket = admin.SocketPath

// adminWait bounds one admin call.
const adminWait = 30 * time.Second

// runAdmin runs `manade admin`: 0 once the verb's answer is printed, 1 on
// a refusal or an unreachable socket, 2 on a usage error.
func runAdmin(args []string, stdout, stderr io.Writer) int {
	q, ok := parseHostToken(args)
	if !ok {
		_, _ = fmt.Fprintln(stderr, adminUsage)
		return 2
	}
	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGTERM, os.Interrupt)
	defer stop()
	ctx, cancel := context.WithTimeout(ctx, adminWait)
	defer cancel()
	t, err := admin.CreateHostToken(ctx, adminSocket, q)
	if err != nil {
		printAdminError(stderr, err)
		return 1
	}
	_, _ = fmt.Fprintln(stdout, t.Token)
	_, _ = fmt.Fprintf(stderr, "The join token for %s is shown only now and expires at %s.\n", t.Name, t.ExpiresAt.UTC().Format(time.RFC3339))
	return 0
}

// parseHostToken reads `host-token <name> [--copy-settings-from <host>]`,
// the flag before or after the name.
func parseHostToken(args []string) (*admin.HostTokenRequest, bool) {
	if len(args) == 0 || args[0] != "host-token" {
		return nil, false
	}
	const flag = "--copy-settings-from"
	q := &admin.HostTokenRequest{}
	for rest := args[1:]; len(rest) > 0; rest = rest[1:] {
		switch a := rest[0]; {
		case a == flag && len(rest) > 1:
			q.CopySettingsFrom, rest = rest[1], rest[1:]
		case strings.HasPrefix(a, flag+"="):
			q.CopySettingsFrom = strings.TrimPrefix(a, flag+"=")
		case strings.HasPrefix(a, "-") || q.Name != "":
			return nil, false
		default:
			q.Name = a
		}
	}
	return q, q.Name != ""
}

func printAdminError(w io.Writer, err error) {
	if oe, ok := errors.AsType[*ownersock.Error](err); ok {
		_, _ = fmt.Fprintln(w, oe.Code+": "+oe.Hint)
		return
	}
	re, ok := errors.AsType[*admin.RefusedError](err)
	if !ok {
		_, _ = fmt.Fprintln(w, "manade admin:", err)
		return
	}
	env := re.Envelope
	_, _ = fmt.Fprintf(w, "%s: %s\n", oneLine(string(env.Code)), oneLine(env.Message))
	for _, f := range env.Fields {
		_, _ = fmt.Fprintf(w, "  %s: %s\n", oneLine(f.Path), oneLine(f.Message))
	}
	if env.Remediation != "" {
		_, _ = fmt.Fprintln(w, oneLine(env.Remediation))
	}
}

// oneLine keeps an answer's text to one printable line.
func oneLine(s string) string {
	out, _ := textsafe.SanitizeSingleLineCapped(s, 512, "…")
	return out
}
