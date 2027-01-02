package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/cplieger/go/health/v2"
	"github.com/cplieger/go/httpwire"
	"github.com/cplieger/go/sqlitestore"
	"github.com/cplieger/go/storewire/backupapi"
	"github.com/cplieger/manade/docs"
	"github.com/cplieger/manade/internal/status"
	"github.com/cplieger/manade/internal/store"
	"github.com/cplieger/manade/internal/wire"
)

// another leaves a store under dataDir whose file went through steps, which
// are not this build's.
func another(t *testing.T, dataDir string, steps ...sqlitestore.Step) {
	t.Helper()
	set, err := sqlitestore.Create(t.Context(), sqlitestore.Config{
		Dir: filepath.Join(dataDir, store.Folder), Version: "v9.0.0",
		Files: []sqlitestore.File{{Name: "manade", Parts: []sqlitestore.Part{{Name: "manade", Steps: steps}}}},
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := set.Close(t.Context()); err != nil {
		t.Fatal(err)
	}
}

var outageOpsRe = regexp.MustCompile(`msg=store.files.open_failed .*\bops=(\S+)`)

// The key file says that there was a store, wherever KEY_PATH puts it.
func TestAKeyWithoutAStoreIsALoss(t *testing.T) {
	key := filepath.Join(t.TempDir(), "manade.key")
	if err := os.WriteFile(key, []byte("a key"), 0o600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("DATA_DIR", t.TempDir())
	t.Setenv("KEY_PATH", key)
	t.Setenv("OPS_LISTEN_ADDR", "127.0.0.1:0")
	useSocket(t)
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	out, code := &syncBuffer{}, make(chan int, 1)
	go func() { code <- serveControlPlane(ctx, out) }()
	waitFor(t, "the store's outage", out, "store.files.open_failed")
	m := outageOpsRe.FindStringSubmatch(out.String())
	if m == nil {
		t.Fatalf("the outage line names no ops address; log:\n%s", out.String())
	}
	if status, body := get(t, "http://"+m[1]+"/healthz"); status != http.StatusServiceUnavailable || !strings.Contains(body, "the store is gone") {
		t.Errorf("/healthz = %d %s, want 503 and the loss", status, body)
	}
	cancel()
	if c := <-code; c != 0 {
		t.Errorf("the stop = %d, want 0", c)
	}
}

// A store whose folder goes away meanwhile is unhealthy, and the status still says what is
// wrong.
func TestTheStoreGoesAwayWhileManadeRuns(t *testing.T) {
	dir := t.TempDir()
	st, err := openStoreAt(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = st.Close() }()
	if err := os.Rename(filepath.Join(dir, store.Folder), filepath.Join(dir, "away")); err != nil {
		t.Fatal(err)
	}
	f := (&apiPorts{}).facts(t.Context(), st, nil, &status.Facts{})
	gone := func(c health.Condition) bool { return c.Code == sqlitestore.CondGone && c.Unhealthy }
	if !slices.ContainsFunc(f.Files["manade"].Conditions, gone) {
		t.Errorf("wrong is %+v; want the store gone, which is red", f.Files["manade"].Conditions)
	}
	if _, err := st.Files(t.Context()); err == nil {
		t.Error("nobody could ask how much room is left, and the figures would say none")
	}
}

// A store file that cannot open holds the control plane in its outage:
// /healthz answers 503 with the class's reason alone, and with the
// shutdown's beside it through a stop, /readyz answers 503, the log names
// the file, its class and its error, the file is left as it was, and a stop
// exits 0 with the lock released.
func TestControlPlaneHoldsItsStoresOutage(t *testing.T) {
	step := func(n int) sqlitestore.Step {
		return sqlitestore.Step{SQL: fmt.Sprintf("create table t%d(id integer primary key) strict", n)}
	}
	for _, tc := range []struct {
		name, reason string
		write        func(t *testing.T, dir string)
	}{
		{"newer", "written by a newer version of manade", func(t *testing.T, dir string) { another(t, dir, step(1), step(2)) }},
		{"of other tables", "the log says why", func(t *testing.T, dir string) { another(t, dir, step(1)) }},
		{"damaged", "its file is damaged", func(t *testing.T, dir string) {
			another(t, dir, step(1))
			if err := os.WriteFile(filepath.Join(dir, store.Folder, "manade.db"), bytes.Repeat([]byte{0x5a}, 16<<10), 0o600); err != nil {
				t.Fatal(err)
			}
		}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			dir := t.TempDir()
			path := filepath.Join(dir, store.Folder, "manade.db")
			tc.write(t, dir)
			before := snapshotPath(t, path)
			t.Setenv("DATA_DIR", dir)
			t.Setenv("OPS_LISTEN_ADDR", "127.0.0.1:0")
			useSocket(t)
			draining, release := make(chan struct{}), make(chan struct{})
			old := drainHook
			drainHook = func() {
				close(draining)
				<-release
			}
			t.Cleanup(func() { drainHook = old })
			ctx, cancel := context.WithCancel(t.Context())
			defer cancel()
			out := &syncBuffer{}
			code := make(chan int, 1)
			go func() { code <- serveControlPlane(ctx, out) }()
			waitFor(t, "the store's outage", out, "store.files.open_failed")
			m := outageOpsRe.FindStringSubmatch(out.String())
			if m == nil {
				t.Fatalf("the outage line names no ops address; log:\n%s", out.String())
			}
			for _, attr := range []string{"folder=" + filepath.Join(dir, store.Folder), "error="} {
				if !strings.Contains(out.String(), attr) {
					t.Errorf("the outage line lacks %q; log:\n%s", attr, out.String())
				}
			}
			status, body := get(t, "http://"+m[1]+"/healthz")
			if status != http.StatusServiceUnavailable || !strings.Contains(body, tc.reason) || strings.Contains(body, "is starting") {
				t.Errorf("/healthz = %d %s, want 503 with %q alone", status, body, tc.reason)
			}
			if status, body := get(t, "http://"+m[1]+"/readyz"); status != http.StatusServiceUnavailable || !strings.Contains(body, "the store cannot open") {
				t.Errorf("/readyz = %d %s, want 503 naming the store", status, body)
			}
			if _, body := get(t, "http://"+m[1]+"/metrics"); !strings.Contains(body, "manade_booting 1\n") {
				t.Errorf("/metrics does not read booting:\n%s", body)
			} else if !strings.Contains(body, `manade_condition{code="store_unreadable",id=""} 1`) {
				t.Errorf("/metrics does not say that the store cannot be read:\n%s", body)
			}
			anybody, _ := ports(t, out, dir)
			if e := refusal(t, anybody.call(t, http.MethodGet, "/api/status", nil), http.StatusServiceUnavailable, "accounts_unavailable"); !strings.Contains(e.Message, "the store does not open: ") {
				t.Errorf("the API says %q, want what helps", e.Message)
			}
			note := filepath.Join(dir, store.Folder, "keep-all.json")
			for wait := time.Now().Add(10 * time.Second); time.Now().Before(wait); time.Sleep(20 * time.Millisecond) {
				if _, err := os.Stat(note); err == nil {
					break
				}
			}
			if _, err := os.Stat(note); err != nil {
				t.Errorf("nothing says that nobody could sign in, so the night after the repair removes backups: %v", err)
			}
			cancel()
			select {
			case <-draining:
			case <-time.After(10 * time.Second):
				t.Fatalf("the stop never read draining; log:\n%s", out.String())
			}
			status, body = get(t, "http://"+m[1]+"/healthz")
			close(release)
			if status != http.StatusServiceUnavailable || !strings.Contains(body, "the control plane is shutting down") || !strings.Contains(body, tc.reason) {
				t.Errorf("/healthz through the stop = %d %s, want 503 naming the shutdown and %q", status, body, tc.reason)
			}
			if c := <-code; c != 0 {
				t.Errorf("serveControlPlane = %d, want 0; log:\n%s", c, out.String())
			}
			if after := snapshotPath(t, path); !bytes.Equal(after, before) {
				t.Errorf("the outage changed the file: %d bytes, was %d", len(after), len(before))
			}
			if _, err := openStoreAt(dir); err == nil || errors.Is(err, sqlitestore.ErrLocked) {
				t.Errorf("opening after the stop = %v, want the outage's error and no lock held", err)
			}
		})
	}
}

// Where the file of manade's own rows alone is damaged, the owner is still signed in, every
// call that needs it says so, and the owner brings a backup back.
func TestTheOwnerBringsABackupBackOverADamagedStore(t *testing.T) {
	t.Run("alone", func(t *testing.T) { bringBackOverADamagedStore(t, false) })
	t.Run("and a damaged key file", func(t *testing.T) { bringBackOverADamagedStore(t, true) })
}

func bringBackOverADamagedStore(t *testing.T, keyToo bool) {
	t.Helper()
	dir := t.TempDir()
	key := filepath.Join(dir, "manade.key")
	t.Setenv("KEY_PATH", key)
	t.Setenv("DATA_DIR", dir)
	useSocket(t)
	out, stop := startControlPlane(t)
	person := makeOwner(t, out, dir)
	for wait := time.Now().Add(30 * time.Second); strings.Count(out.String(), "backup.made") < 2 && time.Now().Before(wait); time.Sleep(50 * time.Millisecond) {
	} // the first nightly one, which a start without any makes at once
	if code := stop(); code != 0 {
		t.Fatalf("the control plane ended with %d", code)
	}
	f, err := os.OpenFile(filepath.Join(dir, store.Folder, "manade.db"), os.O_WRONLY, 0)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := f.Write(make([]byte, 64)); err != nil || f.Close() != nil {
		t.Fatal(err)
	}
	right, err := os.ReadFile(key)
	if err != nil {
		t.Fatal(err)
	}
	if keyToo {
		if err := os.WriteFile(key, []byte("no key"), 0o600); err != nil {
			t.Fatal(err)
		}
	}

	out, ended, _ := beginUntil(t, "store.files.open_failed")
	again, _ := ports(t, out, dir)
	again.Jar = person.Jar
	hint := again.call(t, http.MethodGet, "/api/auth/me", nil).header.Get("Account-Hint")
	for row, call := range callsWithoutBody(t) {
		if strings.HasPrefix(row, "signin.") { // the settings of the sign-in lie beside the accounts
			continue
		}
		a := again.call(t, call.method, call.path, nil, "Account-Expect", hint, "If-Match", `"1"`)
		if e, err := httpwire.DecodeEnvelope(a.body); err != nil || a.status != http.StatusServiceUnavailable || e.Code != "store_damaged" && row != "forge.delete" {
			t.Errorf("%s answers %d %s, want that the store is damaged", row, a.status, a.body)
		}
	}
	var wrong []string
	for _, c := range read[wire.StatusView](t, again.call(t, http.MethodGet, "/api/status", nil), http.StatusOK).Conditions.Conditions {
		wrong = append(wrong, string(c.Code)+":"+c.ID)
	}
	want := []string{"store_damaged:manade", "store_unreadable:"}
	if keyToo {
		want = slices.Insert(want, 0, "key_file_unusable:")
	}
	if !slices.Equal(wrong, want) {
		t.Errorf("the status names %q, want %q", wrong, want)
	}
	m := outageOpsRe.FindStringSubmatch(out.String())
	if _, body := get(t, "http://"+m[1]+"/metrics"); !strings.Contains(body, `manade_condition{code="store_damaged",id="manade"} 1`) || !strings.Contains(body, "manade_booting 1\n") {
		t.Errorf("the figures do not say that the store is damaged:\n%s", body)
	}
	runs := read[backupapi.Runs](t, again.call(t, http.MethodGet, "/api/backups/runs", nil), http.StatusOK).Runs
	if len(runs) == 0 {
		t.Fatal("no backup is named")
	}
	if want := []backupapi.Agreement{"today_unreadable:manade"}; !slices.Equal(runs[0].Asks, want) {
		t.Errorf("bringing it back asks for %q, want %q", runs[0].Asks, want)
	}
	read[backupapi.Asked](t, again.call(t, http.MethodPost, "/api/backups/restore", backupapi.Restore{Run: runs[0].Run, Agreed: runs[0].Asks}, "Account-Expect", hint), http.StatusAccepted)
	select {
	case code := <-ended:
		if code != 0 {
			t.Fatalf("the control plane ended with %d; log:\n%s", code, out)
		}
	case <-time.After(time.Minute):
		t.Fatalf("the control plane did not end by itself; log:\n%s", out)
	}

	if err := os.WriteFile(key, right, 0o600); err != nil {
		t.Fatal(err)
	}
	out, stop = startControlPlane(t)
	again, _ = ports(t, out, dir)
	again.Jar = person.Jar
	if a := again.call(t, http.MethodGet, "/api/status", nil); a.status != http.StatusOK {
		t.Errorf("after the restore the status answers %d %s", a.status, a.body)
	}
	if code := stop(); code != 0 {
		t.Errorf("the control plane ended with %d", code)
	}
}

type bareCall struct{ method, path string }

// callsWithoutBody are the calls of the document that need manade's own rows and take no
// body, by their names.
func callsWithoutBody(t *testing.T) map[string]bareCall {
	t.Helper()
	var doc struct {
		Paths map[string]map[string]struct {
			Body json.RawMessage `json:"requestBody"`
			Name string          `json:"operationId"`
		} `json:"paths"`
	}
	if err := json.Unmarshal(docs.OpenAPI, &doc); err != nil {
		t.Fatal(err)
	}
	fill := strings.NewReplacer("{id}", "1", "{name}", "default", "{key}", "one")
	out := map[string]bareCall{}
	for path, calls := range doc.Paths {
		for method, c := range calls {
			area, _, _ := strings.Cut(c.Name, ".")
			if c.Body == nil && !slices.Contains([]string{"auth", "backups", "document", "lists"}, area) && !strings.HasPrefix(c.Name, "status.") {
				out[c.Name] = bareCall{strings.ToUpper(method), fill.Replace(path)}
			}
		}
	}
	d := out["forge.delete"]
	d.path += "?version=1"
	out["forge.delete"] = d
	if len(out) < 30 {
		t.Fatalf("the document has %d such calls, want all of them", len(out))
	}
	return out
}

// snapshotPath answers the file's bytes, or nil for a directory.
func snapshotPath(t *testing.T, path string) []byte {
	t.Helper()
	if fi, err := os.Stat(path); err != nil || fi.IsDir() {
		return nil
	}
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return b
}

func get(t *testing.T, url string) (int, string) {
	t.Helper()
	req, err := http.NewRequestWithContext(t.Context(), http.MethodGet, url, http.NoBody)
	if err != nil {
		t.Fatal(err)
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	var b bytes.Buffer
	if _, err := b.ReadFrom(resp.Body); err != nil {
		t.Fatal(err)
	}
	return resp.StatusCode, b.String()
}

// A store that no longer knows whether a save is on the disk ends the control
// plane with a failure, so that Docker starts it again.
func TestControlPlaneEndsWithItsStore(t *testing.T) {
	for name, seam := range map[string]*func(*store.Store) <-chan struct{}{"its own file": &stopped, "the people's": &peopleStopped} {
		t.Run(name, func(t *testing.T) {
			t.Setenv("DATA_DIR", t.TempDir())
			t.Setenv("OPS_LISTEN_ADDR", "127.0.0.1:0")
			useSocket(t)
			end, old := make(chan struct{}), *seam
			*seam = func(*store.Store) <-chan struct{} { return end }
			t.Cleanup(func() { *seam = old })
			out := &syncBuffer{}
			code := make(chan int, 1)
			go func() { code <- serveControlPlane(t.Context(), out) }()
			waitFor(t, "the control plane", out, "controlplane.service.ready")
			close(end)
			select {
			case c := <-code:
				if c != 1 || !strings.Contains(out.String(), "nobody knows whether the last save is on the disk") {
					t.Errorf("serveControlPlane = %d, want 1 and the reason; log:\n%s", c, out.String())
				}
			case <-time.After(30 * time.Second):
				t.Fatalf("the control plane went on; log:\n%s", out.String())
			}
		})
	}
}
