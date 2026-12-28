package admin

import (
	"bytes"
	"context"
	"errors"
	"log/slog"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/cplieger/go/errcode"
	"github.com/cplieger/go/httpwire"
	"github.com/cplieger/go/ownersock"
	"github.com/cplieger/manade/internal/codes"
	"github.com/cplieger/manade/internal/enrol"
	"github.com/cplieger/manade/internal/hostlink"
	"github.com/cplieger/manade/internal/store"
)

type fakeTokens struct {
	err error
	tok enrol.JoinToken
	got []enrol.TokenRequest
	mu  sync.Mutex
}

func (f *fakeTokens) create(_ context.Context, q *enrol.TokenRequest) (enrol.JoinToken, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.got = append(f.got, *q)
	return f.tok, f.err
}

func (f *fakeTokens) calls() []enrol.TokenRequest {
	f.mu.Lock()
	defer f.mu.Unlock()
	return slices.Clone(f.got)
}

const hostAddress = "192.0.2.10:7464"

const shownToken = "manade-join-1.test-key" // gitleaks:allow

// shortDir answers a fresh directory whose path does not grow with the test's
// name, so a socket in it stays under the 108-byte unix socket path limit.
func shortDir(t *testing.T) string {
	t.Helper()
	dir, err := os.MkdirTemp("", "adm")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.RemoveAll(dir) })
	return dir
}

// serve answers the admin table on a peer-checked socket and the socket's
// path; log takes the server's log lines.
func serve(t *testing.T, f *fakeTokens, log *bytes.Buffer) string {
	t.Helper()
	path := filepath.Join(shortDir(t), "admin", "admin.sock")
	ln, err := ownersock.Listen(ownersock.Config{Path: path})
	if err != nil {
		t.Fatal(err)
	}
	h := Handler(&Options{CreateToken: f.create, HostAddress: func() string { return hostAddress }, Log: slog.New(slog.NewTextHandler(log, nil))})
	srv := &http.Server{Handler: h, ConnContext: ownersock.ConnContext, ReadHeaderTimeout: time.Second}
	go func() { _ = srv.Serve(ln) }()
	t.Cleanup(func() { _ = srv.Close() })
	return path
}

// The admin socket holds only the acts that need no principal: no verb
// mints a key, stores or reads a credential.
func TestTheAdminTableHoldsOnlyItsHostOnlyVerbs(t *testing.T) {
	var names []string
	for _, e := range Table().Endpoints {
		names = append(names, e.Name)
	}
	if want := []string{"hosts.issue_token"}; !slices.Equal(names, want) {
		t.Errorf("the admin table's rows = %v, want %v", names, want)
	}
}

// A join token is shown once: its row is ShownOnce and not Keyed, so no
// stored answer replays it, and its answer forbids caching.
func TestAJoinTokenIsShownOnce(t *testing.T) {
	i := slices.IndexFunc(Table().Endpoints, func(e httpwire.Endpoint) bool { return e.Name == "hosts.issue_token" })
	if i < 0 {
		t.Fatal("the admin table has no hosts.issue_token row")
	}
	if ep := Table().Endpoints[i]; !ep.ShownOnce || ep.Keyed {
		t.Errorf("hosts.issue_token ShownOnce %v, Keyed %v; want shown once and not Keyed", ep.ShownOnce, ep.Keyed)
	}
	f := &fakeTokens{tok: enrol.JoinToken{Token: shownToken, ExpiresAt: time.Date(2026, 12, 6, 20, 0, 0, 0, time.UTC)}}
	req, err := http.NewRequestWithContext(t.Context(), http.MethodPost, "http://admin/hosts/issue-token", strings.NewReader(`{"name":"nas-1"}`))
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Content-Type", "application/json")
	resp, err := ownersock.Client(serve(t, f, &bytes.Buffer{})).Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	if ct, cc := resp.Header.Get("Content-Type"), resp.Header.Get("Cache-Control"); resp.StatusCode != http.StatusOK || !strings.HasPrefix(ct, "application/json") || cc != "no-store" {
		t.Errorf("POST /hosts/issue-token = %d, Content-Type %q, Cache-Control %q; want 200 JSON with no-store", resp.StatusCode, ct, cc)
	}
}

func TestAHostTokenOverTheSocket(t *testing.T) {
	expires := time.Date(2026, 12, 6, 20, 0, 0, 0, time.UTC)
	f := &fakeTokens{tok: enrol.JoinToken{Token: shownToken, ExpiresAt: expires}}
	path := serve(t, f, &bytes.Buffer{})
	got, err := CreateHostToken(t.Context(), path, &HostTokenRequest{Name: "nas-1"})
	if err != nil {
		t.Fatal(err)
	}
	if want := (JoinToken{Name: "nas-1", Token: shownToken, ExpiresAt: expires}); got != want {
		t.Errorf("CreateHostToken = %+v, want %+v", got, want)
	}
	want := enrol.TokenRequest{By: store.Actor{Kind: store.ActorAdminSocket}, Name: "nas-1", Address: hostAddress}
	if calls := f.calls(); len(calls) != 1 || calls[0] != want {
		t.Errorf("the enrolment was asked %+v, want once %+v", calls, want)
	}
}

func TestAHostTokenRefusalNamesItsField(t *testing.T) {
	f := &fakeTokens{err: errcode.FieldErrors{{Path: "name", Code: errcode.FieldPattern}}}
	path := serve(t, f, &bytes.Buffer{})
	_, err := CreateHostToken(t.Context(), path, &HostTokenRequest{Name: "nas-1"})
	re, ok := errors.AsType[*RefusedError](err)
	if !ok {
		t.Fatalf("CreateHostToken = %v, want a refusal", err)
	}
	env := re.Envelope
	if re.Status != http.StatusUnprocessableEntity || env.Code != "join_token_refused" || env.Remediation == "" || env.RequestID == "" {
		t.Errorf("the refusal = %d %+v, want 422 join_token_refused with a remediation and a request ID", re.Status, env)
	}
	if len(env.Fields) != 1 || env.Fields[0].Path != "name" || env.Fields[0].Code != "pattern" || env.Fields[0].Message != "The value does not match the field's pattern." {
		t.Errorf("the refusal's fields = %+v, want name pattern with httpwire's sentence", env.Fields)
	}
}

func TestAHostTokenRefusalKeepsItsFieldCode(t *testing.T) {
	f := &fakeTokens{err: errcode.FieldErrors{{Path: "name", Code: errcode.FieldRequired}}}
	_, err := CreateHostToken(t.Context(), serve(t, f, &bytes.Buffer{}), &HostTokenRequest{Name: "nas-1"})
	re, ok := errors.AsType[*RefusedError](err)
	if !ok || len(re.Envelope.Fields) != 1 || re.Envelope.Fields[0].Code != "required" || re.Envelope.Fields[0].Message != "The field is required." {
		t.Errorf("CreateHostToken = %v, want one name field with code required", err)
	}
}

func TestAHostTokenRefusalOfTheEnrolmentKeepsItsCode(t *testing.T) {
	for name, tc := range map[string]struct {
		err  *httpwire.Error
		code string
	}{
		"held name":       {hostlink.NameInUse("an enrolled host holds this name"), "host_name_in_use"},
		"address unset":   {&httpwire.Error{Code: codes.HostAddressUnusable, Message: "installation.host_address is empty"}, "host_address_unusable"},
		"listener not up": {&httpwire.Error{Code: codes.HostListenerDown, Message: "the host listener is not serving"}, "host_listener_down"},
	} {
		t.Run(name, func(t *testing.T) {
			_, err := CreateHostToken(t.Context(), serve(t, &fakeTokens{err: tc.err}, &bytes.Buffer{}), &HostTokenRequest{Name: "nas-1"})
			re, ok := errors.AsType[*RefusedError](err)
			if !ok || re.Status != http.StatusConflict || re.Envelope.Code != errcode.Code(tc.code) || re.Envelope.Message != tc.err.Message || len(re.Envelope.Fields) != 0 {
				t.Errorf("CreateHostToken = %v, want 409 %s with the enrolment's message", err, tc.code)
			}
		})
	}
}

func TestAFailedHostTokenAnswersNoCause(t *testing.T) {
	f := &fakeTokens{err: errors.New("bolt: the store's secret cause")}
	var log bytes.Buffer
	path := serve(t, f, &log)
	_, err := CreateHostToken(t.Context(), path, &HostTokenRequest{Name: "nas-1"})
	re, ok := errors.AsType[*RefusedError](err)
	if !ok || re.Status != http.StatusInternalServerError || re.Envelope.Code != "internal_error" {
		t.Fatalf("CreateHostToken = %v, want 500 internal_error", err)
	}
	if strings.Contains(re.Envelope.Message, "secret cause") {
		t.Errorf("the answer carries the cause: %q", re.Envelope.Message)
	}
	if n := strings.Count(log.String(), "secret cause"); n != 1 {
		t.Errorf("the cause is logged %d times, want once; log:\n%s", n, log.String())
	}
}

// The table answers only on a connection the admin socket's peer check
// marked, so mounted on any other listener it runs nothing.
func TestTheAdminTableAnswersOnlyOnThePeerCheckedSocket(t *testing.T) {
	f := &fakeTokens{}
	path := filepath.Join(shortDir(t), "plain.sock")
	ln, err := net.Listen("unix", path)
	if err != nil {
		t.Fatal(err)
	}
	srv := &http.Server{Handler: Handler(&Options{CreateToken: f.create, HostAddress: func() string { return hostAddress }}), ReadHeaderTimeout: time.Second}
	go func() { _ = srv.Serve(ln) }()
	t.Cleanup(func() { _ = srv.Close() })
	_, err = CreateHostToken(t.Context(), path, &HostTokenRequest{Name: "nas-1"})
	re, ok := errors.AsType[*RefusedError](err)
	if !ok || re.Status != http.StatusInternalServerError || re.Envelope.Code != "internal_not_run" {
		t.Errorf("CreateHostToken on an unchecked socket = %v, want 500 internal_not_run", err)
	}
	if calls := f.calls(); len(calls) != 0 {
		t.Errorf("the enrolment was asked %+v on an unchecked socket", calls)
	}
}
