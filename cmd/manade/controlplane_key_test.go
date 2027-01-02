package main

import (
	"bytes"
	"errors"
	"net/http"
	"net/http/cookiejar"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/cplieger/access/accessadmin"
	"github.com/cplieger/access/accesshttp"
	"github.com/cplieger/go/core/sealed"
	"github.com/cplieger/go/health/v2"
	"github.com/cplieger/go/storewire/backupapi"
	"github.com/cplieger/manade/internal/settings"
	"github.com/cplieger/manade/internal/signin/signintest"
	"github.com/cplieger/manade/internal/status"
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
		name, code string
		file       []byte
	}{
		{"missing", "key_file_missing", nil},
		{"foreign", "key_file_foreign", foreign},
		{"damaged", "key_file_unusable", []byte("no key")},
		{"empty", "key_file_unusable", []byte{}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			person, asks := again(t, tc.file)
			awaitRed(t, out, tc.code)
			if got := wrong(t, asks); len(got) != 1 || got[0] != tc.code {
				t.Errorf("the status names %q, want %s", got, tc.code)
			}
			if _, page := opsGet(t, out, http.MethodGet, "/metrics", ""); !strings.Contains(page, `manade_errors_logged_total{event="enrol.authority.open_failed"} 1`) {
				t.Error("the page of the figures does not count the lines at ERROR")
			}
			if _, page := opsGet(t, out, http.MethodGet, "/metrics", ""); !strings.Contains(page, `manade_http_requests_total{code="200",method="GET",refusal="",route="/api/status"}`) {
				t.Error("the page of the figures does not count the calls")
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
	t.Run("gone while manade runs", func(t *testing.T) {
		person, asks := again(t, right)
		awaitReady(t, out)
		if err := os.Remove(key); err != nil {
			t.Fatal(err)
		}
		if got := wrong(t, asks); !slices.Equal(got, []string{"key_file_gone"}) {
			t.Errorf("the status names %q, want key_file_gone", got)
		}
		if code, body := opsGet(t, out, http.MethodGet, "/healthz", ""); code != http.StatusOK {
			t.Errorf("/healthz = %d %s, want 200, since a restart loses the key", code, body)
		}
		// Somebody swaps it in one step, so that a file is there all the time.
		swap := func(file []byte) {
			if err := errors.Join(os.WriteFile(key+".new", file, 0o600), os.Rename(key+".new", key)); err != nil {
				t.Fatal(err)
			}
		}
		swap(right)
		if got := wrong(t, asks); got != nil {
			t.Errorf("with the same key in a new file the status names %q", got)
		}
		swap(foreign)
		if got := wrong(t, asks); !slices.Equal(got, []string{"key_file_gone"}) {
			t.Errorf("with another key swapped in the status names %q, want key_file_gone", got)
		}
		for what, file := range map[string][]byte{"another key": foreign, "no key": []byte("no key")} {
			if err := os.WriteFile(key, file, 0o600); err != nil {
				t.Fatal(err)
			}
			if got := wrong(t, asks); !slices.Equal(got, []string{"key_file_gone"}) {
				t.Errorf("with %s in its place the status names %q, want still key_file_gone", what, got)
			}
		}
		if err := os.Remove(key); err != nil {
			t.Fatal(err)
		}
		person.Jar = program.owner.Jar
		var runs []backupapi.Run
		for wait := time.Now().Add(20 * time.Second); len(runs) == 0 && time.Now().Before(wait); time.Sleep(50 * time.Millisecond) {
			runs = read[backupapi.Runs](t, person.call(t, http.MethodGet, "/api/backups/runs", nil), http.StatusOK).Runs
		}
		if len(runs) == 0 {
			t.Fatal("no backup is named")
		}
		refusal(t, person.call(t, http.MethodPost, "/api/backups/restore", backupapi.Restore{Run: runs[0].Run, Agreed: runs[0].Asks}, "Account-Expect", program.hint), http.StatusConflict, "backup_key_file_gone")
		t.Setenv("DATA_DIR", dir)
		var said bytes.Buffer
		if code := runStore([]string{"reset", "manade", "accounts"}, &said, &said); code == 0 || !strings.Contains(said.String(), "a stop would lose it") {
			t.Errorf("the command on the server ends with %d and says %q, want that nobody stops manade now", code, &said)
		}
		start := map[string]string{"return_to": person.base + "/apps"}
		refusal(t, asks.call(t, http.MethodPost, "/api/connections/start-app", start), http.StatusServiceUnavailable, "key_file_missing")
		if err := os.WriteFile(key, right, 0o600); err != nil {
			t.Fatal(err)
		}
		if got := wrong(t, asks); got != nil {
			t.Errorf("with the file in its place again the status names %q", got)
		}
		if a := asks.call(t, http.MethodPost, "/api/connections/start-app", start); a.status != http.StatusOK {
			t.Errorf("with the file in its place again a new app answers %d %s", a.status, a.body)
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
		_, asks = again(t, right)
		if got := wrong(t, asks); !slices.Equal(got, []string{"key_file_older"}) {
			t.Errorf("with the file from before the status names %q, want key_file_older", got)
		}
		awaitRed(t, out, "key_file_older")
		if err := os.WriteFile(key, made, 0o600); err != nil { // which only the next start sees
			t.Fatal(err)
		}
		t.Setenv("ADMIN_SOCKET", adminSocketRe.FindStringSubmatch(out.String())[1])
		var said bytes.Buffer
		if code := runAdmin([]string{"new-key"}, &said, &said); code == 0 {
			t.Errorf("the older file is taken while another one lies there: %s", &said)
		}
		if err := os.WriteFile(key, right, 0o600); err != nil {
			t.Fatal(err)
		}
		onTheServer(t, out, "new-key") // the owner goes on with it all the same
		_, asks = again(t, right)
		awaitReady(t, out)
		if got := wrong(t, asks); got != nil {
			t.Errorf("after the owner has chosen the file from before the status names %q", got)
		}
	})
	if err := stop(); err != nil {
		t.Errorf("stopped with %v; log:\n%s", err, out)
	}
}

// The disk refuses to note the new key after the file was made: the next try notes it, and the
// one after that is told that the key file is there.
func TestANewKeyIsNotedOnTheNextTry(t *testing.T) {
	st, lost := openStore(t), sealed.NewEphemeral()
	if err := st.NewKey(t.Context(), lost); err != nil {
		t.Fatal(err)
	}
	saveToken(t, st, settings.NewSecrets(lost), "key", "made-up")
	kf, err := sealed.OpenKeyFile(t.Context(), filepath.Join(t.TempDir(), "keys", "manade.key"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = kf.Close() })
	if err := kf.Create(t.Context()); err != nil {
		t.Fatal(err)
	}
	keys := &keyFile{KeyFile: kf, away: status.KeyFile{Code: "key_file_missing"}}
	keys.made.Store(true)
	if n, err := keys.newKey(t.Context(), st); n != 1 || err != nil {
		t.Errorf("the next try answers %d, %v; want that one value is lost", n, err)
	}
	if key, err := st.CheckKey(t.Context(), kf.Sealer()); err != nil || key.Foreign {
		t.Errorf("CheckKey = %+v, %v; want that the new key is the store's own", key, err)
	}
	if _, err := keys.newKey(t.Context(), st); !errors.Is(err, accessadmin.ErrKeyThere) {
		t.Errorf("a try after that answers %v, want ErrKeyThere", err)
	}
}

// A backup holds nothing that one signs in with, and the account of today stays. So the
// authenticator app goes on counting after a restore, and after the way back from it.
func TestTheAuthenticatorAppCountsAfterARestore(t *testing.T) {
	for name, back := range map[string]bool{"restore": false, "restore and back": true} {
		t.Run(name, func(t *testing.T) {
			dir := t.TempDir()
			t.Setenv("DATA_DIR", dir)
			_, out, stop := startProgram(t, dir)
			code, _ := onTheServer(t, out, "setup-token")
			owner := setUp(t, out, dir, code)
			if err := stop(); err != nil {
				t.Fatalf("stopped with %v; log:\n%s", err, out)
			}
			store := func(args ...string) string {
				t.Helper()
				var said bytes.Buffer
				if code := runStore(args, &said, &said); code != 0 {
					t.Fatalf("manade store %v ended with %d: %s", args, code, &said)
				}
				return said.String()
			}
			names := regexp.MustCompile(`manade\S*\.db`).FindAllString(store("backup"), -1)
			if len(names) != 2 {
				t.Fatalf("the backups are %q, want one of each file", names)
			}
			store(append([]string{"restore"}, names...)...)
			if back {
				store("back")
			}
			_, out, stop = startProgram(t, dir)
			person, _ := ports(t, out, dir)
			in := read[accesshttp.SignInOutcome](t, person.call(t, http.MethodPost, "/api/auth/login/password", map[string]string{"username": "alice@home.example", "password": "a long enough passphrase"}, "Account-Expect", ""), http.StatusOK)
			if in.Pending == nil {
				t.Fatal("the password alone signs in")
			}
			next := signintest.Code(t, owner.app, time.Now().Add(30*time.Second)) // that of now has counted once
			if a := person.call(t, http.MethodPost, "/api/auth/login/code", map[string]string{"ticket": in.Pending.Ticket, "code": next}, "Account-Expect", ""); a.status != http.StatusOK {
				t.Errorf("the code answers %d %s, want the owner signed in", a.status, a.body)
			}
			if err := stop(); err != nil {
				t.Errorf("stopped with %v; log:\n%s", err, out)
			}
		})
	}
}

// Each reason for which a key file cannot be used has an advice of its own, and only a damaged
// one is given up: a new key costs every stored value.
func TestOnlyADamagedKeyFileIsGivenUp(t *testing.T) {
	for _, f := range health.KeyFileUnusable().Facts {
		if f.Name != "reason" {
			continue
		}
		for _, why := range f.Values {
			if say := helps[why]; say == "" || strings.Contains(say, "new-key") != (why == "damaged") {
				t.Errorf("for %s the advice is %q", why, say)
			}
		}
		if len(helps) != len(f.Values) {
			t.Errorf("%d reasons have an advice, want %d", len(helps), len(f.Values))
		}
	}
}
