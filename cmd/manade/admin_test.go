package main

import (
	"bytes"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// useAdminSocket points the admin socket at a fresh path.
func useAdminSocket(t *testing.T) {
	t.Helper()
	t.Setenv("ADMIN_SOCKET", filepath.Join(t.TempDir(), "admin", "admin.sock"))
}

func TestAdminUsage(t *testing.T) {
	for name, args := range map[string][]string{"no verb": nil, "unknown verb": {"key-create"}, "a verb that needs an address": {setAddress, "https://manade.example.org"}} {
		t.Run(name, func(t *testing.T) {
			var stdout, stderr bytes.Buffer
			if code := runAdmin(args, &stdout, &stderr); code != 2 || stderr.String() != adminUsage() || stdout.Len() != 0 {
				t.Errorf("manade admin %v = %d, stdout %q, stderr %q; want 2 with the usage", args, code, stdout.String(), stderr.String())
			}
		})
	}
}

func TestTheListOfCommands(t *testing.T) {
	var stderr bytes.Buffer
	runAdmin(nil, io.Discard, &stderr)
	for _, name := range []string{"setup-token", "temporary-password", "reset-second-factor", "relink-oidc", "create-key"} {
		if !strings.Contains(stderr.String(), "\n  manade admin "+name) {
			t.Errorf("the list has no %s: %s", name, &stderr)
		}
	}
}

// The running control plane answers the commands for the accounts on its admin socket.
func TestTheControlPlaneAnswersOnItsAdminSocket(t *testing.T) {
	t.Setenv("DATA_DIR", t.TempDir())
	useSocket(t)
	out, stop := startControlPlane(t)
	if !strings.Contains(out.String(), "admin_socket="+os.Getenv("ADMIN_SOCKET")) {
		t.Errorf("the running line names no admin socket; log:\n%s", out.String())
	}
	if code, said := onTheServer(t, out, "setup-token"); code == "" || strings.Contains(said, code) || strings.Contains(out.String(), code) {
		t.Error("want the code for the first setup on the standard output, and nowhere else")
	}
	if c := stop(); c != 0 {
		t.Fatalf("serveControlPlane = %d, want 0; log:\n%s", c, out.String())
	}
}
