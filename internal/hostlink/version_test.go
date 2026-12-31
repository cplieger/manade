package hostlink

import (
	"context"
	"crypto/tls"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"net/http"
	"path/filepath"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/cplieger/go/httpwire"
	"github.com/cplieger/manade/internal/hostapi"
)

// olderProtocol is a version before this build's.
const olderProtocol = "manade-host/0"

// olderControlPlane answers every /connect as a manade-host/0 control plane
// answers a host of another version: its 426, byte for byte.
func olderControlPlane(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Upgrade", olderProtocol)
	w.Header().Set("Connection", "Upgrade")
	w.WriteHeader(http.StatusUpgradeRequired)
	_, _ = fmt.Fprintf(w, `{"code":"host_version_mismatch","message":"this control plane speaks manade-host/0; update the control plane","remediation":"Update the host or the control plane, whichever is behind.","want":"manade-host/0","got":%q}`, r.Header.Get("Upgrade"))
}

func TestAnOlderHostIsRefusedBeforeAnyHostWork(t *testing.T) {
	var admitted atomic.Int32
	log := &syncBuffer{}
	sock := &rig{srv: NewServer(&ServerOptions{Log: slog.New(slog.NewTextHandler(log, nil)), AdmitSocket: func(context.Context, string) *httpwire.Error {
		admitted.Add(1)
		return nil
	}}), path: filepath.Join(t.TempDir(), "hosts.sock")}
	ln, err := ListenSocket(sock.path)
	if err != nil {
		t.Fatal(err)
	}
	sock.serve(t, ln)
	tr := newTLSRig(t)
	close(tr.a.ready)
	older := map[string]string{"Connection": "Upgrade", "Upgrade": olderProtocol, headerName: "nas", headerBuild: "v1", headerInstance: "i1"}
	for name, tc := range map[string]struct {
		srv  *Server
		dial func(context.Context) (net.Conn, error)
		log  *syncBuffer
	}{
		"on the hosts socket": {sock.srv, sock.dial, log},
		"on the TLS listener": {tr.srv, tr.dialer(t, "nas", tlsT0.AddDate(1, 0, 0)), nil},
	} {
		t.Run(name, func(t *testing.T) {
			a := upgradeOver(t, tc.dial, older)
			v := a.version(t)
			if a.status != http.StatusUpgradeRequired || v.Code != "host_version_mismatch" || v.Want != protocol || v.Got != olderProtocol ||
				v.Message == "" || v.Remediation == "" || a.header.Get("Upgrade") != protocol || a.header.Get("Connection") != "Upgrade" {
				t.Errorf("answer = %d %s, Upgrade %q, Connection %q", a.status, a.body, a.header.Get("Upgrade"), a.header.Get("Connection"))
			}
			if _, ok := tc.srv.Link("nas"); ok {
				t.Error("the refused host holds a link")
			}
			if tc.log != nil && !strings.Contains(tc.log.String(), `msg=link.host.version_refused host=nas host_speaks=manade-host/0 speaks=`+protocol+` update="the host"`) {
				t.Errorf("the log does not say which side to update:\n%s", tc.log)
			}
		})
	}
	if n := admitted.Load(); n != 0 {
		t.Errorf("the socket's name check ran %d times for a host of another version", n)
	}
}

// newLoggedRig is a hosts socket whose control plane logs into the buffer.
func newLoggedRig(t *testing.T) (*rig, *syncBuffer) {
	t.Helper()
	log := &syncBuffer{}
	r := &rig{srv: NewServer(&ServerOptions{Log: slog.New(slog.NewTextHandler(log, nil))}), path: filepath.Join(t.TempDir(), "hosts.sock")}
	ln, err := ListenSocket(r.path)
	if err != nil {
		t.Fatal(err)
	}
	r.serve(t, ln)
	return r, log
}

// A host of the same Major connects whichever side is newer, and the log says
// when it is behind.
func TestAHostOfAnotherMinorConnects(t *testing.T) {
	was := hostapi.Version
	hostapi.Version.Minor = 3
	t.Cleanup(func() { hostapi.Version = was })
	major := strconv.Itoa(was.Major)
	for api, behind := range map[string]bool{major + ".0": true, major + ".3": false, major + ".12": false} {
		t.Run(api, func(t *testing.T) {
			r, log := newLoggedRig(t)
			a := upgradeAnswer(t, r, map[string]string{"Connection": "Upgrade", "Upgrade": protocol, headerAPI: api, headerName: "nas", headerInstance: "i1"})
			if a.status != http.StatusSwitchingProtocols {
				t.Fatalf("answer = %d %s", a.status, a.body)
			}
			if l := r.link(t, "nas", "i1"); l.Version.String() != api {
				t.Errorf("the link holds version %s", l.Version)
			}
			// The server logs the connection after its link is up.
			want := fmt.Sprintf("api=%s behind=%t", api, behind)
			for deadline := time.Now().Add(5 * time.Second); !strings.Contains(log.String(), want); time.Sleep(5 * time.Millisecond) {
				if time.Now().After(deadline) {
					t.Fatalf("the log lacks %q:\n%s", want, log)
				}
			}
		})
	}
	for _, api := range []string{"", strconv.Itoa(was.Major+1) + ".0", major, major + ".x", "0" + major + ".0"} {
		r, _ := newLoggedRig(t)
		if a := upgradeAnswer(t, r, map[string]string{"Connection": "Upgrade", "Upgrade": protocol, headerAPI: api, headerName: "nas"}); a.status != http.StatusBadRequest {
			t.Errorf("Manade-Api %q: answer %d, want 400", api, a.status)
		}
	}
}

func TestARefusalNamesTheSideToUpdate(t *testing.T) {
	was := hostapi.Version
	hostapi.Version.Major = 3
	t.Cleanup(func() { hostapi.Version = was })
	for got, want := range map[string]string{
		"manade-host/2": "the host", "manade-host/4": "the control plane",
		"": "the host or the control plane, so both speak it", "websocket": "the host or the control plane, so both speak it",
	} {
		if side := behind(got); side != want {
			t.Errorf("asked for %q, update %q, want %q", got, side, want)
		}
	}
}

// Whoever reaches the TLS port without a certificate could name any host, so
// the refusal's warning names none.
func TestOnlyAKnownHostIsNamedInTheRefusal(t *testing.T) {
	for name, tc := range map[string]struct {
		tls  *tls.ConnectionState
		host string
		want bool
	}{
		"over the socket":                 {host: "nas", want: true},
		"over the socket, no host's name": {host: "a b"},
		"over TLS without a certificate":  {tls: &tls.ConnectionState{}, host: "nas"},
	} {
		r := &http.Request{Header: http.Header{headerName: {tc.host}}, TLS: tc.tls}
		if got, ok := knownName(r); ok != tc.want || ok && got != tc.host {
			t.Errorf("%s: %q, %t", name, got, ok)
		}
	}
}

func TestANewerHostReadsAnOlderControlPlanesRefusal(t *testing.T) {
	path := filepath.Join(t.TempDir(), "hosts.sock")
	sln, err := ListenSocket(path)
	if err != nil {
		t.Fatal(err)
	}
	tcp, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	a := newAdmission(t)
	for _, ln := range []net.Listener{sln, tls.NewListener(tcp, a.TLSConfig())} {
		srv := &http.Server{Handler: http.HandlerFunc(olderControlPlane), ReadHeaderTimeout: 5 * time.Second}
		go func() { _ = srv.Serve(ln) }()
		t.Cleanup(func() { _ = srv.Close() })
	}
	for name, dial := range map[string]func(context.Context) (net.Conn, error){
		"over the hosts socket": func(ctx context.Context) (net.Conn, error) {
			var d net.Dialer
			return d.DialContext(ctx, "unix", path)
		},
		"over TLS": (&tlsRig{a: a, addr: tcp.Addr().String()}).dialer(t, "nas", tlsT0.AddDate(1, 0, 0)),
	} {
		t.Run(name, func(t *testing.T) {
			var served atomic.Int32
			u := NewUplink(&UplinkOptions{
				Targets: One("older", dial),
				Hello:   func() Hello { return Hello{Name: "nas", Build: "v1", Instance: "i1"} },
				Handler: http.HandlerFunc(func(http.ResponseWriter, *http.Request) { served.Add(1) }),
			})
			ctx, cancel := context.WithCancel(t.Context())
			done := make(chan struct{})
			go func() {
				u.Run(ctx)
				close(done)
			}()
			defer func() {
				cancel()
				<-done
			}()
			for deadline := time.Now().Add(5 * time.Second); ; time.Sleep(5 * time.Millisecond) {
				if ref, ok := errors.AsType[*RefusedError](u.State().Err); ok {
					if ref.Status != http.StatusUpgradeRequired || ref.Code != "host_version_mismatch" || ref.Want != olderProtocol || ref.Got != protocol ||
						ref.Message == "" || ref.Remediation == "" || u.State().Connected() {
						t.Errorf("refused %+v, want the older control plane's 426 naming both versions", ref)
					}
					break
				}
				if time.Now().After(deadline) {
					t.Fatalf("not refused: %+v", u.State())
				}
			}
			if n := served.Load(); n != 0 {
				t.Errorf("the host served %d requests from a control plane of another version", n)
			}
		})
	}
}
