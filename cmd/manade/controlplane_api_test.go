package main

import (
	"bufio"
	"bytes"
	"crypto/tls"
	"crypto/x509"
	"encoding/json"
	"io"
	"net/http"
	"net/http/cookiejar"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/cplieger/access/accesshttp"
	"github.com/cplieger/forgeapi/forgewire"
	"github.com/cplieger/go/core/errcode"
	"github.com/cplieger/go/httpwire"
	"github.com/cplieger/go/storewire/settingsapi"
	"github.com/cplieger/manade/internal/config"
	"github.com/cplieger/manade/internal/signin"
	"github.com/cplieger/manade/internal/signin/signintest"
	"github.com/cplieger/manade/internal/wire"
)

// caller is somebody who calls the API: a person's page with its cookies, or a program
// with a key.
type caller struct {
	*http.Client
	base, key string
	// owner is who made the key, in their browser, and hint is what a call of theirs names
	// them by.
	owner *caller
	hint  string
	// app is the URI of their authenticator app.
	app string
}

// joinCode is a code for the machine name, as the owner makes it.
func (c *caller) joinCode(t *testing.T, name string) string {
	t.Helper()
	return read[wire.JoinCode](t, c.owner.call(t, http.MethodPost, "/api/hosts/"+name+"/join", nil, "Account-Expect", c.hint), http.StatusOK).Code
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

var portsRe = regexp.MustCompile(`msg=(?:controlplane.service.ready|store.files.open_failed) .*\bhttps=(\S+) http=(\S+)`)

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

var adminSocketRe = regexp.MustCompile(`msg=controlplane.service.ready .*\badmin_socket=(\S+)`)

// onTheServer runs `manade admin` beside the control plane whose log out is, and answers
// the secret it prints, and what it says.
func onTheServer(t *testing.T, out *syncBuffer, args ...string) (secret, said string) {
	t.Helper()
	m := adminSocketRe.FindStringSubmatch(out.String())
	if m == nil {
		t.Fatalf("the running line names no admin socket; log:\n%s", out.String())
	}
	t.Setenv("ADMIN_SOCKET", m[1])
	var stdout, stderr bytes.Buffer
	if code := runAdmin(args, &stdout, &stderr); code != 0 {
		t.Fatalf("manade admin %v ended with %d: %s%s", args, code, &stdout, &stderr)
	}
	return strings.TrimSuffix(stdout.String(), "\n"), stderr.String()
}

// Somebody opens manade for the first time, makes it theirs, and gives two programs a
// key each: one that may change settings and one that may only look.
func TestAPIFromTheFirstStart(t *testing.T) {
	dir := t.TempDir()
	_, out, stop := startProgram(t, dir)
	person, plain := ports(t, out, dir)
	code, _ := onTheServer(t, out, "setup-token")

	state := read[accesshttp.StateResponse](t, person.call(t, http.MethodGet, "/api/auth/state", nil), http.StatusOK)
	if !state.SetupRequired || !state.SetupTokenRequired {
		t.Fatalf("state %+v, want a setup asked for, with the code: jobs run on this machine too", state)
	}
	refusal(t, person.call(t, http.MethodGet, poolPath, nil), http.StatusUnauthorized, "auth_required")
	first := map[string]string{"username": "alice@home.example", "password": "a long enough passphrase"}
	refusal(t, person.call(t, http.MethodPost, "/api/auth/setup/password", first, "Account-Expect", ""), http.StatusUnauthorized, "auth_setup_token_required")
	first["token"] = code
	person.twoFactors(t, person.call(t, http.MethodPost, "/api/auth/setup/password", first, "Account-Expect", ""))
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
	if saved.Value.Name != "shed" || saved.Tag == was.Tag || saved.Saved.By != "alice@home.example (API key setup script)" {
		t.Errorf("saved %+v, want the new name under a new tag, by the key", saved)
	}
	waitFor(t, "the pool to take over the change", out, `msg=pool.settings.taken_over revision=2`)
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
	t.Run("nobodyKnowsThePassword", func(t *testing.T) {
		once, said := onTheServer(t, out, "temporary-password", "alice@home.example")
		if !strings.Contains(said, "alice@home.example") {
			t.Errorf("said %q, want whom to give it to", said)
		}
		anew := &caller{Client: withoutCookies(person.Client), base: person.base}
		anew.Jar, _ = cookiejar.New(nil) // never fails
		signIn := func(password string) reply {
			return anew.call(t, http.MethodPost, "/api/auth/login/password", map[string]string{"username": "alice@home.example", "password": password}, "Account-Expect", "")
		}
		if a := signIn("a long enough passphrase"); a.status == http.StatusOK {
			t.Error("the password from before still signs in")
		}
		if in := read[accesshttp.SignInOutcome](t, signIn(once), http.StatusOK); in.Pending == nil {
			t.Error("the temporary password signs in without the second factor")
		}
		refusal(t, anew.call(t, http.MethodGet, poolPath, nil), http.StatusUnauthorized, "auth_required")
		refusal(t, program.call(t, http.MethodGet, poolPath, nil), http.StatusUnauthorized, "auth_key_invalid")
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

// The API closes where the people's file or the certificates do not open, and
// the jobs run all the same.
func TestTheJobsRunWithoutTheAPI(t *testing.T) {
	broken := func(name string) func(*testing.T, string) {
		return func(t *testing.T, dir string) {
			t.Helper()
			if err := os.WriteFile(filepath.Join(dir, name), []byte("broken"), 0o600); err != nil {
				t.Fatal(err)
			}
		}
	}
	for name, tc := range map[string]struct {
		breaks func(*testing.T, string)
		ports  bool
	}{
		"the people's file": {breaks: broken("sqlite-live/accounts.db"), ports: true},
		"no people's file": {ports: true, breaks: func(t *testing.T, dir string) {
			t.Helper()
			if err := os.Remove(filepath.Join(dir, "sqlite-live", "accounts.db")); err != nil {
				t.Fatal(err)
			}
		}},
		"the certificates": {breaks: broken("tls/root.pem")},
	} {
		t.Run(name, func(t *testing.T) {
			dir := t.TempDir()
			_, _, stop := startProgram(t, dir)
			if err := stop(); err != nil {
				t.Fatal(err)
			}
			tc.breaks(t, dir)
			_, out, stop := startProgram(t, dir)
			for wait := time.Now().Add(20 * time.Second); ; time.Sleep(50 * time.Millisecond) {
				code, body := opsGet(t, out, http.MethodGet, "/healthz", "")
				if code == http.StatusServiceUnavailable && strings.Contains(body, `"api_closed: `) && !strings.Contains(body, "starting") {
					break
				}
				if time.Now().After(wait) {
					t.Fatalf("/healthz = %d %s, want it to say that nobody can sign in", code, body)
				}
			}
			if code, body := opsGet(t, out, http.MethodGet, "/readyz", ""); code != http.StatusServiceUnavailable || !strings.Contains(body, "the API is closed") {
				t.Errorf("/readyz = %d %s, want it to say that the API is closed", code, body)
			}
			if _, body := opsGet(t, out, http.MethodGet, "/metrics", ""); !strings.Contains(body, `manade_condition{code="api_closed",id=""} 1`) {
				t.Error("no condition says that the API is closed")
			}
			waitFor(t, "the history to be kept", out, "msg=history.housekeeping.skipped")
			if tc.ports {
				person, _ := ports(t, out, dir)
				refusal(t, person.call(t, http.MethodGet, "/api/auth/state", nil), http.StatusServiceUnavailable, "accounts_unavailable")
			} else if portsRe.MatchString(out.String()) {
				t.Error("the API's ports are open without a certificate")
			}
			if err := stop(); err != nil {
				t.Errorf("stopped with %v; log:\n%s", err, out.String())
			}
		})
	}
}

// A page that holds the line of the lists open hears of a change in a moment, and a stop does
// not wait for the page to go.
func TestAPageHearsThatAListHasChanged(t *testing.T) {
	dir := t.TempDir()
	_, out, stop := startProgram(t, dir)
	code, _ := onTheServer(t, out, "setup-token")
	program := setUp(t, out, dir, code)
	program.call(t, http.MethodGet, "/api/hosts", nil) // the first look at a list says that it is new
	r, err := http.NewRequestWithContext(t.Context(), http.MethodGet, program.base+"/api/lists/live?kind=hosts&kind=runs", http.NoBody)
	if err != nil {
		t.Fatal(err)
	}
	r.Header.Set("Authorization", "Bearer "+program.key)
	line, err := program.Do(r)
	if err != nil || line.StatusCode != http.StatusOK {
		t.Fatalf("the line opens with %+v, %v", line, err)
	}
	defer line.Body.Close()
	lines := bufio.NewScanner(line.Body)
	word := func() (at map[string]httpwire.ListVersion) {
		t.Helper()
		for lines.Scan() {
			if data, there := strings.CutPrefix(lines.Text(), "data: "); there {
				var w httpwire.ListsWord
				if err := json.Unmarshal([]byte(data), &w); err != nil {
					t.Fatal(err)
				}
				return w.At
			}
		}
		t.Fatalf("the line ended early: %v", lines.Err())
		return nil
	}
	was := word()
	if a := program.call(t, http.MethodPost, "/api/hosts", map[string]any{"name": "nas"}); a.status != http.StatusCreated {
		t.Fatalf("answered %d %s", a.status, a.body)
	}
	now := word()
	for now["hosts"] == was["hosts"] { // a word that only says that the line is there
		now = word()
	}
	if len(was) != 2 || now["runs"] != was["runs"] {
		t.Errorf("the lists were at %v and are at %v, want hosts alone to have moved", was, now)
	}
	from := time.Now()
	if err := stop(); err != nil || time.Since(from) > 8*time.Second {
		t.Errorf("stopped with %v after %s, want it at once; log:\n%s", err, time.Since(from), out)
	}
}

// twoFactors goes on from a's sign-in with a password: manade asks for a second factor, and
// the person's authenticator app shows its first code.
func (c *caller) twoFactors(t *testing.T, a reply) (app string) {
	t.Helper()
	in := read[accesshttp.SignInOutcome](t, a, http.StatusOK)
	if in.Pending == nil {
		t.Fatalf("the password alone signs in: %s", a.body)
	}
	app = read[accesshttp.PendingTOTPBeginResponse](t, c.call(t, http.MethodPost, "/api/auth/pending/totp/begin", map[string]string{"ticket": in.Pending.Ticket}, "Account-Expect", ""), http.StatusOK).URI
	read[any](t, c.call(t, http.MethodPost, "/api/auth/pending/totp/finish", map[string]string{"ticket": in.Pending.Ticket, "code": signintest.Code(t, app, time.Now())}, "Account-Expect", ""), http.StatusOK)
	return app
}

// setUp makes the control plane somebody's, by the code from the server, and answers a
// program of theirs that may do everything.
func setUp(t *testing.T, out *syncBuffer, dir, code string) *caller {
	t.Helper()
	person, _ := ports(t, out, dir)
	app := person.twoFactors(t, person.call(t, http.MethodPost, "/api/auth/setup/password", map[string]string{"username": "alice@home.example", "password": "a long enough passphrase", "token": code}, "Account-Expect", ""))
	hint := person.call(t, http.MethodGet, "/api/auth/me", nil).header.Get("Account-Hint")
	var rights []string
	for _, r := range signin.Rights() {
		rights = append(rights, r.Name)
	}
	made := read[accesshttp.KeyCreatedResponse](t, person.call(t, http.MethodPost, "/api/auth/apikeys", map[string]any{"label": "test", "rights": rights}, "Account-Expect", hint), http.StatusCreated)
	return &caller{Client: withoutCookies(person.Client), base: person.base, key: made.Key, owner: person, hint: hint, app: app}
}

// connect checks a pasted key for GitHub and saves it.
func (c *caller) connect(t *testing.T, key, name, text string) {
	t.Helper()
	draft := map[string]any{"key": key, "token": text, "connection": wire.Connection{Name: wire.ConnectionName(name)}}
	draft["test_ticket"] = read[forgewire.TestResult](t, c.call(t, http.MethodPost, "/api/forges/test", draft), http.StatusOK).Ticket
	read[any](t, c.call(t, http.MethodPost, "/api/forges/connect", draft), http.StatusOK)
}
