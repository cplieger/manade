package api_test

import (
	"context"
	"crypto/rand"
	"crypto/rsa"
	"crypto/x509"
	"encoding/json"
	"encoding/pem"
	"errors"
	"fmt"
	"net/http"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/cplieger/access"
	"github.com/cplieger/forgeapi/forgewire"
	"github.com/cplieger/forgeapi/v3"
	"github.com/cplieger/forgeapi/v3/github/apps"
	"github.com/cplieger/forgeapi/v3/github/githubtest"
	"github.com/cplieger/go/core/masked"
	"github.com/cplieger/go/httpwire"
	"github.com/cplieger/go/httpwire/httpwiretest"
	"github.com/cplieger/go/sqlitestore"
	"github.com/cplieger/manade/internal/api"
	"github.com/cplieger/manade/internal/codes"
	"github.com/cplieger/manade/internal/github"
	"github.com/cplieger/manade/internal/store"
	"github.com/cplieger/manade/internal/wire"
)

func (g *gitHub) FetchApp(ctx context.Context, code masked.Secret) (apps.Manifest, error) {
	if g.fetch != nil {
		return apps.Manifest{}, g.fetch
	}
	conn, opts := g.fake.Connection()
	conn.Anonymous = true
	c, err := forgeapi.Open(ctx, conn, append(opts, forgeapi.WithRetries(0))...)
	if err != nil {
		return apps.Manifest{}, err
	}
	return apps.ConvertManifest(ctx, c, code)
}

// SaveConnection fails with the first of g.saves, where there is one.
func (g *gitHub) SaveConnection(ctx context.Context, by *store.Actor, s *forgewire.Saving, name string) error {
	var fails error
	if len(g.saves) > 0 {
		fails, g.saves = g.saves[0], g.saves[1:]
	}
	if fails != nil && !errors.Is(fails, sqlitestore.ErrUnknown) {
		return fails
	}
	return errors.Join(g.Keeper.SaveConnection(ctx, by, s, name), fails)
}

func newAppKey(t *testing.T) string {
	t.Helper()
	key, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatal(err)
	}
	return string(pem.EncodeToMemory(&pem.Block{Type: "RSA PRIVATE KEY", Bytes: x509.MarshalPKCS1PrivateKey(key)}))
}

const returnTo = "https://manade.internal:29260/apps"

// anApp has GitHub turn code into an App that is called slug there and is not installed
// yet, and answers the App's key.
func (a *app) anApp(t *testing.T, code, slug string) string {
	t.Helper()
	made := githubtest.App{ID: 77, Slug: slug, Name: "manade home", ClientID: "Iv1.home", Owner: forgeapi.Owner{Login: "acme", ForgeID: 2, Kind: forgeapi.OwnerOrg}}
	key := newAppKey(t)
	a.github.fake.Apps.SetApp(&made)
	a.github.fake.Apps.AddManifest(code, &githubtest.Manifest{PEM: key, ClientSecret: "client-secret-sentinel", WebhookSecret: "webhook-secret-sentinel", App: made})
	return key
}

func (a *app) form(t *testing.T, body string) wire.AppForm {
	t.Helper()
	return want[wire.AppForm](t, a.serve(a.request(t, http.MethodPost, "/connections/start-app", body)), http.StatusOK)
}

func (a *app) finish(t *testing.T, state, code string) *http.Request {
	t.Helper()
	return a.request(t, http.MethodPost, "/connections/finish-app", `{"state":"`+state+`","code":"`+code+`"}`)
}

// Somebody has GitHub make an App for an organization: manade keeps its key, nobody sees
// it, and the form and the code count once.
func TestAnAppFromGitHubsForm(t *testing.T) {
	a := newApp(t)
	f := a.form(t, `{"organization":"acme","return_to":"`+returnTo+`"}`)
	var form struct {
		Name        string            `json:"name"`
		RedirectURL string            `json:"redirect_url"`
		Rights      map[string]string `json:"default_permissions"`
	}
	if err := json.Unmarshal([]byte(f.Manifest), &form); err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(f.URL, "https://github.com/organizations/acme/settings/apps/new?state=") || !strings.HasPrefix(form.Name, "manade-") || form.RedirectURL != returnTo {
		t.Errorf("the form %+v at %s, want one for acme that comes back to %s", form, f.URL, returnTo)
	}
	if missing := github.Missing(false, form.Rights); len(missing) != 0 || form.Rights["organization_plan"] != "read" || form.Rights["organization_self_hosted_runners"] != "" {
		t.Errorf("the form asks for %v, which lacks %v; want what serves each repository by itself, and the plan", form.Rights, missing)
	}
	if w := a.serve(a.request(t, http.MethodPost, "/connections/start-app", `{"runner_groups":true,"return_to":"`+returnTo+`"}`)); w.Code != http.StatusBadRequest || !strings.Contains(w.Body.String(), `"path":"organization"`) {
		t.Errorf("groups for a person: %d %s, want the organization asked for", w.Code, w.Body)
	}
	paid := a.form(t, `{"organization":"acme","runner_groups":true,"return_to":"`+returnTo+`"}`)
	form.Rights = nil
	if err := json.Unmarshal([]byte(paid.Manifest), &form); err != nil {
		t.Fatal(err)
	}
	if missing := github.Missing(true, form.Rights); len(missing) != 0 || form.Rights["organization_plan"] != "read" || form.Rights["administration"] != "" {
		t.Errorf("for groups the form asks for %v, which lacks %v; want nothing in the repositories themselves", form.Rights, missing)
	}
	key := a.anApp(t, "code-1", "manade-home")
	w := a.serve(a.finish(t, f.State, "code-1"))
	if text := w.Body.String(); strings.Contains(text, strings.Split(key, "\n")[1]) || strings.Contains(text, "sentinel") {
		t.Error("the answer has a secret of the App")
	}
	made := want[wire.AppMade](t, w, http.StatusCreated)
	if c := made.Connection; c.Key != "manade-home" || c.Name != "manade home" || c.Kind != "app" || c.Reading == nil || made.InstallURL != "https://github.com/apps/manade-home/installations/new" || w.Header().Get("Location") != "/api/connections/manade-home" {
		t.Errorf("made %+v at %q, want the App's key under its name", made, w.Header().Get("Location"))
	}
	refused(t, a.serve(a.finish(t, f.State, "code-1")), http.StatusConflict, "app_form_ended")

	again := a.form(t, `{"name":"home","return_to":"`+returnTo+`"}`)
	if !strings.HasPrefix(again.URL, "https://github.com/settings/apps/new?state=") || !strings.Contains(again.Manifest, `"name":"home"`) || !strings.Contains(again.Manifest, `"administration":"write"`) {
		t.Errorf("the form for a person %s at %s", again.Manifest, again.URL)
	}
	refused(t, a.serve(a.finish(t, again.State, "code-1")), http.StatusConflict, "app_code_refused") // GitHub has spent it
	a.anApp(t, "code-3", "manade-home")
	// The form is open still, since the code before can have been cut short.
	if made := want[wire.AppMade](t, a.serve(a.finish(t, again.State, "code-3")), http.StatusCreated); made.Connection.Key != "app-77" {
		t.Errorf("under a name that a key has already, the new one is %q; want one of its own", made.Connection.Key)
	}
	fourth := a.form(t, `{"return_to":"`+returnTo+`"}`)
	a.anApp(t, "code-4", "manade-home")
	before, _, err := a.store.Credential(t.Context(), "app-77")
	if err != nil {
		t.Fatal(err)
	}
	if made := want[wire.AppMade](t, a.serve(a.finish(t, fourth.State, "code-4")), http.StatusCreated); made.Connection.Key != "app-77-2" {
		t.Errorf("with both names taken the new one is %q, want app-77-2", made.Connection.Key)
	}
	if after, _, err := a.store.Credential(t.Context(), "app-77"); err != nil || after.Sealed != before.Sealed {
		t.Errorf("another key was written over, %v", err)
	}
}

// A code that GitHub did not take counts still, and an App whose key did not come is told
// with the page where another key can be made.
func TestAnAppThatDoesNotArrive(t *testing.T) {
	*api.KeepWaits = []time.Duration{0, 0, 0}
	a := newApp(t)
	f := a.form(t, `{"return_to":"`+returnTo+`"}`)
	a.anApp(t, "code-1", "manade-home")
	a.github.fetch = &forgeapi.Error{Code: forgeapi.CodeUnreachable}
	w := a.serve(a.finish(t, f.State, "code-1"))
	refused(t, w, http.StatusBadGateway, "app_not_fetched")
	if !strings.Contains(w.Body.String(), `"problem":"instance_unreachable"`) {
		t.Errorf("answered %s, want what kept GitHub", w.Body)
	}
	a.github.fetch = nil
	want[wire.AppMade](t, a.serve(a.finish(t, f.State, "code-1")), http.StatusCreated)

	full := fmt.Errorf("%w: test: the disk is full", forgewire.ErrNothingSaved)
	for name, tc := range map[string]struct {
		fetch error
		saves []error
		page  string
	}{
		"the answer was lost":     {fetch: &forgeapi.Error{Code: forgeapi.CodeOutcomeUnknown}, page: "https://github.com/organizations/acme/settings/apps"},
		"nothing can be saved":    {saves: []error{full, full, full, full}, page: "https://github.com/organizations/acme/settings/apps/manade-other"},
		"the last save goes well": {saves: []error{full, full, full}},
		"saved without a word":    {saves: []error{sqlitestore.ErrUnknown}},
	} {
		t.Run(name, func(t *testing.T) {
			a := newApp(t)
			f := a.form(t, `{"organization":"acme","return_to":"`+returnTo+`"}`)
			a.anApp(t, "code-2", "manade-other")
			a.github.fetch, a.github.saves = tc.fetch, tc.saves
			w := a.serve(a.finish(t, f.State, "code-2"))
			if tc.page == "" {
				if made := want[wire.AppMade](t, w, http.StatusCreated); made.Connection.Key != "manade-other" {
					t.Errorf("made %+v, want its key kept", made)
				}
				return
			}
			refused(t, w, http.StatusBadGateway, string(codes.AppKeyLost))
			if !strings.Contains(w.Body.String(), `"page":"`+tc.page+`"`) {
				t.Errorf("answered %s, want the page %s", w.Body, tc.page)
			}
			refused(t, a.serve(a.finish(t, f.State, "code-2")), http.StatusConflict, "app_form_ended")
		})
	}
}

// Only whoever may connect keys makes an App, only who asked for the form ends it, and
// GitHub sends nobody to an address without HTTPS.
func TestWhoMakesAnApp(t *testing.T) {
	a := newApp(t)
	looks, connects := a.newKey(t, "looks", access.RightView), a.newKey(t, "connects", access.RightView, access.RightConnections)
	refused(t, a.serve(a.by(t, looks, http.MethodPost, "/connections/start-app", `{"return_to":"`+returnTo+`"}`)), http.StatusForbidden, "auth_right_required")
	f := a.form(t, `{"return_to":"`+returnTo+`"}`)
	a.anApp(t, "code-1", "manade-home")
	refused(t, a.serve(a.by(t, connects, http.MethodPost, "/connections/finish-app", `{"state":"`+f.State+`","code":"code-1"}`)), http.StatusConflict, "app_form_ended")
	for _, to := range []string{"", "http://manade.internal/apps", "https:///apps", "https://u:p@manade.internal", "https://manade.internal/?a=b", "https://manade.internal/#a", "https://manade.example/apps", "javascript:alert(1)"} {
		w := a.serve(a.request(t, http.MethodPost, "/connections/start-app", `{"return_to":"`+to+`"}`))
		if e, err := httpwire.DecodeEnvelope(w.Body.Bytes()); err != nil || w.Code != http.StatusBadRequest || !slices.ContainsFunc(e.Fields, func(f httpwire.EnvelopeField) bool { return f.Path == "return_to" }) {
			t.Errorf("back to %q: %d %s, want the address refused", to, w.Code, w.Body)
		}
	}
	httpwiretest.Contract(t, a.api.API, []httpwiretest.Case{
		{Row: "connections.start_app", Request: a.request(t, http.MethodPost, "/connections/start-app", `{"return_to":"`+returnTo+`"}`)},
		{Row: "connections.finish_app", Request: a.finish(t, f.State, "code-1")},
		{Row: "connections.finish_app", Request: a.finish(t, "none", "code-1")},
	})
}
