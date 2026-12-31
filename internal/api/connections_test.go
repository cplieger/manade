package api_test

import (
	"context"
	"encoding/json"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/cplieger/access"
	"github.com/cplieger/forgeapi/forgewire"
	"github.com/cplieger/forgeapi/v3"
	"github.com/cplieger/forgeapi/v3/creds"
	"github.com/cplieger/forgeapi/v3/github/githubtest"
	"github.com/cplieger/go/httpwire"
	"github.com/cplieger/go/httpwire/httpwiretest"
	"github.com/cplieger/manade/internal/accounts"
	"github.com/cplieger/manade/internal/settings"
	"github.com/cplieger/manade/internal/store"
	"github.com/cplieger/manade/internal/wire"
)

// gitHub is the way to a GitHub that a test makes up. A reading that somebody asks for
// has ended when the answer comes.
type gitHub struct {
	t         *testing.T
	fake      *githubtest.Fake
	conn      forgeapi.Connection
	custody   *creds.Custody
	connector *forgewire.Connector
	store     *store.Store
	asked     map[string]time.Time
	// fetch is what turning a code in fails with, and saves what the saves fail with, in
	// turn. One that fails with ErrUnknown has saved.
	fetch error
	saves []error
	accounts.Keeper
}

// usualGitHub knows alice with a private repository, and acme with one that alice may
// see.
func usualGitHub(t *testing.T) *githubtest.Fake {
	t.Helper()
	f := githubtest.New(t, forgeapi.ProductGitHubCom)
	f.SetUser(&githubtest.User{ID: 1, Login: "alice"})
	f.AddRepo(&githubtest.Repo{ID: 11, Name: "app", Private: true, Owner: forgeapi.Owner{Login: "alice", ForgeID: 1, Kind: forgeapi.OwnerUser}})
	f.AddRepo(&githubtest.Repo{ID: 21, Name: "api", Private: true, Owner: forgeapi.Owner{Login: "acme", ForgeID: 2, Kind: forgeapi.OwnerOrg}})
	return f
}

func (g *gitHub) open(st *store.Store, secrets *settings.Secrets) {
	var opts []forgeapi.Option
	g.conn, opts = g.fake.Connection()
	g.store, g.Keeper, g.asked = st, accounts.Keeper{Store: st, Secrets: secrets}, map[string]time.Time{}
	g.custody = creds.NewCustody(g.Keeper)
	var err error
	if g.connector, err = forgewire.New(forgewire.Config{Custody: g.custody, ClientOptions: append(opts, forgeapi.WithRetries(0)), Apps: true}); err != nil {
		g.t.Fatal(err)
	}
}

func (g *gitHub) close(ctx context.Context) {
	g.connector.Close()
	_ = g.custody.Shutdown(ctx)
}

func (g *gitHub) Connection() forgeapi.Connection { return g.conn }

func (g *gitHub) Connector() *forgewire.Connector { return g.connector }

func (g *gitHub) ReadAgain(key string) {
	r, c := g.reader(key)
	if err := r.Read(g.t.Context(), c); err != nil {
		g.t.Error(err)
	}
	g.asked[key] = time.Now()
}

func (g *gitHub) TakeAccount(ctx context.Context, by *store.Actor, key string, number int64) (bool, string, error) {
	r, c := g.reader(key)
	return r.Take(ctx, by, c, number)
}

func (g *gitHub) reader(key string) (*accounts.Reader, *store.Credential) {
	_, opts := g.fake.Connection()
	c, found, err := g.store.Credential(g.t.Context(), key)
	if err != nil || !found {
		g.t.Errorf("to read %q: %v, %v", key, found, err)
	}
	return accounts.NewReader(&accounts.Options{Store: g.store, Custody: g.custody, Log: slog.New(slog.DiscardHandler), Connection: g.conn, Options: append(opts, forgeapi.WithRetries(0))}), &c
}

func (g *gitHub) Reading(key string) (asked, ended time.Time) { return g.asked[key], g.asked[key] }

// want is the body of w, which has to come with status.
func want[T any](t *testing.T, w *httptest.ResponseRecorder, status int) (v T) {
	t.Helper()
	d := json.NewDecoder(w.Body)
	d.DisallowUnknownFields()
	if text := w.Body.String(); w.Code != status {
		t.Fatalf("answered %d %s, want %d", w.Code, text, status)
	} else if err := d.Decode(&v); err != nil {
		t.Fatalf("answered %s: %v", text, err)
	}
	return v
}

func refused(t *testing.T, w *httptest.ResponseRecorder, status int, code string) {
	t.Helper()
	if e, err := httpwire.DecodeEnvelope(w.Body.Bytes()); err != nil || w.Code != status || string(e.Code) != code {
		t.Fatalf("answered %d %s, want %d %s", w.Code, w.Body, status, code)
	}
}

// connect checks a draft and saves it, as the page does with two presses, and answers
// the key as it is then.
func (a *app) connect(t *testing.T, key, draft string) wire.ConnectionView {
	t.Helper()
	checked := want[forgewire.TestResult](t, a.serve(a.request(t, http.MethodPost, "/forges/test", `{"key":"`+key+`",`+draft+`}`)), http.StatusOK)
	if checked.Account != "alice" {
		t.Fatalf("the key acts as %q, want alice", checked.Account)
	}
	want[struct {
		Version string `json:"version"`
	}](t, a.serve(a.request(t, http.MethodPost, "/forges/connect", `{"key":"`+key+`","test_ticket":"`+checked.Ticket+`",`+draft+`}`)), http.StatusOK)
	return a.connection(t, key)
}

func (a *app) connection(t *testing.T, key string) wire.ConnectionView {
	t.Helper()
	return want[wire.ConnectionView](t, a.serve(a.request(t, http.MethodGet, "/connections/"+key, "")), http.StatusOK)
}

func names(accounts []wire.ConnectionAccount) (out []string) {
	for _, a := range accounts {
		out = append(out, a.Name)
	}
	return out
}

const pasted = "a-pasted-text"

// Somebody connects a key, gives it another name, connects a second one that reaches
// the same accounts, gives it one of them, and removes the first.
func TestAKeyForGitHubFromConnectingToRemoving(t *testing.T) {
	a := newApp(t)
	first := a.connect(t, "home", `"token":"`+pasted+`","connection":{"name":"Home","keep":false}`)
	if first.Name != "Home" || first.Kind != "token" || first.Problem != "" || !slices.Equal(names(first.Accounts), []string{"acme", "alice"}) || first.Reading == nil || first.Reading.EndedAt.IsZero() {
		t.Fatalf("connected %+v, want a token called Home that serves acme and alice", first)
	}
	renamed := a.connect(t, "home", `"connection":{"name":"At home","keep":true}`)
	if renamed.Name != "At home" || renamed.Version != first.Version {
		t.Errorf("with another name %+v, want the name new and the version %s", renamed, first.Version)
	}
	second := a.connect(t, "work", `"token":"`+pasted+`2","connection":{"name":"Work","keep":false}`)
	if len(second.Accounts) != 0 || len(second.AlsoReaches) != 2 || second.AlsoReaches[0].Connection != "home" || second.Problem != "accounts_have_a_key" {
		t.Fatalf("the second key %+v, want both accounts under also_reaches, served by home", second)
	}
	if v := want[wire.ConnectionView](t, a.serve(a.request(t, http.MethodPost, "/connections/work/take-account", `{"account":2}`)), http.StatusOK); !slices.Equal(names(v.Accounts), []string{"acme"}) || v.Problem != "" {
		t.Errorf("the second key %+v once it has acme, want it to serve that alone", v)
	}
	if v := a.connection(t, "home"); !slices.Equal(names(v.Accounts), []string{"alice"}) || len(v.AlsoReaches) != 1 || v.AlsoReaches[0].Name != "acme" || v.AlsoReaches[0].Connection != "work" {
		t.Errorf("the first key %+v, want it to keep alice and to say who serves acme", v)
	}
	refused(t, a.serve(a.request(t, http.MethodPost, "/connections/work/take-account", `{"account":77}`)), http.StatusConflict, "account_not_reached")
	refused(t, a.serve(a.request(t, http.MethodPost, "/connections/nobody/refresh", "")), http.StatusNotFound, "connection_unknown")

	refused(t, a.serve(a.request(t, http.MethodDelete, "/forges/home?version=1", "")), http.StatusConflict, "connection_changed")
	want[map[string]any](t, a.serve(a.request(t, http.MethodDelete, "/forges/home?version="+first.Version, "")), http.StatusOK)
	refused(t, a.serve(a.request(t, http.MethodGet, "/connections/home", "")), http.StatusNotFound, "connection_unknown")
	if v := want[httpwire.List[wire.ConnectionView]](t, a.serve(a.request(t, http.MethodGet, "/connections", "")), http.StatusOK); v.Total != 1 || v.Items[0].Key != "work" || len(v.Items[0].AlsoReaches) != 1 || v.Items[0].AlsoReaches[0].Connection != "" {
		t.Errorf("the list %+v, want work alone, which reaches alice too, whom no key serves now", v)
	}
	if known, err := a.store.Accounts(t.Context()); err != nil || len(known) != 2 {
		t.Errorf("accounts %+v, %v; want alice kept for another key of hers", known, err)
	}
}

// A file of settings has the keys without their text. In another manade each waits for its
// text there, and here each keeps the one it has.
func TestAFileOfSettingsHasTheKeysWithoutTheirText(t *testing.T) {
	a := newApp(t)
	home := a.connect(t, "home", `"token":"`+pasted+`","connection":{"name":"Home","keep":false}`)
	file := a.export(t)
	keys := []any{map[string]any{"key": "home", "name": "Home", "kind": "token"}}
	if got := file["tables"].(map[string]any)["connections"]; !reflect.DeepEqual(got, keys) {
		t.Fatalf("the file has the keys %v, want %v", got, keys)
	}

	other := newApp(t)
	if got := other.missing(t); !reflect.DeepEqual(got, [][]string{{"connections"}, {"served_repository"}, {"joined_host"}}) {
		t.Errorf("a new manade lacks %q, want all it cannot work without", got)
	}
	if w := other.bring(t, file); w.Code != http.StatusOK {
		t.Fatalf("the file was refused: %d %s", w.Code, w.Body)
	}
	if v := other.connection(t, "home"); v.Name != "Home" || v.Kind != "token" || v.Problem != "reconnect" {
		t.Errorf("the key of the file is %+v, want it to wait for its text", v)
	}
	if got := other.missing(t); !slices.ContainsFunc(got, func(g []string) bool { return g[0] == "connections" }) {
		t.Errorf("with a key that has no text manade lacks %q, want the key among it", got)
	}
	if v := other.connect(t, "home", `"token":"`+pasted+`","connection":{"name":"Home","keep":false}`); v.Problem != "" || len(v.Accounts) == 0 {
		t.Errorf("the key with its text is %+v, want it to serve", v)
	}
	if got := other.missing(t); slices.ContainsFunc(got, func(g []string) bool { return g[0] == "connections" }) {
		t.Errorf("with a key manade lacks %q, want no key among it", got)
	}

	a.connect(t, "work", `"token":"`+pasted+`2","connection":{"name":"Work","keep":false}`)
	keys[0].(map[string]any)["name"] = "At home"
	file["tables"].(map[string]any)["connections"] = keys
	if w := a.bring(t, file); w.Code != http.StatusOK {
		t.Fatalf("the file was refused: %d %s", w.Code, w.Body)
	}
	if v := a.connection(t, "home"); v.Name != "At home" || v.Version != home.Version || v.Problem != "" {
		t.Errorf("after the file the key is %+v, want its text kept and the name of the file", v)
	}
	if v := a.connection(t, "work"); v.Name != "Work" {
		t.Errorf("a key that the file lacks is %+v, want it to stay", v)
	}
	keys[0] = map[string]any{"key": "home", "name": "The App", "kind": "app"}
	if w := a.bring(t, file); w.Code != http.StatusOK {
		t.Fatalf("the file was refused: %d %s", w.Code, w.Body)
	}
	if v := a.connection(t, "home"); v.Name != "At home" || v.Kind != "token" {
		t.Errorf("a token that the file calls an App is %+v, want it as it was", v)
	}

	keys[0] = map[string]any{"key": "NO KEY", "name": "", "kind": "password"}
	w := a.bring(t, file)
	for _, field := range []string{"connections[0].key", "connections[0].name", "connections[0].kind"} {
		if w.Code != http.StatusBadRequest || !strings.Contains(w.Body.String(), field) {
			t.Errorf("a file with a key that is none answers %d %s, want %s named", w.Code, w.Body, field)
		}
	}
}

// missing is what manade says that it cannot work without.
func (a *app) missing(t *testing.T) [][]string {
	t.Helper()
	w := a.serve(a.request(t, http.MethodGet, "/settings/sections", ""))
	var got struct{ Missing [][]string }
	if err := json.Unmarshal(w.Body.Bytes(), &got); err != nil || w.Code != http.StatusOK {
		t.Fatalf("the sections answer %d %s", w.Code, w.Body)
	}
	return got.Missing
}

// The text of a key is in no answer, and only its right connects one.
func TestAKeysTextIsNowhere(t *testing.T) {
	a := newApp(t)
	a.connect(t, "home", `"token":"`+pasted+`","connection":{"name":"Home","keep":false}`)
	for _, path := range []string{"/connections", "/connections/home", "/settings/export", "/settings/changes"} {
		if w := a.serve(a.request(t, http.MethodGet, path, "")); w.Code != http.StatusOK || strings.Contains(w.Body.String(), pasted) {
			t.Errorf("%s answers %d, want no text of a key in it", path, w.Code)
		}
	}
	looks := a.newKey(t, "looks", access.RightView, access.RightSettings)
	for _, r := range []*http.Request{
		a.by(t, looks, http.MethodPost, "/forges/test", `{"key":"home","connection":{"name":"Home","keep":true}}`),
		a.by(t, looks, http.MethodPost, "/connections/home/refresh", ""),
		a.by(t, looks, http.MethodDelete, "/forges/home?version=1", ""),
	} {
		refused(t, a.serve(r), http.StatusForbidden, "auth_right_required")
	}
}

func TestEveryAnswerAboutAKeyHasItsShape(t *testing.T) {
	a := newApp(t)
	a.connect(t, "home", `"token":"`+pasted+`","connection":{"name":"Home","keep":false}`)
	httpwiretest.Contract(t, a.api.API, []httpwiretest.Case{
		{Row: "connections.list", Request: a.request(t, http.MethodGet, "/connections?limit=1", "")},
		{Row: "connections.get", Request: a.request(t, http.MethodGet, "/connections/home", "")},
		{Row: "connections.get", Request: a.request(t, http.MethodGet, "/connections/nobody", "")},
		{Row: "connections.refresh", Request: a.request(t, http.MethodPost, "/connections/home/refresh", "")},
		{Row: "connections.take_account", Request: a.request(t, http.MethodPost, "/connections/home/take-account", `{"account":1}`)},
		{Row: "connections.take_account", Request: a.request(t, http.MethodPost, "/connections/home/take-account", `{"account":9}`)},
		{Row: "forge.test", Request: a.request(t, http.MethodPost, "/forges/test", `{"key":"home","connection":{"name":"","keep":true}}`)},
	})
}

// Two pages of a list hold all of it once, forward and back.
func TestAListInPages(t *testing.T) {
	a := newApp(t)
	for _, key := range []string{"a", "b", "c", "d", "e"} {
		if ok, err := a.store.SaveConnection(t.Context(), &store.Actor{}, &store.Credential{Key: key, Name: key, Kind: store.CredentialToken, Binding: 5, Sealed: "sealed"}, 0); !ok || err != nil {
			t.Fatal(ok, err)
		}
	}
	keys := func(l httpwire.List[wire.ConnectionView]) (out string) {
		for i := range l.Items {
			out += string(l.Items[i].Key)
		}
		return out
	}
	read := func(query string) httpwire.List[wire.ConnectionView] {
		t.Helper()
		return want[httpwire.List[wire.ConnectionView]](t, a.serve(a.request(t, http.MethodGet, "/connections?limit=2"+query, "")), http.StatusOK)
	}
	one := read("")
	two := read("&cursor=" + one.NextCursor)
	three := read("&cursor=" + two.NextCursor)
	back := read("&cursor=" + three.PrevCursor)
	if got := []string{keys(one), keys(two), keys(three), keys(back)}; !slices.Equal(got, []string{"ab", "cd", "e", "cd"}) || three.NextCursor != "" || one.PrevCursor != "" || three.Offset != 4 || three.Total != 5 {
		t.Errorf("pages %q, the last from %d of %d; want ab, cd, e and back to cd", got, three.Offset, three.Total)
	}
}

// The name that a key for GitHub has in the API stands in status.get and in the metrics,
// so it is a plain one.
func TestTheNameOfAKeyIsPlain(t *testing.T) {
	a := newApp(t)
	for _, key := range []string{"My key", "ghp/1", strings.Repeat("a", 129)} {
		refused(t, a.serve(a.request(t, http.MethodPost, "/forges/test", `{"key":"`+key+`","token":"`+pasted+`","connection":{"name":"Home","keep":false}}`)), http.StatusUnprocessableEntity, "connection_invalid")
	}
}
