package api_test

import (
	"context"
	"net/http"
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
		{Row: "repositories.save", Request: a.tagged(t, http.MethodPut, "/repositories/11", tag, `{"value":{"served":true,"default_profile":"default","write_variable":true}}`)},
	})
}
