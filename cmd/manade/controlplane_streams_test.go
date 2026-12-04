package main

import (
	"bytes"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// helperEnv marks a run of this test binary as the control plane's process,
// started by TestControlPlaneRefusalKeepsEveryStreamClean.
const helperEnv = "MANADE_TEST_CONTROL_PLANE_PROCESS"

// TestControlPlaneProcess is the subprocess TestControlPlaneRefusalKeepsEveryStreamClean
// starts: it runs the control-plane command exactly as main does, writing
// to the real stdout and stderr. A normal test run skips it.
func TestControlPlaneProcess(t *testing.T) {
	if os.Getenv(helperEnv) == "" {
		t.Skip("runs only as the subprocess of TestControlPlaneRefusalKeepsEveryStreamClean")
	}
	hostsSocket = os.Getenv(helperEnv)
	os.Exit(run([]string{"control-plane"}, os.Stderr))
}

// A refused ALLOWED_HOSTS reaches the operator as one position-only record
// on stderr, with nothing on stdout: no byte of any entry, refused or
// accepted, on either stream. The control plane runs in its own process so
// a write straight to os.Stdout or os.Stderr is seen too.
func TestControlPlaneRefusalKeepsEveryStreamClean(t *testing.T) {
	dir := t.TempDir()
	cmd := exec.Command(os.Args[0], "-test.run=^TestControlPlaneProcess$")
	cmd.Env = append(os.Environ(),
		helperEnv+"="+filepath.Join(t.TempDir(), "hosts.sock"),
		"DATA_DIR="+dir,
		"OPS_LISTEN_ADDR=127.0.0.1:0",
		"ALLOWED_HOSTS=accepted-canary, ,https://u:REFUSED_CANARY@example.invalid",
	)
	var stdout, stderr bytes.Buffer
	cmd.Stdout, cmd.Stderr = &stdout, &stderr
	err := cmd.Run()
	var exit *exec.ExitError
	if !errors.As(err, &exit) || exit.ExitCode() != 1 {
		t.Fatalf("control-plane = %v, want exit 1; stderr:\n%s", err, stderr.String())
	}
	if stdout.Len() != 0 {
		t.Errorf("stdout = %q, want nothing", stdout.String())
	}
	lines := strings.Split(strings.TrimRight(stderr.String(), "\n"), "\n")
	if len(lines) != 1 || !strings.Contains(lines[0], "no Host can match entry 3:") {
		t.Errorf("stderr = %q, want one record naming entry 3", stderr.String())
	}
	for _, v := range []string{"REFUSED_CANARY", "accepted-canary", "example.invalid"} {
		if strings.Contains(stdout.String()+stderr.String(), v) {
			t.Errorf("an output stream carries %q:\nstdout: %s\nstderr: %s", v, stdout.String(), stderr.String())
		}
	}
}
