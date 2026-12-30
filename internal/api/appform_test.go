package api_test

import (
	"context"
	"crypto/rand"
	"crypto/rsa"
	"crypto/x509"
	"encoding/json"
	"encoding/pem"
	"net/http"
	"slices"
	"strings"
	"testing"

	"github.com/cplieger/access"
	"github.com/cplieger/forgeapi/forgewire"
	"github.com/cplieger/forgeapi/v3"
	"github.com/cplieger/forgeapi/v3/github/apps"
	"github.com/cplieger/forgeapi/v3/github/githubtest"
	"github.com/cplieger/go/core/masked"
	"github.com/cplieger/go/httpwire"
	"github.com/cplieger/go/httpwire/httpwiretest"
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

// SaveConnection fails with g.save, where that is set.
func (g *gitHub) SaveConnection(ctx context.Context, by *store.Actor, s *forgewire.Saving, name string) error {
	if g.save != nil {
		return g.save
	}
	return g.Keeper.SaveConnection(ctx, by, s, name)
}

func newAppKey(t *testing.T) string {
	t.Helper()
	key, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatal(err)
	}
	return string(pem.EncodeToMemory(&pem.Block{Type: "RSA PRIVATE KEY", Bytes: x509.MarshalPKCS1PrivateKey(key)}))
}

const returnTo = "https://manade.example/apps"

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
	if missing := github.Missing(true, form.Rights); len(missing) != 0 || form.Rights["administration"] != "" {
		t.Errorf("the form asks for %v, which lacks %v; want what an organization needs", form.Rights, missing)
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
	refused(t, a.serve(a.finish(t, again.State, "code-1")), http.StatusConflict, "app_form_ended") // GitHub has spent the code
	third := a.form(t, `{"return_to":"`+returnTo+`"}`)
	a.anApp(t, "code-3", "manade-home")
	if made := want[wire.AppMade](t, a.serve(a.finish(t, third.State, "code-3")), http.StatusCreated); made.Connection.Key != "app-77" {
		t.Errorf("under a name that a key has already, the new one is %q; want one of its own", made.Connection.Key)
	}
}

// A code that GitHub did not take counts still, and an App whose key did not come is told
// with the page where another key can be made.
func TestAnAppThatDoesNotArrive(t *testing.T) {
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

	for name, breaks := range map[string]func(){
		"the answer was lost":  func() { a.github.fetch = &forgeapi.Error{Code: forgeapi.CodeOutcomeUnknown} },
		"nothing can be saved": func() { a.github.fetch, a.github.save = nil, context.DeadlineExceeded },
	} {
		t.Run(name, func(t *testing.T) {
			f := a.form(t, `{"return_to":"`+returnTo+`"}`)
			a.anApp(t, "code-2", "manade-other")
			breaks()
			w := a.serve(a.finish(t, f.State, "code-2"))
			refused(t, w, http.StatusBadGateway, string(codes.AppKeyLost))
			if !strings.Contains(w.Body.String(), `"page":"https://github.com/`) {
				t.Errorf("answered %s, want the page of the App", w.Body)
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
	for _, to := range []string{"", "http://manade.example/apps", "https:///apps", "https://u:p@manade.example", "https://manade.example/?a=b", "https://manade.example/#a", "javascript:alert(1)"} {
		w := a.serve(a.request(t, http.MethodPost, "/connections/start-app", `{"return_to":"`+to+`"}`))
		if e, err := httpwire.DecodeEnvelope(w.Body.Bytes()); err != nil || w.Code != http.StatusBadRequest || !slices.ContainsFunc(e.Fields, func(f httpwire.EnvelopeField) bool { return f.Path == "return_to" }) {
			t.Errorf("back to %q: %d %s, want the address refused", to, w.Code, w.Body)
		}
	}
	httpwiretest.Contract(t, a.api, []httpwiretest.Case{
		{Row: "connections.start_app", Request: a.request(t, http.MethodPost, "/connections/start-app", `{"return_to":"`+returnTo+`"}`)},
		{Row: "connections.finish_app", Request: a.finish(t, f.State, "code-1")},
		{Row: "connections.finish_app", Request: a.finish(t, "none", "code-1")},
	})
}
