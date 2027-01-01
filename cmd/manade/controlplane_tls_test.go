package main

import (
	"bytes"
	"context"
	"crypto/tls"
	"crypto/x509"
	"errors"
	"log/slog"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/cplieger/go/core/sealed"
	"github.com/cplieger/go/httpserver/v3"
	"github.com/cplieger/manade/internal/hostlink"
	"github.com/cplieger/manade/internal/store"
)

var hostsListenRe = regexp.MustCompile(`msg=controlplane.service.ready .*\bhosts_listen=(\S+)`)

// hostsAddr answers the TLS host listener's address the running line
// names, false when it names none.
func hostsAddr(t *testing.T, out *syncBuffer) (string, bool) {
	t.Helper()
	m := hostsListenRe.FindStringSubmatch(out.String())
	if m == nil {
		return "", false
	}
	return m[1], true
}

// controlPlaneChain completes a TLS handshake with the host listener at
// addr and answers the chain it presented, the control plane's certificate
// first, checked against the CA that follows it.
func controlPlaneChain(t *testing.T, addr string) []*x509.Certificate {
	t.Helper()
	conn, err := tls.DialWithDialer(&net.Dialer{Timeout: 5 * time.Second}, "tcp", addr, &tls.Config{
		MinVersion: tls.VersionTLS12,
		// A joining host trusts the CA its token's key hash names; the test
		// has no token, so it checks the chain against its own CA below.
		InsecureSkipVerify: true,
	})
	if err != nil {
		t.Fatalf("the TLS handshake with %s: %v", addr, err)
	}
	defer conn.Close()
	chain := conn.ConnectionState().PeerCertificates
	if len(chain) != 2 {
		t.Fatalf("the host listener presented %d certificates, want its own and the pool CA", len(chain))
	}
	roots := x509.NewCertPool()
	roots.AddCert(chain[1])
	if _, err := chain[0].Verify(x509.VerifyOptions{Roots: roots, DNSName: hostlink.ControlPlaneName, KeyUsages: []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth}}); err != nil {
		t.Errorf("the control plane's certificate does not verify against the pool CA for %s: %v", hostlink.ControlPlaneName, err)
	}
	if !chain[1].IsCA {
		t.Error("the certificate after the control plane's is not a CA")
	}
	return chain
}

// enrolStatus answers the status of an empty /enrol request over TLS.
func enrolStatus(t *testing.T, addr string) int {
	t.Helper()
	c := &http.Client{Timeout: 5 * time.Second, Transport: &http.Transport{
		TLSClientConfig: &tls.Config{MinVersion: tls.VersionTLS12, InsecureSkipVerify: true},
	}}
	req, err := http.NewRequestWithContext(t.Context(), http.MethodPost, "https://"+addr+hostlink.EnrolPath, strings.NewReader("{}"))
	if err != nil {
		t.Fatal(err)
	}
	resp, err := c.Do(req)
	if err != nil {
		t.Fatalf("POST %s: %v", hostlink.EnrolPath, err)
	}
	_ = resp.Body.Close()
	return resp.StatusCode
}

// A first start creates the key file and the pool CA and serves hosts on
// other machines over TLS, /enrol included; a restart opens the same key
// file and serves the same CA.
func TestControlPlaneServesItsHostsOverTLS(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("DATA_DIR", dir)
	useSocket(t)
	out, stop := startControlPlane(t)
	addr, ok := hostsAddr(t, out)
	if !ok {
		t.Fatalf("the running line names no TLS host listener; log:\n%s", out.String())
	}
	first := controlPlaneChain(t, addr)
	if code := enrolStatus(t, addr); code != http.StatusBadRequest {
		t.Errorf("an /enrol with no token = %d, want 400", code)
	}
	if c := stop(); c != 0 {
		t.Fatalf("serveControlPlane = %d, want 0; log:\n%s", c, out.String())
	}
	key := filepath.Join(dir, "keys", "manade.key")
	if fi, err := os.Lstat(key); err != nil || !fi.Mode().IsRegular() || fi.Mode().Perm() != 0o600 {
		t.Fatalf("the key file %s = %v, %v; want a regular file of mode 0600", key, fi, err)
	}
	keyBytes, err := os.ReadFile(key)
	if err != nil {
		t.Fatal(err)
	}
	out, stop = startControlPlane(t)
	addr, _ = hostsAddr(t, out)
	if again := controlPlaneChain(t, addr); !bytes.Equal(again[1].Raw, first[1].Raw) {
		t.Error("the restart serves another pool CA")
	}
	if c := stop(); c != 0 {
		t.Fatalf("serveControlPlane = %d, want 0; log:\n%s", c, out.String())
	}
	if after, err := os.ReadFile(key); err != nil || !bytes.Equal(after, keyBytes) {
		t.Errorf("the restart changed the key file: %v", err)
	}
}

// KEY_PATH names the key file wherever it is.
func TestControlPlaneCreatesItsKeyFileAtKeyPath(t *testing.T) {
	t.Setenv("DATA_DIR", t.TempDir())
	key := filepath.Join(t.TempDir(), "keys", "manade.key")
	t.Setenv("KEY_PATH", key)
	useSocket(t)
	out, stop := startControlPlane(t)
	if c := stop(); c != 0 {
		t.Fatalf("serveControlPlane = %d, want 0; log:\n%s", c, out.String())
	}
	if fi, err := os.Lstat(key); err != nil || fi.Mode().Perm() != 0o600 {
		t.Errorf("the key file at KEY_PATH = %v, %v; want mode 0600", fi, err)
	}
}

// Without the key that sealed the pool CA's key (the key file deleted or
// replaced by another key) the control plane binds the TLS host listener,
// holds its accept loop and names KEY_PATH in its log, and
// the key file and the pool CA's sealed row stay.
func TestControlPlaneHoldsItsTLSListenerWithoutItsKey(t *testing.T) {
	other := filepath.Join(t.TempDir(), "keys", "manade.key")
	kf, err := sealed.OpenKeyFile(t.Context(), other)
	if err != nil {
		t.Fatal(err)
	}
	if err := errors.Join(kf.Create(t.Context()), kf.Close()); err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		name, logs string
		lose       func(t *testing.T, key string)
	}{
		{"deleted", "no key file", func(t *testing.T, key string) {
			if err := os.Remove(key); err != nil {
				t.Fatal(err)
			}
		}},
		{"anotherKey", "another installation", func(t *testing.T, key string) {
			b, err := os.ReadFile(other)
			if err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(key, b, 0o600); err != nil {
				t.Fatal(err)
			}
		}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			dir := t.TempDir()
			t.Setenv("DATA_DIR", dir)
			useSocket(t)
			out, stop := startControlPlane(t)
			if c := stop(); c != 0 {
				t.Fatalf("serveControlPlane = %d, want 0; log:\n%s", c, out.String())
			}
			key := filepath.Join(dir, "keys", "manade.key")
			tc.lose(t, key)
			before, _ := os.ReadFile(key)
			out, stop = startControlPlane(t)
			for _, text := range []string{"KEY_PATH", tc.logs, "holds its accept loop"} {
				if !strings.Contains(out.String(), text) {
					t.Errorf("the log does not name %q:\n%s", text, out.String())
				}
			}
			for line := range strings.Lines(out.String()) {
				if strings.Contains(line, dir) && !strings.Contains(line, "facts.path="+key) { // a condition names its file
					t.Errorf("the log names the data directory's path: %s", line)
				}
			}
			addr, ok := hostsAddr(t, out)
			if !ok {
				t.Fatalf("the running line names no TLS host listener; log:\n%s", out.String())
			}
			conn, err := tls.DialWithDialer(&net.Dialer{Timeout: time.Second, Deadline: time.Now().Add(time.Second)}, "tcp", addr,
				&tls.Config{MinVersion: tls.VersionTLS12, InsecureSkipVerify: true})
			if err == nil {
				_ = conn.Close()
				t.Error("the TLS host listener completed a handshake with no CA key open")
			}
			if c := stop(); c != 0 {
				t.Fatalf("serveControlPlane = %d, want 0; log:\n%s", c, out.String())
			}
			if after, _ := os.ReadFile(key); !bytes.Equal(after, before) {
				t.Error("the start replaced the key file")
			}
			st, err := openStoreAt(dir)
			if err != nil {
				t.Fatal(err)
			}
			defer st.Close()
			if key, err := st.CheckKey(t.Context(), &sealed.Sealer{}); err != nil || key.Sealed == 0 {
				t.Errorf("what is sealed after the held start: %+v, %v; want it kept", key, err)
			}
		})
	}
}

// A key file others can read is used, with sealed's reach warning: the TLS
// host listener serves under the pool CA it opened before.
func TestControlPlaneUsesAKeyFileOthersCanRead(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("DATA_DIR", dir)
	key := filepath.Join(dir, "keys", "canary-key")
	t.Setenv("KEY_PATH", key)
	useSocket(t)
	out, stop := startControlPlane(t)
	awaitHealthy(t, out)
	addr, ok := hostsAddr(t, out)
	if !ok {
		t.Fatalf("the running line names no TLS host listener; log:\n%s", out.String())
	}
	ca := controlPlaneChain(t, addr)[1]
	if c := stop(); c != 0 {
		t.Fatalf("serveControlPlane = %d, want 0; log:\n%s", c, out.String())
	}
	if lines := reachLines(out.String()); len(lines) != 0 {
		t.Fatalf("the key file the control plane made warns of its reach before any change: %q", lines)
	}
	if err := os.Chmod(key, 0o644); err != nil {
		t.Fatal(err)
	}
	if fi, err := os.Lstat(key); err != nil || fi.Mode().Perm() != 0o644 {
		t.Fatalf("the key file after the chmod = %v, %v; want mode 0644", fi, err)
	}
	out, stop = startControlPlane(t)
	awaitHealthy(t, out)
	logged := out.String()
	lines := reachLines(logged)
	if len(lines) != 1 || !strings.Contains(lines[0], "level=WARN") || !strings.Contains(lines[0], " file=key_file") ||
		!strings.Contains(lines[0], `reach="file reachable by `) || (!strings.Contains(lines[0], "other bits") && !strings.Contains(lines[0], "everyone")) {
		t.Errorf("the reach warnings = %q, want one for the key file naming others' reach", lines)
	}
	if strings.Contains(logged, "holds its accept loop") {
		t.Errorf("the control plane holds the TLS listener for a key file others can read:\n%s", logged)
	}
	if strings.Contains(logged, dir) || strings.Contains(logged, "canary-key") {
		t.Errorf("the log names the key file's path:\n%s", logged)
	}
	if addr, ok = hostsAddr(t, out); !ok {
		t.Fatalf("the running line names no TLS host listener; log:\n%s", logged)
	}
	if got := controlPlaneChain(t, addr)[1]; !bytes.Equal(got.Raw, ca.Raw) {
		t.Error("the TLS host listener serves under another CA than the one it opened before")
	}
	if c := stop(); c != 0 {
		t.Fatalf("serveControlPlane = %d, want 0; log:\n%s", c, out.String())
	}
}

// reachLines answers the sealed.file.reachable lines of a log.
func reachLines(logged string) []string {
	var lines []string
	for l := range strings.Lines(logged) {
		if strings.Contains(l, " msg=sealed.file.reachable ") {
			lines = append(lines, strings.TrimSuffix(l, "\n"))
		}
	}
	return lines
}

// HOSTS_LISTEN_ADDR set empty opens no TLS listener.
func TestControlPlaneOpensNoTLSListenerWhenItsAddressIsEmpty(t *testing.T) {
	t.Setenv("DATA_DIR", t.TempDir())
	useSocket(t)
	t.Setenv("HOSTS_LISTEN_ADDR", "")
	out, stop := startControlPlane(t)
	awaitHealthy(t, out)
	if addr, ok := hostsAddr(t, out); ok {
		t.Errorf("the running line names a TLS host listener at %s with HOSTS_LISTEN_ADDR empty", addr)
	}
	if c := stop(); c != 0 {
		t.Fatalf("serveControlPlane = %d, want 0; log:\n%s", c, out.String())
	}
}

// A TLS host listener that cannot bind refuses start before the store is
// made.
func TestControlPlaneRefusesAHostsListenerThatCannotBind(t *testing.T) {
	for name, addr := range map[string]string{
		// 192.0.2.1 is TEST-NET-1 (RFC 5737), no address of this machine.
		"anotherMachinesAddress": "192.0.2.1:7464",
		"aPortOutOfRange":        "127.0.0.1:99999",
		"anUnknownService":       "127.0.0.1:no-such-service",
	} {
		t.Run(name, func(t *testing.T) {
			dir := t.TempDir()
			t.Setenv("DATA_DIR", dir)
			t.Setenv("OPS_LISTEN_ADDR", "127.0.0.1:0")
			useSocket(t)
			t.Setenv("HOSTS_LISTEN_ADDR", addr)
			var out bytes.Buffer
			if code := serveControlPlane(t.Context(), &out); code != 1 || !strings.Contains(out.String(), "HOSTS_LISTEN_ADDR") {
				t.Errorf("serveControlPlane = %d, want 1 naming HOSTS_LISTEN_ADDR; log:\n%s", code, out.String())
			}
			if _, err := os.Stat(filepath.Join(dir, store.Folder)); !errors.Is(err, os.ErrNotExist) {
				t.Errorf("the refused start made the store: %v", err)
			}
		})
	}
}

// A socket host is refused a name a host enrolled on another machine holds.
func TestControlPlaneRefusesASocketHostAnEnrolledName(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("DATA_DIR", dir)
	st, err := openStoreAt(dir)
	if err != nil {
		t.Fatal(err)
	}
	err = st.UpdateEnrol(t.Context(), func(tx *store.EnrolTx) error {
		return tx.PutPin(&store.Pin{EnrolledAt: time.Now(), LastPresented: time.Now().Add(time.Hour), Name: "nas", Key: bytes.Repeat([]byte{1}, 32)})
	})
	if err = errors.Join(err, st.Close()); err != nil {
		t.Fatal(err)
	}
	sock := useSocket(t)
	out, stop := startControlPlane(t)
	ctx, cancel := context.WithCancel(t.Context())
	up := hostlink.NewUplink(&hostlink.UplinkOptions{
		Targets: hostlink.One(sock, func(ctx context.Context) (net.Conn, error) {
			var d net.Dialer
			return d.DialContext(ctx, "unix", sock)
		}),
		Hello:   func() hostlink.Hello { return hostlink.Hello{Name: "nas", Build: "test", Instance: "i1"} },
		Handler: http.NotFoundHandler(),
		Log:     slog.New(slog.DiscardHandler),
	})
	done := make(chan struct{})
	go func() {
		up.Run(ctx)
		close(done)
	}()
	var refused *hostlink.RefusedError
	for deadline := time.Now().Add(10 * time.Second); !errors.As(up.State().Err, &refused); time.Sleep(20 * time.Millisecond) {
		if time.Now().After(deadline) {
			t.Fatalf("the socket host was not refused: %+v; log:\n%s", up.State(), out.String())
		}
	}
	if refused.Status != http.StatusConflict || refused.Code != "host_name_in_use" {
		t.Errorf("the refusal = %d %s, want 409 host_name_in_use", refused.Status, refused.Code)
	}
	cancel()
	<-done
	if c := stop(); c != 0 {
		t.Fatalf("serveControlPlane = %d, want 0; log:\n%s", c, out.String())
	}
}

// A TLS host listener whose accept loop fails stops the control plane with
// exit 1, as the socket's does.
func TestControlPlaneStopsWhenItsTLSListenerFails(t *testing.T) {
	t.Setenv("DATA_DIR", t.TempDir())
	useSocket(t)
	fail := make(chan struct{})
	old := listenTLS
	listenTLS = func(ctx context.Context, s httpserver.ListenSetting) (net.Listener, error) {
		ln, err := old(ctx, s)
		return &failingListener{Listener: ln, fail: fail}, err
	}
	t.Cleanup(func() { listenTLS = old })
	out, stop := startControlPlane(t)
	awaitHealthy(t, out)
	close(fail)
	waitFor(t, "the TLS host listener's failure", out, "msg=controlplane.service.failed stage=hosts_tls_listener")
	if c := stop(); c != 1 {
		t.Errorf("serveControlPlane = %d, want 1; log:\n%s", c, out.String())
	}
	if !slices.Contains(strings.Fields(out.String()), "level=ERROR") {
		t.Errorf("the failure was not logged as an error:\n%s", out.String())
	}
}
