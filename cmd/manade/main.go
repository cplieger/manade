// Command manade runs the GitHub Actions jobs of private repositories on one's own
// machines. With no argument it is the control plane, which takes the jobs from GitHub,
// gives them to the machines and answers the API, and `manade host` is what runs on a
// machine. `manade health` and `manade host health` are their containers' healthchecks,
// `manade store` the commands for the stopped store, `manade admin` the verbs of the admin
// socket, `manade probe` the in-container side of a machine's test, and
// `manade storage-driver <dir>` answers the graph driver a job's own daemon runs on.
package main

import (
	"cmp"
	"fmt"
	"io"
	"os"
	"strings"
)

// version is set at build time with -ldflags "-X main.version=<tag>", and by an image that
// gets its number after it was built and tested with BUILD_VERSION, which main reads.
var version = "dev"

func main() {
	version = cmp.Or(strings.TrimSpace(os.Getenv("BUILD_VERSION")), version)
	os.Exit(run(os.Args[1:], os.Stderr))
}

// appName is what files, certificates and the log call manade.
const appName = "manade"

// The commands. verbHealth is the container healthcheck of each role.
const (
	verbHealth  = "health"
	verbHost    = "host"
	verbStore   = "store"
	verbAdmin   = "admin"
	verbVersion = "version"
	verbHelp    = "help"
)

const usage = "usage: manade [health | host [health] | store <command> | admin <verb> | version | help [command] | probe [listen] | storage-driver <dir>]"

// run dispatches one command and returns the exit code: 0 after a clean
// shutdown, 1 when it cannot start or stops on a failure, 2 on a usage error.
func run(args []string, stderr io.Writer) int {
	switch {
	case len(args) == 0:
		return runControlPlane(stderr)
	case len(args) == 1 && args[0] == verbHealth:
		return controlPlaneHealth(stderr)
	case args[0] == verbHost:
		return runHost(args[1:], stderr)
	case len(args) == 1 && args[0] == verbVersion:
		_, _ = fmt.Fprintln(os.Stdout, version)
		return 0
	case args[0] == verbHelp:
		return help(args[1:], os.Stdout, stderr)
	case args[0] == verbStore:
		return runStore(args[1:], os.Stdout, stderr)
	case args[0] == verbAdmin:
		return runAdmin(args[1:], os.Stdout, stderr)
	case args[0] == "probe":
		return runProbe(args[1:], stderr)
	case len(args) == 2 && args[0] == "storage-driver":
		return runStorageDriver(args[1], stderr)
	default:
		_, _ = fmt.Fprintln(stderr, usage)
		return 2
	}
}
