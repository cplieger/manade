package main

import (
	"bytes"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
)

// helperEnv marks a run of this test binary as the control plane's process,
// started by TestControlPlaneDroppedHostKeepsEveryStreamClean; its value is
// the directory the process's sockets go in.
const helperEnv = "MANADE_TEST_CONTROL_PLANE_PROCESS"

// TestControlPlaneProcess is the subprocess TestControlPlaneDroppedHostKeepsEveryStreamClean
// starts: it runs the control-plane command exactly as main does, writing
// to the real stdout and stderr. A normal test run skips it.
func TestControlPlaneProcess(t *testing.T) {
	dir := os.Getenv(helperEnv)
	if dir == "" {
		t.Skip("runs only as the subprocess of TestControlPlaneDroppedHostKeepsEveryStreamClean")
	}
	hostsSocket = filepath.Join(dir, "hosts.sock")
	adminSocket = filepath.Join(dir, "admin", "admin.sock")
	os.Exit(run([]string{"control-plane"}, os.Stderr))
}

// An unusable ALLOWED_HOSTS entry reaches the operator as one position-only
// Warn on stderr while the control plane starts, with nothing on stdout: no
// byte of any entry, dropped or kept, on either stream. The control plane
// runs in its own process so a write straight to os.Stdout or os.Stderr is
// seen too.
func TestControlPlaneDroppedHostKeepsEveryStreamClean(t *testing.T) {
	cmd := exec.Command(os.Args[0], "-test.run=^TestControlPlaneProcess$")
	cmd.Env = append(os.Environ(),
		helperEnv+"="+t.TempDir(),
		"DATA_DIR="+t.TempDir(),
		"OPS_LISTEN_ADDR=127.0.0.1:0",
		"HOSTS_LISTEN_ADDR=127.0.0.1:0",
		"ALLOWED_HOSTS=accepted-canary, ,https://u:REFUSED_CANARY@example.invalid",
	)
	var stdout bytes.Buffer
	stderr := &syncBuffer{}
	cmd.Stdout, cmd.Stderr = &stdout, stderr
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	waitFor(t, "the control plane to start", stderr, "The control plane is running")
	if err := cmd.Process.Signal(syscall.SIGTERM); err != nil {
		t.Fatal(err)
	}
	if err := cmd.Wait(); err != nil {
		t.Fatalf("control-plane = %v, want exit 0; stderr:\n%s", err, stderr.String())
	}
	if stdout.Len() != 0 {
		t.Errorf("stdout = %q, want nothing", stdout.String())
	}
	var warns []string
	for line := range strings.SplitSeq(stderr.String(), "\n") {
		if strings.Contains(line, "positions=") {
			warns = append(warns, line)
		}
	}
	if len(warns) != 1 || !strings.Contains(warns[0], "level=WARN") ||
		!strings.Contains(warns[0], "setting=ALLOWED_HOSTS") || !strings.Contains(warns[0], "positions=[2]") {
		t.Errorf("stderr = %q, want one Warn naming ALLOWED_HOSTS and position 2", stderr.String())
	}
	for _, v := range []string{"REFUSED_CANARY", "accepted-canary", "example.invalid"} {
		if strings.Contains(stdout.String()+stderr.String(), v) {
			t.Errorf("an output stream carries %q:\nstdout: %s\nstderr: %s", v, stdout.String(), stderr.String())
		}
	}
}
