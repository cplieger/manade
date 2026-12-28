package github

import (
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"net/http"
	"slices"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"github.com/cplieger/forgeapi/v3"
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

func TestAppGrantPerScope(t *testing.T) {
	f := newFake(t)
	cfg, gh := load(t, true, appLayout)
	r, _, _ := newTestREST(t, f, gh)
	f.app(42, "/repos/acme/app/installation", "/repos/acme/web/installation", "/orgs/acme/installation")
	f.route("/repos/acme/web", jsonOK(`{"full_name":"acme/web","private":true,"owner":{"id":1}}`))
	f.route("/repos/acme/app", jsonOK(`{"full_name":"acme/app","private":true,"owner":{"id":1}}`))
	f.route("/orgs/acme/actions/runner-groups", jsonOK(`{"runner_groups":[{"name":"Default","allows_public_repositories":false}]}`))
	for _, key := range []string{"acme/web", "acme/app", "acme"} {
		if ok, err := r.Private(t.Context(), scope(t, cfg, key)); !ok || err != nil {
			t.Fatalf("Private(%s) = %v, %v", key, ok, err)
		}
	}
	got := mints(t, f, mint42)
	if len(got) != 3 {
		t.Fatalf("mints = %+v, want one per repo scope and one for the organization", got)
	}
	repoPerms := map[string]string{"metadata": "read", "administration": "read", "actions": "read"}
	for i, want := range []int64{12, 11} {
		if !maps.Equal(got[i].Permissions, repoPerms) || !slices.Equal(got[i].Repositories, []int64{want}) {
			t.Errorf("repo-scope grant %d = %+v, want metadata, administration and actions read over %d alone", i, got[i], want)
		}
	}
	if org := got[2]; !maps.Equal(org.Permissions, map[string]string{"metadata": "read", "organization_self_hosted_runners": "read"}) || org.Repositories != nil {
		t.Errorf("org-scope grant = %+v, want metadata and self-hosted runners read with no repository list", org)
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
	if ok, err := r.Private(t.Context(), scope(t, cfg, "acme/web")); ok || err == nil {
		t.Errorf("Private(acme/web) = %v, %v; want the refused mint to prove nothing", ok, err)
	}
	if ok, err := r.Private(t.Context(), scope(t, cfg, "acme/app")); !ok || err != nil {
		t.Errorf("Private(acme/app) = %v, %v; want its own grant to mint and read", ok, err)
	}
}

func TestInstallation(t *testing.T) {
	t.Run("resolvedPerScope", func(t *testing.T) {
		f := newFake(t)
		cfg, gh := load(t, true, appLayout)
		r, _, _ := newTestREST(t, f, gh)
		f.app(42, "/repos/acme/app/installation", "/repos/acme/web/installation", "/orgs/acme/installation")
		f.route("/repos/solo/tool/installation", jsonOK(`{"id":77}`))
		for key, want := range map[string]int64{"acme/web": 42, "acme": 42, "solo/tool": 77} {
			if id, err := r.installation(t.Context(), &scope(t, cfg, key).Place); id != want || err != nil {
				t.Errorf("Installation(%s) = %d, %v; want %d", key, id, err, want)
			}
		}
	})
	t.Run("configuredIDChecked", func(t *testing.T) {
		for owner, fails := range map[int64]bool{77: false, 78: true} {
			f := newFake(t)
			cfg, gh := load(t, true, appLayout)
			r, _, _ := newTestREST(t, f, gh)
			f.route("/repos/solo/tool/installation", jsonOK(fmt.Sprintf(`{"id":%d}`, owner)))
			if _, err := r.installation(t.Context(), &scope(t, cfg, "solo/tool").Place); (err != nil) != fails {
				t.Errorf("installation with the scope on %d = %v, want error %v", owner, err, fails)
			}
		}
	})
	t.Run("configuredIDProvedOnce", func(t *testing.T) {
		f := newFake(t)
		cfg, gh := load(t, true, appLayout)
		r, _, _ := newTestREST(t, f, gh)
		f.route("/repos/solo/tool/installation", jsonOK(`{"id":77}`))
		for range 2 {
			if id, err := r.installation(t.Context(), &scope(t, cfg, "solo/tool").Place); id != 77 || err != nil {
				t.Fatalf("installation(solo/tool) = %d, %v; want 77", id, err)
			}
		}
		if n := len(f.seen("/repos/solo/tool/installation")); n != 1 {
			t.Errorf("lookups = %d, want the configured ID proved once", n)
		}
	})
	t.Run("lookupFails", func(t *testing.T) {
		f := newFake(t)
		cfg, gh := load(t, true, appLayout)
		r, m, _ := newTestREST(t, f, gh)
		if _, err := r.installation(t.Context(), &scope(t, cfg, "acme/app").Place); err == nil {
			t.Error("Installation answered with no installation on GitHub")
		}
		if got := sample(t, m, `manade_github_errors_total{op="installation"}`); got != 1 {
			t.Errorf("installation errors = %v, want 1", got)
		}
	})
	t.Run("patSendsNothing", func(t *testing.T) {
		f := newFake(t)
		cfg, gh := load(t, false, patLayout)
		r, _, _ := newTestREST(t, f, gh)
		if id, err := r.installation(t.Context(), &scope(t, cfg, "acme/app").Place); id != 0 || err != nil {
			t.Errorf("Installation under a PAT = %d, %v; want 0", id, err)
		}
		if len(f.calls) != 0 {
			t.Errorf("calls = %+v, want none", f.calls)
		}
	})
}

func TestRefusedMintFundsNothing(t *testing.T) {
	f := newFake(t)
	cfg, gh := load(t, true, appLayout)
	r, _, _ := newTestREST(t, f, gh)
	f.route("/repos/acme/app/installation", jsonOK(`{"id":42}`))
	f.route(mint42, reply(http.StatusUnprocessableEntity, `{"message":"permission not granted"}`))
	if ok, err := r.Private(t.Context(), scope(t, cfg, "acme/app")); ok || err == nil {
		t.Errorf("Private = %v, %v; want a refused mint to prove nothing", ok, err)
	}
	s := NewSweep(r)
	for _, q := range s.sweep(t.Context(), cfg, true) {
		if q.Complete {
			t.Errorf("sweep read %s whole without a token", q.Repo)
		}
	}
}

// A reinstall ends a selector source: after a mint for 42 answered 404 and
// forgeapi's hold passed, GitHub names 43, so the call answers
// CodeCredentialChanged once and the scope's next call builds a source on
// 43. Both of the scope's grants are dropped.
func TestReinstallRebuildsTheSource(t *testing.T) {
	f := newFake(t)
	cfg, gh := load(t, true, appLayout)
	synctest.Test(t, func(t *testing.T) {
		r, m := newBubbleREST(t, f, gh)
		s := scope(t, cfg, "acme/app")
		f.route("/repos/acme/app/installation", jsonOK(`{"id":42}`))
		f.route(mint42, reply(http.StatusNotFound, `{"message":"Not Found"}`))
		f.route("/repos/acme/app", jsonOK(`{"full_name":"acme/app","private":true,"owner":{"id":1}}`))
		if _, err := r.Private(t.Context(), s); err == nil {
			t.Fatal("Setup: Private over a mint answering 404 = nil error")
		}
		if _, _, err := r.Variable(t.Context(), &s.Place, "MANADE_RUNNER"); err == nil {
			t.Fatal("Setup: Variable over a mint answering 404 = nil error")
		}
		time.Sleep(5*time.Minute + time.Second) // forgeapi's hold on the 404
		f.app(43, "/repos/acme/app/installation")
		_, err := r.Private(t.Context(), s)
		if fe, ok := errors.AsType[*forgeapi.Error](err); !ok || fe.Code != forgeapi.CodeCredentialChanged {
			t.Fatalf("Private after the reinstall = %v, want CodeCredentialChanged", err)
		}
		if _, _, err := r.Variable(t.Context(), &s.Place, "MANADE_RUNNER"); err != nil {
			t.Fatalf("Variable on the rebuilt variable grant: %v", err)
		}
		if got := mints(t, f, mint43); len(got) != 1 || !maps.Equal(got[0].Permissions, variableGrant) {
			t.Errorf("mints for 43 = %+v, want the variable grant's one", got)
		}
		if ok, err := r.Private(t.Context(), s); !ok || err != nil {
			t.Fatalf("Private on the rebuilt source = %v, %v; want true", ok, err)
		}
		if n := len(f.seen(mint43)); n != 2 {
			t.Errorf("mints for 43 = %d, want the variable grant's and the scope's", n)
		}
		if id, err := r.installation(t.Context(), &s.Place); id != 43 || err != nil {
			t.Errorf("installation = %d, %v; want 43", id, err)
		}
		if got := sample(t, m, `manade_github_errors_total{op="installation"}`); got != 1 {
			t.Errorf("installation errors = %v, want 1", got)
		}
	})
}
