package api_test

import (
	"net/http"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/cplieger/forgeapi/v3"
	"github.com/cplieger/forgeapi/v3/github/githubtest"
	"github.com/cplieger/go/httpwire"
	"github.com/cplieger/go/httpwire/httpwiretest"
	"github.com/cplieger/manade/internal/config"
	"github.com/cplieger/manade/internal/serving"
	"github.com/cplieger/manade/internal/wire"
)

func (a *app) account(t *testing.T, id string) wire.GitHubAccountView {
	t.Helper()
	return want[wire.GitHubAccountView](t, a.serve(a.request(t, http.MethodGet, "/accounts/"+id, "")), http.StatusOK)
}

// Somebody has manade serve every repository of an account, and later only one of them.
func TestAnAccountWithAllItsRepositories(t *testing.T) {
	a := newApp(t)
	refused(t, a.serve(a.request(t, http.MethodGet, "/accounts/1", "")), http.StatusNotFound, "account_not_found")
	alices := forgeapi.Owner{Login: "alice", ForgeID: 1, Kind: forgeapi.OwnerUser}
	a.github.fake.AddRepo(&githubtest.Repo{ID: 12, Name: "web", Owner: alices}) // for everybody to see
	a.github.fake.AddRepo(&githubtest.Repo{ID: 13, Name: "old", Owner: alices, Private: true, Archived: true})
	a.connect(t, "home", `"token":"`+pasted+`","connection":{"name":"Home","keep":false}`)
	list := want[httpwire.List[wire.GitHubAccountView]](t, a.serve(a.request(t, http.MethodGet, "/accounts", "")), http.StatusOK)
	if len(list.Items) != 2 || list.Items[0].Name != "acme" || !list.Items[0].Organization || list.Items[0].RunnerGroups == "" || list.Items[1].Name != "alice" || list.Items[1].Organization || list.Items[1].RunnerGroups != "" {
		t.Fatalf("the list %+v, want the organization acme and alice", list)
	}
	alice := list.Items[1]
	if alice.ID != 1 || alice.Tag == "" || alice.Connection != "home" || alice.Private != 1 || alice.Served != 0 || alice.Value.AllRepositories {
		t.Fatalf("%+v, want one repository of the key home, not served", alice)
	}
	w := a.serve(a.tagged(t, http.MethodPut, "/accounts/1", alice.Tag, `{"value":{"all_repositories":true,"default_profile":"nobody","write_variable":true}}`))
	if e, err := httpwire.DecodeEnvelope(w.Body.Bytes()); err != nil || len(e.Fields) != 1 || e.Fields[0].Path != "value.default_profile" {
		t.Errorf("with a kind of job that is not there: %d %s, want its field refused", w.Code, w.Body)
	}
	all := want[wire.GitHubAccountView](t, a.serve(a.tagged(t, http.MethodPut, "/accounts/1", alice.Tag, `{"value":{"all_repositories":true,"default_profile":"default","write_variable":true}}`)), http.StatusOK)
	if !all.Value.AllRepositories || all.Served != 1 || all.Tag == alice.Tag || !all.Running {
		t.Errorf("%+v, want its repository served", all)
	}
	if r := a.repository(t, "11"); r.Value.Served || !r.ByAccount || !slices.Equal(r.State.Profiles, []string{"default"}) {
		t.Errorf("its repository %+v, want it served by the account's word alone", r)
	}
	if r := a.repository(t, "12"); r.Private || r.ByAccount || len(r.State.Profiles) != 0 {
		t.Errorf("her public repository %+v, want it not served", r)
	}
	if r := a.repository(t, "13"); !r.Archived || r.ByAccount || len(r.State.Profiles) != 0 {
		t.Errorf("her archived repository %+v, want it not served", r)
	}
	if r := a.repository(t, "21"); r.ByAccount || len(r.State.Profiles) != 0 {
		t.Errorf("acme's repository %+v, want it left alone", r)
	}
	refused(t, a.serve(a.tagged(t, http.MethodPut, "/accounts/1", alice.Tag, `{"value":{"all_repositories":false,"default_profile":"","write_variable":false}}`)), http.StatusPreconditionFailed, "stale_version")
	gone := a.serve(a.tagged(t, http.MethodDelete, "/profiles/default", a.profile(t, "default").Tag, ""))
	refused(t, gone, http.StatusConflict, "profile_in_use")
	if !strings.Contains(gone.Body.String(), `"alice/*"`) {
		t.Errorf("its kind of job taken away: %s, want the account named", gone.Body)
	}
	few := want[wire.GitHubAccountView](t, a.serve(a.tagged(t, http.MethodPut, "/accounts/1", all.Tag, `{"value":{"all_repositories":false,"default_profile":"","write_variable":false}}`)), http.StatusOK)
	if few.Value.AllRepositories || few.Served != 0 {
		t.Errorf("%+v, want none served any more", few)
	}
	if r := a.repository(t, "11"); r.ByAccount || len(r.State.Profiles) != 0 || len(r.State.Leaving) != 1 {
		t.Errorf("its repository %+v, want it leaving", r)
	}
}

// An account that no key reaches, such as one of a file of settings, is there while the
// settings name it.
func TestAnAccountThatNoKeyReaches(t *testing.T) {
	a := newApp(t)
	a.saved(t, func(s *config.Settings) {
		s.Accounts = map[string]config.Repository{"github:99": {DefaultProfile: "default"}}
	})
	was := a.account(t, "99")
	if was.Name != "" || was.Connection != "" || !was.Value.AllRepositories {
		t.Errorf("%+v, want it with its settings alone", was)
	}
	w := a.serve(a.tagged(t, http.MethodDelete, "/profiles/default", a.profile(t, "default").Tag, ""))
	refused(t, w, http.StatusConflict, "profile_in_use")
	if !strings.Contains(w.Body.String(), `"by":["github:99/*"]`) {
		t.Errorf("its kind of job taken away: %s, want the account named", w.Body)
	}
	for range 2 { // the second is the first once more, after a lost answer
		left := want[wire.GitHubAccountView](t, a.serve(a.tagged(t, http.MethodPut, "/accounts/99", was.Tag, `{"value":{"all_repositories":false,"default_profile":"","write_variable":false}}`)), http.StatusOK)
		if left.ID != 99 || left.Value.AllRepositories {
			t.Errorf("%+v, want nothing left of it", left)
		}
	}
	refused(t, a.serve(a.tagged(t, http.MethodPut, "/accounts/99", was.Tag, `{"value":{"all_repositories":true,"default_profile":"default","write_variable":false}}`)), http.StatusNotFound, "account_not_found")
}

func TestEveryAnswerAboutAnAccountHasItsShape(t *testing.T) {
	a := newApp(t)
	a.connect(t, "home", `"token":"`+pasted+`","connection":{"name":"Home","keep":false}`)
	tag := a.account(t, "2").Tag
	httpwiretest.Contract(t, a.api.API, []httpwiretest.Case{
		{Row: "accounts.list", Request: a.request(t, http.MethodGet, "/accounts?limit=1", "")},
		{Row: "accounts.get", Request: a.request(t, http.MethodGet, "/accounts/2", "")},
		{Row: "accounts.save", Request: a.tagged(t, http.MethodPut, "/accounts/2", tag, `{"value":{"all_repositories":true,"default_profile":"default","write_variable":true}}`)},
	})
}

// The API names each way that an organization can be served.
func TestTheRunnerGroupsOfTheAPI(t *testing.T) {
	for _, use := range []serving.GroupUse{serving.GroupsUsed, serving.GroupsNoRight, serving.GroupsNotInPlan, serving.GroupsUnknown} {
		if !slices.Contains(wire.RunnerGroups("").Values(), string(use)) {
			t.Errorf("the API has no word %q", use)
		}
	}
}

// Somebody who unticks the last account has nothing served any more, so manade says that it
// lacks a repository again.
func TestAnAccountThatIsUntickedIsMissing(t *testing.T) {
	a := newApp(t)
	a.connect(t, "home", `"token":"`+pasted+`","connection":{"name":"Home","keep":false}`)
	lacks := func() bool {
		return slices.ContainsFunc(a.missing(t), func(g []string) bool { return slices.Equal(g, []string{"served_repository"}) })
	}
	for _, all := range []bool{true, false} {
		tag := want[wire.GitHubAccountView](t, a.serve(a.request(t, http.MethodGet, "/accounts/1", "")), http.StatusOK).Tag
		body := `{"value":{"all_repositories":` + strconv.FormatBool(all) + `,"default_profile":"default","write_variable":true}}`
		want[wire.GitHubAccountView](t, a.serve(a.tagged(t, http.MethodPut, "/accounts/1", tag, body)), http.StatusOK)
		if lacks() == all {
			t.Errorf("with the account ticked: %t, manade lacks a repository: %t", all, all)
		}
	}
}
