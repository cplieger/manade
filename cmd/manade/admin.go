package main

import (
	"context"
	"fmt"
	"io"
	"os"
	"os/signal"
	"strings"
	"syscall"

	"github.com/cplieger/access/accessadmin"
	"github.com/cplieger/manade/internal/config"
)

// adminUsage lists the commands for the accounts.
func adminUsage() string {
	var b strings.Builder
	b.WriteString("usage:\n")
	for _, v := range accessadmin.Verbs() {
		b.WriteString(strings.TrimRight("  manade admin "+v.Name+" "+v.Args, " ") + "\n    " + v.Help + "\n")
	}
	return b.String()
}

// runAdmin runs `manade admin`: 0 once the verb's answer is printed, 1 on
// a refusal or an unreachable socket, 2 on a usage error.
func runAdmin(args []string, stdout, stderr io.Writer) int {
	if len(args) == 0 || !accessadmin.Has(args[0]) {
		_, _ = fmt.Fprint(stderr, adminUsage())
		return 2
	}
	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGTERM, os.Interrupt)
	defer stop()
	return accessadmin.Run(ctx, accessadmin.Command{Program: "manade", Socket: config.AdminSocket(), Args: args, Stdout: stdout, Stderr: stderr})
}
