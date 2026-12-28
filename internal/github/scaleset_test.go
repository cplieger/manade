package github

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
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
	leaving("going", grouped("CI", served("acme", "small"))),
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
	b := newBroker(t, f, "acme/app", "acme")
	b.groups["CI"] = 7
	// Each of sets 1, 4 and 5 differs in one way only.
	b.set(1, fakeSet{name: "small", labels: []string{"small", "extra"}, group: 1, disableUpdate: true})
	b.set(2, fakeSet{name: "old", labels: []string{"old"}, group: 1, disableUpdate: true})
	b.set(3, fakeSet{name: "small", labels: []string{"small"}, group: 7, disableUpdate: true})
	b.set(4, fakeSet{name: "big", labels: []string{"big"}, group: 1})
	b.set(5, fakeSet{name: "wide", labels: []string{"other"}, group: 1, disableUpdate: true})
	s, _, m, rec := newTestScaleSets(t, f, gh, &clock{t: time.Now()})

	repo, err := s.Ensure(t.Context(), cfg, scope(t, cfg, "acme/app"))
	if err != nil {
		t.Fatalf("Ensure(acme/app) = %v", err)
	}
	org, err := s.Ensure(t.Context(), cfg, scope(t, cfg, "acme"))
	if err != nil {
		t.Fatalf("Ensure(acme) = %v", err)
	}

	t.Run("repoScope", func(t *testing.T) {
		got := ids(repo)
		if got["small"] != 1 || got["big"] != 4 || got["wide"] != 5 || got["fresh"] != 101 || len(got) != 4 {
			t.Errorf("scale sets = %v, want 1, 4 and 5 kept and fresh created as 101", got)
		}
		for _, ss := range repo {
			if ss.Scope != "repo/11" || ss.Name != "acme/app" {
				t.Errorf("scale set %+v names another scope", ss)
			}
		}
	})
	t.Run("orgScopeUsesItsRunnerGroup", func(t *testing.T) {
		if got := ids(org); got["small"] != 3 || got["going"] != 102 || len(got) != 2 {
			t.Errorf("scale sets = %v, want small found in group 7 and going, which is leaving acme, created; the others are not allowed there", got)
		}
	})
	t.Run("createdAndUpdatedToOneLabel", func(t *testing.T) {
		b.do(func(b *broker) {
			for id, name := range map[int]string{1: "small", 3: "small", 4: "big", 5: "wide", 101: "fresh"} {
				st := b.sets[id]
				if st.name != name || !slices.Equal(st.labels, []string{name}) || !st.disableUpdate {
					t.Errorf("set %d = %+v, want %s with only its own label and runner updates off", id, st, name)
				}
			}
			if b.sets[101].group != 1 {
				t.Errorf("fresh was created in group %d, want the repository's Default, 1", b.sets[101].group)
			}
			if len(b.patches) != 3 {
				t.Errorf("updates = %v, want sets 1, 4 and 5 only", b.patches)
			}
		})
	})
	t.Run("orphanReportedNeverDeleted", func(t *testing.T) {
		b.do(func(b *broker) {
			if _, ok := b.sets[2]; !ok || b.deletes != 0 {
				t.Error("an orphaned scale set was deleted")
			}
		})
		if n := rec.CountLevel(slog.LevelWarn, "config does not name"); n != 1 {
			t.Errorf("orphan WARN lines = %d, want 1", n)
		}
	})
	t.Run("unknownGroupFails", func(t *testing.T) {
		delete(b.groups, "CI")
		if _, err := s.Ensure(t.Context(), cfg, scope(t, cfg, "acme")); err == nil {
			t.Fatal("Ensure succeeded without the runner group")
		}
		if v := sample(t, m, `manade_github_errors_total{op="scaleset"}`); v != 1 {
			t.Errorf("scaleset errors = %v, want 1", v)
		}
	})
}

func TestJIT(t *testing.T) {
	f := newFake(t)
	cfg, gh := load(t, false, setLayout)
	newBroker(t, f, "acme/app")
	s, _, m, _ := newTestScaleSets(t, f, gh, &clock{t: time.Now()})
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
	s, _, m, _ := newTestScaleSets(t, f, gh, &clock{t: time.Now()})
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

var reinstallLayout = []config.Scope{served("acme/app", "small"), installedAs(77, served("solo/tool", "small"))}

// A reinstall gives the installation a new ID, which the scope's client
// cannot follow on its own: Recheck rebuilds it, and its session reopens.
func TestRecheckRebuildsAfterReinstall(t *testing.T) {
	f := newFake(t)
	cfg, gh := load(t, true, reinstallLayout)
	b := newBroker(t, f, "acme/app", "solo/tool")
	b.set(1, fakeSet{name: "small", labels: []string{"small"}, group: 1, disableUpdate: true})
	for _, id := range []string{"42", "43", "77"} {
		f.route("/api/v3/app/installations/"+id+"/access_tokens", reply(http.StatusCreated,
			`{"token":"ghs_scaleset`+id+`","expires_at":"`+time.Now().Add(time.Hour).UTC().Format(time.RFC3339)+`"}`))
	}
	f.app(42, "/repos/acme/app/installation")
	f.route("/repos/solo/tool/installation", jsonOK(`{"id":77}`))
	c := &clock{t: time.Now()}
	clockSleep(t, c)
	s, r, _, rec := newTestScaleSets(t, f, gh, c)
	current := int64(42)
	s.resolve = func(ctx context.Context, sc *config.Scope) (int64, error) {
		if sc.Name == "acme/app" {
			return current, nil
		}
		return r.installation(ctx, sc)
	}
	if _, err := s.JIT(t.Context(), scope(t, cfg, "solo/tool"), ScaleSet{Scope: "repo/21", Name: "solo/tool", Profile: "small", ID: 5}, "r"); err != nil {
		t.Fatalf("JIT(solo/tool) = %v", err)
	}

	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	h := &handler{capacity: 1}
	h.after = func(n int) {
		switch n {
		case 1:
			current = 43
			if err := s.Recheck(ctx); err != nil {
				t.Errorf("Recheck = %v", err)
			}
		case 2:
			cancel()
		}
	}
	s.Listen(ctx, scope(t, cfg, "acme/app"), ScaleSet{Scope: "repo/11", Name: "acme/app", Profile: "small", ID: 1}, "manade", h)

	t.Run("mintsWithTheAppJWT", func(t *testing.T) {
		calls := f.seen("/api/v3/app/installations/42/access_tokens")
		if len(calls) != 1 {
			t.Fatalf("installation 42 mints = %d, want 1", len(calls))
		}
		auth := calls[0].header.Get("Authorization")
		if jwt, ok := strings.CutPrefix(auth, "Bearer "); !ok || strings.Count(jwt, ".") != 2 || strings.Contains(auth, "PRIVATE KEY") {
			t.Errorf("mint authorization = %q, want a signed JWT and never the key", auth)
		}
	})
	t.Run("rebuiltOnTheNewInstallation", func(t *testing.T) {
		if n := len(f.seen("/api/v3/app/installations/43/access_tokens")); n != 1 {
			t.Errorf("installation 43 mints = %d, want 1 from the rebuilt client", n)
		}
		if len(h.opened) != 2 {
			t.Errorf("sessions opened = %d, want 2: the first and the reopened one", len(h.opened))
		}
		b.do(func(b *broker) {
			if b.closes != 2 {
				t.Errorf("closes = %d, want the old session's and the shutdown's", b.closes)
			}
		})
		if n := rec.CountLevel(slog.LevelInfo, "installation changed"); n != 1 {
			t.Errorf("reinstall INFO lines = %d, want 1", n)
		}
	})
	t.Run("configuredIDKept", func(t *testing.T) {
		if n := len(f.seen("/api/v3/app/installations/77/access_tokens")); n != 1 {
			t.Errorf("installation 77 mints = %d, want the one before Recheck", n)
		}
		if n := len(f.seen("/repos/solo/tool/installation")); n != 1 {
			t.Errorf("solo/tool lookups = %d, want the one proof of its configured installation_id and none at Recheck", n)
		}
	})
}

// A recorded scale set is gone once GitHub answers 404 for its ID or names
// another set by it; any other failure tells nothing.
func TestExists(t *testing.T) {
	f := newFake(t)
	cfg, gh := load(t, false, setLayout)
	b := newBroker(t, f, "acme/app")
	b.set(1, fakeSet{name: "small", labels: []string{"small"}, group: 1, disableUpdate: true})
	b.set(2, fakeSet{name: "big", labels: []string{"big"}, group: 1, disableUpdate: true})
	s, _, _, _ := newTestScaleSets(t, f, gh, &clock{t: time.Now()})
	sc := scope(t, cfg, "acme/app")
	for _, tc := range []struct {
		name  string
		ss    ScaleSet
		found bool
	}{
		{name: "present", ss: ScaleSet{Scope: "repo/11", Name: "acme/app", Profile: "small", ID: 1}, found: true},
		{name: "notFound", ss: ScaleSet{Scope: "repo/11", Name: "acme/app", Profile: "small", ID: 9}},
		{name: "anotherSetUnderTheID", ss: ScaleSet{Scope: "repo/11", Name: "acme/app", Profile: "small", ID: 2}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			found, err := s.Exists(t.Context(), sc, tc.ss)
			if err != nil || found != tc.found {
				t.Errorf("Exists(%+v) = %v, %v; want %v", tc.ss, found, err, tc.found)
			}
		})
	}
	t.Run("failureTellsNothing", func(t *testing.T) {
		f.route("/svc/_apis/runtime/runnerscalesets/1", reply(http.StatusForbidden, `{}`))
		if found, err := s.Exists(t.Context(), sc, ScaleSet{Scope: "repo/11", Name: "acme/app", Profile: "small", ID: 1}); err == nil {
			t.Errorf("Exists on a failing GitHub = %v with no error, want the failure", found)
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
	s, _, _, _ := newTestScaleSets(t, f, gh, &clock{t: time.Now()})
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
	s, _, _, _ := newTestScaleSets(t, f, gh, &clock{t: time.Now()})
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
