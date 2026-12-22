package main

import (
	"bytes"
	"context"
	"errors"
	"io"
	"log/slog"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/cplieger/bolttable/v2"
	"github.com/cplieger/go/httpserver/v3"
	"github.com/cplieger/go/masked/maskedtest"
	"github.com/cplieger/manade/internal/hostlink"
	"github.com/cplieger/manade/internal/store"
)

// syncBuffer is a log the test reads while the control plane writes it,
// with the addresses its listeners bound, which the log never names.
type syncBuffer struct {
	buf        bytes.Buffer
	ops, hosts string
	mu         sync.Mutex
}

func (b *syncBuffer) Write(p []byte) (int, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.Write(p)
}

func (b *syncBuffer) String() string {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.String()
}

// useSocket points the control plane's hosts and admin sockets at fresh
// paths and its TLS host listener at a free loopback port.
func useSocket(t *testing.T) string {
	t.Helper()
	t.Setenv("HOSTS_LISTEN_ADDR", "127.0.0.1:0")
	useAdminSocket(t)
	old := hostsSocket
	hostsSocket = filepath.Join(t.TempDir(), "hosts.sock")
	t.Cleanup(func() { hostsSocket = old })
	return hostsSocket
}

// recordListeners has the control plane hand out the addresses its ops and
// TLS host listeners bound.
func recordListeners(t *testing.T, out *syncBuffer) {
	t.Helper()
	old := listening
	listening = func(ops, hosts net.Addr) {
		out.mu.Lock()
		defer out.mu.Unlock()
		out.ops = ops.String()
		if hosts != nil {
			out.hosts = hosts.String()
		}
	}
	t.Cleanup(func() { listening = old })
}

// listeners answers the addresses the listeners bound, empty before they
// bind and for a listener the start opened none for.
func (b *syncBuffer) listeners() (ops, hosts string) {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.ops, b.hosts
}

// namesNoConfiguredValue fails the test when the log names the data
// directory, a listener address as configured or an address a listener
// bound: no log names a value the operator configured.
func namesNoConfiguredValue(t *testing.T, out *syncBuffer) {
	t.Helper()
	log := out.String()
	ops, hosts := out.listeners()
	for _, v := range []string{filepath.Clean(os.Getenv("DATA_DIR")), os.Getenv("OPS_LISTEN_ADDR"), os.Getenv("HOSTS_LISTEN_ADDR"), ops, hosts} {
		if v != "" && v != "." && v != string(filepath.Separator) && strings.Contains(log, v) {
			t.Errorf("the log names the configured value %q:\n%s", v, log)
		}
	}
}

// startControlPlane runs the control plane, its ops listener on a free
// loopback port, until the test ends, waiting for its running line, which
// names no configured value; stop ends it, checks its shutdown lines name
// none either, and answers its exit code.
func startControlPlane(t *testing.T) (out *syncBuffer, stop func() int) {
	t.Helper()
	t.Setenv("OPS_LISTEN_ADDR", "127.0.0.1:0")
	ctx, cancel := context.WithCancel(t.Context())
	out = &syncBuffer{}
	recordListeners(t, out)
	code := make(chan int, 1)
	go func() { code <- serveControlPlane(ctx, out) }()
	t.Cleanup(cancel)
	waitFor(t, "the control plane to start", out, "The control plane is running")
	namesNoConfiguredValue(t, out)
	return out, func() int {
		cancel()
		c := <-code
		namesNoConfiguredValue(t, out)
		return c
	}
}

// opsURL answers the ops listener's URL for path.
func opsURL(t *testing.T, out *syncBuffer, path string) string {
	t.Helper()
	ops, _ := out.listeners()
	if ops == "" {
		t.Fatalf("the ops listener bound no address; log:\n%s", out.String())
	}
	return "http://" + ops + path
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
	path := filepath.Join(dir, store.File)
	t.Setenv("DATA_DIR", dir)
	sock := useSocket(t)
	out, stop := startControlPlane(t)
	if _, err := openStoreAt(path); !errors.Is(err, bolttable.ErrLocked) {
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
	s, err := openStoreAt(path)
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
	waitFor(t, "the host's connection", out, `msg="A host connected" host=default`)
	if st := up.State(); !st.Connected() {
		t.Errorf("the host's state = %+v, want connected", st)
	}
	cancel()
	<-done
	if c := stop(); c != 0 {
		t.Fatalf("serveControlPlane = %d, want 0; log:\n%s", c, out.String())
	}
}

func TestControlPlaneRefusesToStart(t *testing.T) {
	held := t.TempDir()
	s, err := openStoreAt(filepath.Join(held, store.File))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = s.Close() })
	for _, tc := range []struct{ name, dataDir, logs string }{
		{"relative DATA_DIR", "data", "DATA_DIR"},
		{"store held by another process", held, "could not take its store's lock"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Setenv("DATA_DIR", tc.dataDir)
			t.Setenv("OPS_LISTEN_ADDR", "127.0.0.1:0")
			useSocket(t)
			var out syncBuffer
			recordListeners(t, &out)
			if code := serveControlPlane(t.Context(), &out); code != 1 || !strings.Contains(out.String(), tc.logs) {
				t.Errorf("serveControlPlane = %d, want 1 naming %q; log:\n%s", code, tc.logs, out.String())
			}
			namesNoConfiguredValue(t, &out)
		})
	}
	t.Run("an ops address that cannot be bound", func(t *testing.T) {
		held, err := net.Listen("tcp", "127.0.0.1:0")
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = held.Close() })
		t.Setenv("DATA_DIR", t.TempDir())
		t.Setenv("OPS_LISTEN_ADDR", held.Addr().String())
		useSocket(t)
		var out syncBuffer
		recordListeners(t, &out)
		if code := serveControlPlane(t.Context(), &out); code != 1 || !strings.Contains(out.String(), "could not open its ops listener") {
			t.Errorf("serveControlPlane = %d, want 1 naming the ops listener; log:\n%s", code, out.String())
		}
		if strings.Contains(out.String(), held.Addr().String()) {
			t.Errorf("the log names the configured OPS_LISTEN_ADDR:\n%s", out.String())
		}
		namesNoConfiguredValue(t, &out)
	})
	t.Run("a hosts socket that cannot be bound", func(t *testing.T) {
		dir := t.TempDir()
		t.Setenv("DATA_DIR", dir)
		t.Setenv("OPS_LISTEN_ADDR", "127.0.0.1:0")
		useSocket(t)
		file := filepath.Join(t.TempDir(), "file")
		if err := os.WriteFile(file, nil, 0o600); err != nil {
			t.Fatal(err)
		}
		hostsSocket = filepath.Join(file, "hosts.sock")
		var out bytes.Buffer
		if code := serveControlPlane(t.Context(), &out); code != 1 || !strings.Contains(out.String(), "could not listen for its hosts") {
			t.Errorf("serveControlPlane = %d, want 1 naming the socket; log:\n%s", code, out.String())
		}
		st, err := openStoreAt(filepath.Join(dir, store.File))
		if err != nil {
			t.Fatalf("the store stayed held after the refused start: %v", err)
		}
		if err := st.Close(); err != nil {
			t.Fatal(err)
		}
	})
	t.Run("an admin socket in a directory others can open", func(t *testing.T) {
		dir := t.TempDir()
		t.Setenv("DATA_DIR", dir)
		t.Setenv("OPS_LISTEN_ADDR", "127.0.0.1:0")
		useSocket(t)
		open := filepath.Join(t.TempDir(), "admin")
		if err := os.Mkdir(open, 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.Chmod(open, 0o707); err != nil {
			t.Fatal(err)
		}
		adminSocket = filepath.Join(open, "admin.sock")
		var out bytes.Buffer
		if code := serveControlPlane(t.Context(), &out); code != 1 || !strings.Contains(out.String(), "could not open its admin socket") {
			t.Errorf("serveControlPlane = %d, want 1 naming the admin socket; log:\n%s", code, out.String())
		}
		st, err := openStoreAt(filepath.Join(dir, store.File))
		if err != nil {
			t.Fatalf("the store stayed held after the refused start: %v", err)
		}
		if err := st.Close(); err != nil {
			t.Fatal(err)
		}
	})
}

// No start's log shows the environment's credential or the proxy's
// password, a served one or a refused one.
func TestControlPlaneLogsNoCredential(t *testing.T) {
	const token, password = "test-pat-for-the-leak-check", "proxy-pass-for-the-leak-check"
	setCredential := func(t *testing.T) {
		t.Setenv("DATA_DIR", t.TempDir())
		t.Setenv("GITHUB_TOKEN", token)
		t.Setenv("GITHUB_PROXY", "http://ci:"+password+"@proxy.lan:3128")
		useSocket(t)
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
		setCredential(t)
		out, stop := startControlPlane(t)
		awaitHealthy(t, out)
		if c := stop(); c != 0 {
			t.Fatalf("serveControlPlane = %d, want 0; log:\n%s", c, out.String())
		}
		if !strings.Contains(out.String(), "github=true") {
			t.Fatalf("the running line names no GitHub client; log:\n%s", out.String())
		}
		leaks(t, out.String())
	})
	t.Run("refused", func(t *testing.T) {
		setCredential(t)
		t.Setenv("GITHUB_APP_CLIENT_ID", "Iv1.test")
		t.Setenv("OPS_LISTEN_ADDR", "127.0.0.1:0")
		var out bytes.Buffer
		if code := serveControlPlane(t.Context(), &out); code != 1 {
			t.Fatalf("serveControlPlane = %d, want 1; log:\n%s", code, out.String())
		}
		leaks(t, out.String())
	})
}

// With ALLOWED_HOSTS empty the ops listener still refuses a rebinding name
// and admits an IP literal another machine would send.
func TestControlPlaneOpsHostCheckWithNoAllowedHosts(t *testing.T) {
	t.Setenv("DATA_DIR", t.TempDir())
	t.Setenv("ALLOWED_HOSTS", "")
	useSocket(t)
	out, stop := startControlPlane(t)
	awaitHealthy(t, out)
	if code, body := opsGet(t, out, http.MethodGet, "/metrics", "attacker.example"); code != http.StatusForbidden || !strings.Contains(body, "host_not_allowed") {
		t.Errorf("Host attacker.example = %d %s, want 403 host_not_allowed", code, body)
	}
	if code, body := opsGet(t, out, http.MethodGet, "/healthz", "192.168.1.77:7465"); code != http.StatusOK {
		t.Errorf("Host 192.168.1.77:7465 = %d %s, want 200", code, body)
	}
	if c := stop(); c != 0 {
		t.Fatalf("serveControlPlane = %d, want 0; log:\n%s", c, out.String())
	}
}

// An ALLOWED_HOSTS entry no Host can match is dropped and the control plane
// starts: the ops listener answers the other entries and refuses the
// dropped one's host.
func TestControlPlaneDropsAnUnusableAllowedHost(t *testing.T) {
	t.Setenv("DATA_DIR", t.TempDir())
	t.Setenv("ALLOWED_HOSTS", "http://dropped.lan,scrape.lan")
	useSocket(t)
	out, stop := startControlPlane(t)
	awaitHealthy(t, out)
	if code, body := opsGet(t, out, http.MethodGet, "/healthz", "scrape.lan"); code != http.StatusOK {
		t.Errorf("Host scrape.lan = %d %s, want 200", code, body)
	}
	if code, body := opsGet(t, out, http.MethodGet, "/healthz", "dropped.lan"); code != http.StatusForbidden || !strings.Contains(body, "host_not_allowed") {
		t.Errorf("Host dropped.lan = %d %s, want 403 host_not_allowed", code, body)
	}
	if !strings.Contains(out.String(), "positions=[0]") {
		t.Errorf("the log names no dropped position 0:\n%s", out.String())
	}
	if c := stop(); c != 0 {
		t.Fatalf("serveControlPlane = %d, want 0; log:\n%s", c, out.String())
	}
}

// The ops listener answers /healthz, /readyz and /metrics alone, with no
// sign-in, to the machine itself, an IP literal and an ALLOWED_HOSTS name,
// and refuses a page that rebinds a name of its own to the address.
// /readyz answers 200 once the host listeners accept.
func TestControlPlaneOpsListener(t *testing.T) {
	t.Setenv("DATA_DIR", t.TempDir())
	t.Setenv("ALLOWED_HOSTS", "scrape.lan")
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
		{"anAllowedName", http.MethodGet, "/healthz", "scrape.lan:7465", "", http.StatusOK},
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
	waitFor(t, "the host's connection", out, `msg="A host connected" host=default`)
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
		waitFor(t, "the hosts listener's failure", out, "The control plane's hosts listener stopped on a failure")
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
		recordListeners(t, out)
		code := make(chan int, 1)
		go func() { code <- serveControlPlane(ctx, out) }()
		waitFor(t, "the control plane to start", out, "The control plane is running")
		close(fail)
		select {
		case c := <-code:
			if c != 1 || !strings.Contains(out.String(), "test: the ops listener failed") {
				t.Errorf("serveControlPlane = %d, want 1 naming the failure; log:\n%s", c, out.String())
			}
			namesNoConfiguredValue(t, out)
		case <-time.After(10 * time.Second):
			t.Fatalf("the control plane kept running with its ops listener stopped; log:\n%s", out.String())
		}
	})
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
			if _, err := os.Stat(filepath.Join(dir, store.File)); !errors.Is(err, os.ErrNotExist) {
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
