package docker

import (
	"context"
	"errors"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"github.com/cplieger/go/httpclient/v2"
)

func TestDial(t *testing.T) {
	t.Run("negotiates the daemon's lower version", func(t *testing.T) {
		d := newDaemon(t, "1.43")
		d.handle("GET /images/x/json", func(w http.ResponseWriter, _ *http.Request) { writeError(w, http.StatusNotFound, "no such image") })
		c := d.dial(t)
		if got := c.APIVersion(); got != "1.43" {
			t.Errorf("APIVersion = %q, want 1.43", got)
		}
		if _, _, err := c.InspectImage(t.Context(), "x"); err != nil {
			t.Fatalf("InspectImage: %v", err)
		}
		if v := d.seen(http.MethodGet, "/version"); len(v) != 1 || v[0].version != "" {
			t.Errorf("/version requests = %+v, want one unversioned", v)
		}
		if p := d.seen(http.MethodGet, "/images/x/json"); len(p) != 1 || p[0].version != "1.43" {
			t.Errorf("/images/x/json requests = %+v, want one under /v1.43/", p)
		}
	})
	t.Run("caps a newer daemon at the client's version", func(t *testing.T) {
		if got := newDaemon(t, "1.56").dial(t).APIVersion(); got != "1.51" {
			t.Errorf("APIVersion = %q, want 1.51", got)
		}
	})
	t.Run("accepts the floor", func(t *testing.T) {
		if got := newDaemon(t, "1.40").dial(t).APIVersion(); got != "1.40" {
			t.Errorf("APIVersion = %q, want 1.40", got)
		}
	})
	t.Run("refuses a daemon below the floor", func(t *testing.T) {
		d := newDaemon(t, "1.39")
		_, err := dialWith(t.Context(), d.ln.dial, nil)
		if !errors.Is(err, errAPIVersion) || !strings.Contains(err.Error(), "1.39") {
			t.Errorf("Dial = %v, want errAPIVersion naming 1.39", err)
		}
	})
	t.Run("refuses a daemon whose minimum is above the client", func(t *testing.T) {
		d := newDaemonRange(t, "1.60", "1.55")
		_, err := dialWith(t.Context(), d.ln.dial, nil)
		if !errors.Is(err, errAPIVersion) || !strings.Contains(err.Error(), "1.55") {
			t.Errorf("Dial = %v, want errAPIVersion naming 1.55", err)
		}
	})
	t.Run("refuses a malformed version", func(t *testing.T) {
		d := newDaemon(t, "canary.forty\n")
		if _, err := dialWith(t.Context(), d.ln.dial, nil); !errors.Is(err, errAPIVersion) || strings.Contains(err.Error(), "\n") || strings.Contains(err.Error(), "canary") {
			t.Errorf("Dial = %v, want errAPIVersion on one line", err)
		}
	})
}

func TestDialUnixSocket(t *testing.T) {
	// A short directory keeps the socket path under the 108-byte limit.
	dir, err := os.MkdirTemp("", "mdk")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.RemoveAll(dir) })
	socket := filepath.Join(dir, "d.sock")
	var lc net.ListenConfig
	ln, err := lc.Listen(t.Context(), "unix", socket)
	if err != nil {
		t.Fatal(err)
	}
	srv := httptest.NewUnstartedServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		writeJSON(w, http.StatusOK, map[string]string{"ApiVersion": "1.47", "MinAPIVersion": "1.24"})
	}))
	srv.Listener = ln
	srv.Start()
	t.Cleanup(srv.Close)
	c, err := Dial(t.Context(), socket, nil)
	if err != nil || c.APIVersion() != "1.47" {
		t.Fatalf("Dial = %v", err)
	}
	c.Close()
	if _, err := Dial(t.Context(), filepath.Join(dir, "absent.sock"), nil); err == nil {
		t.Error("Dial on a missing socket succeeded")
	}
}

func TestCallTimeout(t *testing.T) {
	answer := func(w http.ResponseWriter, _ *http.Request) {
		writeJSON(w, http.StatusOK, map[string]string{"ServerVersion": "29.0.0", "Driver": "overlay2"})
	}
	t.Run("a slow answer inside the call timeout arrives", func(t *testing.T) {
		synctest.Test(t, func(t *testing.T) {
			d := newDaemon(t, "1.51")
			d.handle("GET /info", after(CallTimeout-time.Second, answer))
			info, err := d.dial(t).Info(t.Context())
			if err != nil || info.ServerVersion != "29.0.0" || info.Driver != "overlay2" {
				t.Errorf("Info = %+v, %v", info, err)
			}
		})
	})
	t.Run("an answer past it is cut at it", func(t *testing.T) {
		synctest.Test(t, func(t *testing.T) {
			d := newDaemon(t, "1.51")
			d.handle("GET /info", hold)
			c := d.dial(t)
			start := time.Now()
			_, err := c.Info(t.Context())
			if !errors.Is(err, context.DeadlineExceeded) || time.Since(start) != CallTimeout {
				t.Errorf("Info = %v after %s, want a deadline at %s", err, time.Since(start), CallTimeout)
			}
		})
	})
	t.Run("a pull is bounded by its own timeout, not the call's", func(t *testing.T) {
		synctest.Test(t, func(t *testing.T) {
			d := newDaemon(t, "1.51")
			d.handle("POST /images/create", after(10*time.Minute, func(w http.ResponseWriter, _ *http.Request) {
				_, _ = w.Write([]byte(`{"status":"Status: Downloaded newer image"}` + "\n"))
			}))
			if err := d.dial(t).PullImage(t.Context(), "slow:1", ""); err != nil {
				t.Errorf("PullImage answered after 10 minutes = %v, want success", err)
			}
		})
	})
}

// The observer hears of a call that Docker failed, and of none that it refused or that
// its caller gave up.
func TestTheObserverHearsWhatFailed(t *testing.T) {
	d := newDaemon(t, "1.51")
	asked := make(chan struct{})
	d.handle("GET /containers/{id}/json", func(w http.ResponseWriter, r *http.Request) {
		switch r.PathValue("id") {
		case "gone":
			writeError(w, http.StatusNotFound, "No such container: gone")
		case "server":
			writeError(w, http.StatusInternalServerError, "a fault")
		case "slow":
			close(asked)
			<-r.Context().Done()
		}
	})
	d.handle("POST /images/create", func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte(`{"error":"the disk is on fire"}`))
	})
	d.handle("GET /events", func(http.ResponseWriter, *http.Request) {})
	c := d.dial(t)
	_, _, _ = c.InspectContainer(t.Context(), "gone")
	ctx, cancel := context.WithCancel(t.Context())
	go func() { <-asked; cancel() }()
	_, _, _ = c.InspectContainer(ctx, "slow")
	if got := d.failures(); len(got) != 0 {
		t.Errorf("after a refusal and a call that was given up: %q, want nothing", got)
	}
	_, _, _ = c.InspectContainer(t.Context(), "server")
	_ = c.PullImage(t.Context(), "ghcr.io/x:1", "")
	_ = c.Events(t.Context(), func(string) {})
	d.ln.Close()
	_ = d.srv.Close()
	_ = c.Ping(t.Context())
	if got := d.failures(); !slices.Equal(got, []string{"inspect", "pull", "events", "ping"}) {
		t.Errorf("after a fault, two answers that broke off and with the daemon gone: %q, want inspect, pull, events and ping", got)
	}
	for _, op := range d.observed() {
		if !slices.Contains(Ops, op) {
			t.Errorf("%s is not in the list of calls", op)
		}
	}
}

func TestDaemonError(t *testing.T) {
	d := newDaemon(t, "1.51")
	d.handle("GET /containers/{id}/json", func(w http.ResponseWriter, r *http.Request) {
		switch r.PathValue("id") {
		case "conflict":
			writeError(w, http.StatusConflict, "removal in progress")
		case "server":
			writeError(w, http.StatusInternalServerError, "line one\nline two\x1b[31m")
		case "canary":
			writeError(w, http.StatusBadRequest, "invalid mount config: bind source path does not exist: /srv/CANARY")
		case "space":
			writeError(w, http.StatusInternalServerError, "write /var/lib/docker/CANARY: no space left on device")
		case "plain":
			w.WriteHeader(http.StatusBadGateway)
			_, _ = w.Write([]byte("<html>"))
		}
	})
	c := d.dial(t)
	t.Run("a conflict matches ErrConflict", func(t *testing.T) {
		_, _, err := c.InspectContainer(t.Context(), "conflict")
		ae, ok := errors.AsType[*daemonError](err)
		if !errors.Is(err, ErrConflict) || errors.Is(err, errNotFound) || !ok || ae.Code != 409 || ae.Op != "inspect" {
			t.Errorf("err = %v, want an inspect daemonError 409 matching ErrConflict only", err)
		}
	})
	t.Run("the error names the call and the status, never the daemon's text", func(t *testing.T) {
		_, _, err := c.InspectContainer(t.Context(), "canary")
		if err == nil || strings.Contains(err.Error(), "CANARY") || !strings.Contains(err.Error(), "inspect") || !strings.Contains(err.Error(), "400") {
			t.Errorf("err = %q, want the call and its status alone", err)
		}
	})
	t.Run("a refusal for space matches ErrNoSpace and names no path", func(t *testing.T) {
		_, _, err := c.InspectContainer(t.Context(), "space")
		if !errors.Is(err, ErrNoSpace) || strings.Contains(err.Error(), "CANARY") {
			t.Errorf("err = %q, want ErrNoSpace naming no path", err)
		}
	})
	t.Run("a server error is one line", func(t *testing.T) {
		_, _, err := c.InspectContainer(t.Context(), "server")
		if err == nil || strings.ContainsAny(err.Error(), "\n\x1b") || strings.Contains(err.Error(), "line one") {
			t.Errorf("err = %q, want one line without the daemon's text", err)
		}
		if !errors.Is(err, httpclient.ErrServerError) {
			t.Errorf("err = %v, want httpclient.ErrServerError", err)
		}
	})
	t.Run("a body that is not JSON falls back to the status text", func(t *testing.T) {
		_, _, err := c.InspectContainer(t.Context(), "plain")
		if err == nil || !strings.HasSuffix(err.Error(), "Bad Gateway") {
			t.Errorf("err = %v, want the status text", err)
		}
	})
	t.Run("a missing image is told apart from another 404", func(t *testing.T) {
		missing := &daemonError{Code: http.StatusNotFound, Message: "No such image: ghcr.io/x@sha256:1"}
		other := &daemonError{Code: http.StatusNotFound, Message: "No such container: r1"}
		fault := &daemonError{Code: http.StatusInternalServerError, Message: "pull: no such image in the mirror"}
		if !errors.Is(missing, ErrImageMissing) || errors.Is(other, ErrImageMissing) || !errors.Is(other, errNotFound) || errors.Is(fault, ErrImageMissing) {
			t.Errorf("missing image %v, other 404 %v, a 500 %v", errors.Is(missing, ErrImageMissing), errors.Is(other, ErrImageMissing), errors.Is(fault, ErrImageMissing))
		}
	})
	t.Run("a missing network is told apart from another 404", func(t *testing.T) {
		// Docker Engine 29.9.3's answer to a start whose network was removed.
		missing := &daemonError{Code: http.StatusNotFound, Message: "failed to set up container networking: network manade not found"}
		for _, other := range []*daemonError{
			{Code: http.StatusNotFound, Message: "No such container: r1"},
			{Code: http.StatusNotFound, Message: "No such image: ghcr.io/x@sha256:1"},
			{Code: http.StatusNotFound, Message: "page not found"},
			{Code: http.StatusInternalServerError, Message: "failed to set up container networking: network manade not found"},
		} {
			if errors.Is(other, ErrNetworkMissing) {
				t.Errorf("%d %q matches ErrNetworkMissing", other.Code, other.Message)
			}
		}
		if !errors.Is(missing, ErrNetworkMissing) || errors.Is(missing, ErrImageMissing) {
			t.Errorf("the missing network matches ErrNetworkMissing %v, ErrImageMissing %v", errors.Is(missing, ErrNetworkMissing), errors.Is(missing, ErrImageMissing))
		}
	})
}

func TestCallCapsTheBody(t *testing.T) {
	d := newDaemon(t, "1.51")
	d.handle("GET /info", func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte(`{"Driver":"` + strings.Repeat("x", jsonLimit) + `"}`))
	})
	if _, err := d.dial(t).Info(t.Context()); !errors.As(err, new(*httpclient.ResponseTooLargeError)) {
		t.Errorf("Info = %v, want ResponseTooLargeError", err)
	}
}

func TestParseAPIVersion(t *testing.T) {
	for _, s := range []string{"", "1", "1.", ".40", "1.x", "-1.40", "1.-4", "+1.40", "1.40.1", "32768.0", "1.65536"} {
		if _, err := parseAPIVersion(s); err == nil {
			t.Errorf("parseAPIVersion(%q) succeeded", s)
		}
	}
	v, err := parseAPIVersion("1.9")
	w, _ := parseAPIVersion("1.10")
	if err != nil || v >= w || v.String() != "1.9" {
		t.Errorf("parseAPIVersion(1.9) = %v, %v; want 1.9, ordered below 1.10", v, err)
	}
}

// A call the connection fails names its call, never the request's URL,
// whose path and query carry container names and image references.
func TestATransportFailureNamesNoURL(t *testing.T) {
	d := newDaemon(t, "1.51")
	d.handle("POST /images/create", func(w http.ResponseWriter, _ *http.Request) {
		conn, _, err := http.NewResponseController(w).Hijack()
		if err == nil {
			_ = conn.Close()
		}
	})
	err := d.dial(t).PullImage(t.Context(), "registry.canary.lan/canary/runner:1", "")
	if err == nil || strings.Contains(err.Error(), "canary") || !strings.Contains(err.Error(), "docker pull") {
		t.Errorf("PullImage = %v, want the call named and no URL", err)
	}
}
