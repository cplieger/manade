package hostlink

import (
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"
)

// callServer answers each request with h and dials it once.
func callServer(t *testing.T, h http.HandlerFunc) net.Conn {
	t.Helper()
	srv := httptest.NewServer(h)
	t.Cleanup(srv.Close)
	c, err := net.Dial("tcp", srv.Listener.Addr().String())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = c.Close() })
	return c
}

func TestEnrolSendsItsRequestAndReadsTheCertificates(t *testing.T) {
	var got EnrolRequest
	conn := callServer(t, func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost || r.URL.Path != EnrolPath {
			t.Errorf("%s %s, want POST %s", r.Method, r.URL.Path, EnrolPath)
		}
		b, _ := io.ReadAll(r.Body)
		_ = json.Unmarshal(b, &got)
		_ = json.NewEncoder(w).Encode(&Issued{Certificate: []byte{1}, CA: []byte{2}})
	})
	is, err := Enrol(t.Context(), conn, &EnrolRequest{Token: "s", Name: "nas", CSR: []byte{3}})
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(is.Certificate, []byte{1}) || !bytes.Equal(is.CA, []byte{2}) {
		t.Errorf("issued = %+v", is)
	}
	if got.Token != "s" || got.Name != "nas" || !bytes.Equal(got.CSR, []byte{3}) {
		t.Errorf("the control plane read %+v", got)
	}
}

func TestARefusedEnrolmentIsARefusedError(t *testing.T) {
	conn := callServer(t, func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusForbidden)
		_, _ = io.WriteString(w, `{"code":"token_used","message":"this join token was spent","remediation":"Give the host a new join token.","request_id":"r1"}`)
	})
	_, err := Enrol(t.Context(), conn, &EnrolRequest{})
	ref, ok := errors.AsType[*RefusedError](err)
	if !ok || ref.Status != http.StatusForbidden || ref.Code != "token_used" || ref.Remediation != "Give the host a new join token." {
		t.Errorf("Enrol = %v, want a 403 token_used refusal", err)
	}
}

// A refused /renew leaves the connection in order, so the upgrade can follow
// on it.
func TestARefusedRenewalLeavesTheConnectionInOrder(t *testing.T) {
	calls := 0
	conn := callServer(t, func(w http.ResponseWriter, r *http.Request) {
		calls++
		if r.URL.Path == RenewPath {
			w.WriteHeader(http.StatusServiceUnavailable)
			_, _ = io.WriteString(w, `{"code":"unavailable","message":"retry"}`)
			return
		}
		_, _ = io.WriteString(w, `{"certificate":"AQ==","ca":"Ag=="}`)
	})
	if _, err := Renew(t.Context(), conn); err == nil {
		t.Fatal("a 503 renewed")
	}
	if _, err := Enrol(t.Context(), conn, &EnrolRequest{}); err != nil {
		t.Errorf("the next request on the connection: %v", err)
	}
	if calls != 2 {
		t.Errorf("the control plane read %d requests on the connection, want 2", calls)
	}
}

func TestAnUnansweredRenewalIsNotARefusal(t *testing.T) {
	was := callTimeout
	callTimeout = 200 * time.Millisecond
	t.Cleanup(func() { callTimeout = was })
	host, cp := net.Pipe()
	defer func() { _ = cp.Close() }()
	go func() { _, _ = io.Copy(io.Discard, cp) }()
	start := time.Now()
	_, err := Renew(t.Context(), host)
	if err == nil {
		t.Fatal("an unanswered /renew answered")
	}
	if _, ok := errors.AsType[*RefusedError](err); ok {
		t.Errorf("Renew = %v, a refusal; want the deadline's error", err)
	}
	if took := time.Since(start); took < callTimeout {
		t.Errorf("gave up after %v, before its deadline", took)
	}
}
