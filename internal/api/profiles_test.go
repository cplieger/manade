package api_test

import (
	"encoding/json"
	"net/http"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/cplieger/access"
	"github.com/cplieger/go/httpwire"
	"github.com/cplieger/go/httpwire/httpwiretest"
	"github.com/cplieger/manade/internal/config"
	"github.com/cplieger/manade/internal/hostapi"
	"github.com/cplieger/manade/internal/pool"
	"github.com/cplieger/manade/internal/wire"
)

func (a *app) profile(t *testing.T, name string) wire.ProfileView {
	t.Helper()
	return want[wire.ProfileView](t, a.serve(a.request(t, http.MethodGet, "/profiles/"+name, "")), http.StatusOK)
}

// valueOf is v as a body has it.
func valueOf(t *testing.T, v any) string {
	t.Helper()
	b, err := json.Marshal(map[string]any{"value": v})
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

// Somebody adds a kind of job, sets it, and takes it away once nobody uses it.
func TestAKindOfJobFromAddingToTakingAway(t *testing.T) {
	a := newApp(t)
	w := a.serve(a.request(t, http.MethodPost, "/profiles", `{"name":"large"}`))
	p := want[wire.ProfileView](t, w, http.StatusCreated)
	if p.Name != "large" || p.Tag == "" || !slices.Equal(p.Value.Hosts, []string{"*"}) || p.Value.Image != "base" || !p.Running || w.Header().Get("Location") != "/api/profiles/large" {
		t.Fatalf("added %+v at %q, want large with the usual settings", p, w.Header().Get("Location"))
	}
	refused(t, a.serve(a.request(t, http.MethodPost, "/profiles", `{"name":"large"}`)), http.StatusConflict, "profile_name_in_use")
	refused(t, a.serve(a.request(t, http.MethodPost, "/profiles", `{"name":"Not This"}`)), http.StatusBadRequest, "invalid_body")

	v := p.Value
	v.MilliCPUs = 4000
	saved := want[wire.ProfileView](t, a.serve(a.tagged(t, http.MethodPut, "/profiles/large", p.Tag, valueOf(t, v))), http.StatusOK)
	if saved.Value.MilliCPUs != 4000 || saved.Tag == p.Tag {
		t.Errorf("saved %+v, want 4000 under a new tag", saved)
	}
	v.Hosts = []string{"nobody"}
	w = a.serve(a.tagged(t, http.MethodPut, "/profiles/large", saved.Tag, valueOf(t, v)))
	if e, err := httpwire.DecodeEnvelope(w.Body.Bytes()); err != nil || len(e.Fields) != 1 || e.Fields[0].Path != "value.hosts[0]" || e.Fields[0].Code != "host_unknown" {
		t.Errorf("on a machine that is not there: %d %s, want its field refused", w.Code, w.Body)
	}

	a.connect(t, "home", `"token":"`+pasted+`","connection":{"name":"Home","keep":false}`)
	a.saved(t, func(s *config.Settings) {
		s.Repositories = map[string]config.Repository{"github:11": {DefaultProfile: "default"}}
	})
	if got := a.profile(t, "large").State; len(got.Serves) != 1 || got.Serves[0] != (wire.RepositoryName{ID: 11, Name: "alice/app"}) || len(got.Leaving) != 0 {
		t.Errorf("large %+v, want it to serve alice/app", got)
	}
	w = a.serve(a.tagged(t, http.MethodDelete, "/profiles/large", saved.Tag, ""))
	refused(t, w, http.StatusConflict, "profile_in_use")
	if !strings.Contains(w.Body.String(), `"by":["alice/app"]`) {
		t.Errorf("answered %s, want the repository that uses it", w.Body)
	}
	v.Hosts, v.Access = []string{"*"}, nil
	saved = want[wire.ProfileView](t, a.serve(a.tagged(t, http.MethodPut, "/profiles/large", saved.Tag, valueOf(t, v))), http.StatusOK)
	if len(saved.State.Leaving) != 1 || len(saved.State.Serves) != 0 {
		t.Errorf("for no repository %+v, want alice/app leaving", saved.State)
	}
	refused(t, a.serve(a.tagged(t, http.MethodDelete, "/profiles/large", saved.Tag, "")), http.StatusConflict, "profile_in_use")
	rows, err := a.store.GitHub(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	out := outOf(&rows, "large")
	if err := a.store.Settle(t.Context(), out, out, time.Now()); err != nil {
		t.Fatal(err)
	}
	if w := a.serve(a.tagged(t, http.MethodDelete, "/profiles/large", saved.Tag, "")); w.Code != http.StatusNoContent {
		t.Errorf("taken away: %d %s, want 204", w.Code, w.Body)
	}
	refused(t, a.serve(a.request(t, http.MethodGet, "/profiles/large", "")), http.StatusNotFound, "profile_not_found")
}

// Only who may run commands on a machine makes a kind of job that is as good as it, or
// changes one.
func TestAKindOfJobAsGoodAsTheMachine(t *testing.T) {
	a := newApp(t)
	a.saved(t, func(s *config.Settings) {
		h := s.Hosts["default"]
		h.Egress = config.Egress{Open: true, Internet: true}
		s.Hosts["default"] = h
		p := s.Profiles["default"]
		p.Access = nil
		s.Profiles["default"] = p
	})
	key := a.newKey(t, "settings", access.RightView, access.RightSettings)
	p := a.profile(t, "default")
	for name, change := range map[string]func(*config.Profile){
		"all rights": func(p *config.Profile) { p.Privileged = true },
		"its Docker": func(p *config.Profile) { p.DockerSocket = true },
		"a folder": func(p *config.Profile) {
			p.Mounts = []config.Mount{{Source: "/srv/cache", Target: "/cache", ReadOnly: true}}
		},
		"a kernel's modules": func(p *config.Profile) { p.Capabilities = []string{"SYS_MODULE"} },
	} {
		v := p.Value
		change(&v)
		save := a.by(t, key, http.MethodPut, "/profiles/default", valueOf(t, v))
		save.Header.Set("If-Match", `"`+p.Tag+`"`)
		if w := a.serve(save); w.Code != http.StatusForbidden || !strings.Contains(w.Body.String(), "right_missing") {
			t.Errorf("%s without the right: %d %s, want it refused", name, w.Code, w.Body)
		}
		p = want[wire.ProfileView](t, a.serve(a.tagged(t, http.MethodPut, "/profiles/default", p.Tag, valueOf(t, v))), http.StatusOK)
	}
	usual := p.Value
	usual.Privileged, usual.DockerSocket, usual.Capabilities, usual.Mounts = false, false, nil, []config.Mount{{Source: "cache", Target: "/cache"}}
	save := a.by(t, key, http.MethodPut, "/profiles/default", valueOf(t, usual))
	save.Header.Set("If-Match", `"`+p.Tag+`"`)
	if w := a.serve(save); w.Code != http.StatusOK {
		t.Errorf("back to the usual rights, with a volume: %d %s, want it saved", w.Code, w.Body)
	}
}

// A kind of job says where it is ready, and why it runs nowhere.
func TestWhereAKindOfJobRuns(t *testing.T) {
	a := newApp(t)
	ready := func(name string, serving, up bool) pool.HostView {
		return pool.HostView{Host: name, Serving: serving, State: pool.HostReady, Status: &hostapi.Status{Profiles: []hostapi.ProfileStatus{{Name: "default", Ready: up}}}}
	}
	a.pool.now.Hosts = []pool.HostView{ready("a", true, true), ready("b", true, false), ready("c", false, true)}
	if got := a.profile(t, "default").State; !slices.Equal(got.ReadyOn, []string{"a"}) || len(got.Stopped) != 0 {
		t.Errorf("ready on %q, stopped by %v; want a alone, and nothing against it", got.ReadyOn, got.Stopped)
	}
	a.stored(t, "profiles", "$.default.container.memory_bytes", `"much"`)
	got := a.profile(t, "default")
	if !slices.Equal(got.Invalid, []string{"container.memory_bytes"}) || len(got.State.Stopped) == 0 || got.State.Stopped[0].Path != "profiles[default].container.memory_bytes" {
		t.Errorf("%+v, want the field that this version cannot read named, and the kind stopped by it", got)
	}
}

func TestEveryAnswerAboutAKindOfJobHasItsShape(t *testing.T) {
	a := newApp(t)
	p := a.profile(t, "default")
	httpwiretest.Contract(t, a.api, []httpwiretest.Case{
		{Row: "profiles.list", Request: a.request(t, http.MethodGet, "/profiles?limit=1", "")},
		{Row: "profiles.get", Request: a.request(t, http.MethodGet, "/profiles/default", "")},
		{Row: "profiles.create", Request: a.request(t, http.MethodPost, "/profiles", `{"name":"large"}`)},
		{Row: "profiles.save", Request: a.tagged(t, http.MethodPut, "/profiles/default", p.Tag, valueOf(t, p.Value))},
		{Row: "profiles.delete", Request: a.tagged(t, http.MethodDelete, "/profiles/default", "old", "")},
	})
}
