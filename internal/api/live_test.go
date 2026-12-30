package api_test

import (
	"context"
	"errors"
	"maps"
	"net/http"
	"slices"
	"testing"
	"testing/synctest"
	"time"

	"github.com/cplieger/go/httpwire"
	"github.com/cplieger/go/sqlitestore/storetest"
	"github.com/cplieger/manade/internal/pool"
	"github.com/cplieger/manade/internal/store"
)

// every are all lists that a page can hear of.
const every = "/lists/now?kind=hosts&kind=profiles&kind=repositories&kind=connections&kind=jobs&kind=status&kind=runs&kind=journal"

// What a page shows is read again when it has changed, and only then: each change moves the
// lists that show it, whoever or whatever has made it.
func TestAListSaysThatItHasChanged(t *testing.T) {
	a := newApp(t)
	a.pool.now.Booted = true
	history := func(t *testing.T, fn func(*store.HistoryTx) error) {
		t.Helper()
		if err := a.store.UpdateHistory(t.Context(), fn); err != nil {
			t.Fatal(err)
		}
	}
	synctest.Test(t, func(t *testing.T) {
		ctx, stop := context.WithCancel(t.Context())
		over := make(chan struct{})
		go func() { a.api.Watch(ctx); close(over) }()
		defer func() { stop(); <-over }()
		where := func() map[string]httpwire.ListVersion {
			t.Helper()
			time.Sleep(2 * time.Second)
			synctest.Wait()
			at := want[httpwire.ListsWord](t, a.serve(a.request(t, http.MethodGet, every, "")), http.StatusOK).At
			if len(at) != 8 {
				t.Fatalf("the lists are %v, want eight", at)
			}
			return at
		}
		where()
		was := where()
		for range 30 {
			if now := where(); !maps.Equal(now, was) {
				t.Fatalf("the lists are at %v and were at %v, though nothing has changed", now, was)
			}
		}
		for _, step := range []struct {
			name string
			do   func()
			want []string
		}{
			{"a job waits", func() {
				a.pool.mu.Lock()
				a.pool.now.Waiting = []pool.Waiting{{Repo: "repo/5/12", Name: "test", RunID: 4, Reason: pool.JobWaitingForSlot, Created: ended}}
				a.pool.mu.Unlock()
			}, []string{"jobs", "status"}},
			{"a machine is added", func() {
				if w := a.serve(a.request(t, http.MethodPost, "/hosts", `{"name":"nas","join":false}`)); w.Code != http.StatusCreated {
					t.Fatalf("answered %d %s", w.Code, w.Body)
				}
			}, []string{"hosts", "journal"}},
			{"a job runs", func() {
				history(t, func(h *store.HistoryTx) error {
					return h.PutRun(&store.Run{ID: 1, Repository: "alice/app", Runner: "r1", SeenAt: time.Now()})
				})
			}, []string{"jobs"}},
			{"it has ended", func() {
				history(t, func(h *store.HistoryTx) error {
					return h.PutRun(&store.Run{ID: 1, Repository: "alice/app", Runner: "r1", SeenAt: time.Now(), EndedAt: time.Now()})
				})
			}, []string{"jobs", "runs"}},
			{"what it left is kept", func() {
				history(t, func(h *store.HistoryTx) error {
					return h.PutBlob(1, &store.Blob{StoredAt: time.Now(), Log: "text"})
				})
			}, []string{"runs"}},
			{"the finished jobs are cleared", func() {
				if w := a.serve(a.request(t, http.MethodPost, "/runs/clear", `{"before":"2100-01-01T00:00:00Z"}`)); w.Code != http.StatusOK {
					t.Fatalf("answered %d %s", w.Code, w.Body)
				}
			}, []string{"journal", "runs"}},
			{"a key is there", func() {
				if err := a.store.PutCredential(t.Context(), &store.Credential{Key: "spare", Name: "Spare", Kind: store.CredentialToken, Binding: 9, Sealed: "sealed"}); err != nil {
					t.Fatal(err)
				}
			}, []string{"connections", "status"}}, // which said that there is none
			{"a moment in which nothing can be read", func() {
				undo := storetest.FailReads(t, a.store.DB(), errors.New("test: the disk is gone"))
				time.Sleep(3 * time.Second)
				synctest.Wait()
				undo()
			}, nil},
		} {
			was = where()
			step.do()
			now := where()
			var moved []string
			for list, at := range now {
				if at != was[list] {
					moved = append(moved, list)
				}
			}
			if slices.Sort(moved); !slices.Equal(moved, step.want) {
				t.Errorf("%s: %q have changed, want %q", step.name, moved, step.want)
			}
		}
		// Nobody listens for a while. A page can read a list then that is soon as it was before,
		// so whoever listens again reads each one once more.
		was = where()
		time.Sleep(2 * time.Minute)
		a.pool.mu.Lock()
		looks := a.pool.looks
		a.pool.mu.Unlock()
		time.Sleep(10 * time.Minute)
		a.pool.mu.Lock()
		if a.pool.looks != looks {
			t.Errorf("the pool was looked at %d times while nobody listened", a.pool.looks-looks)
		}
		a.pool.mu.Unlock()
		where()
		for list, at := range where() {
			if at == was[list] && list != "runs" && list != "journal" {
				t.Errorf("%s counts as read, though nobody has looked at it for a while", list)
			}
		}
	})
}
