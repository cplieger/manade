package main

import (
	"bytes"
	"context"
	"errors"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/cplieger/go/core/errcode"
	"github.com/cplieger/go/ownersock"
	"github.com/cplieger/manade/internal/admin"
	"github.com/cplieger/manade/internal/enrol"
)

// useAdminSocket points the admin socket at a fresh path.
func useAdminSocket(t *testing.T) string {
	t.Helper()
	sock := filepath.Join(t.TempDir(), "admin", "admin.sock")
	t.Setenv("ADMIN_SOCKET", sock)
	return sock
}

type tokenAsks struct {
	err error
	got []enrol.TokenRequest
	mu  sync.Mutex
}

func (a *tokenAsks) create(_ context.Context, q *enrol.TokenRequest) (enrol.JoinToken, error) {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.got = append(a.got, *q)
	return enrol.JoinToken{Token: "manade-join-1.shown-once", ExpiresAt: time.Date(2026, 12, 6, 20, 0, 0, 0, time.UTC)}, a.err
}

// serveAdmin answers the admin table on the admin socket with a fake
// enrolment.
func serveAdmin(t *testing.T, a *tokenAsks) {
	t.Helper()
	ln, err := ownersock.Listen(ownersock.Config{Path: useAdminSocket(t)})
	if err != nil {
		t.Fatal(err)
	}
	h := admin.Handler(&admin.Options{CreateToken: a.create, HostAddress: func() string { return "192.0.2.10:7464" }})
	srv := &http.Server{Handler: h, ConnContext: ownersock.ConnContext, ReadHeaderTimeout: time.Second}
	go func() { _ = srv.Serve(ln) }()
	t.Cleanup(func() { _ = srv.Close() })
}

func TestAdminUsage(t *testing.T) {
	for name, args := range map[string][]string{
		"no verb":       nil,
		"unknown verb":  {"key-create"},
		"no name":       {"host-token"},
		"two names":     {"host-token", "nas-1", "nas-2"},
		"unknown flag":  {"host-token", "--address", "192.0.2.1:7464", "nas-1"},
		"copy flag":     {"host-token", "nas-1", "--copy-settings-from", "default"},
		"copy flag, eq": {"host-token", "--copy-settings-from=default", "nas-1"},
	} {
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
	for _, name := range []string{"host-token", "setup-token", "temporary-password", "reset-second-factor", "relink-oidc", "create-key"} {
		if !strings.Contains(stderr.String(), "\n  manade admin "+name) {
			t.Errorf("the list has no %s: %s", name, &stderr)
		}
	}
}

func TestAdminHostTokenPrintsTheTokenOnce(t *testing.T) {
	a := &tokenAsks{}
	serveAdmin(t, a)
	var stdout, stderr bytes.Buffer
	if code := runAdmin([]string{"host-token", "nas-1"}, &stdout, &stderr); code != 0 {
		t.Fatalf("manade admin host-token nas-1 = %d; stderr %q", code, stderr.String())
	}
	if stdout.String() != "manade-join-1.shown-once\n" {
		t.Errorf("stdout = %q, want the token alone on one line", stdout.String())
	}
	if !strings.Contains(stderr.String(), "2026-12-06T20:00:00Z") {
		t.Errorf("stderr = %q, want the token's expiry", stderr.String())
	}
	if len(a.got) != 1 || a.got[0].Name != "nas-1" {
		t.Errorf("the enrolment was asked %+v, want nas-1 once", a.got)
	}
}

// failingWriter is a stdout whose writes fail, as a full volume's does.
type failingWriter struct{}

func (failingWriter) Write([]byte) (int, error) { return 0, errors.New("no space left on device") }

func TestAdminHostTokenWhoseDeliveryFailsExitsOne(t *testing.T) {
	serveAdmin(t, &tokenAsks{})
	var stderr bytes.Buffer
	code := runAdmin([]string{"host-token", "nas-1"}, failingWriter{}, &stderr)
	if code != 1 || !strings.Contains(stderr.String(), "could not be written") || strings.Contains(stderr.String(), "shown-once") || strings.Contains(stderr.String(), "shown only now") {
		t.Errorf("manade admin host-token with a failing stdout = %d, stderr %q; want 1, no token and no success line", code, stderr.String())
	}
}

func TestAdminHostTokenRefusalNamesTheField(t *testing.T) {
	serveAdmin(t, &tokenAsks{err: errcode.FieldErrors{{Path: "name", Code: errcode.FieldPattern}}})
	var stdout, stderr bytes.Buffer
	if code := runAdmin([]string{"host-token", "nas-1"}, &stdout, &stderr); code != 1 || stdout.Len() != 0 {
		t.Fatalf("manade admin host-token = %d, stdout %q; want 1 and nothing on stdout", code, stdout.String())
	}
	for _, want := range []string{"join_token_refused", "name: The value does not match the field's pattern.", "Fix each field"} {
		if !strings.Contains(stderr.String(), want) {
			t.Errorf("stderr = %q, want it to name %q", stderr.String(), want)
		}
	}
}

func TestAdminWithNoControlPlane(t *testing.T) {
	useAdminSocket(t)
	var stderr bytes.Buffer
	if code := runAdmin([]string{"host-token", "nas-1"}, io.Discard, &stderr); code != 1 || !strings.HasPrefix(stderr.String(), ownersock.CodeUnavailable+": ") {
		t.Errorf("manade admin host-token with no control plane = %d, stderr %q; want 1 and %s with its hint", code, stderr.String(), ownersock.CodeUnavailable)
	}
}

// The running control plane serves host-token on its admin socket, and the commands for
// the accounts beside it. Its first-boot settings carry no installation.host_address, so
// the token is refused with the setting to set.
func TestControlPlaneAnswersHostTokenOnItsAdminSocket(t *testing.T) {
	t.Setenv("DATA_DIR", t.TempDir())
	useSocket(t)
	out, stop := startControlPlane(t)
	if !strings.Contains(out.String(), "admin_socket="+os.Getenv("ADMIN_SOCKET")) {
		t.Errorf("the running line names no admin socket; log:\n%s", out.String())
	}
	var stdout, stderr bytes.Buffer
	if code := runAdmin([]string{"host-token", "nas-1"}, &stdout, &stderr); code != 1 || stdout.Len() != 0 || !strings.Contains(stderr.String(), "host_address_unusable: installation.host_address is empty: set it to") {
		t.Errorf("manade admin host-token = %d, stdout %q, stderr %q; want 1 asking to set installation.host_address", code, stdout.String(), stderr.String())
	}
	if code, said := onTheServer(t, out, "setup-token"); code == "" || strings.Contains(said, code) || strings.Contains(out.String(), code) {
		t.Errorf("the code for the first setup is %q, with %q beside it; want it on the standard output alone", code, said)
	}
	if c := stop(); c != 0 {
		t.Fatalf("serveControlPlane = %d, want 0; log:\n%s", c, out.String())
	}
}
