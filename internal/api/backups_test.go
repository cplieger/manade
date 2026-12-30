package api_test

import (
	"net/http"
	"testing"
	"time"

	"github.com/cplieger/access"
	"github.com/cplieger/go/storewire/backupapi"
)

// A program makes a backup before an update and sees it in the list. It brings none back,
// deletes none and does not set how many stay: that takes a person who has just signed in.
func TestAProgramMakesABackup(t *testing.T) {
	a := newApp(t)
	made := want[backupapi.Attempt](t, a.serve(a.request(t, http.MethodPost, "/backups/make", "")), http.StatusAccepted)
	for wait := time.Now().Add(20 * time.Second); made.Ended == nil; time.Sleep(20 * time.Millisecond) {
		if time.Now().After(wait) {
			t.Fatalf("the attempt is %+v after 20 seconds", made)
		}
		made = want[backupapi.Attempt](t, a.serve(a.request(t, http.MethodGet, "/backups/attempts/"+string(made.Attempt), "")), http.StatusOK)
	}
	all := want[backupapi.Runs](t, a.serve(a.request(t, http.MethodGet, "/backups/runs", "")), http.StatusOK)
	if len(all.Runs) != 1 || made.Failed != "" || all.Runs[0].Run != made.Run || all.Runs[0].Why != "by_key" || all.Runs[0].By != "alice@home.example (all)" || len(all.Runs[0].Files) != 2 {
		t.Fatalf("the attempt is %+v and the list %+v, want one backup of both files, by the key", made, all)
	}
	if n, there := all.Runs[0].Counts["finished_jobs"]; !there || n != 0 {
		t.Errorf("it counts %v, want no finished job", all.Runs[0].Counts)
	}
	for _, c := range []struct{ method, path, body string }{
		{http.MethodPost, "/backups/restore", `{"run":"` + string(made.Run) + `"}`},
		{http.MethodDelete, "/backups/runs/" + string(made.Run), ""},
		{http.MethodPost, "/backups/move", `{"folder":""}`},
		{http.MethodPut, "/settings/backups", `{"value":{"hour":3,"nightly":1,"by_hand":1,"by_key":1}}`},
	} {
		if w := a.serve(a.tagged(t, c.method, c.path, "0", c.body)); w.Code != http.StatusForbidden && w.Code != http.StatusUnauthorized {
			t.Errorf("%s %s by a key answers %d %s, want it refused", c.method, c.path, w.Code, w.Body)
		}
	}
	if a.restarts != 0 {
		t.Error("a refused call restarts manade")
	}
	looks := a.newKey(t, "looks", access.RightView, access.RightSettings)
	if w := a.serve(a.by(t, looks, http.MethodPost, "/backups/make", "")); w.Code != http.StatusForbidden {
		t.Errorf("a key without the right makes a backup: %d %s", w.Code, w.Body)
	}
	if w := a.serve(a.by(t, looks, http.MethodGet, "/backups/state", "")); w.Code != http.StatusOK {
		t.Errorf("who may look does not see how the backups stand: %d %s", w.Code, w.Body)
	}
}
