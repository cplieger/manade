//go:build integration

package hostit

import (
	"bytes"
	"context"
	"crypto/tls"
	"crypto/x509"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/cookiejar"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/cplieger/manade/internal/signin/signintest"
)

// The start file as somebody copies it, which is to be the one beside the README once this
// version replaces the running one: manade and a machine start, a person sets it up from
// outside with the code that a command on the server prints, and sees the machine there.
// manade itself has no Docker.
func TestTheStartFile(t *testing.T) {
	needImage(t, appImage())
	needImage(t, baked("host"))
	dir := t.TempDir()
	own := filepath.Join(dir, "own.yaml")
	if err := os.WriteFile(own, []byte("services:\n  manade: {image: \""+appImage()+"\", pull_policy: never}\n  manade-host: {image: \""+baked("host")+"\", pull_policy: never}\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	project := "manadetest-" + randHex(t)
	compose := func(args ...string) []string {
		return append([]string{"compose", "-p", project, "-f", "testdata/start/compose.yaml", "-f", own}, args...)
	}
	t.Cleanup(func() {
		if t.Failed() {
			out, _ := exec.Command("docker", compose("logs", "--tail", "100")...).CombinedOutput()
			t.Logf("the log:\n%s", out)
		}
		if out, err := exec.Command("docker", compose("down", "-v", "-t", "60")...).CombinedOutput(); err != nil {
			t.Errorf("taking it down: %v: %s", err, out)
		}
	})
	docker(t, compose("create")...)
	seedDomains(t, "manade-host")
	docker(t, compose("up", "-d", "--wait", "--wait-timeout", "300")...)

	if got := docker(t, "inspect", "-f", "{{.HostConfig.Privileged}} {{range .Mounts}}{{.Destination}} {{end}}", "manade"); !strings.HasPrefix(got, "false ") || strings.Contains(got, "docker") {
		t.Errorf("manade is privileged or has a Docker: %s", got)
	}
	code, err := exec.CommandContext(t.Context(), "docker", "exec", "manade", "/manade", "admin", "setup-token").Output()
	if err != nil {
		t.Fatalf("no code for the first setup: %v", err)
	}
	docker(t, "cp", "manade:/data/tls-public/bundle.pem", dir)
	call := person(t, filepath.Join(dir, "bundle.pem"))
	var in struct{ Pending struct{ Ticket string } }
	call(http.MethodPost, "/api/auth/setup/password", map[string]string{"username": "alice@home.example", "password": "a long enough passphrase", "token": strings.TrimSpace(string(code))}, &in)
	var app struct{ URI string }
	call(http.MethodPost, "/api/auth/pending/totp/begin", map[string]string{"ticket": in.Pending.Ticket}, &app)
	call(http.MethodPost, "/api/auth/pending/totp/finish", map[string]string{"ticket": in.Pending.Ticket, "code": signintest.Code(t, app.URI, time.Now())}, nil)

	connected := func() {
		t.Helper()
		var hosts struct {
			Items []struct {
				Name  string
				State struct {
					Is, Detail string
					Connected  bool
					Capacity   struct {
						CPUs   int64 `json:"milli_cpus"`
						Memory int64 `json:"memory_bytes"`
					}
				}
			}
		}
		for wait := time.Now().Add(2 * time.Minute); ; time.Sleep(2 * time.Second) {
			call(http.MethodGet, "/api/hosts", nil, &hosts)
			// with room for a job of the kind that is there at first
			if len(hosts.Items) == 1 && hosts.Items[0].State.Connected && hosts.Items[0].State.Capacity.CPUs >= 2000 && hosts.Items[0].State.Capacity.Memory >= 4<<30 {
				return
			}
			if time.Now().After(wait) {
				t.Fatalf("the machines are %+v, want the one of the start file connected, with 2 processors and 4 GiB for jobs", hosts.Items)
			}
		}
	}
	connected()
	docker(t, compose("stop")...) // with the times of the file, which a machine without a job does not need
	for _, name := range []string{"manade", "manade-host"} {
		if got := docker(t, "inspect", "-f", "{{.State.ExitCode}}", name); strings.TrimSpace(got) != "0" {
			t.Errorf("%s stopped with %s, want 0", name, got)
		}
	}
	docker(t, compose("up", "-d", "--wait", "--wait-timeout", "300")...)
	connected() // for the same person, who is still signed in
}

// Without its data folder manade would forget everything with the next update, so it does not
// start, and says what to mount.
func TestNoStartWithoutTheDataFolder(t *testing.T) {
	needImage(t, appImage())
	name := "manadetest-" + randHex(t)
	t.Cleanup(func() { _ = exec.Command("docker", "rm", "-f", "-v", name).Run() })
	ctx, cancel := context.WithTimeout(t.Context(), time.Minute)
	defer cancel()
	out, err := exec.CommandContext(ctx, "docker", "run", "--name", name, appImage(), "control-plane").CombinedOutput()
	if e, ok := errors.AsType[*exec.ExitError](err); !ok || e.ExitCode() != 1 || !strings.Contains(string(out), "the data folder is not mounted") {
		t.Errorf("without a data folder it ends with %v and says %s; want 1, and what is missing", err, out)
	}
}

// person answers what calls manade's API as a browser does, with the root in the file at
// pem alone, and reads the answer into its last argument.
func person(t *testing.T, pem string) func(method, path string, body, into any) {
	t.Helper()
	b, err := os.ReadFile(pem)
	if err != nil {
		t.Fatal(err)
	}
	roots := x509.NewCertPool()
	jar, err := cookiejar.New(nil)
	if !roots.AppendCertsFromPEM(b) || err != nil {
		t.Fatalf("no certificate in %s, %v", b, err)
	}
	c := &http.Client{Jar: jar, Timeout: 30 * time.Second, Transport: &http.Transport{TLSClientConfig: &tls.Config{RootCAs: roots}}}
	return func(method, path string, body, into any) {
		t.Helper()
		text, err := json.Marshal(body)
		if err != nil {
			t.Fatal(err)
		}
		r, err := http.NewRequestWithContext(t.Context(), method, "https://127.0.0.1:29260"+path, bytes.NewReader(text))
		if err != nil {
			t.Fatal(err)
		}
		r.Header.Set("Sec-Fetch-Site", "same-origin")
		if method != http.MethodGet {
			r.Header.Set("Content-Type", "application/json")
			r.Header.Set("Wire-Version", "1.0")
			r.Header.Set("Account-Expect", "")
		} else {
			r.Body, r.ContentLength = http.NoBody, 0
		}
		resp, err := c.Do(r)
		if err != nil {
			t.Fatalf("%s %s: %v", method, path, err)
		}
		defer resp.Body.Close()
		got, err := io.ReadAll(resp.Body)
		if err != nil || resp.StatusCode/100 != 2 {
			t.Fatalf("%s %s: %d %s, %v", method, path, resp.StatusCode, got, err)
		}
		if into != nil {
			if err := json.Unmarshal(got, into); err != nil {
				t.Fatalf("%s %s answered %s: %v", method, path, got, err)
			}
		}
	}
}
