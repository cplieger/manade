package api_test

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/cplieger/access"
	"github.com/cplieger/go/storewire/backupapi"
	"github.com/cplieger/go/storewire/settingsapi"
)

// A program makes a backup before an update, sees it in the list, and sets the hour and the
// folder. It brings none back, deletes none and does not have fewer of them kept: that takes
// a person who has just signed in.
func TestAProgramMakesABackup(t *testing.T) {
	a := newApp(t)
	made := want[backupapi.Attempt](t, a.serve(a.request(t, http.MethodPost, "/backups/make", "")), http.StatusAccepted)
	for wait := time.Now().Add(time.Minute); made.Ended == nil; time.Sleep(20 * time.Millisecond) {
		if time.Now().After(wait) {
			t.Fatalf("the attempt is %+v after a minute", made)
		}
		made = want[backupapi.Attempt](t, a.serve(a.request(t, http.MethodGet, "/backups/attempts/"+string(made.Attempt), "")), http.StatusOK)
	}
	all := want[backupapi.Runs](t, a.serve(a.request(t, http.MethodGet, "/backups/runs", "")), http.StatusOK)
	if len(all.Runs) != 1 || made.Failed != "" || all.Runs[0].Run != made.Run || all.Runs[0].Why != "by_key" || all.Runs[0].By != "alice@home.example (all)" || len(all.Runs[0].Files) != 2 {
		t.Fatalf("the attempt is %+v and the list %+v, want one backup of both files, by the key", made, all)
	}
	for _, c := range []struct{ method, path, body string }{
		{http.MethodPost, "/backups/restore", `{"run":"` + string(made.Run) + `"}`},
		{http.MethodDelete, "/backups/runs/" + string(made.Run), ""},
	} {
		if w := a.serve(a.tagged(t, c.method, c.path, "0", c.body)); w.Code != http.StatusForbidden && w.Code != http.StatusUnauthorized {
			t.Errorf("%s %s by a key answers %d %s, want it refused", c.method, c.path, w.Code, w.Body)
		}
	}
	was := want[settingsapi.View[backupapi.Settings]](t, a.serve(a.request(t, http.MethodGet, "/settings/backups", "")), http.StatusOK)
	set := func(nightly backupapi.Kept) *httptest.ResponseRecorder {
		next := was.Value
		next.Hour, next.Nightly = 5, nightly
		body, err := json.Marshal(map[string]any{"value": next})
		if err != nil {
			t.Fatal(err)
		}
		return a.serve(a.tagged(t, http.MethodPut, "/settings/backups", was.Tag, string(body)))
	}
	refused(t, set(was.Value.Nightly-1), http.StatusForbidden, "person_required")
	if now := want[settingsapi.View[backupapi.Settings]](t, set(was.Value.Nightly+1), http.StatusOK).Value; now.Hour != 5 || now.Nightly != was.Value.Nightly+1 {
		t.Errorf("a key has set %+v, want the hour 5 and one more kept", now)
	}
	if a.restarts != 0 {
		t.Error("a refused call restarts manade")
	}
	looks := a.newKey(t, "looks", access.RightView)
	if w := a.serve(a.by(t, looks, http.MethodPost, "/backups/make", "")); w.Code != http.StatusForbidden {
		t.Errorf("a key without the right makes a backup: %d %s", w.Code, w.Body)
	}
	if w := a.serve(a.by(t, looks, http.MethodGet, "/backups/state", "")); w.Code != http.StatusOK {
		t.Errorf("who may look does not see how the backups stand: %d %s", w.Code, w.Body)
	}
}
