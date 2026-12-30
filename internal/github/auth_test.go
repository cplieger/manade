package github

import (
	"encoding/json"
	"maps"
	"net/http"
	"slices"
	"strings"
	"testing"

	"github.com/cplieger/manade/internal/config"
)

var appLayout = []config.Scope{
	served("acme/app", "small", "wide"), served("acme/web", "wide"), served("acme", "wide"),
	installedAs(77, served("solo/tool", "wide")),
}

const (
	mint42 = "/app/installations/42/access_tokens"
	mint43 = "/app/installations/43/access_tokens"
)

// tokenRequest is a token request's grant as forgeapi sends it.
type tokenRequest struct {
	Permissions  map[string]string `json:"permissions"`
	Repositories []int64           `json:"repository_ids"`
}

// mints decodes the token requests sent to path.
func mints(t *testing.T, f *fakeGitHub, path string) []tokenRequest {
	t.Helper()
	var out []tokenRequest
	for _, c := range f.seen(path) {
		var m tokenRequest
		if err := json.Unmarshal([]byte(c.body), &m); err != nil {
			t.Fatalf("token request %q: %v", c.body, err)
		}
		out = append(out, m)
	}
	return out
}

// What an App needs is by the manual's tables of the calls that manade makes
// (https://docs.github.com/en/rest/authentication/permissions-required-for-github-apps):
// one that serves an organization by its runner groups needs no Administration.
func TestTheRightsAnAppLacks(t *testing.T) {
	for _, tc := range []struct {
		organization bool
		held         map[string]string
		want         []string
	}{
		{false, map[string]string{"administration": "write", "actions": "read", "actions_variables": "write"}, nil},
		{false, map[string]string{"administration": "write", "actions": "write", "actions_variables": "write"}, nil},
		{false, map[string]string{"administration": "read", "actions": "read"}, []string{"administration:write", "actions_variables:write"}},
		{false, nil, []string{"administration:write", "actions:read", "actions_variables:write"}},
		{true, map[string]string{"organization_self_hosted_runners": "write", "actions": "read", "actions_variables": "write"}, nil},
		{true, map[string]string{"administration": "write", "actions": "read", "actions_variables": "read"}, []string{"organization_self_hosted_runners:write", "actions_variables:write"}},
	} {
		if got := Missing(tc.organization, tc.held); !slices.Equal(got, tc.want) {
			t.Errorf("Missing(%v, %v) = %q, want %q", tc.organization, tc.held, got, tc.want)
		}
	}
}

func TestAppGrantPerScope(t *testing.T) {
	f := newFake(t)
	cfg, gh := load(t, true, appLayout)
	r, _, _ := newTestREST(t, f, gh)
	f.app(42, "/repos/acme/app/installation", "/repos/acme/web/installation", "/orgs/acme/installation")
	f.route("/repos/acme/web", jsonOK(`{"full_name":"acme/web","private":true,"owner":{"id":1}}`))
	f.route("/repos/acme/app", jsonOK(`{"full_name":"acme/app","private":true,"owner":{"id":1}}`))
	f.route("/orgs/acme/actions/runners/5", jsonOK(`{"busy":true}`))
	for _, key := range []string{"acme/web", "acme/app"} {
		if ok, err := r.private(t.Context(), scope(t, cfg, key)); !ok || err != nil {
			t.Fatalf("Private(%s) = %v, %v", key, ok, err)
		}
	}
	if _, found, err := r.Runner(t.Context(), &scope(t, cfg, "acme").Place, 5); !found || err != nil {
		t.Fatalf("Runner(acme) = %v, %v", found, err)
	}
	got := mints(t, f, mint42)
	if len(got) != 3 {
		t.Fatalf("mints = %+v, want one per repo scope and one for the organization", got)
	}
	repoPerms := map[string]string{"metadata": "read", "administration": "read"}
	for i, want := range []int64{12, 11} {
		if !maps.Equal(got[i].Permissions, repoPerms) || !slices.Equal(got[i].Repositories, []int64{want}) {
			t.Errorf("repo-scope grant %d = %+v, want metadata and administration read over %d alone", i, got[i], want)
		}
	}
	if org := got[2]; !maps.Equal(org.Permissions, map[string]string{"metadata": "read", "organization_self_hosted_runners": "write"}) || org.Repositories != nil {
		t.Errorf("org-scope grant = %+v, want metadata read and self-hosted runners written, with no repository list", org)
	}
	if c := f.seen("/repos/acme/web"); len(c) != 1 || !strings.HasPrefix(c[0].header.Get("Authorization"), "Bearer ghs_minted") {
		t.Errorf("read = %+v, want it sent with the minted token", c)
	}
}

// GitHub refuses a whole mint when one named repository is gone from the
// installation, so a gone repository must not take its siblings with it.
func TestAppGoneRepositoryStopsOnlyItsScope(t *testing.T) {
	f := newFake(t)
	cfg, gh := load(t, true, appLayout)
	r, _, _ := newTestREST(t, f, gh)
	f.app(42, "/repos/acme/app/installation", "/repos/acme/web/installation")
	minted := f.routes[mint42]
	f.route(mint42, func(w http.ResponseWriter, req *http.Request) {
		var m tokenRequest
		_ = json.NewDecoder(req.Body).Decode(&m)
		if slices.Contains(m.Repositories, 12) {
			reply(http.StatusUnprocessableEntity, `{"message":"There is at least one repository that does not exist or is not accessible to the parent installation."}`)(w, req)
			return
		}
		minted(w, req)
	})
	f.route("/repos/acme/app", jsonOK(`{"full_name":"acme/app","private":true,"owner":{"id":1}}`))
	if ok, err := r.private(t.Context(), scope(t, cfg, "acme/web")); ok || err == nil {
		t.Errorf("Private(acme/web) = %v, %v; want the refused mint to prove nothing", ok, err)
	}
	if ok, err := r.private(t.Context(), scope(t, cfg, "acme/app")); !ok || err != nil {
		t.Errorf("Private(acme/app) = %v, %v; want its own grant to mint and read", ok, err)
	}
}

func TestRefusedMintFundsNothing(t *testing.T) {
	f := newFake(t)
	cfg, gh := load(t, true, appLayout)
	r, _, _ := newTestREST(t, f, gh)
	f.route("/repos/acme/app/installation", jsonOK(`{"id":42}`))
	f.route(mint42, reply(http.StatusUnprocessableEntity, `{"message":"permission not granted"}`))
	if ok, err := r.private(t.Context(), scope(t, cfg, "acme/app")); ok || err == nil {
		t.Errorf("Private = %v, %v; want a refused mint to prove nothing", ok, err)
	}
	s := NewSweep(r)
	for _, q := range s.sweep(t.Context(), cfg, true) {
		if q.Complete {
			t.Errorf("sweep read %s whole without a token", q.Repo)
		}
	}
}

// The runs are read under the right to read them and no other, which an organization's
// App has too.
func TestTheQueueIsReadUnderActionsAlone(t *testing.T) {
	f := newFake(t)
	cfg, gh := load(t, true, appLayout)
	r, _, _ := newTestREST(t, f, gh)
	f.app(42)
	NewSweep(r).sweep(t.Context(), cfg, true)
	got := mints(t, f, mint42)
	if len(got) == 0 {
		t.Fatal("no token was asked for")
	}
	for _, m := range got {
		if !maps.Equal(m.Permissions, map[string]string{"metadata": "read", "actions": "read"}) || len(m.Repositories) != 1 {
			t.Errorf("a token for %+v, want metadata and actions read over one repository", m)
		}
	}
}

// An App installed anew has another installation, and each grant of a scope is
// minted there from then on.
func TestAnotherInstallationMintsAnew(t *testing.T) {
	f := newFake(t)
	cfg, gh := load(t, true, appLayout)
	r, _, _ := newTestREST(t, f, gh)
	f.app(42)
	f.app(43)
	f.route("/repos/acme/app", jsonOK(`{"full_name":"acme/app","private":true,"owner":{"id":1}}`))
	before := *scope(t, cfg, "acme/app")
	after := before
	after.InstallationID = 43
	for _, s := range []*config.Scope{&before, &before, &after, &after} {
		if ok, err := r.private(t.Context(), s); !ok || err != nil {
			t.Fatalf("Private on installation %d = %v, %v", s.InstallationID, ok, err)
		}
	}
	if old, anew := len(mints(t, f, mint42)), len(mints(t, f, mint43)); old != 1 || anew != 1 {
		t.Errorf("mints: %d for the old installation and %d for the new one, want one each", old, anew)
	}
}
