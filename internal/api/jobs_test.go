package api_test

import (
	"errors"
	"fmt"
	"net/http"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/cplieger/access"
	"github.com/cplieger/go/health/v2"
	"github.com/cplieger/go/httpwire"
	"github.com/cplieger/go/httpwire/httpwiretest"
	"github.com/cplieger/manade/internal/config"
	"github.com/cplieger/manade/internal/github"
	"github.com/cplieger/manade/internal/hostapi"
	"github.com/cplieger/manade/internal/pool"
	"github.com/cplieger/manade/internal/signin"
	"github.com/cplieger/manade/internal/store"
	"github.com/cplieger/manade/internal/wire"
)

// atWork has the pool run job 1, no longer see the machine of job 2, and wait with job 3,
// which GitHub has given to it, and with one that GitHub still has.
func (a *app) atWork(t *testing.T) {
	t.Helper()
	if err := a.store.UpdateHistory(t.Context(), func(h *store.HistoryTx) error {
		at := func(r store.Run) error {
			r.Scope, r.Profile, r.SeenAt, r.RunID = "alice/app", "default", ended, 70
			r.Repository = "alice/app"
			return h.PutRun(&r)
		}
		return errors.Join(
			at(store.Run{ID: 1, Job: "test", Runner: "r1", Host: "default", QueuedAt: ended, StartedAt: ended.Add(time.Second)}),
			at(store.Run{ID: 2, Job: "build", Runner: "r2", Host: "gone", QueuedAt: ended.Add(-time.Hour), StartedAt: ended}),
			at(store.Run{ID: 3, Job: "lint", QueuedAt: ended.Add(time.Minute)}),
			at(store.Run{ID: 4, Job: "old", Result: "failed", EndedAt: ended}),
		)
	}); err != nil {
		t.Fatal(err)
	}
	set := github.ScaleSet{Scope: "repo/5/12", Name: "alice/app", Profile: "default"}
	a.pool.now.Repos = []pool.RepoStatus{{Repo: "repo/5/12", Name: "alice/app"}, {Repo: "repo/5/13", Name: "alice/web"}}
	a.pool.now.Busy = []pool.BusyRunner{{Name: "r1", Endable: true}, {Name: "r2"}}
	a.pool.now.Waiting = []pool.Waiting{
		{ScaleSet: set, Repo: "repo/5/12", Name: "deploy", RunID: 71, Created: ended.Add(2 * time.Minute), Reason: "scope_not_served", Detail: "held_by_other_pool", HeldBy: "other"},
		{ScaleSet: github.ScaleSet{Scope: "repo/5/13", Name: "alice/web", Profile: "default"}, Assigned: true, Reason: "starting"},
		{ScaleSet: set, Assigned: true, Reason: "waiting_for_slot", Hosts: []pool.HostWait{{Host: "default", Reason: "full", Runners: 4, Limit: 4}}},
	}
}

func (a *app) jobs(t *testing.T, query string) (out []string) {
	t.Helper()
	l := want[httpwire.List[wire.JobView]](t, a.serve(a.request(t, http.MethodGet, "/jobs"+query, "")), http.StatusOK)
	for i := range l.Items {
		j := &l.Items[i]
		why := ""
		if j.Waits != nil {
			why = fmt.Sprint(" ", j.Waits.Reason, " ", j.Waits.HeldBy, len(j.Waits.Hosts))
		}
		out = append(out, fmt.Sprint(j.ID, " ", strings.TrimPrefix(j.Repository, "alice/"), "/", j.Job, " ", j.State, why))
	}
	return out
}

// Those that run come first, then the oldest, each with why it waits.
func TestTheJobsThatRunOrWait(t *testing.T) {
	a := newApp(t)
	a.atWork(t)
	if got, want := a.jobs(t, ""), []string{"2 app/build running", "1 app/test running", "0 web/ queued starting 0", "3 app/lint queued waiting_for_slot 1", "0 app/deploy queued scope_not_served other0"}; !slices.Equal(got, want) {
		t.Errorf("%q\nwant %q", got, want)
	}
	if got := a.jobs(t, "?state=running&host=default"); !slices.Equal(got, []string{"1 app/test running"}) {
		t.Errorf("on one machine %q", got)
	}
	if got := a.jobs(t, "?repository=alice/web"); !slices.Equal(got, []string{"0 web/ queued starting 0"}) {
		t.Errorf("of another repository %q", got)
	}
	a.pool.now.Waiting = a.pool.now.Waiting[:1] // its runner has come since the store was read
	if got := a.jobs(t, "?limit=1&state=queued"); !slices.Equal(got, []string{"3 app/lint queued starting 0"}) {
		t.Errorf("%q, want the job that has just got its runner", got)
	}
}

// Somebody with the right ends a job that runs, once, and the journal says who.
func TestAJobIsEnded(t *testing.T) {
	a := newApp(t)
	a.atWork(t)
	get := func(id string) wire.JobView {
		t.Helper()
		return want[wire.JobView](t, a.serve(a.request(t, http.MethodGet, "/jobs/"+id, "")), http.StatusOK)
	}
	refused(t, a.serve(a.by(t, a.newKey(t, "looks", access.RightView), http.MethodPost, "/jobs/1/cancel", "")), http.StatusForbidden, "auth_right_required")
	for id, code := range map[string]string{"2": "job_out_of_reach", "3": "job_not_started"} {
		refused(t, a.serve(a.request(t, http.MethodPost, "/jobs/"+id+"/cancel", "")), http.StatusConflict, code)
		httpwiretest.Offers(t, a.api.API, get(id).Offers, func(string) *http.Request { return a.request(t, http.MethodPost, "/jobs/"+id+"/cancel", "") })
	}
	if o, err := get("1").Offers.Read(); err != nil || !canDo(o.Cancel) {
		t.Errorf("%+v, %v; want that it can be ended", o, err)
	}
	night := a.newKey(t, "night", signin.RightJobs)
	for range 2 {
		j := want[wire.JobView](t, a.serve(a.by(t, night, http.MethodPost, "/jobs/1/cancel", "")), http.StatusAccepted)
		if o, err := j.Offers.Read(); j.State != wire.JobEnding || err != nil || canDo(o.Cancel) {
			t.Errorf("%+v, want it ending", j)
		}
	}
	for _, id := range []string{"4", "9"} {
		refused(t, a.serve(a.request(t, http.MethodPost, "/jobs/"+id+"/cancel", "")), http.StatusNotFound, "job_unknown")
	}
	if got := a.journal(t); !slices.Equal(got, []string{"alice@home.example (API key night): job_cancelled alice/app map[host:default id:1 job:test profile:default]"}) {
		t.Errorf("the journal %q", got)
	}
}

func (a *app) journal(t *testing.T) (out []string) {
	t.Helper()
	for _, e := range want[httpwire.List[wire.JournalLine]](t, a.serve(a.request(t, http.MethodGet, "/journal", "")), http.StatusOK).Items {
		out = append(out, fmt.Sprintf("%s: %s %s %v", e.By.Name, e.Action, e.Subject, e.Facts))
	}
	return out
}

// A machine is checked when somebody asks, and lets go of the jobs that its change waits
// for.
func TestTheActsOnAMachine(t *testing.T) {
	a := newApp(t)
	a.pool.now.Hosts = []pool.HostView{{
		Host: "default", State: "unproved", Detail: "check_not_passed", ProbeFailed: true, StateSince: ended,
		Probe: &hostapi.ProbeReport{Checks: []hostapi.ProbeCheck{
			{Name: "gateway", Target: "192.0.2.1", Leg: "job", Reason: "connected", Required: true}, {Name: "dns", Leg: "job", Required: true, Pass: true},
		}},
	}}
	h := a.host(t, "default")
	if len(h.State.NotPassed) != 1 || h.State.NotPassed[0].Name != "gateway" || h.State.Detail != "check_not_passed" || !h.State.Since.Equal(ended) {
		t.Errorf("%+v, want the check that did not pass", h.State)
	}
	httpwiretest.Offers(t, a.api.API, h.Offers, func(call string) *http.Request {
		return a.request(t, http.MethodPost, "/hosts/default/"+strings.ReplaceAll(strings.TrimPrefix(call, "hosts."), "_", "-"), "")
	})
	refused(t, a.serve(a.request(t, http.MethodPost, "/hosts/default/test", "")), http.StatusConflict, "host_not_up")
	now := &a.pool.now.Hosts[0]
	now.Checkable, now.WaitedFor, now.ToEnd = true, 2, 2
	calls := func(h *wire.HostView) (out []string) {
		o, err := h.Offers.Read()
		if err != nil {
			t.Fatal(err)
		}
		for name, held := range map[string]bool{
			"pause": canDo(o.Pause), "resume": canDo(o.Resume), "test": canDo(o.Test), "apply": canDo(o.ApplyNow), "cancel": canDo(o.CancelJoin), "delete": canDo(o.Delete),
		} {
			if held {
				out = append(out, name)
			}
		}
		slices.Sort(out)
		return out
	}
	h = a.host(t, "default")
	if got := calls(&h); !slices.Equal(got, []string{"apply", "delete", "pause", "test"}) || h.State.WaitedFor != 2 {
		t.Errorf("can do %q, waited for %d", got, h.State.WaitedFor)
	}
	if h := want[wire.HostView](t, a.serve(a.request(t, http.MethodPost, "/hosts/default/test", "")), http.StatusAccepted); !h.State.TestAskedAt.Equal(ended) || !h.State.TestEndedAt.IsZero() {
		t.Errorf("%+v, want the check asked for and open", h.State)
	}
	a.pool.behind = true
	refused(t, a.serve(a.request(t, http.MethodPost, "/hosts/default/apply-now", "")), http.StatusConflict, "pool_behind")
	a.pool.behind = false
	for range 2 {
		h := want[wire.HostView](t, a.serve(a.request(t, http.MethodPost, "/hosts/default/apply-now", "")), http.StatusAccepted)
		if got := calls(&h); slices.Contains(got, "apply") || h.State.WaitedFor != 2 {
			t.Errorf("after it %q, waited for %d", got, h.State.WaitedFor)
		}
	}
	if got := a.journal(t); !slices.Equal(got, []string{"alice@home.example (API key all): jobs_stopped hosts[default] map[jobs:2]"}) {
		t.Errorf("the journal %q, want one line", got)
	}
}

// Only the jobs on the kinds that a repository leaves are ended.
func TestARepositoryIsGoneAtOnce(t *testing.T) {
	a := newApp(t)
	a.connect(t, "home", `"token":"`+pasted+`","connection":{"name":"Home","keep":false}`)
	const path = "/repositories/11"
	for _, body := range []string{`{"value":{"served":true,"default_profile":"default","write_variable":false}}`, `{"value":{"served":false,"default_profile":"","write_variable":false}}`} {
		want[wire.RepositoryView](t, a.serve(a.tagged(t, http.MethodPut, path, a.repository(t, "11").Tag, body)), http.StatusOK)
	}
	a.pool.now.Stops = []pool.Stop{{Repo: "repo/1/11", Profile: "default", Queued: 1, Assigned: 2, Running: 2}}
	r := want[wire.RepositoryView](t, a.serve(a.request(t, http.MethodGet, path, "")), http.StatusOK)
	if len(r.State.Leaving) != 1 || r.State.Leaving[0].Jobs != 3 || r.State.Leaving[0].Running != 2 {
		t.Fatalf("%+v, want three jobs of which two run", r.State.Leaving)
	}
	if o, err := r.Offers.Read(); err != nil || !canDo(o.StopNow) {
		t.Errorf("%+v, %v; want that they can be ended", o, err)
	}
	for range 2 {
		if r := want[wire.RepositoryView](t, a.serve(a.request(t, http.MethodPost, path+"/stop-now", "")), http.StatusAccepted); r.State.Leaving[0].Running != 0 {
			t.Errorf("%+v, want them ended", r.State.Leaving)
		}
	}
	if got := a.journal(t); len(got) == 0 || got[0] != "alice@home.example (API key all): jobs_stopped repositories[github:11] map[jobs:2]" {
		t.Errorf("the journal %q", got)
	}
}

// What is wrong has its code, and the list of codes says what it means.
func TestTheStatus(t *testing.T) {
	a := newApp(t)
	a.atWork(t)
	s := want[wire.StatusView](t, a.serve(a.request(t, http.MethodGet, "/status", "")), http.StatusOK)
	if len(s.Conditions.Conditions) != 1 || s.Conditions.Conditions[0].Code != "no_connection" || s.Version != "v0.0.0-test" || s.Jobs == nil || *s.Jobs != (wire.JobCounts{Running: 2, Queued: 3}) {
		t.Errorf("%+v, want that there is no key", s)
	}
	codes := want[health.Codes](t, a.serve(a.request(t, http.MethodGet, "/status/codes/all", "")), http.StatusOK)
	is := s.Conditions.Conditions[0]
	if err := codes.Check(health.Condition{Code: string(is.Code), ID: is.ID, Level: is.Level, Since: is.Since, Facts: is.Facts}); err != nil {
		t.Error(err)
	}
}

func TestEveryAnswerAboutAJobHasItsShape(t *testing.T) {
	a := newApp(t)
	a.atWork(t)
	a.pool.now.Hosts = []pool.HostView{{Host: "default", State: pool.HostReady, Checkable: true, WaitedFor: 1, ToEnd: 1}}
	httpwiretest.Contract(t, a.api.API, []httpwiretest.Case{
		{Row: "jobs.list", Request: a.request(t, http.MethodGet, "/jobs?offers=true", "")},
		{Row: "jobs.get", Request: a.request(t, http.MethodGet, "/jobs/3", "")},
		{Row: "jobs.cancel", Request: a.request(t, http.MethodPost, "/jobs/1/cancel", "")},
		{Row: "hosts.test", Request: a.request(t, http.MethodPost, "/hosts/default/test", "")},
		{Row: "hosts.apply_now", Request: a.request(t, http.MethodPost, "/hosts/default/apply-now", "")},
		{Row: "hosts.list", Request: a.request(t, http.MethodGet, "/hosts?offers=true", "")},
		{Row: "profiles.list", Request: a.request(t, http.MethodGet, "/profiles?offers=true", "")},
		{Row: "status.get", Request: a.request(t, http.MethodGet, "/status", "")},
		{Row: "status.codes.all", Request: a.request(t, http.MethodGet, "/status/codes/all", "")},
	})
}

// canDo reports that o can be done now.
func canDo(o httpwire.Offer[httpwire.None]) bool {
	_, ok := o.Held()
	return ok
}

// What has the name of a kind of job at GitHub is named, and somebody has manade work with
// that one and no other.
func TestATakenNameIsTakenOver(t *testing.T) {
	a := newApp(t)
	a.pool.now.Booted = true
	a.pool.now.Scopes = []pool.ScopeStatus{
		{Scope: "repo/5/12", Name: "alice/app", Detail: "name_taken", Taken: []pool.TakenName{{Profile: "default", ID: 9, Name: "default"}}},
		{Scope: "org/7/default", Name: "acme", Detail: "name_taken", Taken: []pool.TakenName{{Profile: "default", ID: 4, Group: true}}},
	}
	named := func() (out []string) {
		for _, c := range want[wire.StatusView](t, a.serve(a.request(t, http.MethodGet, "/status", "")), http.StatusOK).Conditions.Conditions {
			if number, ok := c.Facts.Text("number"); ok {
				kind, _ := c.Facts.Text("kind")
				out = append(out, c.ID+" "+kind+" "+number)
			}
		}
		return out
	}
	if got := named(); !slices.Equal(got, []string{"organization:7:default runner_group 4", "repository:12:default scale_set 9"}) {
		t.Errorf("in the way %q", got)
	}
	const it = `{"place":"repository:12","profile":"default","kind":"scale_set","number":9}`
	for _, no := range []string{
		`{"place":"repository:12","profile":"default","kind":"scale_set","number":4}`, `{"place":"organization:12","profile":"default","kind":"scale_set","number":9}`,
		`{"place":"repository:12","profile":"small","kind":"scale_set","number":9}`, `{"place":"repository:12","profile":"default","kind":"runner_group","number":9}`,
	} {
		refused(t, a.serve(a.request(t, http.MethodPost, "/connections/take-over", no)), http.StatusConflict, "name_not_taken")
	}
	refused(t, a.serve(a.by(t, a.newKey(t, "jobs", signin.RightJobs), http.MethodPost, "/connections/take-over", it)), http.StatusForbidden, "auth_right_required")
	if w := a.serve(a.request(t, http.MethodPost, "/connections/take-over", it)); w.Code != http.StatusAccepted {
		t.Errorf("%d %s, want it accepted", w.Code, w.Body)
	}
	if got := named(); !slices.Equal(got, []string{"organization:7:default runner_group 4"}) {
		t.Errorf("in the way after it %q", got)
	}
	if got := a.journal(t); !slices.Equal(got, []string{"alice@home.example (API key all): name_taken_over alice/app map[number:9 profile:default]"}) {
		t.Errorf("the journal %q", got)
	}
}

// The machines of a kind of job look for a newer image when somebody asks, and say what
// they have.
func TestAnImageIsLookedFor(t *testing.T) {
	a := newApp(t)
	p := a.profile(t, "default")
	if len(p.State.Images) != 0 {
		t.Errorf("images %+v with no machine", p.State.Images)
	}
	pull := func(string) *http.Request { return a.request(t, http.MethodPost, "/profiles/default/pull", "") }
	if o, err := p.Offers.Read(); err != nil || canDo(o.Pull) {
		t.Errorf("%+v, %v; want it blocked", o, err)
	}
	httpwiretest.Offers(t, a.api.API, p.Offers, pull)
	refused(t, a.serve(pull("")), http.StatusConflict, "profile_not_up")
	a.pool.now.Hosts = []pool.HostView{{
		Host: "default", State: pool.HostReady, Checkable: true, Profiles: []string{"default"},
		Status: &hostapi.Status{Profiles: []hostapi.ProfileStatus{{Name: "default", Image: "ghcr.io/x/y:1", Digest: "sha256:a", Runner: "2.339.1", CheckedAt: ended, FailedAt: ended, Failure: "denied", Ready: true}}},
	}}
	p = want[wire.ProfileView](t, a.serve(pull("")), http.StatusAccepted)
	if len(p.State.Images) != 1 || p.State.Images[0].Host != "default" || p.State.Images[0].Failure != "denied" || p.State.Images[0].Runner != "2.339.1" || !p.State.PullAskedAt.Equal(ended) {
		t.Errorf("%+v, want its image and when it was asked for", p.State)
	}
	if o, err := p.Offers.Read(); err != nil || !canDo(o.Pull) || !canDo(o.Delete) {
		t.Errorf("%+v, %v; want it offered", o, err)
	}
	httpwiretest.Contract(t, a.api.API, []httpwiretest.Case{{Row: "profiles.pull", Request: pull("")}, {Row: "profiles.get", Request: a.request(t, http.MethodGet, "/profiles/default", "")}})
}

// A list that is at hand whole is read page by page, there and back, each row once, also
// when another one comes or goes between two pages.
func TestAListThatChangesBetweenTwoPages(t *testing.T) {
	a := newApp(t)
	hosts := func(names ...string) {
		a.saved(t, func(s *config.Settings) {
			clear(s.Hosts)
			for _, n := range append(names, "default") {
				s.Hosts[n] = config.NewHost()
			}
		})
	}
	read := func(cursor string) (httpwire.List[wire.HostView], string) {
		t.Helper()
		l := want[httpwire.List[wire.HostView]](t, a.serve(a.request(t, http.MethodGet, "/hosts?limit=2&cursor="+cursor, "")), http.StatusOK)
		names := ""
		for i := range l.Items {
			names += string(l.Items[i].Name) + " "
		}
		return l, names
	}
	hosts("b", "c", "e", "f")
	one, first := read("")
	hosts("a", "b", "e", "f") // a comes and c goes
	two, second := read(one.NextCursor)
	three, third := read(two.NextCursor)
	_, back := read(three.PrevCursor)
	if first != "b c " || second != "default e " || third != "f " || back != "default e " || three.NextCursor != "" || two.Offset != 2 || two.Total != 5 {
		t.Errorf("pages %q, %q, %q and back %q, the second at %d of %d", first, second, third, back, two.Offset, two.Total)
	}
	hosts("b")
	if _, names := read(three.PrevCursor); names != "b default " {
		t.Errorf("before a row that is gone %q, want what is left", names)
	}
	last, names := read(two.NextCursor)
	if names != "" || last.NextCursor != "" || last.Offset != 2 {
		t.Errorf("after the last row %q at %d", names, last.Offset)
	}
	if _, names := read(last.PrevCursor); names != "b default " {
		t.Errorf("back from there %q, want what is left", names)
	}
	hosts("a", "b")
	if _, names := read(two.PrevCursor); names != "a b " {
		t.Errorf("before the first page's end %q, want the first page", names)
	}
}

// Jobs that GitHub does not tell apart are each listed once, whatever the pages.
func TestJobsOfOneName(t *testing.T) {
	a := newApp(t)
	a.pool.now.Repos = []pool.RepoStatus{{Repo: "repo/5/12", Name: "alice/app"}}
	for range 5 {
		a.pool.now.Waiting = append(a.pool.now.Waiting, pool.Waiting{Scope: "repo/5/12", Profile: "default", Repo: "repo/5/12", Name: "twin", RunID: 1, Created: ended, Reason: "too_large"})
	}
	n, cursor := 0, ""
	for range 3 {
		l := want[httpwire.List[wire.JobView]](t, a.serve(a.request(t, http.MethodGet, "/jobs?limit=2&cursor="+cursor, "")), http.StatusOK)
		n, cursor = n+len(l.Items), l.NextCursor
	}
	if n != 5 || cursor != "" {
		t.Errorf("%d of five jobs on three pages, and the next at %q", n, cursor)
	}
}

// A job that GitHub has given to somebody else since, which nobody was told of, is not
// shown for ever.
func TestAJobThatIsNoLongerOurs(t *testing.T) {
	a := newApp(t)
	seen := func(at time.Time) {
		if err := a.store.UpdateHistory(t.Context(), func(h *store.HistoryTx) error {
			return h.PutRun(&store.Run{ID: 1, Scope: "alice/app", Repository: "alice/app", Profile: "default", Job: "lint", SeenAt: at})
		}); err != nil {
			t.Fatal(err)
		}
	}
	asked := pool.SetCounts{Name: "alice/app", Profile: "default", ID: 1, Polled: ended}
	for name, tc := range map[string]struct {
		sets   []pool.SetCounts
		seen   time.Time
		booted bool
		want   int
	}{
		"its runner has just come": {[]pool.SetCounts{asked}, time.Now(), true, 1},
		"nobody counts it":         {[]pool.SetCounts{asked}, ended, true, 0},
		"its key is gone":          {nil, ended, true, 0},
		"GitHub is not asked yet":  {[]pool.SetCounts{{ScaleSet: asked.ScaleSet}}, ended, true, 1},
		"at the start":             {nil, ended, false, 1},
	} {
		seen(tc.seen)
		a.pool.now.Sets, a.pool.now.Booted = tc.sets, tc.booted
		if got := a.jobs(t, ""); len(got) != tc.want {
			t.Errorf("%s: %q, want %d jobs", name, got, tc.want)
		}
	}
}

// After an update from an older manade everything is in the way at once, and one call has it
// all.
func TestAllThatIsInTheWayIsTakenOver(t *testing.T) {
	a := newApp(t)
	a.pool.now.Booted = true
	a.pool.now.Scopes = []pool.ScopeStatus{
		{Scope: "repo/5/12", Name: "alice/app", Detail: "name_taken", Taken: []pool.TakenName{{Profile: "default", ID: 9, Name: "default"}, {Profile: "docker", ID: 10, Name: "docker"}}},
		{Scope: "repo/5/13", Name: "alice/web", Detail: "name_taken", Taken: []pool.TakenName{{Profile: "default", ID: 11, Name: "default"}}},
	}
	refused(t, a.serve(a.by(t, a.newKey(t, "jobs", signin.RightJobs), http.MethodPost, "/connections/take-over-all", "")), http.StatusForbidden, "auth_right_required")
	for _, count := range []config.Amount{3, 0} {
		if got := want[wire.TakenOver](t, a.serve(a.request(t, http.MethodPost, "/connections/take-over-all", "")), http.StatusAccepted); got.Count != count {
			t.Errorf("%d taken over, want %d", got.Count, count)
		}
	}
	if got := a.journal(t); len(got) != 3 {
		t.Errorf("the journal %q, want a line for each", got)
	}
}

// The jobs that run or wait are searched and narrowed too, and the short lists by name.
func TestTheJobsThatSomebodyLooksFor(t *testing.T) {
	a := newApp(t)
	a.pool.now.Repos = []pool.RepoStatus{{Repo: "repo/5/12", Name: "alice/app"}, {Repo: "repo/6/13", Name: "acme/api"}}
	for repo, name := range map[string]string{"repo/5/12": "lint", "repo/6/13": "build"} {
		a.pool.now.Waiting = append(a.pool.now.Waiting, pool.Waiting{Scope: repo, Profile: "default", Repo: repo, Name: name, RunID: 1, Created: ended, Reason: "too_large"})
	}
	for query, names := range map[string]string{"": "build lint ", "?q=LINT": "lint ", "?q=acme+build": "build ", "?account=acme&account=alice": "build lint ", "?account=alice": "lint ", "?state=running": "", "?state=queued&state=running&profile=default": "build lint "} {
		l := want[httpwire.List[wire.JobView]](t, a.serve(a.request(t, http.MethodGet, "/jobs"+query, "")), http.StatusOK)
		all := []string{}
		for i := range l.Items {
			all = append(all, l.Items[i].Job)
		}
		slices.Sort(all)
		got := ""
		for _, n := range all {
			got += n + " "
		}
		if got != names {
			t.Errorf("%s: %q, want %q", query, got, names)
		}
	}
	if s := a.serve(a.request(t, http.MethodGet, "/jobs?counts=true&account=acme", "")).Body.String(); !strings.Contains(s, `"account":{"acme":1,"alice":1}`) || !strings.Contains(s, `"state":{"queued":1}`) || strings.Contains(s, `"":`) {
		t.Errorf("the numbers behind the filters: %s", s)
	}
	for path, total := range map[string]string{"/hosts?q=DEF": `"total":1`, "/hosts?q=nobody": `"total":0`, "/profiles?q=default+base": `"total":1`, "/profiles?q=x": `"total":0`, "/accounts?q=x": `"total":0`, "/connections?q=x": `"total":0`, "/stats/jobs?q=x": `"total":0`, "/journal?q=x&by=person&action=a&action=b": `"total":0`} {
		if w := a.serve(a.request(t, http.MethodGet, path, "")); w.Code != http.StatusOK || !strings.Contains(w.Body.String(), total) {
			t.Errorf("%s: %d %s, want %s", path, w.Code, w.Body, total)
		}
	}
}
