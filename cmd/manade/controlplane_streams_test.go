package main

import (
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"syscall"
	"testing"
)

// programDir is where program has built, "" while no test needed it.
var programDir string

// program builds manade as it ships, once for all tests.
var program = sync.OnceValues(func() (_ string, err error) {
	if programDir, err = os.MkdirTemp("", "manade-program-"); err != nil {
		return "", err
	}
	bin := filepath.Join(programDir, "manade")
	out, err := exec.Command("go", "build", "-tags", "noui", "-o", bin, ".").CombinedOutput()
	if err != nil {
		return "", fmt.Errorf("go build: %w\n%s", err, out)
	}
	return bin, nil
})

func TestMain(m *testing.M) {
	_ = os.Setenv("LOG_FORMAT", "text") // these tests look for a line's name and fields as text
	code := m.Run()
	if programDir != "" {
		_ = os.RemoveAll(programDir)
	}
	os.Exit(code)
}

// startProgram runs the built `manade control-plane` over dataDir until stop, which
// answers how it ended. Its ports are free ones, and its sockets lie in a folder of
// this test.
func startProgram(t *testing.T, dataDir string, env ...string) (stdout, stderr *syncBuffer, stop func() error) {
	t.Helper()
	bin, err := program()
	if err != nil {
		t.Fatal(err)
	}
	sockets := t.TempDir()
	cmd := exec.Command(bin, "control-plane")
	cmd.Env = append(os.Environ(), "DATA_DIR="+dataDir, "LISTEN_ADDR=127.0.0.1:0", "PLAIN_LISTEN_ADDR=127.0.0.1:0", "OPS_LISTEN_ADDR=127.0.0.1:0", "HOSTS_LISTEN_ADDR=127.0.0.1:0",
		"HOSTS_SOCKET="+filepath.Join(sockets, "hosts.sock"), "ADMIN_SOCKET="+filepath.Join(sockets, "admin", "admin.sock"))
	cmd.Env = append(cmd.Env, env...)
	stdout, stderr = &syncBuffer{}, &syncBuffer{}
	cmd.Stdout, cmd.Stderr = stdout, stderr
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	ended := false
	stop = func() error {
		ended = true
		return errors.Join(cmd.Process.Signal(syscall.SIGTERM), cmd.Wait())
	}
	t.Cleanup(func() {
		if !ended {
			_ = cmd.Process.Kill()
			_ = cmd.Wait()
		}
	})
	waitFor(t, "the control plane to start", stderr, "controlplane.service.ready")
	return stdout, stderr, stop
}

// An unusable ALLOWED_HOSTS entry reaches the operator as one position-only
// Warn on stderr while the control plane starts, with nothing on stdout: no
// byte of any entry, dropped or kept, on either stream.
func TestControlPlaneDroppedHostKeepsEveryStreamClean(t *testing.T) {
	stdout, stderr, stop := startProgram(t, t.TempDir(), "ALLOWED_HOSTS=accepted-canary, ,https://u:REFUSED_CANARY@example.invalid")
	if err := stop(); err != nil {
		t.Fatalf("control-plane = %v, want exit 0; stderr:\n%s", err, stderr.String())
	}
	if stdout.String() != "" {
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

// An image says its version in a variable, since it has none yet when it is built.
func TestTheVersionOfAnImage(t *testing.T) {
	bin, err := program()
	if err != nil {
		t.Fatal(err)
	}
	for said, want := range map[string]string{"": version + "\n", "v1.4.0-dev.4": "v1.4.0-dev.4\n", " v1.4.0 ": "v1.4.0\n"} {
		cmd := exec.Command(bin, "version")
		cmd.Env = append(os.Environ(), "BUILD_VERSION="+said)
		if out, err := cmd.Output(); err != nil || string(out) != want {
			t.Errorf("with BUILD_VERSION=%q: %q, %v; want %q", said, out, err, want)
		}
	}
}
