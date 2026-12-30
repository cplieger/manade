package main

import (
	"fmt"
	"io"
	"strings"
)

// commands are the ones that people type, in the order of the list.
var commands = []struct{ name, args, does string }{
	{"control-plane", "", "Runs the control plane: it takes the jobs from GitHub, gives them to the runners and answers the API."},
	{"host", "", "Runs the runner host of a machine: it runs the jobs that the control plane gives it."},
	{"health", "", "Answers whether manade in this container is well, for the container's health check. After control-plane or host it answers for that one."},
	{"store", "<command>", "Looks at the backups, brings one back and repairs the data while the control plane is stopped."},
	{"admin", "<command>", "Helps on the server when nobody can sign in, and makes the first API key."},
	{"version", "", "Prints the version."},
	{"help", "[command]", "Prints this list, or how a command is used."},
}

// help is `manade help`: 0 with the list or the use of the command args names, 2 for one
// that there is not.
func help(args []string, stdout, stderr io.Writer) int {
	switch {
	case len(args) == 0:
		var b strings.Builder
		b.WriteString("usage: manade <command>\n\n")
		for _, c := range commands {
			_, _ = fmt.Fprintf(&b, "  %s\n    %s\n", strings.TrimRight(c.name+" "+c.args, " "), c.does)
		}
		_, _ = io.WriteString(stdout, b.String())
		return 0
	case len(args) == 1 && args[0] == "store":
		return runStore([]string{"help"}, stdout, stderr)
	case len(args) == 1 && args[0] == "admin":
		_, _ = io.WriteString(stdout, adminUsage())
		return 0
	case len(args) == 1:
		for _, c := range commands {
			if c.name == args[0] {
				_, _ = fmt.Fprintf(stdout, "usage: manade %s\n\n%s\n", strings.TrimRight(c.name+" "+c.args, " "), c.does)
				return 0
			}
		}
	}
	_, _ = fmt.Fprintln(stderr, "manade help: there is no such command")
	return 2
}
