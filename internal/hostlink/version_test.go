package hostlink

import (
	"context"
	"crypto/tls"
	"errors"
	"fmt"
	"net"
	"net/http"
	"path/filepath"
	"sync/atomic"
	"testing"
	"time"

	"github.com/cplieger/go/httpwire"
)

// olderProtocol is the wire version before this build's.
const olderProtocol = "manade-host/9"

// olderControlPlane answers every /connect as a manade-host/9 control plane
// answers a host of another version: its 426, byte for byte.
func olderControlPlane(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Upgrade", olderProtocol)
	w.Header().Set("Connection", "Upgrade")
	w.WriteHeader(http.StatusUpgradeRequired)
	_, _ = fmt.Fprintf(w, `{"code":"host_version_mismatch","message":"this control plane speaks manade-host/9; upgrade the host or the control plane so both speak it","remediation":"Run the host and the control plane from the same manade release.","want":"manade-host/9","got":%q}`, r.Header.Get("Upgrade"))
}

func TestAnOlderHostIsRefusedBeforeAnyHostWork(t *testing.T) {
	var admitted atomic.Int32
	sock := &rig{srv: NewServer(&ServerOptions{AdmitSocket: func(context.Context, string) *httpwire.Error {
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
	}{
		"on the hosts socket": {sock.srv, sock.dial},
		"on the TLS listener": {tr.srv, tr.dialer(t, "nas", tlsT0.AddDate(1, 0, 0))},
	} {
		t.Run(name, func(t *testing.T) {
			a := upgradeOver(t, tc.dial, older)
			v := a.version(t)
			if a.status != http.StatusUpgradeRequired || v.Code != "host_version_mismatch" || v.Want != "manade-host/10" || v.Got != olderProtocol ||
				v.Message == "" || v.Remediation == "" || a.header.Get("Upgrade") != "manade-host/10" || a.header.Get("Connection") != "Upgrade" {
				t.Errorf("answer = %d %s, Upgrade %q, Connection %q", a.status, a.body, a.header.Get("Upgrade"), a.header.Get("Connection"))
			}
			if _, ok := tc.srv.Link("nas"); ok {
				t.Error("the refused host holds a link")
			}
		})
	}
	if n := admitted.Load(); n != 0 {
		t.Errorf("the socket's name check ran %d times for a host of another version", n)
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
					if ref.Status != http.StatusUpgradeRequired || ref.Code != "host_version_mismatch" || ref.Want != olderProtocol || ref.Got != "manade-host/10" ||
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
