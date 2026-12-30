package main

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/signal"
	"strings"
	"syscall"
	"time"

	"github.com/cplieger/access/accessadmin"
	"github.com/cplieger/go/core/textsafe"
	"github.com/cplieger/go/ownersock"
	"github.com/cplieger/manade/internal/admin"
	"github.com/cplieger/manade/internal/config"
)

// adminUsage lists the commands: the one for a machine, then those for the accounts.
func adminUsage() string {
	var b strings.Builder
	b.WriteString("usage:\n  manade admin host-token <name>\n    Prints the code that a machine on another computer joins with once. An earlier code for it ends.\n")
	for _, v := range accessadmin.Verbs() {
		b.WriteString(strings.TrimRight("  manade admin "+v.Name+" "+v.Args, " ") + "\n    " + v.Help + "\n")
	}
	return b.String()
}

// adminWait bounds one admin call.
const adminWait = 30 * time.Second

// runAdmin runs `manade admin`: 0 once the verb's answer is printed, 1 on
// a refusal or an unreachable socket, 2 on a usage error.
func runAdmin(args []string, stdout, stderr io.Writer) int {
	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGTERM, os.Interrupt)
	defer stop()
	socket := cmp.Or(config.AdminSocket(), admin.SocketPath)
	if len(args) > 0 && accessadmin.Has(args[0]) {
		return accessadmin.Run(ctx, accessadmin.Command{Program: "manade", Socket: socket, Args: args, Stdout: stdout, Stderr: stderr})
	}
	q, ok := parseHostToken(args)
	if !ok {
		_, _ = fmt.Fprint(stderr, adminUsage())
		return 2
	}
	ctx, cancel := context.WithTimeout(ctx, adminWait)
	defer cancel()
	t, err := admin.CreateHostToken(ctx, socket, q)
	if err != nil {
		printAdminError(stderr, err)
		return 1
	}
	if _, err := fmt.Fprintln(stdout, t.Token); err != nil {
		_, _ = fmt.Fprintf(stderr, "manade admin: the join token for %s was made but could not be written to stdout; it holds the name until it expires at %s\n", t.Name, t.ExpiresAt.UTC().Format(time.RFC3339))
		return 1
	}
	_, _ = fmt.Fprintf(stderr, "The join token for %s is shown only now and expires at %s.\n", t.Name, t.ExpiresAt.UTC().Format(time.RFC3339))
	return 0
}

func parseHostToken(args []string) (*admin.HostTokenRequest, bool) {
	if len(args) != 2 || args[0] != "host-token" || strings.HasPrefix(args[1], "-") {
		return nil, false
	}
	return &admin.HostTokenRequest{Name: args[1]}, true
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
