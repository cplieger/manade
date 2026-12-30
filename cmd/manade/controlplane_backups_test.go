package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/cplieger/go/sqlitestore/backup"
	"github.com/cplieger/manade/internal/config"
	"github.com/cplieger/manade/internal/store"
)

// variable reads the runner variable that the settings below dataDir have, after it has
// changed it to the one given, where one is.
func variable(t *testing.T, dataDir, to string) (now string) {
	t.Helper()
	st, err := store.Open(t.Context(), dataDir, store.Options{Log: slog.New(slog.DiscardHandler)})
	if err != nil {
		t.Fatal(err)
	}
	defer func() {
		if err := st.Close(); err != nil {
			t.Error(err)
		}
	}()
	if to != "" {
		if err := st.Edit(t.Context(), "test", func(set *config.Settings) error { set.Pool.RunnerVariable = to; return nil }); err != nil {
			t.Fatal(err)
		}
	}
	s, err := st.Settings(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	return s.Settings.Pool.RunnerVariable
}

// aBackup starts the control plane over dataDir until both files have their backup, and
// answers what brings that back, and its names.
func aBackup(t *testing.T, dataDir string) (*copies, []string) {
	t.Helper()
	t.Setenv("DATA_DIR", dataDir)
	useSocket(t)
	saved, err := newCopies(dataDir, slog.New(slog.DiscardHandler))
	if err != nil {
		t.Fatal(err)
	}
	out, stop := startControlPlane(t)
	for wait := time.Now().Add(30 * time.Second); strings.Count(out.String(), "backup.made") < 2; time.Sleep(50 * time.Millisecond) {
		if time.Now().After(wait) {
			t.Fatalf("no backup of each file after 30 seconds: %s", out)
		}
	}
	if code := stop(); code != 0 {
		t.Fatalf("the control plane ended with %d", code)
	}
	f, err := saved.List(t.Context())
	if err != nil || len(f.Backups) != 2 {
		t.Fatalf("the backups are %+v, %v; want one of each file", f, err)
	}
	var names []string
	for _, b := range f.Backups {
		names = append(names, b.Name)
	}
	return saved, names
}

// A start makes the backup that is due, and carries out what somebody has asked for
// before it opens the store.
func TestABackupIsMadeAndComesBack(t *testing.T) {
	dir := t.TempDir()
	variable(t, dir, "BEFORE")
	saved, names := aBackup(t, dir)
	variable(t, dir, "AFTER")
	if err := saved.Ask(t.Context(), backup.Choice{Names: names, Who: "alice"}); err != nil {
		t.Fatal(err)
	}
	_, stop := startControlPlane(t)
	stop()
	if got := variable(t, dir, ""); got != "BEFORE" {
		t.Errorf("the settings are of %s, want those of the backup", got)
	}
	if last, ok, err := saved.Last(t.Context()); err != nil || !ok || last.Refused != "" || last.Ended.IsZero() || last.Who != "alice" {
		t.Errorf("the last change is %+v, %v, %v; want it done, for alice", last, ok, err)
	}
}

// The backups have what the store has, so a folder of theirs that everybody can read is told.
func TestAFolderOfBackupsForAllIsTold(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("DATA_DIR", dir)
	useSocket(t)
	folder := filepath.Join(dir, "backups")
	if err := errors.Join(os.Mkdir(folder, 0o700), os.Chmod(folder, 0o755)); err != nil {
		t.Fatal(err)
	}
	out, stop := startControlPlane(t)
	const told = `manade_condition{code="data_reach_wide",id="backups:folder"} 1`
	for wait := time.Now().Add(20 * time.Second); ; time.Sleep(50 * time.Millisecond) {
		_, got := opsGet(t, out, http.MethodGet, "/metrics", "")
		if strings.Contains(got, told) {
			break
		}
		if time.Now().After(wait) {
			t.Fatalf("no %s among:\n%s", told, got)
		}
	}
	if code := stop(); code != 0 {
		t.Errorf("the control plane ended with %d", code)
	}
}

// A stop while the store opens, or while a backup comes back, says nothing about the files.
// What was asked for is done at the next start.
func TestAStopBeforeTheStoreIsOpen(t *testing.T) {
	dir := t.TempDir()
	variable(t, dir, "BEFORE")
	saved, names := aBackup(t, dir)
	variable(t, dir, "AFTER")
	if err := saved.Ask(t.Context(), backup.Choice{Names: names, Who: "alice"}); err != nil {
		t.Fatal(err)
	}
	t.Setenv("HOSTS_LISTEN_ADDR", "") // which a stop would end before the store
	stopped, stop := context.WithCancel(t.Context())
	stop()
	out := &syncBuffer{}
	if code := serveControlPlane(stopped, out); code != 0 || strings.Contains(out.String(), "level=ERROR") {
		t.Errorf("a stop ended with %d, want 0 and no error; log:\n%s", code, out)
	}
	if got := variable(t, dir, ""); got != "AFTER" {
		t.Errorf("the settings are of %s after the stop, want those of before it", got)
	}
	_, end := startControlPlane(t)
	end()
	if got := variable(t, dir, ""); got != "BEFORE" {
		t.Errorf("the settings are of %s, want those of the backup", got)
	}
}

// A restore that a power cut ended is told at the next start, and not tried again.
func TestARestoreThatWasCutIsTold(t *testing.T) {
	dir := t.TempDir()
	variable(t, dir, "BEFORE")
	saved, names := aBackup(t, dir)
	variable(t, dir, "AFTER")
	if err := saved.Ask(t.Context(), backup.Choice{Names: names, Who: "alice"}); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(dir, store.Folder, "restore.json")
	var asked map[string]any
	b, err := os.ReadFile(path)
	if err == nil {
		err = json.Unmarshal(b, &asked)
	}
	if err != nil {
		t.Fatal(err)
	}
	asked["Begun"] = asked["Asked"]
	if b, err = json.Marshal(asked); err == nil {
		err = os.WriteFile(path, b, 0o600)
	}
	if err != nil {
		t.Fatal(err)
	}
	out, stop := startControlPlane(t)
	stop()
	if got := variable(t, dir, ""); got != "AFTER" || !strings.Contains(out.String(), "refused="+string(backup.RefusedCut)) {
		t.Errorf("the settings are of %s and the log is %s; want nothing brought back, and that told", got, out)
	}
}

// Where today's file breaks in the middle, nothing is brought back before a person has
// agreed to lose what only that file has.
func TestABackupWaitsForAWordOnADamagedFile(t *testing.T) {
	dir := t.TempDir()
	variable(t, dir, "BEFORE")
	saved, names := aBackup(t, dir)
	manyEvents(t, dir)
	variable(t, dir, "AFTER")
	path := filepath.Join(dir, store.Folder, "manade.db")
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	const page = 4096
	copy(b[len(b)-20*page:len(b)-10*page], bytes.Repeat([]byte{0x5a}, 10*page)) // among the events, which lie last
	if err := os.WriteFile(path, b, 0o600); err != nil {
		t.Fatal(err)
	}
	restore := func(c backup.Choice) backup.Change {
		t.Helper()
		c.Names, c.Who = names, "alice"
		if err := saved.Ask(t.Context(), c); err != nil {
			t.Fatal(err)
		}
		_, stop := startControlPlane(t)
		stop()
		last, ok, err := saved.Last(t.Context())
		if err != nil || !ok {
			t.Fatalf("no word on what became of it: %v, %v", ok, err)
		}
		return last
	}
	if last := restore(backup.Choice{}); last.Refused != backup.RefusedToday || last.File != "manade" || variable(t, dir, "") != "AFTER" {
		t.Errorf("the last change is %+v and the settings are of %s; want a question about manade's file, and nothing changed", last, variable(t, dir, ""))
	}
	if last := restore(backup.Choice{WithoutToday: []string{"manade"}}); last.Refused != "" || variable(t, dir, "") != "BEFORE" {
		t.Errorf("the last change is %+v and the settings are of %s; want the backup's", last, variable(t, dir, ""))
	}
}

// manyEvents fills the file below dataDir with the events of a machine.
func manyEvents(t *testing.T, dataDir string) {
	t.Helper()
	st, err := store.Open(t.Context(), dataDir, store.Options{Log: slog.New(slog.DiscardHandler)})
	if err != nil {
		t.Fatal(err)
	}
	if err := st.UpdateHistory(t.Context(), func(h *store.HistoryTx) error {
		for i := range 4000 {
			if err := h.PutHostEvent(&store.HostEvent{At: time.UnixMilli(int64(i)), Host: "nas", Kind: store.HostEventState, State: "ready", Detail: strings.Repeat("x", 100)}); err != nil {
				return err
			}
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	if err := st.Close(); err != nil {
		t.Fatal(err)
	}
}

// The command on the server knows the same backups and brings them back.
func TestTheCommandOnTheServer(t *testing.T) {
	dir := t.TempDir()
	variable(t, dir, "BEFORE")
	_, names := aBackup(t, dir)
	variable(t, dir, "AFTER")
	command := func(want int, args ...string) string {
		t.Helper()
		var out, errs bytes.Buffer
		if code := runStore(args, &out, &errs); code != want {
			t.Fatalf("manade store %v ended with %d: %s%s", args, code, &out, &errs)
		}
		return out.String() + errs.String()
	}
	command(0, "check")
	for _, name := range names {
		if out := command(0, "backups"); !strings.Contains(out, name) {
			t.Errorf("the list is %s, want %s in it", out, name)
		}
	}
	command(0, append([]string{"restore"}, names...)...)
	if got := variable(t, dir, ""); got != "BEFORE" {
		t.Errorf("the settings are of %s, want those of the backup", got)
	}
	command(0, "back")
	if got := variable(t, dir, ""); got != "AFTER" {
		t.Errorf("the settings are of %s, want those from before the restore", got)
	}
	command(2, "nonsense")
}

// On a new server the command brings back what people had set. Who had joined and who had a
// code comes with no backup, so each machine joins once more, and an old key or code opens
// nothing.
func TestABackupInAnEmptyInstallation(t *testing.T) {
	old, dir := t.TempDir(), t.TempDir()
	variable(t, old, "BEFORE")
	st, err := store.Open(t.Context(), old, store.Options{Log: slog.New(slog.DiscardHandler)})
	if err != nil {
		t.Fatal(err)
	}
	err = errors.Join(
		st.Edit(t.Context(), "test", func(set *config.Settings) error { set.Hosts["nas"] = config.NewHost(); return nil }),
		st.UpdateEnrol(t.Context(), func(e *store.EnrolTx) error {
			return errors.Join(e.PutPin(&store.Pin{Name: "nas", EnrolledAt: time.Now(), Key: []byte("the old machine's")}),
				e.PutJoin([]byte("the old code's"), &store.Join{Name: "nas", CreatedAt: time.Now(), ExpiresAt: time.Now().Add(time.Hour)}))
		}), st.Close(),
	)
	if err != nil {
		t.Fatal(err)
	}
	_, names := aBackup(t, old)
	t.Setenv("DATA_DIR", dir)
	var out bytes.Buffer
	if code := runStore(append([]string{"restore", "--from=" + filepath.Join(old, "backups")}, names...), &out, &out); code != 0 {
		t.Fatalf("manade store restore ended with %d: %s", code, &out)
	}
	log, stop := startControlPlane(t)
	awaitHealthy(t, log)
	if code := stop(); code != 0 {
		t.Fatalf("the control plane ended with %d; log:\n%s", code, log)
	}
	if got := variable(t, dir, ""); got != "BEFORE" {
		t.Errorf("the settings are of %s, want those of the backup", got)
	}
	if st, err = store.Open(t.Context(), dir, store.Options{Log: slog.New(slog.DiscardHandler)}); err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	o, err := st.Overview(t.Context())
	if _, there := o.Settings.Settings.Hosts["nas"]; err != nil || !there || len(o.Pins) != 0 || len(o.Joins) != 0 {
		t.Errorf("nas is there %v, who joined %v, who has a code %v, %v; want nas alone", there, o.Pins, o.Joins, err)
	}
}
