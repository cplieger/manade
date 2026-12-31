package api_test

import (
	"context"
	"net/http"
	"net/netip"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/cplieger/access"
	"github.com/cplieger/go/httpwire"
	"github.com/cplieger/go/httpwire/httpwiretest"
	"github.com/cplieger/manade/internal/config"
	"github.com/cplieger/manade/internal/enrol"
	"github.com/cplieger/manade/internal/pool"
	"github.com/cplieger/manade/internal/signin"
	"github.com/cplieger/manade/internal/store"
	"github.com/cplieger/manade/internal/wire"
)

// poolNow is a pool that runs by the settings as soon as it is given them.
type poolNow struct {
	t     *testing.T
	store *store.Store
	now   pool.Snapshot
	// named says that a code is being made, which holds the machine's name.
	named bool
	// looks counts the snapshots.
	looks int
	// asked counts who waited for it.
	asked int
	// behind is a pool that does not run by the newest settings.
	behind bool
	// mu guards now and named while requests run at the same time.
	mu sync.Mutex
}

func (p *poolNow) holds(name bool) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.named = name
}

// joining tells the pool while it holds a machine's name.
type joining struct {
	*enrol.Enrol
	pool *poolNow
}

func (j *joining) CreateToken(ctx context.Context, q *enrol.TokenRequest) (enrol.JoinToken, error) {
	j.pool.holds(true)
	defer j.pool.holds(false)
	return j.Enrol.CreateToken(ctx, q)
}

func (p *poolNow) Snapshot() pool.Snapshot {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.looks++
	return p.now
}

// Running waits for a machine's name where the pool lets one of before go.
func (p *poolNow) Running(ctx context.Context) bool {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.asked++
	if p.named {
		p.t.Error("the pool is waited for by who holds the name it waits for")
	}
	st, err := p.store.Settings(ctx)
	if err != nil {
		p.t.Error(err)
		return false
	}
	if p.behind {
		return false
	}
	p.now.Revision = st.Revision
	return true
}

type noRecord struct{}

func (noRecord) EnrolmentRefused(enrol.Reason) {}

const usualNetwork = `"network":{"subnet":"","dns":["1.1.1.1"],"egress":{"internet":false,"ipv6":false,"open":false,"allow":[],"block6":[]}}`

func (a *app) host(t *testing.T, name string) wire.HostView {
	t.Helper()
	return want[wire.HostView](t, a.serve(a.request(t, http.MethodGet, "/hosts/"+name, "")), http.StatusOK)
}

// tagged is the request with the tag that it needs.
func (a *app) tagged(t *testing.T, method, path, tag, body string) *http.Request {
	t.Helper()
	r := a.request(t, method, path, body)
	r.Header.Set("If-Match", `"`+tag+`"`)
	return r
}

// Somebody adds a machine, sets it, pauses it, and takes it away.
func TestAMachineFromAddingToTakingAway(t *testing.T) {
	a := newApp(t)
	w := a.serve(a.request(t, http.MethodPost, "/hosts", `{"name":"nas"}`))
	added := want[wire.HostView](t, w, http.StatusCreated)
	if h := added; h.Name != "nas" || h.Tag == "" || !h.Accepting || !h.Running || h.Value.Room != nil || h.State.Is != "disconnected" || h.State.Connected || w.Header().Get("Location") != "/api/hosts/nas" {
		t.Fatalf("added %+v at %q, want nas with the usual settings", added, w.Header().Get("Location"))
	}
	refused(t, a.serve(a.request(t, http.MethodPost, "/hosts", `{"name":"nas"}`)), http.StatusConflict, "host_name_in_use")

	saved := want[wire.HostView](t, a.serve(a.tagged(t, http.MethodPut, "/hosts/nas", added.Tag, `{"value":{"room":{"milli_cpus":4000,"memory_bytes":8589934592,"disk_bytes":0,"max_runners":2},`+usualNetwork+`}}`)), http.StatusOK)
	if saved.Value.Room == nil || saved.Value.Room.MilliCPUs != 4000 || len(saved.Value.Network.DNS) != 1 || saved.Tag == added.Tag || !saved.Accepting {
		t.Errorf("saved %+v, want the room and one resolver, under a new tag", saved)
	}
	refused(t, a.serve(a.tagged(t, http.MethodPut, "/hosts/nas", added.Tag, `{"value":{`+usualNetwork+`}}`)), http.StatusPreconditionFailed, "stale_version")
	w = a.serve(a.tagged(t, http.MethodPut, "/hosts/nas", saved.Tag, `{"value":{"room":{"milli_cpus":0,"memory_bytes":1,"disk_bytes":0,"max_runners":0},`+usualNetwork+`}}`))
	if e, err := httpwire.DecodeEnvelope(w.Body.Bytes()); err != nil || e.Code != "invalid_body" || len(e.Fields) != 1 || e.Fields[0].Path != "value.room.milli_cpus" {
		t.Errorf("a room with no processor: %d %s, want its field refused", w.Code, w.Body)
	}

	paused := ""
	for i, act := range []string{"pause", "pause", "resume"} {
		h := want[wire.HostView](t, a.serve(a.request(t, http.MethodPost, "/hosts/nas/"+act, "")), http.StatusOK)
		if h.Accepting != (act == "resume") || h.Value.Room == nil {
			t.Errorf("after %s %+v, want the machine otherwise as it was", act, h)
		}
		if i == 1 && h.Tag != paused {
			t.Error("a pause of a paused machine is another save")
		}
		paused = h.Tag
	}

	a.saved(t, func(s *config.Settings) {
		p := s.Profiles["default"]
		p.Hosts = []string{"nas"}
		s.Profiles["default"] = p
	})
	w = a.serve(a.tagged(t, http.MethodDelete, "/hosts/nas", a.host(t, "nas").Tag, ""))
	refused(t, w, http.StatusConflict, "host_in_use")
	if !strings.Contains(w.Body.String(), `"by":["default"]`) {
		t.Errorf("answered %s, want the kind of job that names it", w.Body)
	}
	a.saved(t, func(s *config.Settings) {
		p := s.Profiles["default"]
		p.Hosts = []string{"*"}
		s.Profiles["default"] = p
	})
	tag := a.host(t, "nas").Tag
	if w := a.serve(a.tagged(t, http.MethodDelete, "/hosts/nas", tag, "")); w.Code != http.StatusNoContent {
		t.Fatalf("taken away: %d %s, want 204", w.Code, w.Body)
	}
	// Who sends it once more after a lost answer takes this for done.
	refused(t, a.serve(a.tagged(t, http.MethodDelete, "/hosts/nas", tag, "")), http.StatusNotFound, "host_unknown")
	refused(t, a.serve(a.request(t, http.MethodGet, "/hosts/nas", "")), http.StatusNotFound, "host_unknown")
	if l := want[httpwire.List[wire.HostView]](t, a.serve(a.request(t, http.MethodGet, "/hosts", "")), http.StatusOK); l.Total != 1 || l.Items[0].Name != "default" {
		t.Errorf("the list %+v, want default alone", l)
	}
}

// A machine shows what its own start file allows, and a save beyond that names the field.
func TestTheLimitsOfAMachine(t *testing.T) {
	a := newApp(t)
	if h := a.host(t, "default"); h.Limits != nil {
		t.Errorf("limits %+v before the machine has said any, want none", h.Limits)
	}
	private := netip.MustParsePrefix("192.168.1.0/24")
	if err := a.store.UpdateHistory(t.Context(), func(h *store.HistoryTx) error {
		return h.PutHostSeen("default", &store.HostSeen{Ceiling: &config.Ceiling{Private: []netip.Prefix{private}}})
	}); err != nil {
		t.Fatal(err)
	}
	h := a.host(t, "default")
	if h.Limits == nil || !h.Limits.Internet || h.Limits.Open || h.Limits.IPv6 || !slices.Equal(h.Limits.Private, []netip.Prefix{private}) || h.Limits.Blocked == nil {
		t.Fatalf("limits %+v, want the internet and one private network", h.Limits)
	}
	if err := a.store.UpdateHistory(t.Context(), func(h *store.HistoryTx) error {
		return h.PutHostSeen("default", &store.HostSeen{Ceiling: &config.Ceiling{Open: true, NoInternet: true, Private: []netip.Prefix{private}}})
	}); err != nil {
		t.Fatal(err)
	}
	if l := a.host(t, "default").Limits; l == nil || l.Open || l.Internet {
		t.Errorf("limits %+v, want no open network where the internet is not allowed", l)
	}
	w := a.serve(a.tagged(t, http.MethodPut, "/hosts/default", h.Tag, `{"value":{"network":{"subnet":"","dns":["192.168.1.1","192.168.2.1"],"egress":{"internet":false,"ipv6":false,"open":false,"allow":[],"block6":[]}}}}`))
	if e, err := httpwire.DecodeEnvelope(w.Body.Bytes()); err != nil || len(e.Fields) != 1 || e.Fields[0].Path != "value.network.dns[1]" || e.Fields[0].Code != "host_forbids" {
		t.Errorf("a network beyond them: %d %s, want its field refused", w.Code, w.Body)
	}
}

// A machine on another computer joins with a code. A key makes one only with the right for
// that, which the one to set machines up is not.
func TestAMachineOnAnotherComputer(t *testing.T) {
	a := newApp(t)
	want[wire.HostView](t, a.serve(a.request(t, http.MethodPost, "/hosts", `{"name":"shed"}`)), http.StatusCreated)
	code := func(name string) *http.Request { return a.person(t, http.MethodPost, "/hosts/"+name+"/join", "") }
	refused(t, a.serve(code("shed")), http.StatusConflict, "host_address_unusable")
	a.saved(t, func(s *config.Settings) { s.Installation.HostAddress = "192.0.2.1:7464" })
	join := func(right string) *http.Request {
		return a.by(t, a.newKey(t, right, access.RightView, right), http.MethodPost, "/hosts/shed/join", "")
	}
	refused(t, a.serve(join(signin.RightRunners)), http.StatusForbidden, "auth_right_required")
	want[wire.JoinCode](t, a.serve(join(signin.RightAdd)), http.StatusOK)
	first := want[wire.JoinCode](t, a.serve(code("shed")), http.StatusOK)
	if left := time.Until(first.EndsAt); first.Code == "" || left > 10*time.Minute || left < 9*time.Minute || !a.host(t, "shed").State.JoinEndsAt.Equal(first.EndsAt) {
		t.Fatalf("%+v, want a code for ten minutes, and its end at the machine", first)
	}
	next := want[wire.JoinCode](t, a.serve(code("shed")), http.StatusOK)
	if next.Code == first.Code || !a.host(t, "shed").State.JoinEndsAt.Equal(next.EndsAt) {
		t.Errorf("a new code %+v, want another than the first", next)
	}
	refused(t, a.serve(code("nobody")), http.StatusNotFound, "host_unknown")
	if h := want[wire.HostView](t, a.serve(a.request(t, http.MethodPost, "/hosts/shed/cancel-join", "")), http.StatusOK); !h.State.JoinEndsAt.IsZero() {
		t.Errorf("%+v, want no code open any more", h.State)
	}
	refused(t, a.serve(a.request(t, http.MethodPost, "/hosts/nobody/cancel-join", "")), http.StatusNotFound, "host_unknown")
	for _, name := range []string{"manade-control-plane", "-x"} {
		w := a.serve(a.request(t, http.MethodPost, "/hosts", `{"name":"`+name+`"}`))
		if e, err := httpwire.DecodeEnvelope(w.Body.Bytes()); err != nil || len(e.Fields) != 1 || e.Fields[0].Path != "name" {
			t.Errorf("a machine called %q: %d %s, want its name refused", name, w.Code, w.Body)
		}
	}
}

// A machine that somebody takes away while another one asks for its code gets none.
func TestNoCodeForAMachineThatGoes(t *testing.T) {
	a := newApp(t)
	a.saved(t, func(s *config.Settings) {
		s.Installation.HostAddress, s.Hosts["shed"] = "192.0.2.1:7464", s.Hosts["default"]
	})
	a.saved(t, func(s *config.Settings) { delete(s.Hosts, "shed") })
	refused(t, a.serve(a.person(t, http.MethodPost, "/hosts/shed/join", "")), http.StatusNotFound, "host_unknown")
	o, err := a.store.Overview(t.Context())
	if err != nil || len(o.Joins) != 0 {
		t.Errorf("codes %v, %v; want none", o.Joins, err)
	}
}

// The last machine that is large enough for a kind of job on every machine can go, and
// the kind waits for another one.
func TestTheLargestMachineGoes(t *testing.T) {
	a := newApp(t)
	a.saved(t, func(s *config.Settings) {
		small := s.Hosts["default"]
		small.Room = &config.Room{MilliCPUs: 1000, Memory: 1 << 30}
		s.Hosts["small"] = small
	})
	if w := a.serve(a.tagged(t, http.MethodDelete, "/hosts/default", a.host(t, "default").Tag, "")); w.Code != http.StatusNoContent {
		t.Errorf("taken away: %d %s, want 204", w.Code, w.Body)
	}
}

// Whoever may pause machines may not set or add one, and the other way round.
func TestARightForEachActOnAMachine(t *testing.T) {
	a := newApp(t)
	jobs, machines := a.newKey(t, "jobs", signin.RightJobs), a.newKey(t, "machines", signin.RightRunners)
	refused(t, a.serve(a.by(t, jobs, http.MethodPost, "/hosts", `{"name":"nas"}`)), http.StatusForbidden, "auth_right_required")
	refused(t, a.serve(a.by(t, machines, http.MethodPost, "/hosts/default/pause", "")), http.StatusForbidden, "auth_right_required")
}

func TestEveryAnswerAboutAMachineHasItsShape(t *testing.T) {
	a := newApp(t)
	tag := a.host(t, "default").Tag
	httpwiretest.Contract(t, a.api.API, []httpwiretest.Case{
		{Row: "hosts.list", Request: a.request(t, http.MethodGet, "/hosts?limit=1", "")},
		{Row: "hosts.get", Request: a.request(t, http.MethodGet, "/hosts/default", "")},
		{Row: "hosts.create", Request: a.request(t, http.MethodPost, "/hosts", `{"name":"nas"}`)},
		{Row: "hosts.save", Request: a.tagged(t, http.MethodPut, "/hosts/default", tag, `{"value":{`+usualNetwork+`}}`)},
		{Row: "hosts.pause", Request: a.request(t, http.MethodPost, "/hosts/default/pause", "")},
		{Row: "hosts.resume", Request: a.request(t, http.MethodPost, "/hosts/default/resume", "")},
		{Row: "hosts.join", Request: a.person(t, http.MethodPost, "/hosts/default/join", "")},
		{Row: "hosts.cancel_join", Request: a.request(t, http.MethodPost, "/hosts/default/cancel-join", "")},
		{Row: "hosts.delete", Request: a.tagged(t, http.MethodDelete, "/hosts/default", "old", "")},
	})
}

// A save whose answer got lost is sent again, also after a restart.
func TestARepeatedSaveOfAMachineLandsOnce(t *testing.T) {
	a := newApp(t)
	other := a.newKey(t, "another", rightNames()...)
	first := true
	httpwiretest.Resend(t, &httpwiretest.Rewrite{
		Start: func() *httpwire.API {
			if !first {
				a.again(t)
			}
			first = false
			return a.api.API
		},
		Write:  a.request(t, http.MethodPut, "/hosts/default", `{"value":{`+usualNetwork+`}}`),
		Change: a.request(t, http.MethodPut, "/hosts/default", `{"value":{`+strings.Replace(usualNetwork, "1.1.1.1", "9.9.9.9", 1)+`}}`),
		Reads:  []*http.Request{a.request(t, http.MethodGet, "/hosts/default", ""), a.request(t, http.MethodGet, "/settings/changes", "")},
		Other: func(r *http.Request) *http.Request {
			r = r.Clone(r.Context())
			r.Header.Set("Authorization", "Bearer "+other)
			return r
		},
	})
}

func (p *poolNow) Stop(runner string) (runs, first bool) {
	i := slices.IndexFunc(p.now.Busy, func(b pool.BusyRunner) bool { return b.Name == runner })
	if i >= 0 {
		first, p.now.Busy[i].Ending = !p.now.Busy[i].Ending, true
	}
	return i >= 0, first
}

func (p *poolNow) StopWaitedFor(host string) int {
	h := p.at(host)
	n := h.ToEnd
	h.ToEnd = 0
	return n
}

func (p *poolNow) StopLeaving(repository string) int {
	i := slices.IndexFunc(p.now.Stops, func(s pool.Stop) bool { return s.Repo == repository })
	n := p.now.Stops[i].Running
	p.now.Stops[i].Running = 0
	return n
}

func (p *poolNow) Check(host string) bool {
	h := p.at(host)
	h.CheckAsked = ended
	return h.Checkable
}

func (p *poolNow) TakeOver(scope string, name *pool.TakenName, record func(id int, group int64) error) (bool, error) {
	if err := record(int(name.ID), 0); err != nil {
		return false, err
	}
	i := slices.IndexFunc(p.now.Scopes, func(s pool.ScopeStatus) bool { return s.Scope == scope })
	n := len(p.now.Scopes[i].Taken)
	p.now.Scopes[i].Taken = slices.DeleteFunc(p.now.Scopes[i].Taken, func(t pool.TakenName) bool { return t == *name })
	return len(p.now.Scopes[i].Taken) < n, nil
}

func (p *poolNow) PullImage(_ context.Context, profile string) (n int) {
	for i := range p.now.Hosts {
		if h := &p.now.Hosts[i]; h.Checkable && slices.Contains(h.Profiles, profile) {
			n++
		}
	}
	p.now.Pulls = map[string]time.Time{profile: ended}
	return n
}

func (p *poolNow) at(host string) *pool.HostView {
	return &p.now.Hosts[slices.IndexFunc(p.now.Hosts, func(h pool.HostView) bool { return h.Host == host })]
}
