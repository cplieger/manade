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
	"github.com/cplieger/go/httpwire"
	"github.com/cplieger/go/httpwire/httpwiretest"
	"github.com/cplieger/manade/internal/signin"
	"github.com/cplieger/manade/internal/store"
	"github.com/cplieger/manade/internal/wire"
)

var ended = time.Date(2026, 12, 29, 3, 0, 0, 0, time.UTC)

// ran puts five finished jobs into the history, number 1 the oldest, and what the last
// one left.
func (a *app) ran(t *testing.T) {
	t.Helper()
	if err := a.store.UpdateHistory(t.Context(), func(h *store.HistoryTx) error {
		var err error
		for i := range uint64(5) {
			code := 1
			err = errors.Join(err, h.PutRun(&store.Run{
				ID: i + 1, RunID: 70, Repository: "alice/app", Job: "test", Profile: "default", Host: "nas", Runner: fmt.Sprint("r", i), Image: "sha256:image", Result: "failed", Exit: "failed", ExitCode: &code,
				SeenAt: ended, EndedAt: ended.Add(time.Duration(i) * time.Minute), WaitMS: 1500, DurationMS: 60000, Usage: &store.Usage{CPUMS: 9, PeakMemory: 1 << 30},
			}))
		}
		return errors.Join(err, h.PutBlob(5, &store.Blob{StoredAt: ended, Log: "<script>alert(1)</script>\n", Diag: []byte("tar"), Blocked: []string{"registry.npmjs.org"}}))
	}); err != nil {
		t.Fatal(err)
	}
}

// The finished jobs are read page by page, each once, also when another one ends
// between two pages.
func TestTheFinishedJobs(t *testing.T) {
	a := newApp(t)
	a.ran(t)
	read := func(query string) httpwire.List[wire.RunView] {
		t.Helper()
		return want[httpwire.List[wire.RunView]](t, a.serve(a.request(t, http.MethodGet, "/runs?limit=2"+query, "")), http.StatusOK)
	}
	ids := func(l httpwire.List[wire.RunView]) (out []wire.RunID) {
		for i := range l.Items {
			out = append(out, l.Items[i].ID)
		}
		return out
	}
	one := read("")
	if err := a.store.UpdateHistory(t.Context(), func(h *store.HistoryTx) error {
		return h.PutRun(&store.Run{ID: 6, Repository: "alice/web", Result: "succeeded", SeenAt: ended, EndedAt: ended.Add(time.Hour)})
	}); err != nil {
		t.Fatal(err)
	}
	two := read("&cursor=" + one.NextCursor)
	three := read("&cursor=" + two.NextCursor)
	back := read("&cursor=" + three.PrevCursor)
	if !slices.Equal(ids(one), []wire.RunID{5, 4}) || !slices.Equal(ids(two), []wire.RunID{3, 2}) || !slices.Equal(ids(three), []wire.RunID{1}) || !slices.Equal(ids(back), []wire.RunID{3, 2}) || three.NextCursor != "" || one.PrevCursor != "" {
		t.Errorf("pages %v, %v, %v and back %v; want 5 4, 3 2, 1 and 3 2", ids(one), ids(two), ids(three), ids(back))
	}
	if three.Offset != 5 || three.Total != 6 {
		t.Errorf("the last page is at %d of %d, want 5 of 6", three.Offset, three.Total)
	}
	for query, found := range map[string][]wire.RunID{"&q=WEB": {6}, "&q=test+app": {5, 4}, "&repository=alice/web&repository=alice/app": {6, 5}, "&account=acme": nil, "&account=alice&result=succeeded": {6}} {
		if got := ids(read(query)); !slices.Equal(got, found) {
			t.Errorf("%s: %v, want %v", query, got, found)
		}
	}
	if s := a.serve(a.request(t, http.MethodGet, "/runs?limit=1&counts=true&result=succeeded", "")).Body.String(); !strings.Contains(s, `"result":{"failed":5,"succeeded":1}`) || !strings.Contains(s, `"repository":{"alice/web":1}`) {
		t.Errorf("the numbers behind the filters: %s", s)
	}
	if got := ids(read("&repository=alice/web&result=succeeded")); !slices.Equal(got, []wire.RunID{6}) {
		t.Errorf("of alice/web %v, want 6", got)
	}
	if err := a.store.UpdateHistory(t.Context(), func(h *store.HistoryTx) error {
		return h.PutRun(&store.Run{ID: 7, Repository: "alice/lost", SeenAt: ended, EndedAt: ended.Add(-time.Hour)})
	}); err != nil {
		t.Fatal(err)
	}
	if got := ids(read("&result=unknown")); !slices.Equal(got, []wire.RunID{7}) {
		t.Errorf("with no result %v, want 7", got)
	}
	if err := a.store.UpdateHistory(t.Context(), func(h *store.HistoryTx) error { return h.DeleteRun(7) }); err != nil {
		t.Fatal(err)
	}
	if got := ids(read("&ended_from=2026-12-29T03:01:00Z&ended_to=2026-12-29T03:02:00Z")); !slices.Equal(got, []wire.RunID{3, 2}) {
		t.Errorf("in one minute %v, want 3 and 2: both ends count", got)
	}

	if _, err := a.store.ClearRuns(t.Context(), &store.Actor{}, ended.Add(90*time.Second)); err != nil { // number 1 and 2
		t.Fatal(err)
	}
	gone := read("&cursor=" + two.NextCursor)
	if len(gone.Items) != 0 || gone.Offset != 4 || gone.Total != 4 || gone.NextCursor != "" {
		t.Errorf("after the last one %+v, want the end of four", gone)
	}
	if got := ids(read("&cursor=" + gone.PrevCursor)); !slices.Equal(got, []wire.RunID{4, 3}) {
		t.Errorf("back from there %v, want 4 and 3", got)
	}
	if got := ids(read("&cursor=" + two.PrevCursor)); !slices.Equal(got, []wire.RunID{5, 4}) {
		t.Errorf("before the second page %v, want 5 and 4", got)
	}

	r := want[wire.RunView](t, a.serve(a.request(t, http.MethodGet, "/runs/5", "")), http.StatusOK)
	if r.Left == nil || r.Left.Blocked != 1 || r.Left.Log != 26 || r.Left.Diagnostics != 3 || r.Used == nil || r.Waited != 1500 || r.ExitCode == nil || *r.ExitCode != 1 || r.Image != "sha256:image" {
		t.Errorf("%+v, want what it left, what it used and its image", r)
	}
	if r := want[wire.RunView](t, a.serve(a.request(t, http.MethodGet, "/runs/4", "")), http.StatusOK); r.Left != nil {
		t.Errorf("%+v, want nothing left", r.Left)
	}
	refused(t, a.serve(a.request(t, http.MethodGet, "/runs/99", "")), http.StatusNotFound, "run_unknown")
}

// What a job printed is a file to save, for those who may read logs alone.
func TestWhatAFailedJobLeft(t *testing.T) {
	a := newApp(t)
	a.ran(t)
	looks := a.newKey(t, "looks", access.RightView)
	for path, want := range map[string][2]string{"log": {"text/plain; charset=utf-8", "<script>alert(1)</script>\n"}, "diagnostics": {"application/x-tar", "tar"}} {
		w := a.serve(a.request(t, http.MethodGet, "/runs/5/"+path, ""))
		if w.Code != http.StatusOK || w.Header().Get("Content-Type") != want[0] || w.Body.String() != want[1] || !strings.HasPrefix(w.Header().Get("Content-Disposition"), "attachment;") {
			t.Errorf("%s answers %d %v %q, want %q as a file", path, w.Code, w.Header(), w.Body, want[1])
		}
		refused(t, a.serve(a.by(t, looks, http.MethodGet, "/runs/5/"+path, "")), http.StatusForbidden, "auth_right_required")
		refused(t, a.serve(a.request(t, http.MethodGet, "/runs/4/"+path, "")), http.StatusNotFound, "run_unknown")
	}
}

// The names that a job was kept from are for those who may read logs.
func TestWhatAJobWasKeptFrom(t *testing.T) {
	a := newApp(t)
	a.ran(t)
	if got := want[wire.BlockedNames](t, a.serve(a.request(t, http.MethodGet, "/runs/5/blocked", "")), http.StatusOK); !slices.Equal(got.Names, []string{"registry.npmjs.org"}) {
		t.Errorf("%q, want the registry", got.Names)
	}
	refused(t, a.serve(a.by(t, a.newKey(t, "looks", access.RightView), http.MethodGet, "/runs/5/blocked", "")), http.StatusForbidden, "auth_right_required")
	refused(t, a.serve(a.request(t, http.MethodGet, "/runs/4/blocked", "")), http.StatusNotFound, "run_unknown")
}

// Only who may delete the history does, and the journal says who did what.
func TestTheJournalSaysWhoDidWhat(t *testing.T) {
	a := newApp(t)
	a.ran(t)
	const until = `{"before":"2026-12-29T03:02:00Z"}`
	refused(t, a.serve(a.by(t, a.newKey(t, "looks", access.RightView, access.RightSettings), http.MethodPost, "/runs/clear", until)), http.StatusForbidden, "auth_right_required")
	if n := want[wire.RunsCleared](t, a.serve(a.by(t, a.newKey(t, "clears", signin.RightHistory), http.MethodPost, "/runs/clear", until)), http.StatusOK); n.Runs != 2 {
		t.Errorf("%d deleted, want 2", n.Runs)
	}
	a.connect(t, "home", `"token":"`+pasted+`","connection":{"name":"Home","keep":false}`)
	want[wire.HostView](t, a.serve(a.by(t, a.newKey(t, "night", signin.RightJobs), http.MethodPost, "/hosts/default/pause", "")), http.StatusOK)
	l := want[httpwire.List[wire.JournalLine]](t, a.serve(a.request(t, http.MethodGet, "/journal", "")), http.StatusOK)
	var got []string
	for _, e := range l.Items {
		got = append(got, fmt.Sprintf("%s %s: %s %s", e.By.Kind, e.By.Name, e.Action, e.Subject))
	}
	if want := []string{
		"api_key alice@home.example (API key night): settings_saved hosts[default]", "api_key alice@home.example (API key all): connection_saved home", "api_key alice@home.example (API key clears): runs_cleared ",
	}; !slices.Equal(got, want) {
		t.Errorf("the journal %q\nwant %q", got, want)
	}
	if strings.Contains(fmt.Sprint(l), pasted) {
		t.Error("the journal holds the text of a key")
	}
	if l := want[httpwire.List[wire.JournalLine]](t, a.serve(a.request(t, http.MethodGet, "/journal?subject=home", "")), http.StatusOK); l.Total != 1 {
		t.Errorf("%d lines of home, want 1", l.Total)
	}
}

func TestEveryAnswerAboutAFinishedJobHasItsShape(t *testing.T) {
	a := newApp(t)
	a.ran(t)
	a.saved(t, written)
	httpwiretest.Contract(t, a.api.API, []httpwiretest.Case{
		{Row: "runs.list", Request: a.request(t, http.MethodGet, "/runs?limit=1", "")},
		{Row: "runs.get", Request: a.request(t, http.MethodGet, "/runs/5", "")},
		{Row: "runs.log", Request: a.request(t, http.MethodGet, "/runs/5/log", "")},
		{Row: "runs.diagnostics", Request: a.request(t, http.MethodGet, "/runs/5/diagnostics", "")},
		{Row: "runs.blocked", Request: a.request(t, http.MethodGet, "/runs/5/blocked", "")},
		{Row: "runs.clear", Request: a.person(t, http.MethodPost, "/runs/clear", `{"before":"2026-12-29T03:00:00Z"}`)},
		{Row: "journal.list", Request: a.request(t, http.MethodGet, "/journal?limit=1", "")},
	})
}
