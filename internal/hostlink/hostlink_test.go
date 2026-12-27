package hostlink

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"maps"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"syscall"
	"testing"
	"time"

	"github.com/cplieger/go/httpwire"
	"github.com/cplieger/manade/internal/hostapi"
)

// answer is the control plane's answer to one upgrade request.
type answer struct {
	header http.Header
	body   []byte
	status int
}

// versionBody is the 426's body, which a host of another wire version
// reads by its own shape.
type versionBody struct {
	Code        string `json:"code"`
	Message     string `json:"message"`
	Remediation string `json:"remediation"`
	Want        string `json:"want"`
	Got         string `json:"got"`
}

func (a *answer) version(t *testing.T) versionBody {
	t.Helper()
	var v versionBody
	if err := json.Unmarshal(a.body, &v); err != nil {
		t.Fatalf("426 body %q: %v", a.body, err)
	}
	return v
}

// envelope decodes the answer as httpwire's error envelope, failing on a
// body that is not one or carries no remediation or request ID.
func (a *answer) envelope(t *testing.T) httpwire.Envelope {
	t.Helper()
	env, err := httpwire.DecodeEnvelope(a.body)
	if err != nil {
		t.Fatalf("answer %d %q is not the envelope: %v", a.status, a.body, err)
	}
	if env.Remediation == "" || env.RequestID == "" || a.header.Get("Content-Type") != "application/json" {
		t.Errorf("answer %d %q (Content-Type %q) lacks a remediation or a request ID", a.status, a.body, a.header.Get("Content-Type"))
	}
	return env
}

// upgradeAnswer sends one /connect request with headers to the rig.
func upgradeAnswer(t *testing.T, r *rig, headers map[string]string) answer {
	t.Helper()
	return upgradeOver(t, r.dial, headers)
}

// upgradeOver sends one /connect request with headers on a connection dial
// opens.
func upgradeOver(t *testing.T, dial func(context.Context) (net.Conn, error), headers map[string]string) answer {
	t.Helper()
	conn, err := dial(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = conn.Close() })
	req, err := http.NewRequestWithContext(t.Context(), http.MethodPost, "http://manade/connect", http.NoBody)
	if err != nil {
		t.Fatal(err)
	}
	for k, v := range headers {
		req.Header.Set(k, v)
	}
	if err := req.Write(conn); err != nil {
		t.Fatal(err)
	}
	resp, err := http.ReadResponse(bufio.NewReader(conn), req)
	if err != nil {
		t.Fatal(err)
	}
	var body []byte
	if resp.StatusCode != http.StatusSwitchingProtocols {
		body, _ = io.ReadAll(resp.Body)
	}
	_ = resp.Body.Close()
	return answer{header: resp.Header, body: body, status: resp.StatusCode}
}

// requestAnswer sends one request other than the upgrade to the rig.
func requestAnswer(t *testing.T, dial func(context.Context) (net.Conn, error), method, target string) answer {
	t.Helper()
	conn, err := dial(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = conn.Close() })
	req, err := http.NewRequestWithContext(t.Context(), method, "http://manade"+target, http.NoBody)
	if err != nil {
		t.Fatal(err)
	}
	if err := req.Write(conn); err != nil {
		t.Fatal(err)
	}
	resp, err := http.ReadResponse(bufio.NewReader(conn), req)
	if err != nil {
		t.Fatal(err)
	}
	body, _ := io.ReadAll(resp.Body)
	_ = resp.Body.Close()
	return answer{header: resp.Header, body: body, status: resp.StatusCode}
}

// TestOtherRequestsAnswerTheEnvelope holds the hosts socket's answers to
// anything but an upgrade to httpwire's envelope; the TLS listener's are
// TestTheTLSListenerAnswersTheEnvelope's.
func TestOtherRequestsAnswerTheEnvelope(t *testing.T) {
	r := newRig(t, nil)
	t.Run("405 for another method on /connect", func(t *testing.T) {
		a := requestAnswer(t, r.dial, http.MethodGet, "/connect")
		if env := a.envelope(t); a.status != http.StatusMethodNotAllowed || env.Code != "method_not_allowed" || a.header.Get("Allow") != http.MethodPost {
			t.Errorf("answer = %d %s, Allow %q", a.status, a.body, a.header.Get("Allow"))
		}
	})
	t.Run("404 for another path", func(t *testing.T) {
		for _, target := range []string{"/", "/enrol", "/status"} {
			a := requestAnswer(t, r.dial, http.MethodPost, target)
			if env := a.envelope(t); a.status != http.StatusNotFound || env.Code != "not_found" || env.Message != "nothing is served at this path" {
				t.Errorf("%s: answer = %d %s, want a 404 that echoes no path", target, a.status, a.body)
			}
		}
	})
}

func TestUpgradeAnswers(t *testing.T) {
	r := newRig(t, nil)
	good := map[string]string{"Connection": "Upgrade", "Upgrade": protocol, headerAPI: hostapi.Version.String(), headerName: "nas", headerBuild: "v1", headerInstance: "i1"}
	with := func(k, v string) map[string]string {
		h := maps.Clone(good)
		if v == "" {
			delete(h, k)
		} else {
			h[k] = v
		}
		return h
	}
	t.Run("101 for a host speaking the protocol", func(t *testing.T) {
		a := upgradeAnswer(t, r, good)
		if a.status != http.StatusSwitchingProtocols || a.header.Get("Upgrade") != protocol {
			t.Errorf("answer = %d, Upgrade %q", a.status, a.header.Get("Upgrade"))
		}
		if l := r.link(t, "nas", "i1"); l.Build != "v1" {
			t.Errorf("link = %+v", l.Hello)
		}
	})
	t.Run("426 for no upgrade at all", func(t *testing.T) {
		a := upgradeAnswer(t, r, with("Upgrade", ""))
		if v := a.version(t); a.status != http.StatusUpgradeRequired || v.Code != "host_version_mismatch" || v.Want != protocol || v.Got != "" {
			t.Errorf("answer = %d %s", a.status, a.body)
		}
	})
	t.Run("426 without Connection: upgrade", func(t *testing.T) {
		a := upgradeAnswer(t, r, with("Connection", "keep-alive"))
		if a.status != http.StatusUpgradeRequired {
			t.Errorf("answer = %d", a.status)
		}
	})
	t.Run("400 for a name no host may have", func(t *testing.T) {
		for _, name := range []string{"", "NAS", "../x", "10.0.0.1"} {
			a := upgradeAnswer(t, r, with(headerName, name))
			if env := a.envelope(t); a.status != http.StatusBadRequest || env.Code != "bad_request" {
				t.Errorf("name %q: answer = %d %s", name, a.status, a.body)
			}
		}
		if _, ok := r.srv.Link("NAS"); ok {
			t.Error("a refused name holds a link")
		}
	})
}

// TestPeerTextIsLoggedClean sends a Hello whose fields hold the unsafe runes
// a header can carry; a CR or LF it cannot, since the server refuses one in
// a header value (RFC 9110 §5.5).
func TestPeerTextIsLoggedClean(t *testing.T) {
	var logs syncBuffer
	r := &rig{srv: NewServer(&ServerOptions{Log: slog.New(slog.NewJSONHandler(&logs, &slog.HandlerOptions{Level: slog.LevelDebug}))}), path: filepath.Join(t.TempDir(), "hosts.sock")}
	ln, err := ListenSocket(r.path)
	if err != nil {
		t.Fatal(err)
	}
	r.serve(t, ln)
	const build, instance, section = "v1\u202egnp.exe", "i1\u0085forged", "7\u2028x"
	a := upgradeAnswer(t, r, map[string]string{"Connection": "Upgrade", "Upgrade": protocol, headerAPI: hostapi.Version.String(), headerName: "nas", headerBuild: build, headerInstance: instance, headerSection: section})
	if a.status != http.StatusSwitchingProtocols {
		t.Fatalf("answer = %d %s", a.status, a.body)
	}
	r.link(t, "nas", instance)
	const replacing = "i2\u2029x"
	if a := upgradeAnswer(t, r, map[string]string{"Connection": "Upgrade", "Upgrade": protocol, headerAPI: hostapi.Version.String(), headerName: "nas", headerBuild: build, headerInstance: replacing}); a.status != http.StatusSwitchingProtocols {
		t.Fatalf("replacing answer = %d %s", a.status, a.body)
	}
	_ = r.link(t, "nas", replacing).Close()
	want := map[string]map[string]string{
		"A host connected": {"host": "nas", "build": "v1 gnp.exe", "instance": "i1 forged", "section": "7 x"},
		replacedMsg: {
			"host": "nas", "instance": "i2 x", "replaced_instance": "i1 forged",
		},
		"A host disconnected": {"host": "nas", "instance": "i2 x"},
	}
	deadline := time.Now().Add(5 * time.Second)
	for len(want) > 0 && time.Now().Before(deadline) {
		for line := range strings.Lines(logs.String()) {
			var rec map[string]any
			if err := json.Unmarshal([]byte(line), &rec); err != nil {
				t.Fatalf("log line %q: %v", line, err)
			}
			msg, _ := rec["msg"].(string)
			fields, ok := want[msg]
			if !ok {
				continue
			}
			for k, v := range fields {
				if rec[k] != v {
					t.Errorf("%s: %s = %q, want %q", msg, k, rec[k], v)
				}
			}
			delete(want, msg)
		}
		time.Sleep(5 * time.Millisecond)
	}
	if len(want) > 0 {
		t.Errorf("no log line for %v in:\n%s", slices.Collect(maps.Keys(want)), logs.String())
	}
}

const replacedMsg = "A host connected under a name that was already connected, and the newer connection replaces the older; two hosts holding one identity make it flap"

// TestReplacedConnectionWarnsOncePerNamePerWindow replaces one name's
// connection three times in a window and once after it, and another name's
// once inside it.
func TestReplacedConnectionWarnsOncePerNamePerWindow(t *testing.T) {
	var logs syncBuffer
	clock := &wallClock{t: tlsT0}
	// reads counts the limiter's clock reads, one per replacement: the
	// suppressed replacements write no line to wait for.
	var reads atomic.Int64
	now := func() time.Time { reads.Add(1); return clock.Now() }
	r := &rig{srv: NewServer(&ServerOptions{Log: slog.New(slog.NewJSONHandler(&logs, nil)), Now: now}), path: filepath.Join(t.TempDir(), "hosts.sock")}
	ln, err := ListenSocket(r.path)
	if err != nil {
		t.Fatal(err)
	}
	r.serve(t, ln)
	connect := func(name, instance string) {
		t.Helper()
		if a := upgradeAnswer(t, r, map[string]string{"Connection": "Upgrade", "Upgrade": protocol, headerAPI: hostapi.Version.String(), headerName: name, headerBuild: "v1", headerInstance: instance}); a.status != http.StatusSwitchingProtocols {
			t.Fatalf("%s %s: answer = %d %s", name, instance, a.status, a.body)
		}
		r.link(t, name, instance)
	}
	waitReads := func(n int64) {
		t.Helper()
		deadline := time.Now().Add(5 * time.Second)
		for reads.Load() < n && time.Now().Before(deadline) {
			time.Sleep(time.Millisecond)
		}
		if got := reads.Load(); got < n {
			t.Fatalf("clock read %d times, want %d", got, n)
		}
	}
	// connect returns before register reaches the limiter, so each wait
	// fixes which replacement wins its name's window.
	waitWarns := func(n int) {
		t.Helper()
		deadline := time.Now().Add(5 * time.Second)
		for strings.Count(logs.String(), replacedMsg) < n && time.Now().Before(deadline) {
			time.Sleep(time.Millisecond)
		}
		if got := strings.Count(logs.String(), replacedMsg); got < n {
			t.Fatalf("%d replaced-connection warnings, want %d", got, n)
		}
	}
	connect("nas", "i1")
	connect("nas", "i2")
	waitWarns(1)
	connect("nas", "i3")
	connect("nas", "i4")
	connect("pi", "p1")
	connect("pi", "p2")
	waitWarns(2)
	waitReads(4)
	clock.Set(tlsT0.Add(time.Minute))
	connect("nas", "i5")
	waitWarns(3)

	type warning struct {
		Host, Instance string
		Suppressed     int
	}
	want := []warning{{"nas", "i2", 0}, {"pi", "p2", 0}, {"nas", "i5", 2}}
	var got []warning
	for line := range strings.Lines(logs.String()) {
		var rec struct {
			Msg        string `json:"msg"`
			Level      string `json:"level"`
			Host       string `json:"host"`
			Instance   string `json:"instance"`
			Suppressed int    `json:"suppressed"`
		}
		if err := json.Unmarshal([]byte(line), &rec); err != nil {
			t.Fatalf("log line %q: %v", line, err)
		}
		if rec.Msg == replacedMsg && rec.Level == "WARN" {
			got = append(got, warning{rec.Host, rec.Instance, rec.Suppressed})
		}
	}
	if !slices.Equal(got, want) {
		t.Errorf("warnings = %+v, want %+v\n%s", got, want, logs.String())
	}
}

// TestReplacedConnectionWarningsHoldBoundedNames fills the limiter's
// replaceWarnKeys names inside one window: every further name shares one
// overflow window, so only the first of them logs.
func TestReplacedConnectionWarningsHoldBoundedNames(t *testing.T) {
	var logs syncBuffer
	clock := &wallClock{t: tlsT0}
	s := NewServer(&ServerOptions{Log: slog.New(slog.NewJSONHandler(&logs, nil)), Now: clock.Now})
	warn := func(name string) {
		s.warnReplaced(&Link{Name: name, Instance: "b"}, &Link{Instance: "a"})
	}
	for i := range replaceWarnKeys + 3 {
		warn(fmt.Sprintf("host-%d", i))
	}
	if n := strings.Count(logs.String(), replacedMsg); n != replaceWarnKeys+1 {
		t.Errorf("%d warnings for %d names, want %d", n, replaceWarnKeys+3, replaceWarnKeys+1)
	}
	clock.Set(tlsT0.Add(time.Minute))
	warn("host-late")
	if n := strings.Count(logs.String(), replacedMsg); n != replaceWarnKeys+2 {
		t.Errorf("%d warnings after the window, want %d", n, replaceWarnKeys+2)
	}
}

func TestUplinkReportsARefusal(t *testing.T) {
	r := newRig(t, nil)
	u, _ := r.host(t, "Bad Name", "i1", newBackend(), nil)
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		if refused, ok := errors.AsType[*RefusedError](u.State().Err); ok {
			if refused.Status != http.StatusBadRequest || refused.Code != "bad_request" || refused.Remediation == "" || u.State().Connected() {
				t.Errorf("state = %+v", u.State())
			}
			return
		}
		time.Sleep(5 * time.Millisecond)
	}
	t.Fatalf("state = %+v, want the refusal", u.State())
}

func TestCallsOverOneLink(t *testing.T) {
	r := newRig(t, nil)
	b := newBackend()
	r.host(t, "nas", "i1", b, nil)
	l := r.link(t, "nas", "i1")

	t.Run("a held stream and a long probe leave other calls answered", func(t *testing.T) {
		ctx, cancel := context.WithCancel(t.Context())
		defer cancel()
		events := make(chan *hostapi.Event, 4)
		go func() { _ = l.API.Events(ctx, func(ev *hostapi.Event) { events <- ev }) }()
		<-events
		probed := make(chan error, 1)
		go func() {
			_, err := l.API.Probe(ctx, 10*time.Minute)
			probed <- err
		}()
		for b.probing.Load() == 0 {
			time.Sleep(time.Millisecond)
		}
		for range 5 {
			if st, err := l.API.Status(t.Context()); err != nil || st.InstanceID != "i1" {
				t.Fatalf("status during the held calls = %+v, %v", st, err)
			}
		}
		b.changes <- hostapi.Runner{Name: "r1"}
		if ev := <-events; ev.Runner == nil || ev.Runner.Name != "r1" {
			t.Errorf("event = %+v", ev)
		}
		b.release <- struct{}{}
		if err := <-probed; err != nil {
			t.Errorf("probe = %v", err)
		}
	})
	t.Run("300 concurrent calls on the one connection", func(t *testing.T) {
		var wg sync.WaitGroup
		var failed atomic.Int32
		for range 300 {
			wg.Go(func() {
				if _, err := l.API.Status(t.Context()); err != nil {
					failed.Add(1)
				}
			})
		}
		wg.Wait()
		if n := failed.Load(); n != 0 {
			t.Errorf("%d of 300 calls failed", n)
		}
		if cur, _ := r.srv.Link("nas"); cur != l {
			t.Error("the calls replaced the link")
		}
	})
}

func TestStoppingTheUplinkEndsAHeldStream(t *testing.T) {
	r := newRig(t, nil)
	b := newBackend()
	b.streams = make(chan context.Context, 1)
	_, stop := r.host(t, "nas", "i1", b, nil)
	l := r.link(t, "nas", "i1")
	events := make(chan *hostapi.Event, 4)
	ended := make(chan error, 1)
	go func() { ended <- l.API.Events(t.Context(), func(ev *hostapi.Event) { events <- ev }) }()
	var stream context.Context
	select {
	case stream = <-b.streams:
	case <-time.After(5 * time.Second):
		t.Fatal("the host never subscribed the stream")
	}
	if stream.Value(uplinkRun{}) != "nas" {
		t.Error("the stream's context is not the uplink's run")
	}
	select {
	case <-events:
	case <-time.After(5 * time.Second):
		t.Fatal("the stream sent no first event")
	}
	go stop()
	select {
	case <-stream.Done():
	case <-time.After(5 * time.Second):
		t.Fatal("the held events stream outlived the uplink")
	}
	select {
	case <-ended:
	case <-time.After(5 * time.Second):
		t.Fatal("the stream stayed open to the control plane after the uplink stopped")
	}
}

func TestDeadlinesClearedOnTheUpgradedConnection(t *testing.T) {
	r := &rig{srv: NewServer(nil), path: filepath.Join(t.TempDir(), "hosts.sock")}
	r.srv.handshake = 100 * time.Millisecond
	ln, err := ListenSocket(r.path)
	if err != nil {
		t.Fatal(err)
	}
	r.serve(t, ln)
	r.host(t, "nas", "i1", newBackend(), nil)
	l := r.link(t, "nas", "i1")
	time.Sleep(3 * r.srv.handshake)
	if _, err := l.API.Status(t.Context()); err != nil {
		t.Errorf("a call past the handshake's deadlines = %v", err)
	}
	select {
	case <-l.Done():
		t.Error("the link closed on the handshake's deadline")
	default:
	}
}

func TestASilentPeerIsDroppedOnEachSide(t *testing.T) {
	const ping = 150 * time.Millisecond
	var hostSide, cpSide freezer
	r := &rig{srv: NewServer(nil), path: filepath.Join(t.TempDir(), "hosts.sock"), ping: ping}
	r.srv.ping = ping
	ln, err := ListenSocket(r.path)
	if err != nil {
		t.Fatal(err)
	}
	r.serve(t, &wrapListener{Listener: ln, wrap: func(c net.Conn) net.Conn { return cpSide.wrap(c) }})
	// No redial reaches the control plane after the freeze, whose
	// replacement would close the link for it.
	var cut atomic.Bool
	dial := func(ctx context.Context) (net.Conn, error) {
		if cut.Load() {
			return nil, errors.New("cut off")
		}
		c, err := r.dial(ctx)
		if err != nil {
			return nil, err
		}
		return hostSide.wrap(c), nil
	}
	u, _ := r.host(t, "nas", "i1", newBackend(), dial)
	l := r.link(t, "nas", "i1")
	for !u.State().Connected() {
		time.Sleep(time.Millisecond)
	}
	// Each side's peer goes silent and never closes, so each side learns of
	// it only by its own pings.
	frozen := time.Now()
	cut.Store(true)
	hostSide.last().frozen.Store(true)
	cpSide.last().frozen.Store(true)

	// The slack absorbs scheduling under -race on a loaded machine; a side
	// that waits for pingTimeout's production pings (20s) still exceeds it.
	bound := 2*ping + 5*time.Second
	select {
	case <-l.Done():
	case <-time.After(bound):
		t.Fatalf("the control plane kept a silent host's link past %s", bound)
	}
	if took := time.Since(frozen); took < ping {
		t.Errorf("the control plane dropped the link after %s, before a ping could go unanswered", took)
	}
	for u.State().Connected() && time.Since(frozen) < bound {
		time.Sleep(time.Millisecond)
	}
	if u.State().Connected() {
		t.Fatalf("the host kept a silent control plane's connection past %s", bound)
	}
}

func TestANewerConnectionReplacesTheOlder(t *testing.T) {
	r := newRig(t, nil)
	_, stopOld := r.host(t, "nas", "old", newBackend(), nil)
	old := r.link(t, "nas", "old")
	r.host(t, "nas", "new", newBackend(), nil)
	r.link(t, "nas", "new")
	select {
	case <-old.Done():
	case <-time.After(5 * time.Second):
		t.Fatal("the replaced link stayed open")
	}
	stopOld()
	cur := r.link(t, "nas", "new")
	if _, err := cur.API.Status(t.Context()); err != nil {
		t.Errorf("the newer link = %v", err)
	}
}

func TestADroppedLinkLeavesTheRegistry(t *testing.T) {
	r := newRig(t, nil)
	_, stop := r.host(t, "nas", "i1", newBackend(), nil)
	l := r.link(t, "nas", "i1")
	stop()
	<-l.Done()
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		if _, ok := r.srv.Link("nas"); !ok {
			if _, err := l.API.Status(t.Context()); err == nil {
				t.Error("a call over a closed link succeeded")
			}
			return
		}
		time.Sleep(5 * time.Millisecond)
	}
	t.Fatal("a closed link stayed registered")
}

// An upgrade that registers its link after Serve has closed every link
// is closed at once, so no connection outlives Serve.
func TestALinkRegisteredAfterCloseIsClosed(t *testing.T) {
	s := NewServer(&ServerOptions{Log: slog.New(slog.DiscardHandler)})
	conn, peer := net.Pipe()
	t.Cleanup(func() { _ = peer.Close() })
	go func() { _, _ = io.Copy(io.Discard, peer) }()
	l, err := s.open(t.Context(), conn, 0, &Hello{Name: "nas", Instance: "i1"})
	if err != nil {
		t.Fatal(err)
	}
	s.closeAll()
	s.register(l)
	select {
	case <-l.Done():
	case <-time.After(5 * time.Second):
		t.Fatal("the late link stayed open")
	}
	if _, ok := s.Link("nas"); ok {
		t.Error("the late link was registered")
	}
	waited := make(chan struct{})
	go func() {
		s.wg.Wait()
		close(waited)
	}()
	select {
	case <-waited:
	case <-time.After(5 * time.Second):
		t.Error("Serve's wait would hold for the late link")
	}
}

func TestTheHostRedialsAfterConnectionRefused(t *testing.T) {
	path := filepath.Join(t.TempDir(), "hosts.sock")
	r := &rig{srv: NewServer(nil), path: path}
	u, _ := r.host(t, "nas", "i1", newBackend(), nil)
	for u.State().Err == nil {
		time.Sleep(time.Millisecond)
	}
	if u.State().Connected() {
		t.Fatal("connected with no control plane")
	}
	ln, err := ListenSocket(path)
	if err != nil {
		t.Fatal(err)
	}
	r.serve(t, ln)
	r.link(t, "nas", "i1")
}

func TestBackoff(t *testing.T) {
	b := backoff{min: time.Second, max: 30 * time.Second, reset: time.Minute}
	want := []time.Duration{time.Second, 2 * time.Second, 4 * time.Second, 8 * time.Second, 16 * time.Second, 30 * time.Second, 30 * time.Second}
	for i, w := range want {
		if got := b.after(time.Second); got != w {
			t.Errorf("wait %d = %s, want %s", i, got, w)
		}
	}
	if got := b.after(time.Minute); got != time.Second {
		t.Errorf("after a connection that lasted a minute = %s, want 1s", got)
	}
	if got := b.after(0); got != 2*time.Second {
		t.Errorf("the dial after the reset's = %s, want 2s", got)
	}
}

func TestListenSocket(t *testing.T) {
	t.Run("mode 0600", func(t *testing.T) {
		path := filepath.Join(t.TempDir(), "hosts.sock")
		ln, err := ListenSocket(path)
		if err != nil {
			t.Fatal(err)
		}
		defer ln.Close()
		fi, err := os.Lstat(path)
		if err != nil {
			t.Fatal(err)
		}
		if fi.Mode().Type() != os.ModeSocket || fi.Mode().Perm() != 0o600 {
			t.Errorf("mode = %s", fi.Mode())
		}
	})
	t.Run("a stale socket removed", func(t *testing.T) {
		path := filepath.Join(t.TempDir(), "hosts.sock")
		stale, err := net.ListenUnix("unix", &net.UnixAddr{Name: path, Net: "unix"})
		if err != nil {
			t.Fatal(err)
		}
		stale.SetUnlinkOnClose(false)
		_ = stale.Close()
		var d net.Dialer
		if _, err := d.DialContext(t.Context(), "unix", path); !errors.Is(err, syscall.ECONNREFUSED) {
			t.Fatalf("dial to the stale socket = %v, want connection refused", err)
		}
		ln, err := ListenSocket(path)
		if err != nil {
			t.Fatal(err)
		}
		defer ln.Close()
		c, err := d.DialContext(t.Context(), "unix", path)
		if err != nil {
			t.Fatalf("dial after the listen = %v", err)
		}
		_ = c.Close()
	})
	t.Run("closing removes only its own socket", func(t *testing.T) {
		path := filepath.Join(t.TempDir(), "hosts.sock")
		first, err := ListenSocket(path)
		if err != nil {
			t.Fatal(err)
		}
		second, err := ListenSocket(path)
		if err != nil {
			t.Fatal(err)
		}
		defer second.Close()
		_ = first.Close()
		if _, err := os.Lstat(path); err != nil {
			t.Errorf("the newer socket after the older closed: %v", err)
		}
		_ = second.Close()
		if _, err := os.Lstat(path); !errors.Is(err, os.ErrNotExist) {
			t.Errorf("the socket after its listener closed: %v", err)
		}
	})
}

// failingListener's Accept fails for good once fail is closed.
type failingListener struct {
	net.Listener
	fail chan struct{}
}

func (l *failingListener) Accept() (net.Conn, error) {
	<-l.fail
	return nil, errors.New("test: the listener broke")
}

// The accept loop's state is what the host_listener check reads: set
// while Serve accepts, cleared when its accept loop fails or it stops.
func TestServerAccepting(t *testing.T) {
	waitAccepting := func(t *testing.T, s *Server) {
		t.Helper()
		for deadline := time.Now().Add(5 * time.Second); !s.Accepting(); {
			if time.Now().After(deadline) {
				t.Fatal("Serve's accept loop never reported running")
			}
			time.Sleep(time.Millisecond)
		}
	}
	t.Run("aFailedAcceptLoop", func(t *testing.T) {
		s := NewServer(&ServerOptions{Log: slog.New(slog.DiscardHandler)})
		if s.Accepting() {
			t.Error("Accepting before Serve, want false")
		}
		ln, err := ListenSocket(filepath.Join(t.TempDir(), "hosts.sock"))
		if err != nil {
			t.Fatal(err)
		}
		fl := &failingListener{Listener: ln, fail: make(chan struct{})}
		done := make(chan error, 1)
		go func() { done <- s.Serve(t.Context(), fl) }()
		waitAccepting(t, s)
		close(fl.fail)
		if err := <-done; err == nil {
			t.Error("Serve returned nil after its accept loop failed")
		}
		if s.Accepting() {
			t.Error("Accepting after the accept loop failed, want false")
		}
		_ = ln.Close()
	})
	t.Run("aStop", func(t *testing.T) {
		s := NewServer(&ServerOptions{Log: slog.New(slog.DiscardHandler)})
		ln, err := ListenSocket(filepath.Join(t.TempDir(), "hosts.sock"))
		if err != nil {
			t.Fatal(err)
		}
		ctx, cancel := context.WithCancel(t.Context())
		done := make(chan error, 1)
		go func() { done <- s.Serve(ctx, ln) }()
		waitAccepting(t, s)
		cancel()
		if err := <-done; err != nil {
			t.Errorf("Serve = %v after the stop, want nil", err)
		}
		if s.Accepting() {
			t.Error("Accepting after the stop, want false")
		}
	})
}

// The uplink's own log names neither the target it dials nor a failed
// dial's address: both are the host's settings.
func TestTheUplinkLogsNoTarget(t *testing.T) {
	r := newRig(t, nil)
	var logs syncBuffer
	const target = "canary-target"
	failed := false
	u := NewUplink(&UplinkOptions{
		Targets: One(target, func(ctx context.Context) (net.Conn, error) {
			if !failed {
				failed = true
				var d net.Dialer
				return d.DialContext(ctx, "unix", filepath.Join(t.TempDir(), "canary.sock"))
			}
			return r.dial(ctx)
		}),
		Hello:   func() Hello { return Hello{Name: "canaryhost", Build: "v1.0.0-dev.1", Instance: "i1"} },
		Handler: hostapi.NewServer(newBackend(), "i1", nil).Handler(),
		Log:     slog.New(slog.NewTextHandler(&logs, &slog.HandlerOptions{Level: slog.LevelDebug})),
	})
	u.wait = backoff{min: 10 * time.Millisecond, max: 40 * time.Millisecond, reset: time.Minute}
	ctx, cancel := context.WithCancel(t.Context())
	done := make(chan struct{})
	go func() {
		u.Run(ctx)
		close(done)
	}()
	t.Cleanup(func() {
		cancel()
		<-done
	})
	r.link(t, "canaryhost", "i1")
	deadline := time.Now().Add(5 * time.Second)
	for !strings.Contains(logs.String(), "The host is connected to the control plane") {
		if time.Now().After(deadline) {
			t.Fatalf("no connected line in:\n%s", logs.String())
		}
		time.Sleep(5 * time.Millisecond)
	}
	if strings.Contains(logs.String(), "canary") {
		t.Errorf("the uplink's log names its target or the host:\n%s", logs.String())
	}
}
