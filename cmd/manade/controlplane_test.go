package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
	"unicode"

	"github.com/cplieger/go/core/masked/maskedtest"
	"github.com/cplieger/go/httpserver/v3"
	"github.com/cplieger/go/ownersock"
	"github.com/cplieger/go/sqlitestore"
	"github.com/cplieger/go/storewire/reachapi"
	"github.com/cplieger/go/storewire/settingsapi"
	"github.com/cplieger/manade/internal/hostlink"
	"github.com/cplieger/manade/internal/store"
)

// syncBuffer is a log the test reads while the control plane writes it.
type syncBuffer struct {
	mu   sync.Mutex
	buf  strings.Builder
	rest []byte
}

// Write keeps a line of a JSON log as text, in which these tests look for its name and fields.
func (b *syncBuffer) Write(p []byte) (int, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.rest = append(b.rest, p...)
	for {
		line, rest, whole := bytes.Cut(b.rest, []byte("\n"))
		if !whole {
			return len(p), nil
		}
		b.buf.WriteString(asText("", line) + "\n")
		b.rest = bytes.Clone(rest)
	}
}

func (b *syncBuffer) String() string {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.String() + string(b.rest)
}

// asText is an object as slog's text handler writes it, with group before each name, and
// anything else as it is.
func asText(group string, line []byte) string {
	in := json.NewDecoder(bytes.NewReader(line))
	if open, err := in.Token(); err != nil || open != json.Delim('{') {
		return string(line)
	}
	var out []string
	for in.More() {
		name, err := in.Token()
		var value json.RawMessage
		if err != nil || in.Decode(&value) != nil {
			return string(line)
		}
		var text string
		switch {
		case value[0] == '{':
			out = append(out, asText(fmt.Sprint(group, name, "."), value))
			continue
		case json.Unmarshal(value, &text) != nil:
			text = string(value)
		}
		if text == "" || strings.ContainsFunc(text, func(r rune) bool { return r == '=' || r == '"' || unicode.IsSpace(r) || !unicode.IsPrint(r) }) {
			text = strconv.Quote(text)
		}
		out = append(out, fmt.Sprint(group, name, "=", text))
	}
	return strings.Join(out, " ")
}

// useSocket points the control plane's hosts and admin sockets at fresh
// paths and its TLS host listener at a free loopback port.
func useSocket(t *testing.T) string {
	t.Helper()
	for _, name := range []string{"HOSTS_LISTEN_ADDR", "LISTEN_ADDR", "PLAIN_LISTEN_ADDR"} {
		t.Setenv(name, "127.0.0.1:0")
	}
	useAdminSocket(t)
	sock := filepath.Join(t.TempDir(), "hosts.sock")
	t.Setenv("HOSTS_SOCKET", sock)
	return sock
}

// startControlPlane runs the control plane, its ops listener on a free
// loopback port, until the test ends, waiting for its running line; stop
// ends it and answers its exit code.
func startControlPlane(t *testing.T) (out *syncBuffer, stop func() int) {
	t.Helper()
	out, ended, cancel := beginControlPlane(t)
	return out, func() int {
		cancel()
		return <-ended
	}
}

// beginControlPlane is startControlPlane for one that can end by itself, with its code on
// ended.
func beginControlPlane(t *testing.T) (out *syncBuffer, ended <-chan int, stop func()) {
	t.Helper()
	return beginUntil(t, "controlplane.service.ready")
}

// beginUntil starts the control plane and waits for the line in its log.
func beginUntil(t *testing.T, line string) (out *syncBuffer, ended <-chan int, stop func()) {
	t.Helper()
	t.Setenv("OPS_LISTEN_ADDR", "127.0.0.1:0")
	ctx, cancel := context.WithCancel(t.Context())
	out = &syncBuffer{}
	code := make(chan int, 1)
	go func() { code <- serveControlPlane(ctx, out) }()
	t.Cleanup(cancel)
	waitFor(t, "the control plane to start", out, line)
	return out, code, cancel
}

var opsRe = regexp.MustCompile(`msg=controlplane.service.ready .*\bops=(\S+)`)

// opsURL answers the ops listener's URL for path, read from the running
// line.
func opsURL(t *testing.T, out *syncBuffer, path string) string {
	t.Helper()
	m := opsRe.FindStringSubmatch(out.String())
	if m == nil {
		t.Fatalf("the running line names no ops address; log:\n%s", out.String())
	}
	return "http://" + m[1] + path
}

// opsGet sends method to the ops listener's path with Host host, the URL's
// when empty, answering the status and body.
func opsGet(t *testing.T, out *syncBuffer, method, path, host string) (int, string) {
	t.Helper()
	req, err := http.NewRequestWithContext(t.Context(), method, opsURL(t, out, path), http.NoBody)
	if err != nil {
		t.Fatal(err)
	}
	if host != "" {
		req.Host = host
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatalf("%s %s: %v", method, path, err)
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(resp.Body)
	if err != nil {
		t.Fatal(err)
	}
	return resp.StatusCode, string(body)
}

// awaitHealthy waits for /healthz to answer 200, the first generation
// booted.
func awaitHealthy(t *testing.T, out *syncBuffer) {
	t.Helper()
	for deadline := time.Now().Add(10 * time.Second); ; time.Sleep(20 * time.Millisecond) {
		code, body := opsGet(t, out, http.MethodGet, "/healthz", "")
		if code == http.StatusOK {
			return
		}
		if time.Now().After(deadline) {
			t.Fatalf("/healthz = %d %s, want 200; log:\n%s", code, body, out.String())
		}
	}
}

// awaitReady waits for /readyz to answer 200, which it does once the TLS
// host listener's accept loop runs: that loop starts on its own goroutine
// after /healthz already answers 200. Any answer but 200 or the not
// accepting 503 fails at once.
func awaitReady(t *testing.T, out *syncBuffer) {
	t.Helper()
	notAccepting := `{"status":"unhealthy","reasons":["` + readyHosts + `"]}`
	for deadline := time.Now().Add(10 * time.Second); ; time.Sleep(20 * time.Millisecond) {
		code, body := opsGet(t, out, http.MethodGet, "/readyz", "")
		if code == http.StatusOK {
			return
		}
		if code != http.StatusServiceUnavailable || strings.TrimSpace(body) != notAccepting {
			t.Fatalf("/readyz = %d %s, want 200 or 503 %s", code, body, notAccepting)
		}
		if time.Now().After(deadline) {
			t.Fatalf("/readyz = %d %s, want 200; log:\n%s", code, body, out.String())
		}
	}
}

// awaitRed waits until /healthz names the condition.
func awaitRed(t *testing.T, out *syncBuffer, condition string) {
	t.Helper()
	for deadline := time.Now().Add(10 * time.Second); ; time.Sleep(20 * time.Millisecond) {
		code, body := opsGet(t, out, http.MethodGet, "/healthz", "")
		if code == http.StatusServiceUnavailable && strings.Contains(body, condition+": ") {
			return
		}
		if time.Now().After(deadline) {
			t.Fatalf("/healthz = %d %s, want 503 for %s; log:\n%s", code, body, condition, out.String())
		}
	}
}

func waitFor(t *testing.T, what string, out *syncBuffer, line string) {
	t.Helper()
	for deadline := time.Now().Add(10 * time.Second); !strings.Contains(out.String(), line); {
		if time.Now().After(deadline) {
			t.Fatalf("waited for %s; log:\n%s", what, out.String())
		}
		time.Sleep(10 * time.Millisecond)
	}
}

func TestControlPlaneHoldsTheStoreUntilStopped(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("DATA_DIR", dir)
	sock := useSocket(t)
	out, stop := startControlPlane(t)
	if _, err := openStoreAt(dir); !errors.Is(err, sqlitestore.ErrLocked) {
		t.Errorf("Open while the control plane runs = %v, want ErrLocked", err)
	}
	if fi, err := os.Lstat(sock); err != nil || fi.Mode()&os.ModeSocket == 0 || fi.Mode().Perm() != 0o600 {
		t.Errorf("hosts socket = %v, %v; want a socket with mode 0600", fi, err)
	}
	if c := stop(); c != 0 {
		t.Fatalf("serveControlPlane = %d, want 0; log:\n%s", c, out.String())
	}
	if _, err := os.Lstat(sock); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("hosts socket after the stop: %v, want it removed", err)
	}
	s, err := openStoreAt(dir)
	if err != nil {
		t.Fatalf("the store stayed held after the stop: %v", err)
	}
	if err := s.Close(); err != nil {
		t.Fatal(err)
	}
}

// A host dialing the socket is answered with the upgrade and registered.
func TestControlPlaneAnswersItsHosts(t *testing.T) {
	t.Setenv("DATA_DIR", t.TempDir())
	sock := useSocket(t)
	out, stop := startControlPlane(t)
	ctx, cancel := context.WithCancel(t.Context())
	up := hostlink.NewUplink(&hostlink.UplinkOptions{
		Targets: hostlink.One(sock, func(ctx context.Context) (net.Conn, error) {
			var d net.Dialer
			return d.DialContext(ctx, "unix", sock)
		}),
		Hello:   func() hostlink.Hello { return hostlink.Hello{Name: "default", Build: "test", Instance: "i1"} },
		Handler: http.NotFoundHandler(),
		Log:     slog.New(slog.DiscardHandler),
	})
	done := make(chan struct{})
	go func() {
		up.Run(ctx)
		close(done)
	}()
	waitFor(t, "the host's connection", out, `msg=link.host.connected host=default`)
	// The control plane writes its line before the host has read the answer.
	for end := time.Now().Add(5 * time.Second); ; time.Sleep(time.Millisecond) {
		if st := up.State(); st.Connected() {
			break
		} else if time.Now().After(end) {
			t.Fatalf("the host's state = %+v, want connected", st)
		}
	}
	cancel()
	<-done
	if c := stop(); c != 0 {
		t.Fatalf("serveControlPlane = %d, want 0; log:\n%s", c, out.String())
	}
}

func TestControlPlaneRefusesToStart(t *testing.T) {
	held := t.TempDir()
	s, err := openStoreAt(held)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = s.Close() })
	for _, tc := range []struct{ name, dataDir, logs string }{
		{"relative DATA_DIR", "data", "DATA_DIR"},
		{"store held by another process", held, "folder=" + filepath.Join(held, store.Folder)},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Setenv("DATA_DIR", tc.dataDir)
			t.Setenv("OPS_LISTEN_ADDR", "127.0.0.1:0")
			useSocket(t)
			out := &syncBuffer{}
			if code := serveControlPlane(t.Context(), out); code != 1 || !strings.Contains(out.String(), tc.logs) {
				t.Errorf("serveControlPlane = %d, want 1 naming %q; log:\n%s", code, tc.logs, out.String())
			}
		})
	}
	t.Run("a hosts socket that cannot be bound", func(t *testing.T) {
		dir := t.TempDir()
		t.Setenv("DATA_DIR", dir)
		t.Setenv("OPS_LISTEN_ADDR", "127.0.0.1:0")
		useSocket(t)
		file := filepath.Join(t.TempDir(), "file")
		if err := os.WriteFile(file, nil, 0o600); err != nil {
			t.Fatal(err)
		}
		t.Setenv("HOSTS_SOCKET", filepath.Join(file, "hosts.sock"))
		out := &syncBuffer{}
		if code := serveControlPlane(t.Context(), out); code != 1 || !strings.Contains(out.String(), "msg=app.start.failed stage=hosts_socket") {
			t.Errorf("serveControlPlane = %d, want 1 naming the socket; log:\n%s", code, out.String())
		}
		st, err := openStoreAt(dir)
		if err != nil {
			t.Fatalf("the store stayed held after the refused start: %v", err)
		}
		if err := st.Close(); err != nil {
			t.Fatal(err)
		}
	})
}

// Without its admin socket manade does all but the commands on the server, and says so.
func TestNoAdminSocketStopsNothingElse(t *testing.T) {
	file := filepath.Join(t.TempDir(), "file")
	if err := os.WriteFile(file, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	_, out, stop := startProgram(t, t.TempDir(), "ADMIN_SOCKET="+filepath.Join(file, "admin.sock"))
	waitFor(t, "the start to end", out, "controlplane.service.started")
	if err := stop(); err != nil {
		t.Errorf("control-plane = %v, want exit 0", err)
	}
	if !strings.Contains(out.String(), "level=ERROR msg=controlplane.admin_socket.open_failed") {
		t.Errorf("the log does not say that the commands do not work:\n%s", out.String())
	}
	if strings.Contains(out.String(), "admin_socket=") {
		t.Errorf("the log names a socket that is not there:\n%s", out.String())
	}
}

// No start's log shows a key for GitHub or the proxy's password, of a start that
// used both or of a refused one.
func TestControlPlaneLogsNoCredential(t *testing.T) {
	const token, password = "test-pat-for-the-leak-check", "proxy-pass-for-the-leak-check"
	setProxy := func(t *testing.T, scheme string) (dataDir string) {
		dataDir = t.TempDir()
		t.Setenv("DATA_DIR", dataDir)
		t.Setenv("HTTPS_PROXY", scheme+"://ci:"+password+"@proxy.lan:3128")
		useSocket(t)
		return dataDir
	}
	leaks := func(t *testing.T, out string) {
		t.Helper()
		for _, text := range []string{token, password} {
			if maskedtest.Leak(out, text) {
				t.Errorf("the log shows %q:\n%s", text, out)
			}
		}
	}
	t.Run("served", func(t *testing.T) {
		dir := setProxy(t, "http")
		connectTo(t, fakeAt(t, "app"))
		out, stop := startControlPlane(t) // a first start, whose settings nobody has to confirm
		awaitHealthy(t, out)
		if c := stop(); c != 0 {
			t.Fatalf("serveControlPlane = %d, want 0; log:\n%s", c, out.String())
		}
		saveTokenAt(t, dir, filepath.Join(dir, "keys", "manade.key"), token, tick(11))
		out, stop = startControlPlane(t)
		waitFor(t, "the pool to serve what the key reaches", out, "accounts=1 repositories=1")
		awaitHealthy(t, out)
		if c := stop(); c != 0 {
			t.Fatalf("serveControlPlane = %d, want 0; log:\n%s", c, out.String())
		}
		leaks(t, out.String())
	})
	t.Run("refused", func(t *testing.T) {
		setProxy(t, "ftp")
		t.Setenv("OPS_LISTEN_ADDR", "127.0.0.1:0")
		var out bytes.Buffer
		if code := serveControlPlane(t.Context(), &out); code != 1 {
			t.Fatalf("serveControlPlane = %d, want 1; log:\n%s", code, out.String())
		}
		leaks(t, out.String())
	})
}

// Everybody behind a reverse proxy has their own address, by the word of the proxy that the
// owner has named: the wrong passwords of one hold up nobody else, and HTTPS up to the proxy
// is HTTPS.
func TestAProxyIsNoVisitor(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("DATA_DIR", dir)
	useSocket(t)
	out, stop := startControlPlane(t)
	defer stop()
	person := makeOwner(t, out, dir)
	_, plain := ports(t, out, dir)
	proxy := &net.Dialer{LocalAddr: &net.TCPAddr{IP: net.IPv4(127, 0, 0, 9)}}
	plain.Transport = &http.Transport{DialContext: proxy.DialContext, DisableKeepAlives: true}
	signIn := func(from, password string) reply {
		return plain.call(t, http.MethodPost, "/api/auth/login/password", map[string]string{"username": "alice@home.example", "password": password},
			"Account-Expect", "", "X-Forwarded-For", from, "X-Forwarded-Proto", "https")
	}
	if a := signIn("203.0.113.8", "a long enough passphrase"); a.status == http.StatusOK {
		t.Errorf("before anybody has named the proxy its word counts: %d %s", a.status, a.body)
	}
	const path = "/api/signin/reach"
	hint := person.call(t, http.MethodGet, "/api/auth/me", nil).header.Get("Account-Hint")
	now := read[settingsapi.View[reachapi.Reach]](t, person.call(t, http.MethodGet, path, nil), http.StatusOK)
	now.Value.TrustedProxies = reachapi.Proxies{"127.0.0.9"}
	read[any](t, person.call(t, http.MethodPut, path, map[string]any{"value": now.Value}, "If-Match", `"`+now.Tag+`"`, "Account-Expect", hint), http.StatusOK)
	wrong := http.StatusUnauthorized
	for range 30 {
		if wrong = signIn("203.0.113.7", "a wrong passphrase").status; wrong != http.StatusUnauthorized {
			break
		}
	}
	if wrong != http.StatusTooManyRequests {
		t.Fatalf("30 wrong passwords in a row end with %d, want 429", wrong)
	}
	if a := signIn("203.0.113.8", "a long enough passphrase"); a.status != http.StatusOK {
		t.Errorf("somebody else behind the proxy gets %d %s, want in", a.status, a.body)
	}
	// Both can be said on the server too, where the page is out of reach.
	onTheServer(t, out, "reset-reach")
	if a := signIn("203.0.113.8", "a long enough passphrase"); a.status == http.StatusOK {
		t.Errorf("after reset-reach the proxy's word still counts: %d %s", a.status, a.body)
	}
	onTheServer(t, out, "set-address", "https://manade.example.net", "--proxy", "127.0.0.9")
	if a := signIn("203.0.113.8", "a long enough passphrase"); a.status != http.StatusOK {
		t.Errorf("after set-address --proxy somebody behind it gets %d %s, want in", a.status, a.body)
	}
}

// A program that watches manade calls the ops port by a name, which the owner saves. The
// name counts at once and after a restart.
func TestTheNamesThatMonitoringUses(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("DATA_DIR", dir)
	useSocket(t)
	out, stop := startControlPlane(t)
	awaitHealthy(t, out)
	person := makeOwner(t, out, dir)
	hint := person.call(t, http.MethodGet, "/api/auth/me", nil).header.Get("Account-Hint")
	asks := func(out *syncBuffer, want int) {
		t.Helper()
		if code, body := opsGet(t, out, http.MethodGet, "/healthz", "scrape.lan:29261"); code != want {
			t.Errorf("by the name = %d %s, want %d", code, body, want)
		}
	}
	asks(out, http.StatusForbidden)
	const path = "/api/signin/reach"
	now := read[settingsapi.View[reachapi.Reach]](t, person.call(t, http.MethodGet, path, nil), http.StatusOK)
	now.Value.MonitoringNames = reachapi.Names{"scrape.lan"}
	read[any](t, person.call(t, http.MethodPut, path, map[string]any{"value": now.Value}, "If-Match", `"`+now.Tag+`"`, "Account-Expect", hint), http.StatusOK)
	asks(out, http.StatusOK)
	if c := stop(); c != 0 {
		t.Fatalf("serveControlPlane = %d, want 0; log:\n%s", c, out.String())
	}
	out, stop = startControlPlane(t)
	awaitHealthy(t, out)
	asks(out, http.StatusOK)
	stop()
}

// The ops listener answers /healthz, /readyz and /metrics alone, with no
// sign-in, to the machine itself and an IP literal, and refuses a page that
// rebinds a name of its own to the address.
// /readyz answers 200 once the host listeners accept.
func TestControlPlaneOpsListener(t *testing.T) {
	t.Setenv("DATA_DIR", t.TempDir())
	useSocket(t)
	out, stop := startControlPlane(t)
	awaitHealthy(t, out)
	t.Run("readyz", func(t *testing.T) { awaitReady(t, out) })
	t.Run("metrics", func(t *testing.T) {
		code, body := opsGet(t, out, http.MethodGet, "/metrics", "")
		for _, line := range []string{`manade_build_info{version="` + version + `"} 1`, "manade_booting 0"} {
			if code != http.StatusOK || !strings.Contains(body, line+"\n") {
				t.Errorf("/metrics = %d, want 200 holding %q:\n%s", code, line, body)
			}
		}
	})
	for _, tc := range []struct {
		name, method, path, host, code string
		want                           int
	}{
		{"localhostFromTheMachine", http.MethodGet, "/metrics", "localhost", "", http.StatusOK},
		{"anIPLiteral", http.MethodGet, "/metrics", "[2001:db8::7]:7465", "", http.StatusOK},
		{"head", http.MethodHead, "/healthz", "", "", http.StatusOK},
		{"aRebindingName", http.MethodGet, "/metrics", "attacker.example", "host_not_allowed", http.StatusForbidden},
		{"anotherPath", http.MethodGet, "/api/runs", "", "not_found", http.StatusNotFound},
		{"theProductPage", http.MethodGet, "/", "", "not_found", http.StatusNotFound},
		{"anotherMethod", http.MethodPost, "/healthz", "", "method_not_allowed", http.StatusMethodNotAllowed},
	} {
		t.Run(tc.name, func(t *testing.T) {
			code, body := opsGet(t, out, tc.method, tc.path, tc.host)
			if code != tc.want || !strings.Contains(body, tc.code) {
				t.Errorf("%s %s Host %q = %d %s, want %d %s", tc.method, tc.path, tc.host, code, body, tc.want, tc.code)
			}
		})
	}
	if c := stop(); c != 0 {
		t.Fatalf("serveControlPlane = %d, want 0; log:\n%s", c, out.String())
	}
}

// /healthz and /readyz answer 503 with the drain's reason while the pool
// shuts down.
func TestControlPlaneHealthzThroughTheDrain(t *testing.T) {
	t.Setenv("DATA_DIR", t.TempDir())
	useSocket(t)
	draining, release := make(chan struct{}), make(chan struct{})
	old := drainHook
	drainHook = func() {
		close(draining)
		<-release
	}
	t.Cleanup(func() { drainHook = old })
	out, stop := startControlPlane(t)
	awaitHealthy(t, out)
	code := make(chan int, 1)
	go func() { code <- stop() }()
	<-draining
	for _, path := range []string{"/healthz", "/readyz"} {
		got, body := opsGet(t, out, http.MethodGet, path, "")
		if got != http.StatusServiceUnavailable || !strings.Contains(body, "the control plane is shutting down") {
			t.Errorf("%s through the drain = %d %s, want 503 naming the shutdown", path, got, body)
		}
	}
	close(release)
	if c := <-code; c != 0 {
		t.Fatalf("serveControlPlane = %d, want 0; log:\n%s", c, out.String())
	}
}

// connectHost dials the control plane's socket as the host default, its
// API served by h, until the test ends.
func connectHost(t *testing.T, sock string, out *syncBuffer, h http.Handler) {
	t.Helper()
	ctx, cancel := context.WithCancel(context.WithoutCancel(t.Context()))
	up := hostlink.NewUplink(&hostlink.UplinkOptions{
		Targets: hostlink.One(sock, func(ctx context.Context) (net.Conn, error) {
			var d net.Dialer
			return d.DialContext(ctx, "unix", sock)
		}),
		Hello:   func() hostlink.Hello { return hostlink.Hello{Name: "default", Build: "test", Instance: "i1"} },
		Handler: h,
		Log:     slog.New(slog.DiscardHandler),
	})
	done := make(chan struct{})
	go func() {
		up.Run(ctx)
		close(done)
	}()
	t.Cleanup(func() {
		cancel()
		<-done
	})
	waitFor(t, "the host's connection", out, `msg=link.host.connected host=default`)
}

// The pool's shutdown reads its hosts over their links, so the control
// plane holds them open until that is done.
func TestControlPlaneKeepsItsHostsThroughThePoolsShutdown(t *testing.T) {
	t.Setenv("DATA_DIR", t.TempDir())
	sock := useSocket(t)
	var stopping atomic.Bool
	read, called, release := make(chan struct{}), make(chan struct{}), make(chan struct{})
	var readOnce, once sync.Once
	out, stop := startControlPlane(t)
	connectHost(t, sock, out, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if stopping.Load() {
			once.Do(func() { close(called) })
			<-release
		} else {
			readOnce.Do(func() { close(read) })
		}
		http.Error(w, "test: no host API", http.StatusServiceUnavailable)
	}))
	// The link's "connected" line comes before the pool takes the host up, so
	// a stop before the pool's first read of it would find no host to drain.
	select {
	case <-read:
	case <-time.After(10 * time.Second):
		t.Fatalf("the pool never read the connected host; log:\n%s", out.String())
	}
	// Every read from here on is the stopping pool's, the last pass included.
	stopping.Store(true)
	code := make(chan int, 1)
	go func() { code <- stop() }()
	select {
	case <-called:
	case <-time.After(10 * time.Second):
		t.Fatalf("the pool's shutdown called no host; log:\n%s", out.String())
	}
	select {
	case c := <-code:
		t.Errorf("serveControlPlane = %d while the pool's shutdown still read its host", c)
	case <-time.After(300 * time.Millisecond):
	}
	close(release)
	if c := <-code; c != 0 {
		t.Fatalf("serveControlPlane = %d, want 0; log:\n%s", c, out.String())
	}
}

// failingListener fails its Accept once fail is closed.
type failingListener struct {
	net.Listener
	fail chan struct{}
}

func (l *failingListener) Accept() (net.Conn, error) {
	accepted := make(chan struct{})
	defer close(accepted)
	go func() {
		select {
		case <-l.fail:
			_ = l.Close()
		case <-accepted:
		}
	}()
	return l.Listener.Accept()
}

// A listener that stops on a failure stops the control plane with exit 1,
// so the restart policy restarts it.
func TestControlPlaneStopsWhenAListenerFails(t *testing.T) {
	t.Run("hosts", func(t *testing.T) {
		t.Setenv("DATA_DIR", t.TempDir())
		useSocket(t)
		fail := make(chan struct{})
		old := listenHosts
		listenHosts = func(path string) (net.Listener, error) {
			ln, err := old(path)
			return &failingListener{Listener: ln, fail: fail}, err
		}
		t.Cleanup(func() { listenHosts = old })
		out, stop := startControlPlane(t)
		close(fail)
		waitFor(t, "the hosts listener's failure", out, "msg=app.run.failed stage=hosts_listener")
		if c := stop(); c != 1 {
			t.Errorf("serveControlPlane = %d, want 1; log:\n%s", c, out.String())
		}
	})
	t.Run("ops", func(t *testing.T) {
		t.Setenv("DATA_DIR", t.TempDir())
		useSocket(t)
		fail := make(chan struct{})
		old := runOps
		runOps = func(ctx context.Context, ops *httpserver.Ops, served ...httpserver.Served) error {
			ctx, cancel := context.WithCancel(ctx)
			defer cancel()
			go func() {
				<-fail
				cancel()
			}()
			_ = old(ctx, ops, served...)
			return errors.New("test: the ops listener failed")
		}
		t.Cleanup(func() { runOps = old })
		t.Setenv("OPS_LISTEN_ADDR", "127.0.0.1:0")
		ctx, cancel := context.WithCancel(t.Context())
		defer cancel()
		out := &syncBuffer{}
		code := make(chan int, 1)
		go func() { code <- serveControlPlane(ctx, out) }()
		waitFor(t, "the control plane to start", out, "controlplane.service.ready")
		close(fail)
		select {
		case c := <-code:
			if c != 1 || !strings.Contains(out.String(), "test: the ops listener failed") {
				t.Errorf("serveControlPlane = %d, want 1 naming the failure; log:\n%s", c, out.String())
			}
		case <-time.After(10 * time.Second):
			t.Fatalf("the control plane kept running with its ops listener stopped; log:\n%s", out.String())
		}
	})
}

// The jobs run on without the socket for the commands on the server, as they do when it does
// not open.
func TestControlPlaneRunsOnWithoutItsAdminSocket(t *testing.T) {
	t.Setenv("DATA_DIR", t.TempDir())
	useSocket(t)
	fail := make(chan struct{})
	old := listenAdmin
	listenAdmin = func(c ownersock.Config) (net.Listener, error) {
		ln, err := old(c)
		return &failingListener{Listener: ln, fail: fail}, err
	}
	t.Cleanup(func() { listenAdmin = old })
	out, stop := startControlPlane(t)
	awaitHealthy(t, out)
	close(fail)
	waitFor(t, "the socket's failure", out, "msg=lifecycle.part.ended stage=admin_socket")
	awaitHealthy(t, out)
	if c := stop(); c != 0 {
		t.Errorf("serveControlPlane = %d, want 0; log:\n%s", c, out.String())
	}
}

func TestControlPlaneRefusesItsOpsSettings(t *testing.T) {
	for _, tc := range []struct{ name, key, value, want string }{
		{"anOpsAddressThatCannotBind", "OPS_LISTEN_ADDR", "127.0.0.1:99999", "OPS_LISTEN_ADDR"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			dir := t.TempDir()
			t.Setenv("DATA_DIR", dir)
			t.Setenv("OPS_LISTEN_ADDR", "127.0.0.1:0")
			t.Setenv(tc.key, tc.value)
			useSocket(t)
			var out bytes.Buffer
			if code := serveControlPlane(t.Context(), &out); code != 1 || !strings.Contains(out.String(), tc.want) {
				t.Errorf("serveControlPlane = %d, want 1 naming %s; log:\n%s", code, tc.want, out.String())
			}
			if _, err := os.Stat(filepath.Join(dir, store.Folder)); !errors.Is(err, os.ErrNotExist) {
				t.Errorf("the refused start made the store: %v", err)
			}
		})
	}
}

func TestControlPlaneUsage(t *testing.T) {
	var out bytes.Buffer
	if code := run([]string{"control-plane", "now"}, &out); code != 2 || !strings.Contains(out.String(), controlPlaneUsage) {
		t.Errorf("run(control-plane now) = %d, %q, want 2 and the usage line", code, out.String())
	}
}
