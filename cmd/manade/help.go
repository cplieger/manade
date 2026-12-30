package main

import (
	"fmt"
	"io"
	"strings"
)

// commands are the ones that people type, in the order of the list.
var commands = []struct{ name, args, does string }{
	{verbControlPlane, "[health]", "Runs the control plane: it takes the jobs from GitHub, gives them to the runners and answers the API. With health it answers the health check of its container."},
	{verbHost, "[health]", "Runs the runner host of a machine: it runs the jobs that the control plane gives it. With health it answers the health check of its container."},
	{verbStore, "<command>", "Lists the backups, brings one back, goes back to the state before that, or begins with an empty file, while the control plane is stopped."},
	{verbAdmin, "<command>", "Helps on the server when nobody can sign in, and makes the first API key."},
	{verbVersion, "", "Prints the version."},
	{verbHelp, "[command]", "Prints this list, or how a command is used."},
}

// help is `manade help`: 0 with the list or the use of the command args names, 2 for one
// that there is not.
func help(args []string, stdout, stderr io.Writer) int {
	if len(args) == 0 {
		var b strings.Builder
		b.WriteString("usage: manade [command]\n\nWithout a command it runs the pool that config.yaml sets up.\n\n")
		for _, c := range commands {
			_, _ = fmt.Fprintf(&b, "  %s\n    %s\n", strings.TrimRight(c.name+" "+c.args, " "), c.does)
		}
		_, _ = io.WriteString(stdout, b.String())
		return 0
	}
	switch name := strings.Join(args, " "); name {
	case verbStore:
		return runStore([]string{verbHelp}, stdout, stderr)
	case verbAdmin:
		_, _ = io.WriteString(stdout, adminUsage())
		return 0
	default:
		for _, c := range commands {
			if c.name == name {
				_, _ = fmt.Fprintf(stdout, "usage: manade %s\n\n%s\n", strings.TrimRight(c.name+" "+c.args, " "), c.does)
				return 0
			}
		}
		_, _ = fmt.Fprintln(stderr, "manade help: there is no such command")
		return 2
	}
}
