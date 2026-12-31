package api_test

import (
	"context"
	"errors"
	"net/http"
	"slices"
	"testing"
	"time"

	"github.com/cplieger/go/httpwire"
	"github.com/cplieger/go/sqlitestore/storetest"
	"github.com/cplieger/manade/internal/api"
	"github.com/cplieger/manade/internal/pool"
	"github.com/cplieger/manade/internal/store"
)

// lists is an app whose lists are looked at, and where they were.
type lists struct {
	*app
	t   *testing.T
	was map[string]httpwire.ListVersion
}

// now answers where each list is.
func (l *lists) now() map[string]httpwire.ListVersion {
	l.t.Helper()
	const every = "/lists/now?kind=hosts&kind=profiles&kind=repositories&kind=connections&kind=jobs&kind=status&kind=runs&kind=journal&kind=today"
	at := want[httpwire.ListsWord](l.t, l.serve(l.request(l.t, http.MethodGet, every, "")), http.StatusOK).At
	if len(at) != 9 {
		l.t.Fatalf("the lists are %v, want nine", at)
	}
	return at
}

// moved are the lists that have changed since was.
func (l *lists) moved() []string {
	l.t.Helper()
	var out []string
	for list, at := range l.now() {
		if at != l.was[list] {
			out = append(out, list)
		}
	}
	slices.Sort(out)
	return out
}

func (l *lists) looks() int {
	l.pool.mu.Lock()
	defer l.pool.mu.Unlock()
	return l.pool.looks
}

// looked waits until each list was looked at some times more, by an app that listens.
func (l *lists) looked() {
	l.t.Helper()
	from := l.looks()
	for wait := time.Now().Add(20 * time.Second); l.looks() < from+30; time.Sleep(5 * time.Millisecond) {
		if l.now(); time.Now().After(wait) {
			l.t.Fatal("nobody looks at the lists")
		}
	}
}

// expect waits until want have changed, and sees that no other list does.
func (l *lists) expect(what string, want ...string) {
	l.t.Helper()
	for wait := time.Now().Add(10 * time.Second); !slices.Equal(l.moved(), want) && time.Now().Before(wait); {
		time.Sleep(5 * time.Millisecond)
	}
	l.looked()
	if got := l.moved(); !slices.Equal(got, want) {
		l.t.Errorf("%s: %q have changed, want %q", what, got, want)
	}
	l.was = l.now()
}

func newLists(t *testing.T) *lists {
	t.Helper()
	api.LookOften(t)
	l := &lists{app: newApp(t), t: t}
	l.pool.now.Booted = true
	ctx, stop := context.WithCancel(t.Context())
	over := make(chan struct{})
	go func() { l.api.Watch(ctx); close(over) }()
	t.Cleanup(func() { stop(); <-over })
	l.looked()
	l.was = l.now()
	return l
}

func (l *lists) waits(jobs ...pool.Waiting) {
	l.pool.mu.Lock()
	defer l.pool.mu.Unlock()
	l.pool.now.Waiting = jobs
}

var waitingJob = pool.Waiting{Repo: "repo/5/12", Name: "test", RunID: 4, Reason: pool.JobWaitingForSlot, Created: ended}

// What a page shows is read again when it has changed, and only then: each change moves the
// lists that show it, whoever or whatever has made it.
func TestAListSaysThatItHasChanged(t *testing.T) {
	l := newLists(t)
	history := func(fn func(*store.HistoryTx) error) {
		t.Helper()
		if err := l.store.UpdateHistory(t.Context(), fn); err != nil {
			t.Fatal(err)
		}
	}
	asks := func(path, body string, status int) {
		t.Helper()
		if w := l.serve(l.request(t, http.MethodPost, path, body)); w.Code != status {
			t.Fatalf("answered %d %s", w.Code, w.Body)
		}
	}
	l.expect("nothing happens")
	first := waitingJob
	first.Name, first.Created = "lint", ended.Add(-time.Hour)
	l.waits(waitingJob, first) // the page sorts them, the pool does not
	l.expect("two jobs wait", "jobs", "status")
	if w := l.serve(l.request(t, http.MethodGet, "/jobs?offers=true", "")); w.Code != http.StatusOK {
		t.Fatalf("answered %d %s", w.Code, w.Body)
	}
	l.expect("a page reads them")
	asks("/hosts", `{"name":"nas"}`, http.StatusCreated)
	l.looked()
	if got := l.moved(); !slices.Contains(got, "hosts") || !slices.Contains(got, "journal") || slices.Contains(got, "runs") {
		t.Errorf("a machine is added: %q have changed, want hosts and the journal, and no finished job", got)
	}
	l.was = l.now() // others say for a moment that the pool does not run by this save yet
	run := store.Run{ID: 1, Repository: "alice/app", Runner: "r1", SeenAt: ended}
	history(func(h *store.HistoryTx) error { return h.PutRun(&run) })
	l.expect("a job runs", "jobs")
	run.EndedAt = ended
	history(func(h *store.HistoryTx) error { return h.PutRun(&run) })
	l.expect("it has ended", "jobs", "runs")
	history(func(h *store.HistoryTx) error { return h.PutBlob(1, &store.Blob{StoredAt: ended, Log: "text"}) })
	l.expect("what it left is kept", "runs")
	if w := l.serve(l.person(t, http.MethodPost, "/runs/clear", `{"before":"2100-01-01T00:00:00Z"}`)); w.Code != http.StatusOK {
		t.Fatalf("clearing the history: %d %s", w.Code, w.Body)
	}
	l.expect("the finished jobs are cleared", "journal", "runs")
	if ok, err := l.store.SaveConnection(t.Context(), &store.Actor{}, &store.Credential{Key: "spare", Name: "Spare", Kind: store.CredentialToken, Binding: 9, Sealed: "sealed"}, 0); err != nil || !ok {
		t.Fatal(ok, err)
	}
	l.expect("a key is there", "connections", "journal", "status") // which said that there is none
	undo := storetest.FailReads(t, l.store.DB(), errors.New("test: the disk is gone"))
	all := []string{"connections", "hosts", "jobs", "profiles", "repositories", "status"}
	l.expect("nothing can be read", all...)
	undo()
	l.expect("it can again", all...)
}

// A page can read what is over a moment later, before anybody looks. It hears that this is
// not what is there any more.
func TestAReadBetweenTwoLooks(t *testing.T) {
	l := newLists(t)
	l.waits(waitingJob)
	l.expect("a job waits", "jobs", "status")
	time.Sleep(time.Second) // nobody listens, so nobody looks
	before := l.looks()
	time.Sleep(100 * time.Millisecond)
	if n := l.looks(); n != before {
		t.Errorf("the pool was looked at %d times while nobody listened", n-before)
	}
	l.waits()
	if at := l.now()["jobs"]; at == l.was["jobs"] {
		t.Error("the first who listens again does not hear what has changed meanwhile")
	}
	l.waits(waitingJob)
	l.looked()
	time.Sleep(time.Second)
	l.waits()
	read := l.serve(l.request(t, http.MethodGet, "/jobs", "")).Header().Get("List-Version")
	l.waits(waitingJob)
	l.looked()
	if now := `jobs="` + string(l.now()["jobs"]) + `"`; read == "" || read == now {
		t.Errorf("a page that has read what is over is at %s, and the list is at %s", read, now)
	}
}

// Another time zone moves midnight, so an open chart is read again.
func TestAnotherTimeZoneIsAnotherDay(t *testing.T) {
	l := newLists(t)
	tag := tagOf(t, l.serve(l.request(t, http.MethodGet, "/settings/general", "")))
	if w := l.serve(l.tagged(t, http.MethodPut, "/settings/general", tag, `{"value":{"time_zone":"Pacific/Kiritimati"}}`)); w.Code != http.StatusOK {
		t.Fatalf("answered %d %s", w.Code, w.Body)
	}
	l.looked()
	if got := l.moved(); !slices.Contains(got, "today") {
		t.Errorf("%q have changed, want today among them", got)
	}
}
