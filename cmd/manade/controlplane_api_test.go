package main

import (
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

	"github.com/cplieger/go/errcode"
	"github.com/cplieger/go/httpwire"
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

// read is a's body, which has to come with status.
func read[T any](t *testing.T, a reply, status int) (v T) {
	t.Helper()
	if a.status != status {
		t.Fatalf("answered %d %s, want %d", a.status, a.body, status)
	}
	if err := json.Unmarshal(a.body, &v); err != nil {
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

type poolView struct {
	Tag   string `json:"tag"`
	Value struct {
		Name           string `json:"name"`
		RunnerVariable string `json:"runner_variable"`
		HeadReserve    int64  `json:"head_reserve_ms"`
		ImageRefresh   int64  `json:"image_refresh_ms"`
	} `json:"value"`
	Saved struct {
		By string `json:"by"`
	} `json:"saved"`
}

const poolPath = "/api/settings/pool"

// Somebody opens manade for the first time, makes it theirs, and gives two programs a
// key each: one that may change settings and one that may only look.
func TestAPIFromTheFirstStart(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("DATA_DIR", dir)
	useSocket(t)
	out, stop := startControlPlane(t)
	person, plain := ports(t, out, dir)

	state := read[struct {
		SetupRequired bool `json:"setup_required"`
		TokenRequired bool `json:"setup_token_required"`
	}](t, person.call(t, http.MethodGet, "/api/auth/state", nil), http.StatusOK)
	if !state.SetupRequired {
		t.Fatalf("state %+v, want a setup asked for", state)
	}
	refusal(t, person.call(t, http.MethodGet, poolPath, nil), http.StatusUnauthorized, "auth_required")
	read[any](t, person.call(t, http.MethodPost, "/api/auth/setup/password", map[string]string{"username": "alice@home.example", "password": "a long enough passphrase"}, "Account-Expect", ""), http.StatusOK)
	hint := person.call(t, http.MethodGet, "/api/auth/me", nil).header.Get("Account-Hint")
	key := func(label string, rights ...string) *caller {
		made := read[struct {
			Key string `json:"key"`
		}](t, person.call(t, http.MethodPost, "/api/auth/apikeys", map[string]any{"label": label, "rights": rights}, "Account-Expect", hint), http.StatusCreated)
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
	waitFor(t, "the pool to take over the change", out, `msg="The pool takes over what changed" revision=2`)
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
	if code := stop(); code != 0 {
		t.Errorf("stopped with %d; log:\n%s", code, out.String())
	}
	for _, secret := range []string{program.key, looks.key, "a long enough passphrase"} {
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
