package github

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/actions/scaleset"
	"github.com/cplieger/forgeapi/v3"
	"github.com/cplieger/manade/internal/config"
)

var setLayout = []config.Scope{
	served("acme/app", "small", "big", "wide", "fresh"),
}

// ids maps each scale set's profile to its ID.
func ids(sets []ScaleSet) map[string]int {
	out := map[string]int{}
	for _, ss := range sets {
		out[ss.Profile] = ss.ID
	}
	return out
}

func TestEnsure(t *testing.T) {
	f := newFake(t)
	cfg, gh := load(t, false, setLayout)
	b := newBroker(t, f, "acme/app")
	// Each of 4 and 5 differs in one way only.
	b.set(1, fakeSet{name: "small", labels: []string{"small"}, group: 1, disableUpdate: true})
	b.set(2, fakeSet{name: "old", labels: []string{"old"}, group: 1, disableUpdate: true})
	b.set(4, fakeSet{name: "big", labels: []string{"big"}, group: 1})
	b.set(5, fakeSet{name: "mine", labels: []string{"wide"}, group: 1, disableUpdate: true})
	s, m, rec := newTestScaleSets(t, f, gh, &clock{t: time.Now()})
	at := &Stand{Scope: scope(t, cfg, "acme/app"), Made: map[string]ScaleSet{"small": {ID: 1}, "big": {ID: 4}, "wide": {ID: 5}}}
	var saved []ScaleSet
	sets, taken, err := s.Ensure(t.Context(), cfg, at, func(ss ScaleSet) error {
		saved = append(saved, ss)
		return nil
	})
	if err != nil || len(taken) != 0 {
		t.Fatalf("Ensure(acme/app) = %+v, %v", taken, err)
	}
	if got := ids(sets); got["small"] != 1 || got["big"] != 4 || got["wide"] != 5 || got["fresh"] != 101 || len(got) != 4 {
		t.Errorf("scale sets = %v, want 1, 4 and 5 kept and fresh made as 101", got)
	}
	if want := (ScaleSet{Scope: "repo/11", Name: "acme/app", Profile: "fresh", ID: 101}); !slices.Equal(saved, []ScaleSet{want}) {
		t.Errorf("saved %+v, want %+v alone", saved, want)
	}
	for id, name := range map[int]string{1: "small", 4: "big", 5: "wide", 101: "fresh"} {
		if st := b.sets[id]; st.name != name || !slices.Equal(st.labels, []string{name}) || !st.disableUpdate || st.group != 1 {
			t.Errorf("set %d = %+v, want %s with only its own label, runner updates off, in the repository's group", id, st, name)
		}
	}
	if len(b.patches) != 2 || b.sets[2] == nil {
		t.Errorf("updates %v and the other one %+v, want 4 and 5 put right and 2 left alone", b.patches, b.sets[2])
	}
	if n := sample(t, m, `manade_scale_sets_foreign{scope="acme/app"}`); n != 1 {
		t.Errorf("%v scale sets are somebody else's, want the one called old", n)
	}
	b.sets[1].name = "mine"
	b.set(6, fakeSet{name: "small", labels: []string{"small"}, group: 1, disableUpdate: true})
	if sets, taken, err := s.Ensure(t.Context(), cfg, at, func(ScaleSet) error { return nil }); err != nil || ids(sets)["small"] != 1 || b.sets[1].name != "mine" {
		t.Errorf("Ensure with small renamed and its name taken = %+v, %+v, %v; want set 1 kept as it is", sets, taken, err)
	}
	if n := sample(t, m, `manade_scale_sets_foreign{scope="acme/app"}`); n != 2 {
		t.Errorf("%v scale sets are somebody else's, want old and the second small", n)
	}
	if n := countOf(rec.Messages(), "github.scale_set.foreign"); n != 2 {
		t.Errorf("a look and a change were named %d times, want twice", n)
	}
	b.scaleSetsFail = true
	if _, _, err := s.Ensure(t.Context(), cfg, at, func(ScaleSet) error { return nil }); err == nil {
		t.Error("Ensure answered with GitHub refusing the list")
	}
	if v := sample(t, m, `manade_github_errors_total{op="scaleset"}`); v != 1 {
		t.Errorf("scaleset errors = %v, want 1", v)
	}
}

func countOf(all []string, one string) (n int) {
	for _, s := range all {
		if s == one {
			n++
		}
	}
	return n
}

func TestJIT(t *testing.T) {
	f := newFake(t)
	cfg, gh := load(t, false, setLayout)
	newBroker(t, f, "acme/app")
	s, m, _ := newTestScaleSets(t, f, gh, &clock{t: time.Now()})
	ss := ScaleSet{Scope: "repo/11", Name: "acme/app", Profile: "small", ID: 9}
	j, err := s.JIT(t.Context(), scope(t, cfg, ss.Name), ss, "manade-small-1")
	if err != nil || j.Config != "jit-manade-small-1" || j.RunnerID != 501 {
		t.Errorf("JIT = %+v, %v, want the config for the named runner and its registration ID", j, err)
	}
	f.route("/svc/_apis/runtime/runnerscalesets/9/generatejitconfig", reply(http.StatusForbidden, `{}`))
	if _, err := s.JIT(t.Context(), scope(t, cfg, ss.Name), ss, "manade-small-2"); err == nil {
		t.Error("a refused JIT request succeeded")
	}
	if v := sample(t, m, `manade_github_errors_total{op="jit"}`); v != 1 {
		t.Errorf("jit errors = %v, want 1", v)
	}
}

func TestRemoveRunner(t *testing.T) {
	f := newFake(t)
	cfg, gh := load(t, false, setLayout)
	b := newBroker(t, f, "acme/app", "acme/old")
	s, m, _ := newTestScaleSets(t, f, gh, &clock{t: time.Now()})
	b.do(func(b *broker) {
		b.remove[2] = http.StatusNotFound
		b.remove[3] = http.StatusBadRequest
		b.remove[4] = http.StatusForbidden
		b.remove[5] = http.StatusBadRequest
	})
	for _, tc := range []struct {
		want   error
		name   string
		id     int64
		errors float64
		fails  bool
		// dropped names a scope the settings no longer hold.
		dropped bool
	}{
		{name: "removed", id: 1},
		{name: "droppedScope", id: 5, dropped: true, want: ErrRunnerBusy},
		{name: "alreadyGone", id: 2},
		{name: "busy", id: 3, want: ErrRunnerBusy},
		{name: "refused", id: 4, fails: true, errors: 1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			sc := scope(t, cfg, "acme/app")
			if tc.dropped {
				sc = &config.Scope{Key: "repo/99", Name: "acme/old", Owner: "acme", Repository: 99, Kind: config.ScopeRepo}
			}
			err := s.RemoveRunner(t.Context(), sc, tc.id)
			switch {
			case tc.fails && (err == nil || errors.Is(err, ErrRunnerBusy)):
				t.Errorf("RemoveRunner = %v, want a failure that keeps the container", err)
			case !tc.fails && !errors.Is(err, tc.want):
				t.Errorf("RemoveRunner = %v, want %v", err, tc.want)
			}
			if v := sample(t, m, `manade_github_errors_total{op="scaleset"}`); v != tc.errors {
				t.Errorf("scaleset errors = %v, want %v", v, tc.errors)
			}
		})
	}
}

// An App installed anew has another installation, which the scope's client cannot
// follow: it gets another, and signs for it with the App's key.
func TestAnotherInstallationGetsAClientOfItsOwn(t *testing.T) {
	f := newFake(t)
	cfg, gh := load(t, true, setLayout)
	newBroker(t, f, "acme/app")
	mint := func(id string) string { return "/api/v3/app/installations/" + id + "/access_tokens" }
	for _, id := range []string{"42", "43"} {
		f.route(mint(id), reply(http.StatusCreated,
			`{"token":"ghs_scaleset`+id+`","expires_at":"`+time.Now().Add(time.Hour).UTC().Format(time.RFC3339)+`"}`))
	}
	s, _, _ := newTestScaleSets(t, f, gh, &clock{t: time.Now()})
	before := *scope(t, cfg, "acme/app")
	after := before
	after.InstallationID = 43
	for _, sc := range []*config.Scope{&before, &before, &after, &after} {
		if _, err := s.JIT(t.Context(), sc, ScaleSet{Scope: "repo/11", Name: "acme/app", Profile: "small", ID: 5}, "r"); err != nil {
			t.Fatalf("JIT on installation %d = %v", sc.InstallationID, err)
		}
	}
	old, anew := f.seen(mint("42")), f.seen(mint("43"))
	if len(old) != 1 || len(anew) != 1 {
		t.Fatalf("mints: %d for the old installation and %d for the new one, want one each", len(old), len(anew))
	}
	auth := old[0].header.Get("Authorization")
	if jwt, ok := strings.CutPrefix(auth, "Bearer "); !ok || strings.Count(jwt, ".") != 2 || strings.Contains(auth, "PRIVATE KEY") {
		t.Errorf("mint authorization = %q, want a signed JWT and never the key", auth)
	}
}

// A scale set is deleted by its number, under any name, and one that is gone already
// counts as deleted. A repository with another name now is left alone: the number
// can be somebody else's there.
func TestDelete(t *testing.T) {
	setup := func(t *testing.T, name string) (*broker, *fakeGitHub, func(id int) error) {
		f := newFake(t)
		cfg, gh := load(t, false, setLayout)
		b := newBroker(t, f, "acme/app")
		b.set(1, fakeSet{name: "small", labels: []string{"small"}, group: 1, disableUpdate: true})
		b.set(2, fakeSet{name: "renamed by hand", labels: []string{"big"}, group: 1, disableUpdate: true})
		s, _, _ := newTestScaleSets(t, f, gh, &clock{t: time.Now()})
		sc := scope(t, cfg, "acme/app")
		// Public by now, which is why it leaves.
		f.route(restPath(&sc.Place), reply(http.StatusOK, fmt.Sprintf(`{"full_name":%q,"private":false,"owner":{"id":%d}}`, name, max(sc.Account, 1))))
		f.route("/svc/_apis/runtime/runnerscalesets/7", reply(http.StatusOK, ""))
		return b, f, func(id int) error {
			return s.Delete(t.Context(), sc, ScaleSet{Scope: sc.Key, Name: sc.Name, Profile: "small", ID: id})
		}
	}
	for name, id := range map[string]int{"present": 1, "renamed by hand": 2, "gone": 9, "deleted and empty": 7} {
		t.Run(name, func(t *testing.T) {
			b, _, del := setup(t, "acme/app")
			if err := del(id); err != nil {
				t.Errorf("Delete(%d) = %v, want it deleted", id, err)
			}
			b.do(func(b *broker) {
				if want := 2 - map[int]int{1: 1, 2: 1}[id]; len(b.sets) != want || b.sets[id] != nil {
					t.Errorf("%d scale sets are left, want %d without %d", len(b.sets), want, id)
				}
			})
		})
	}
	t.Run("another repository has the name", func(t *testing.T) {
		b, _, del := setup(t, "acme/moved")
		if err := del(1); !errors.Is(err, errRenamed) {
			t.Errorf("Delete at a name the repository no longer has = %v, want errRenamed", err)
		}
		b.do(func(b *broker) {
			if len(b.sets) != 2 {
				t.Errorf("%d scale sets are left, want both", len(b.sets))
			}
		})
	})
	t.Run("jobs wait there", func(t *testing.T) {
		b, _, del := setup(t, "acme/app")
		for _, jobs := range []int{1, -1} {
			b.do(func(b *broker) { b.sets[1].assigned = jobs })
			if err := del(1); !errors.Is(err, ErrHasJobs) {
				t.Errorf("Delete with %d jobs that wait, or no word on them = %v, want ErrHasJobs", jobs, err)
			}
		}
		b.do(func(b *broker) {
			if b.sets[1] == nil {
				t.Error("the scale set is gone, and its job with it")
			} else {
				b.sets[1].assigned = 0
			}
		})
		if err := del(1); err != nil {
			t.Errorf("Delete once GitHub has taken the job back = %v, want it deleted", err)
		}
	})
	t.Run("a failure", func(t *testing.T) {
		_, f, del := setup(t, "acme/app")
		f.route("/svc/_apis/runtime/runnerscalesets/1", reply(http.StatusForbidden, `{}`))
		if err := del(1); err == nil {
			t.Error("Delete at a failing GitHub = nil, want the failure")
		}
	})
}

// hostile is answer text that must never reach an error: control bytes
// and a forged log line.
const hostile = "\x1b[2K\x00\ntime=2026-01-01T00:00:00Z level=ERROR msg=\"forged line\" hostile"

// clean fails t when text carries any part of hostile.
func clean(t *testing.T, text string) {
	t.Helper()
	if strings.Contains(text, "forged") || strings.Contains(text, "hostile") || strings.ContainsAny(text, "\x00\x1b\n") {
		t.Errorf("error %q carries the answer's text", text)
	}
}

// failed names each scaleset error by its class and never quotes its
// text; a forgeapi error and a context error stay matchable.
func TestFailedClasses(t *testing.T) {
	var decode any
	jsonErr := json.Unmarshal([]byte(hostile), &decode)
	appKey := &forgeapi.Error{Code: forgeapi.CodeAppKeyInvalid}
	outcome := &forgeapi.Error{Code: forgeapi.CodeOutcomeUnknown, Refusal: context.Canceled}
	for _, tc := range []struct {
		err  error
		is   error
		name string
		want string
	}{
		{
			name: "rateLimit", err: &scaleset.RateLimitError{Kind: scaleset.RateLimitPrimary, StatusCode: http.StatusForbidden},
			want: "github: op: primary rate limit, status 403",
		},
		{
			name: "status", err: fmt.Errorf(`request GET https://x failed(status="409 Conflict"): %s`, hostile),
			want: "github: op: status 409",
		},
		{
			name: "noAnswer", err: fmt.Errorf("failed to send request: %w", &url.Error{Op: "Get", URL: "https://x/" + hostile, Err: errors.New(hostile)}),
			want: "github: op: no answer",
		},
		{
			name: "undecoded", err: fmt.Errorf("failed to decode %s: %w", hostile, jsonErr),
			want: "github: op: an answer that did not decode",
		},
		{name: "other", err: errors.New(hostile), want: "github: op: no status"},
		{
			name: "forgeapi", err: fmt.Errorf("failed to get JWT for GitHub App auth: %s: %w", hostile, appKey), is: appKey,
			want: "github: op: " + appKey.Error(),
		},
		{name: "context", err: context.Canceled, is: context.Canceled, want: "github: op: context canceled"},
		{
			name: "deadline", err: fmt.Errorf("failed to send request: %s: %w", hostile, &url.Error{Op: "Post", URL: "https://x/" + hostile, Err: context.DeadlineExceeded}),
			is: context.DeadlineExceeded, want: "github: op: context deadline exceeded",
		},
		{
			name: "forgeapiContext", err: fmt.Errorf("%s: %w", hostile, outcome), is: context.Canceled,
			want: "github: op: " + outcome.Error(),
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			err := failed("op", tc.err)
			if err.Error() != tc.want {
				t.Errorf("failed = %q, want %q", err, tc.want)
			}
			clean(t, err.Error())
			if tc.is != nil && !errors.Is(err, tc.is) {
				t.Errorf("failed = %v, want it to match %v", err, tc.is)
			}
		})
	}
}

// A refused scaleset request's error names the call and the answer's
// status, and carries none of the body GitHub sent, in any of the shapes
// scaleset reads it from.
func TestFailedCarriesNoAnswerText(t *testing.T) {
	f := newFake(t)
	cfg, gh := load(t, false, setLayout)
	newBroker(t, f, "acme/app")
	s, _, _ := newTestScaleSets(t, f, gh, &clock{t: time.Now()})
	ss := ScaleSet{Scope: "repo/11", Name: "acme/app", Profile: "small", ID: 9}
	ctx := scaleset.WithRequestRetry(t.Context(), noRetry)
	for _, tc := range []struct {
		name, want string
		h          http.HandlerFunc
	}{
		{name: "exception", want: "status 403", h: reply(http.StatusForbidden,
			`{"typeName":"GitHub.Actions.Runtime.WebApi.VssServiceException","message":`+strconv.Quote(hostile)+`}`, "Content-Type", "application/json")},
		{name: "plainText", want: "status 500", h: reply(http.StatusInternalServerError, hostile, "Content-Type", "text/plain")},
		{name: "notJSON", want: "status 422", h: reply(http.StatusUnprocessableEntity, hostile, "Content-Type", "application/json")},
		{name: "conflict", want: "status 409", h: reply(http.StatusConflict,
			`{"typeName":"x","message":`+strconv.Quote(hostile)+`}`, "Content-Type", "application/json")},
		{name: "rateLimit", want: "secondary rate limit, status 429", h: reply(http.StatusTooManyRequests, hostile, "Retry-After", "1")},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f.route("/svc/_apis/runtime/runnerscalesets/9/generatejitconfig", tc.h)
			_, err := s.JIT(ctx, scope(t, cfg, ss.Name), ss, "manade-small-1")
			if want := "github: JIT config in acme/app: " + tc.want; err == nil || err.Error() != want {
				t.Fatalf("JIT = %v, want %q", err, want)
			}
			clean(t, err.Error())
		})
	}
}

// A renamed repository keeps its number, and the address its runners register
// at follows the new name.
func TestARenamedRepositoryRegistersUnderItsNewName(t *testing.T) {
	f := newFake(t)
	b := newBroker(t, f, "acme/app", "acme/new")
	b.set(9, fakeSet{name: "small", group: 1})
	cfg, gh := load(t, false, appLayout)
	s, _, _ := newTestScaleSets(t, f, gh, &clock{t: time.Now()})
	sc := *scope(t, cfg, "acme/app")
	ss := ScaleSet{Scope: sc.Key, Name: sc.Name, Profile: "small", ID: 9}
	registered := func(name string) int {
		return len(f.seen("/api/v3/repos/" + name + "/actions/runners/registration-token"))
	}
	for range 2 {
		if _, err := s.JIT(t.Context(), &sc, ss, "r"); err != nil {
			t.Fatal(err)
		}
	}
	sc.Name = "acme/new"
	if _, err := s.JIT(t.Context(), &sc, ss, "r"); err != nil {
		t.Fatal(err)
	}
	if before, after := registered("acme/app"), registered("acme/new"); before != 1 || after != 1 {
		t.Errorf("registrations under the old name %d, under the new one %d; want one each", before, after)
	}
}
