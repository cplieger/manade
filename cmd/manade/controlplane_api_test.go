package main

import (
	"bytes"
	"crypto/tls"
	"crypto/x509"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"net/http/cookiejar"
	"net/netip"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/cplieger/access/accesshttp"
	"github.com/cplieger/access/account"
	"github.com/cplieger/go/errcode"
	"github.com/cplieger/go/httpwire"
	"github.com/cplieger/go/storewire/settingsapi"
	"github.com/cplieger/manade/internal/config"
	"github.com/cplieger/manade/internal/settings"
	"github.com/cplieger/manade/internal/signin"
	"github.com/cplieger/manade/internal/store"
)

// caller is somebody who calls the API: a person's page with its cookies, or a program
// with a key.
type caller struct {
	*http.Client
	base, key string
}

// reply is what a call answered.
type reply struct {
	header http.Header
	body   []byte
	status int
}

func (c *caller) call(t *testing.T, method, path string, body any, header ...string) reply {
	t.Helper()
	var in io.Reader = http.NoBody
	if body != nil {
		b, err := json.Marshal(body)
		if err != nil {
			t.Fatal(err)
		}
		in = bytes.NewReader(b)
	}
	r, err := http.NewRequestWithContext(t.Context(), method, c.base+path, in)
	if err != nil {
		t.Fatal(err)
	}
	if body != nil {
		r.Header.Set("Content-Type", "application/json")
	}
	if method != http.MethodGet {
		r.Header.Set("Wire-Version", "1.0")
	}
	if c.key != "" {
		r.Header.Set("Authorization", "Bearer "+c.key)
	} else {
		r.Header.Set("Sec-Fetch-Site", "same-origin")
	}
	for i := 0; i < len(header); i += 2 {
		r.Header.Set(header[i], header[i+1])
	}
	resp, err := c.Do(r)
	if err != nil {
		t.Fatalf("%s %s: %v", method, path, err)
	}
	defer resp.Body.Close()
	b, err := io.ReadAll(resp.Body)
	if err != nil {
		t.Fatal(err)
	}
	return reply{status: resp.StatusCode, header: resp.Header, body: b}
}

// read is a's body, which has to come with status and to hold nothing T does not know.
func read[T any](t *testing.T, a reply, status int) (v T) {
	t.Helper()
	if a.status != status {
		t.Fatalf("answered %d %s, want %d", a.status, a.body, status)
	}
	d := json.NewDecoder(bytes.NewReader(a.body))
	d.DisallowUnknownFields()
	if err := d.Decode(&v); err != nil {
		t.Fatalf("answered %s: %v", a.body, err)
	}
	return v
}

func refusal(t *testing.T, a reply, status int, code errcode.Code) httpwire.Envelope {
	t.Helper()
	e, err := httpwire.DecodeEnvelope(a.body)
	if err != nil || a.status != status || e.Code != code {
		t.Fatalf("answered %d %s, want %d %s", a.status, a.body, status, code)
	}
	return e
}

var portsRe = regexp.MustCompile(`msg="The control plane is running" .*\bhttps=(\S+) http=(\S+)`)

// ports answers a caller on each of the API's ports, over HTTPS with the control
// plane's own root and nothing else.
func ports(t *testing.T, out *syncBuffer, dir string) (https, plain *caller) {
	t.Helper()
	m := portsRe.FindStringSubmatch(out.String())
	if m == nil {
		t.Fatalf("the running line names no ports; log:\n%s", out.String())
	}
	pem, err := os.ReadFile(filepath.Join(dir, "tls-public", "bundle.pem"))
	if err != nil {
		t.Fatal(err)
	}
	roots := x509.NewCertPool()
	if !roots.AppendCertsFromPEM(pem) {
		t.Fatal("the bundle holds no certificate")
	}
	client := func() *http.Client {
		jar, err := cookiejar.New(nil)
		if err != nil {
			t.Fatal(err)
		}
		tr := &http.Transport{TLSClientConfig: &tls.Config{RootCAs: roots}, DisableKeepAlives: true}
		return &http.Client{Transport: tr, Jar: jar, Timeout: 30 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	}
	return &caller{Client: client(), base: "https://" + m[1]}, &caller{Client: client(), base: "http://" + m[2]}
}

type poolView = settingsapi.View[config.Pool]

const poolPath = "/api/settings/pool"

// setupCode is what a command on the server prints before the first setup.
func setupCode(t *testing.T, dir string) string {
	t.Helper()
	log := slog.New(slog.DiscardHandler)
	st, err := store.Open(t.Context(), dir, store.Options{Log: log})
	if err != nil {
		t.Fatal(err)
	}
	keys := openKeys(t.Context(), filepath.Join(dir, "keys", "key"), st, log)
	db, err := st.People()
	if err != nil {
		t.Fatal(err)
	}
	people, err := signin.Open(t.Context(), &signin.Options{DB: db, Secrets: secretsOf(keys), Log: log})
	if err != nil {
		t.Fatal(err)
	}
	code, err := people.IssueSetupToken(t.Context(), account.OutOfBand("test"), time.Hour)
	if err := errors.Join(err, people.Close(t.Context()), st.Close(), keys.Close()); err != nil {
		t.Fatal(err)
	}
	return code.Reveal()
}

// Somebody opens manade for the first time, makes it theirs, and gives two programs a
// key each: one that may change settings and one that may only look.
func TestAPIFromTheFirstStart(t *testing.T) {
	dir := t.TempDir()
	code := setupCode(t, dir)
	_, out, stop := startProgram(t, dir)
	person, plain := ports(t, out, dir)

	state := read[accesshttp.StateResponse](t, person.call(t, http.MethodGet, "/api/auth/state", nil), http.StatusOK)
	if !state.SetupRequired || !state.SetupTokenRequired {
		t.Fatalf("state %+v, want a setup asked for, with the code: jobs run on this machine too", state)
	}
	refusal(t, person.call(t, http.MethodGet, poolPath, nil), http.StatusUnauthorized, "auth_required")
	first := map[string]string{"username": "alice@home.example", "password": "a long enough passphrase"}
	refusal(t, person.call(t, http.MethodPost, "/api/auth/setup/password", first, "Account-Expect", ""), http.StatusUnauthorized, "auth_setup_token_required")
	first["token"] = code
	read[any](t, person.call(t, http.MethodPost, "/api/auth/setup/password", first, "Account-Expect", ""), http.StatusOK)
	hint := person.call(t, http.MethodGet, "/api/auth/me", nil).header.Get("Account-Hint")
	key := func(label string, rights ...string) *caller {
		made := read[accesshttp.KeyCreatedResponse](t, person.call(t, http.MethodPost, "/api/auth/apikeys", map[string]any{"label": label, "rights": rights}, "Account-Expect", hint), http.StatusCreated)
		return &caller{Client: person.Client, base: person.base, key: made.Key}
	}
	program, looks := key("setup script", "view", "settings"), key("dashboard", "view")
	program.Client, looks.Client = withoutCookies(program.Client), withoutCookies(looks.Client)

	was := read[poolView](t, program.call(t, http.MethodGet, poolPath, nil), http.StatusOK)
	if was.Value.Name != "manade" {
		t.Fatalf("the pool's name is %q at the first start, want manade", was.Value.Name)
	}
	next := was
	next.Value.Name = "shed"
	refusal(t, looks.call(t, http.MethodPut, poolPath, map[string]any{"value": next.Value}, "If-Match", `"`+was.Tag+`"`), http.StatusForbidden, "auth_right_required")
	saved := read[poolView](t, program.call(t, http.MethodPut, poolPath, map[string]any{"value": next.Value}, "If-Match", `"`+was.Tag+`"`), http.StatusOK)
	if saved.Value.Name != "shed" || saved.Tag == was.Tag || saved.Saved.By != "alice@home.example (setup script)" {
		t.Errorf("saved %+v, want the new name under a new tag, by the key", saved)
	}
	waitFor(t, "the pool to run by the change", out, `msg="The pool runs by the changed settings" revision=2`)
	next.Value.Name = "barn"
	refusal(t, program.call(t, http.MethodPut, poolPath, map[string]any{"value": next.Value}, "If-Match", `"`+was.Tag+`"`), http.StatusPreconditionFailed, "stale_version")
	next.Value.Name = "No Name"
	if e := refusal(t, program.call(t, http.MethodPut, poolPath, map[string]any{"value": next.Value}, "If-Match", `"`+saved.Tag+`"`), http.StatusBadRequest, "invalid_body"); len(e.Fields) != 1 || e.Fields[0].Path != "value.name" || e.Fields[0].Code != errcode.FieldPattern {
		t.Errorf("refused at %+v, want the name's form", e.Fields)
	}

	t.Run("thePlainPort", func(t *testing.T) {
		if a := plain.call(t, http.MethodGet, poolPath, nil); a.status != http.StatusPermanentRedirect || a.header.Get("Location") != person.base+poolPath {
			t.Errorf("answered %d to %q, want to be sent to the port over HTTPS", a.status, a.header.Get("Location"))
		}
		withKey := *plain
		withKey.key = program.key
		refusal(t, withKey.call(t, http.MethodGet, poolPath, nil), http.StatusForbidden, "auth_https_required")
	})
	t.Run("anotherPagesWrite", func(t *testing.T) {
		refusal(t, person.call(t, http.MethodPut, poolPath, map[string]any{"value": was.Value}, "If-Match", `"`+saved.Tag+`"`, "Sec-Fetch-Site", "cross-site"), http.StatusForbidden, "cross_origin_refused")
	})
	if err := stop(); err != nil {
		t.Errorf("stopped with %v; log:\n%s", err, out.String())
	}
	for _, secret := range []string{code, program.key, looks.key, "a long enough passphrase"} {
		if strings.Contains(out.String(), secret) {
			t.Error("a key or the password stands in the log")
		}
	}
}

func withoutCookies(c *http.Client) *http.Client {
	own := *c
	own.Jar = nil
	return &own
}

// A caller from a network that the settings give to jobs is none from home.
func TestAJobsNetworkIsNotHome(t *testing.T) {
	st, err := openStoreAt(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = st.Close() }()
	now, err := st.Settings(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	h := now.Settings.Hosts["default"]
	h.Subnet = netip.MustParsePrefix("10.99.0.0/24")
	if err := st.SaveSettings(t.Context(), &settings.Change{Hosts: &settings.Edit[map[string]config.Host]{Tag: now.Tags["hosts"], Value: map[string]config.Host{"default": h}}, Who: "test"}); err != nil {
		t.Fatal(err)
	}
	beside := besideJobs(st)
	for addr, want := range map[string]bool{"10.99.0.7": true, "192.168.1.20": false} {
		if got := beside(t.Context(), netip.MustParseAddr(addr)); got != want {
			t.Errorf("%s calls from beside manade: %v, want %v", addr, got, want)
		}
	}
	_ = st.Close()
	if !beside(t.Context(), netip.MustParseAddr("192.168.1.20")) {
		t.Error("with a store that does not answer somebody passes for home")
	}
}
