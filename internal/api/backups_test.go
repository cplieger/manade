package api_test

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/cplieger/access"
	"github.com/cplieger/go/storewire/backupapi"
	"github.com/cplieger/go/storewire/settingsapi"
)

// A program makes a backup before an update, sees it in the list, and sets up the nightly one:
// its folder, its hour and more that stay. It brings none back, deletes none and keeps no
// fewer: that takes a person who has just signed in.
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
	if len(all.Runs) != 1 || made.Failed != "" || all.Runs[0].Run != made.Run || all.Runs[0].Why != "by_key" || all.Runs[0].By != "alice@home.example (API key all)" || len(all.Runs[0].Files) != 2 {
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
	nights := func(nightly int) *httptest.ResponseRecorder {
		t.Helper()
		was := want[settingsapi.View[backupapi.Settings]](t, a.serve(a.request(t, http.MethodGet, "/settings/backups", "")), http.StatusOK)
		return a.serve(a.tagged(t, http.MethodPut, "/settings/backups", was.Tag, fmt.Sprintf(`{"value":{"hour":5,"nightly":%d,"by_hand":7,"by_key":3}}`, nightly)))
	}
	if w := nights(8); w.Code != http.StatusOK {
		t.Errorf("a later hour and one more by a key answer %d %s, want them saved", w.Code, w.Body)
	}
	if got := a.journal(t); len(got) == 0 || got[0] != "alice@home.example (API key all): settings_saved backups map[change:1]" {
		t.Errorf("the journal is %q, want who has changed the backups", got)
	}
	for _, fewer := range []int{2, 0} {
		if w := nights(fewer); w.Code != http.StatusForbidden && w.Code != http.StatusUnauthorized {
			t.Errorf("%d nightly ones in place of 8 by a key answer %d %s, want it refused", fewer, w.Code, w.Body)
		}
	}
	if w := a.serve(a.request(t, http.MethodPost, "/backups/move", `{"folder":"elsewhere"}`)); w.Code != http.StatusConflict || !strings.Contains(w.Body.String(), "backup_folder_gone") { // none is mounted
		t.Errorf("another folder by a key answers %d %s, want that it is not there", w.Code, w.Body)
	}
	if a.restarts != 0 {
		t.Error("a refused call restarts manade")
	}
	looks := a.newKey(t, "looks", access.RightView)
	if w := a.serve(a.by(t, looks, http.MethodPost, "/backups/make", "")); w.Code != http.StatusForbidden {
		t.Errorf("a key without the right makes a backup: %d %s", w.Code, w.Body)
	}
	for path, code := range map[string]int{"/backups/state": http.StatusOK, "/settings/backups": http.StatusOK} {
		if w := a.serve(a.by(t, looks, http.MethodGet, path, "")); w.Code != code {
			t.Errorf("who may look asks for %s: %d %s, want %d", path, w.Code, w.Body, code)
		}
	}
}
