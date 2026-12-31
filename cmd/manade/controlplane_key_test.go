package main

import (
	"net/http"
	"net/http/cookiejar"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/cplieger/access/accesshttp"
	"github.com/cplieger/manade/internal/signin/signintest"
	"github.com/cplieger/manade/internal/wire"
)

// The disk with the key file is late at a start, or somebody has mounted another one. manade
// says so and goes on: a program reads what is stored, nobody gets in by the password alone,
// and with the right file everything is as before. Where that is lost for good, a command on
// the server makes another one.
func TestWithoutItsKeyFile(t *testing.T) {
	other := t.TempDir()
	_, _, stop := startProgram(t, other)
	if err := stop(); err != nil {
		t.Fatal(err)
	}
	foreign, err := os.ReadFile(filepath.Join(other, "keys", "manade.key"))
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	key := filepath.Join(dir, "keys", "manade.key")
	_, out, stop := startProgram(t, dir)
	code, _ := onTheServer(t, out, "setup-token")
	program := setUp(t, out, dir, code)
	right, err := os.ReadFile(key)
	if err != nil {
		t.Fatal(err)
	}
	whole := t // a program ends with the test that has started it
	// again restarts manade with the file, none where it is nil, and answers its person and
	// its program.
	again := func(t *testing.T, file []byte) (person, asks *caller) {
		t.Helper()
		if err := stop(); err != nil {
			t.Fatalf("stopped with %v; log:\n%s", err, out)
		}
		if err := os.Remove(key); err != nil && !os.IsNotExist(err) {
			t.Fatal(err)
		}
		if file != nil {
			if err := os.WriteFile(key, file, 0o600); err != nil {
				t.Fatal(err)
			}
		}
		_, out, stop = startProgram(whole, dir)
		person, _ = ports(t, out, dir)
		return person, &caller{Client: withoutCookies(person.Client), base: person.base, key: program.key}
	}
	wrong := func(t *testing.T, asks *caller) (all []string) {
		t.Helper()
		for _, c := range read[wire.StatusView](t, asks.call(t, http.MethodGet, "/api/status", nil), http.StatusOK).Conditions.Conditions {
			if strings.HasPrefix(string(c.Code), "key_file") {
				all = append(all, string(c.Code))
			}
		}
		return all
	}
	for _, tc := range []struct {
		name, code, reason string
		file               []byte
	}{
		{"missing", "key_file_missing", "the key file is missing", nil},
		{"foreign", "key_file_foreign", "the key file is that of another installation", foreign},
	} {
		t.Run(tc.name, func(t *testing.T) {
			person, asks := again(t, tc.file)
			if code, body := opsGet(t, out, http.MethodGet, "/healthz", ""); code != http.StatusServiceUnavailable || !strings.Contains(body, tc.reason) {
				t.Errorf("/healthz = %d %s, want it to say that %s", code, body, tc.reason)
			}
			if got := wrong(t, asks); len(got) != 1 || got[0] != tc.code {
				t.Errorf("the status names %q, want %s", got, tc.code)
			}
			person.Jar, _ = cookiejar.New(nil) // never fails
			in := read[accesshttp.SignInOutcome](t, person.call(t, http.MethodPost, "/api/auth/login/password", map[string]string{"username": "alice@home.example", "password": "a long enough passphrase"}, "Account-Expect", ""), http.StatusOK)
			if in.Pending == nil {
				t.Fatal("the password alone signs in")
			}
			a := person.call(t, http.MethodPost, "/api/auth/login/code", map[string]string{"ticket": in.Pending.Ticket, "code": signintest.Code(t, program.app, time.Now())}, "Account-Expect", "")
			if a.status == http.StatusOK || !strings.Contains(string(a.body), "auth_second_factor_unavailable") {
				t.Errorf("a code answers %d %s, want that nobody can check it now", a.status, a.body)
			}
			refusal(t, asks.call(t, http.MethodPost, "/api/connections/start-app", map[string]string{"return_to": person.base + "/apps"}), http.StatusServiceUnavailable, "key_file_missing")
			if now, err := os.ReadFile(key); string(now) != string(tc.file) || tc.file == nil && !os.IsNotExist(err) {
				t.Error("the start has made or changed the key file")
			}
		})
	}
	t.Run("the right one again", func(t *testing.T) {
		_, asks := again(t, right)
		awaitReady(t, out)
		if got := wrong(t, asks); got != nil {
			t.Errorf("the status names %q", got)
		}
	})
	t.Run("lost for good", func(t *testing.T) {
		again(t, nil)
		if _, said := onTheServer(t, out, "new-key"); said == "" {
			t.Error("the command says nothing")
		}
		made, err := os.ReadFile(key)
		if err != nil || string(made) == string(right) {
			t.Fatalf("no new key file: %v", err)
		}
		_, asks := again(t, made)
		awaitReady(t, out) // the machines' certificate authority is a new one
		if got := wrong(t, asks); got != nil {
			t.Errorf("the status names %q", got)
		}
	})
	if err := stop(); err != nil {
		t.Errorf("stopped with %v; log:\n%s", err, out)
	}
}
