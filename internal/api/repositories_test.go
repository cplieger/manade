package api_test

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"

	"github.com/cplieger/go/httpwire"
	"github.com/cplieger/go/httpwire/httpwiretest"
	"github.com/cplieger/go/sqlitestore"
	"github.com/cplieger/manade/internal/config"
	"github.com/cplieger/manade/internal/pool"
	"github.com/cplieger/manade/internal/serving"
	"github.com/cplieger/manade/internal/store"
	"github.com/cplieger/manade/internal/wire"
)

// stored writes value at path of a section's text, as another version saved it.
func (a *app) stored(t *testing.T, section, path, value string) {
	t.Helper()
	a.saved(t, written)
	if err := a.store.DB().Save(t.Context(), func(ctx context.Context, tx *sqlitestore.Tx) error {
		_, err := tx.ExecContext(ctx, `update settings_sections set body = json_set(body, ?, json(?)) where name = ?`, path, value, section)
		return err
	}); err != nil {
		t.Fatal(err)
	}
}

// outOf are the rows of the kind of job profile, as the pool names them.
func outOf(g *store.GitHub, profile string) (out []serving.Out) {
	for _, r := range g.Serves {
		if r.Profile == profile {
			out = append(out, serving.Out{Profile: r.Profile, Repository: r.Repository, Account: r.Account})
		}
	}
	return out
}

func (a *app) repository(t *testing.T, id string) wire.RepositoryView {
	t.Helper()
	return want[wire.RepositoryView](t, a.serve(a.request(t, http.MethodGet, "/repositories/"+id, "")), http.StatusOK)
}

// Somebody has manade run a repository's jobs, and no longer.
func TestARepositoryFromServingToLeaving(t *testing.T) {
	a := newApp(t)
	refused(t, a.serve(a.request(t, http.MethodGet, "/repositories/11", "")), http.StatusNotFound, "repository_not_found")
	a.connect(t, "home", `"token":"`+pasted+`","connection":{"name":"Home","keep":false}`)
	list := want[httpwire.List[wire.RepositoryView]](t, a.serve(a.request(t, http.MethodGet, "/repositories", "")), http.StatusOK)
	if len(list.Items) != 2 || list.Items[0].Name != "acme/api" || list.Items[1].Name != "alice/app" {
		t.Fatalf("the list %+v, want acme/api and alice/app", list)
	}
	r := list.Items[1]
	if r.ID != 11 || r.Tag == "" || !r.Reached || !r.Private || r.Value.Served || len(r.State.Profiles) != 0 {
		t.Fatalf("%+v, want it reached and not served", r)
	}
	w := a.serve(a.tagged(t, http.MethodPut, "/repositories/11", r.Tag, `{"value":{"served":true,"default_profile":"nobody","write_variable":true}}`))
	if e, err := httpwire.DecodeEnvelope(w.Body.Bytes()); err != nil || len(e.Fields) != 1 || e.Fields[0].Path != "value.default_profile" {
		t.Errorf("with a kind of job that is not there: %d %s, want its field refused", w.Code, w.Body)
	}
	served := want[wire.RepositoryView](t, a.serve(a.tagged(t, http.MethodPut, "/repositories/11", r.Tag, `{"value":{"served":true,"default_profile":"default","write_variable":true}}`)), http.StatusOK)
	if !served.Value.Served || !slices.Equal(served.State.Profiles, []string{"default"}) || served.Tag == r.Tag || !served.Running {
		t.Errorf("served %+v, want it to use default", served)
	}
	refused(t, a.serve(a.tagged(t, http.MethodPut, "/repositories/11", r.Tag, `{"value":{"served":false,"default_profile":"","write_variable":false}}`)), http.StatusPreconditionFailed, "stale_version")

	a.pool.now.Repos = []pool.RepoStatus{{Repo: "repo/1/11", Route: pool.RouteStatus{Variable: "MANADE_RUNNER", Value: "small", State: "hand_set"}}}
	a.pool.now.Stops = []pool.Stop{{Repo: "repo/1/11", Profile: "default", Queued: 1, Assigned: 2}}
	left := want[wire.RepositoryView](t, a.serve(a.tagged(t, http.MethodPut, "/repositories/11", served.Tag, `{"value":{"served":false,"default_profile":"","write_variable":false}}`)), http.StatusOK)
	if left.Value.Served || len(left.State.Profiles) != 0 || len(left.State.Leaving) != 1 || left.State.Leaving[0].Jobs != 3 || left.State.Leaving[0].Ended || left.State.Leaving[0].Since.IsZero() {
		t.Errorf("no longer served %+v, want default left with three jobs", left)
	}
	if v := left.State.Variable; v == nil || v.Name != "MANADE_RUNNER" || v.State != "hand_set" {
		t.Errorf("its variable %+v, want it as the pool saw it", v)
	}
	if left.Tag == "" || left.Tag == r.Tag || left.Tag == served.Tag {
		t.Errorf("tags %q, %q and %q; want a new one for each state", r.Tag, served.Tag, left.Tag)
	}
}

// A repository that no key reaches any more is there while it is served, so that
// somebody can end that.
func TestARepositoryThatNoKeyReaches(t *testing.T) {
	a := newApp(t)
	a.saved(t, func(s *config.Settings) {
		s.Repositories = map[string]config.Repository{"github:99": {DefaultProfile: "default"}}
	})
	r := a.repository(t, "99")
	if r.Reached || r.Name != "" || !r.Value.Served {
		t.Errorf("%+v, want it served and not reached", r)
	}
	w := a.serve(a.tagged(t, http.MethodDelete, "/profiles/default", a.profile(t, "default").Tag, ""))
	refused(t, w, http.StatusConflict, "profile_in_use")
	if !strings.Contains(w.Body.String(), `"by":["github:99"]`) {
		t.Errorf("its kind of job taken away: %s, want the repository named", w.Body)
	}
	for range 2 { // the second is the first once more, after a lost answer
		left := want[wire.RepositoryView](t, a.serve(a.tagged(t, http.MethodPut, "/repositories/99", r.Tag, `{"value":{"served":false,"default_profile":"","write_variable":false}}`)), http.StatusOK)
		if left.ID != 99 || left.Value.Served || left.Reached {
			t.Errorf("no longer served %+v, want nothing left of it", left)
		}
	}
	refused(t, a.serve(a.tagged(t, http.MethodPut, "/repositories/99", r.Tag, `{"value":{"served":true,"default_profile":"default","write_variable":false}}`)), http.StatusNotFound, "repository_not_found")
	if known, err := a.store.Settings(t.Context()); err != nil || len(known.Settings.Repositories) != 0 {
		t.Errorf("%+v, %v; want it gone", known.Settings.Repositories, err)
	}
}

func TestEveryAnswerAboutARepositoryHasItsShape(t *testing.T) {
	a := newApp(t)
	a.connect(t, "home", `"token":"`+pasted+`","connection":{"name":"Home","keep":false}`)
	tag := a.repository(t, "11").Tag
	httpwiretest.Contract(t, a.api.API, []httpwiretest.Case{
		{Row: "repositories.list", Request: a.request(t, http.MethodGet, "/repositories?limit=1", "")},
		{Row: "repositories.get", Request: a.request(t, http.MethodGet, "/repositories/11", "")},
		{Row: "repositories.save_many", Request: a.request(t, http.MethodPost, "/repositories/save-many", `{"items":[{"id":11,"tag":"`+tag+`","value":{"served":false,"default_profile":"","write_variable":false}}]}`)},
		{Row: "repositories.save", Request: a.tagged(t, http.MethodPut, "/repositories/11", tag, `{"value":{"served":true,"default_profile":"default","write_variable":true}}`)},
	})
}

// The page of the repositories: by account, by name, and which of them are served, each
// with its number.
func TestTheRepositoriesThatSomebodyLooksFor(t *testing.T) {
	a := newApp(t)
	a.connect(t, "home", `"token":"`+pasted+`","connection":{"name":"Home","keep":false}`)
	r := a.repository(t, "11")
	want[wire.RepositoryView](t, a.serve(a.tagged(t, http.MethodPut, "/repositories/11", r.Tag, `{"value":{"served":true,"default_profile":"default","write_variable":true}}`)), http.StatusOK)
	if r.Account != "alice" || r.AccountID == 0 {
		t.Errorf("alice/app is of %q, %d", r.Account, r.AccountID)
	}
	for query, names := range map[string][]string{
		"":                            {"acme/api", "alice/app"},
		"?q=ALICE":                    {"alice/app"},
		"?q=api+acme":                 {"acme/api"},
		"?account=acme":               {"acme/api"},
		"?account=acme&account=alice": {"acme/api", "alice/app"},
		"?served=true":                {"alice/app"},
		"?served=false":               {"acme/api"},
		"?served=true&account=acme":   {},
		"?served=true&served=false":   {"acme/api", "alice/app"},
	} {
		l := want[httpwire.List[wire.RepositoryView]](t, a.serve(a.request(t, http.MethodGet, "/repositories"+query, "")), http.StatusOK)
		got := []string{}
		for i := range l.Items {
			got = append(got, l.Items[i].Name)
		}
		if !slices.Equal(got, names) || l.Total != int64(len(names)) {
			t.Errorf("%s: %q of %d, want %q", query, got, l.Total, names)
		}
	}
	w := a.serve(a.request(t, http.MethodGet, "/repositories?served=true&counts=true", ""))
	if s := w.Body.String(); w.Code != http.StatusOK || !strings.Contains(s, `"counts":{"account":{"alice":1},"served":{"false":1,"true":1}}`) {
		t.Errorf("the numbers behind the filters: %d %s", w.Code, s)
	}
}

// Several repositories are saved together or not at all, and each refusal names its row.
func TestSeveralRepositoriesInOneSave(t *testing.T) {
	a := newApp(t)
	a.connect(t, "home", `"token":"`+pasted+`","connection":{"name":"Home","keep":false}`)
	api, app := a.repository(t, "21"), a.repository(t, "11")
	item := func(r wire.RepositoryView, tag, profile string) string {
		return fmt.Sprintf(`{"id":%d,"tag":%q,"value":{"served":%t,"default_profile":%q,"write_variable":false}}`, r.ID, tag, profile != "", profile)
	}
	send := func(items ...string) *httptest.ResponseRecorder {
		return a.serve(a.request(t, http.MethodPost, "/repositories/save-many", `{"items":[`+strings.Join(items, ",")+`]}`))
	}
	fields := func(w *httptest.ResponseRecorder) (out []string) {
		e, err := httpwire.DecodeEnvelope(w.Body.Bytes())
		if err != nil {
			t.Fatalf("%d %s: %v", w.Code, w.Body, err)
		}
		for _, f := range e.Fields {
			out = append(out, f.Path+" "+string(f.Code))
		}
		return out
	}
	unsaved := func(why string) {
		t.Helper()
		if known, err := a.store.Settings(t.Context()); err != nil || len(known.Settings.Repositories) != 0 {
			t.Errorf("%s: %+v, %v; want nothing saved", why, known.Settings.Repositories, err)
		}
	}

	if w := send(item(app, app.Tag, "default"), item(api, "old", "default")); w.Code != http.StatusPreconditionFailed || !slices.Equal(fields(w), []string{"items[1].tag row_stale"}) {
		t.Errorf("with an old tag: %d %s", w.Code, w.Body)
	}
	unsaved("with an old tag")
	if w := send(item(app, app.Tag, "default"), item(api, api.Tag, "nobody")); w.Code != http.StatusBadRequest || len(fields(w)) != 1 || !strings.HasPrefix(fields(w)[0], "items[1].value.default_profile ") {
		t.Errorf("with a kind of job that is not there: %d %s", w.Code, w.Body)
	}
	unsaved("with a kind of job that is not there")
	if w := send(item(app, app.Tag, "default"), item(app, app.Tag, "")); w.Code != http.StatusBadRequest || !slices.Equal(fields(w), []string{"items[1].id duplicate"}) {
		t.Errorf("one twice: %d %s", w.Code, w.Body)
	}
	if w := send(item(app, app.Tag, "default"), item(wire.RepositoryView{ID: 77}, "any", "default")); w.Code != http.StatusBadRequest || !slices.Equal(fields(w), []string{"items[1].id unknown"}) {
		t.Errorf("one that is not there: %d %s", w.Code, w.Body)
	}
	unsaved("one that is not there")
	if w := send(item(wire.RepositoryView{ID: 77}, "any", "default"), item(api, "old", "default")); w.Code != http.StatusPreconditionFailed || !slices.Equal(fields(w), []string{"items[1].tag row_stale", "items[0].id unknown"}) {
		t.Errorf("one that is not there beside an old tag: %d %s", w.Code, w.Body)
	}
	unsaved("one that is not there beside an old tag")

	both := want[wire.SavedRepositories](t, send(item(app, app.Tag, "default"), item(api, api.Tag, "default")), http.StatusOK).Items
	if len(both) != 2 || both[0].ID != app.ID || both[1].ID != api.ID || !both[0].Value.Served || !both[1].Value.Served || both[0].Tag == app.Tag || both[1].Tag == api.Tag || both[0].Tag == both[1].Tag {
		t.Errorf("both saved: %+v", both)
	}
	if w := send(item(app, app.Tag, "default"), item(api, api.Tag, "default")); w.Code != http.StatusPreconditionFailed || len(fields(w)) != 2 {
		t.Errorf("the same once more: %d %s", w.Code, w.Body)
	}
	one := want[wire.SavedRepositories](t, send(item(app, both[0].Tag, "")), http.StatusOK).Items
	if len(one) != 1 || one[0].Value.Served || !a.repository(t, "21").Value.Served {
		t.Errorf("one taken out: %+v, want the other one kept", one)
	}
}
