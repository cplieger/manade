package store

import (
	"bytes"
	"context"
	"errors"
	"log/slog"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"github.com/cplieger/go/health/v2"
	"github.com/cplieger/go/sqlitestore"
	"github.com/cplieger/go/sqlitestore/storetest"
	"github.com/cplieger/manade/internal/serving"
	"github.com/cplieger/manade/internal/settings/settingstest"
)

func open(t *testing.T, dir string) *Store {
	t.Helper()
	s, err := Open(t.Context(), dir, Options{Build: "test", Log: slog.New(slog.DiscardHandler)})
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	return s
}

func newStore(t *testing.T) *Store {
	t.Helper()
	s := open(t, t.TempDir())
	t.Cleanup(func() { mustClose(t, s) })
	settingstest.Confirm(t, s.db)
	return s
}

func mustClose(t *testing.T, s *Store) {
	t.Helper()
	if err := s.Close(); err != nil {
		t.Fatalf("Close: %v", err)
	}
}

// history runs fn in one save over the history.
func history(t *testing.T, s *Store, fn func(h *HistoryTx) error) {
	t.Helper()
	if err := s.UpdateHistory(t.Context(), fn); err != nil {
		t.Fatal(err)
	}
}

// count answers the rows of table.
func count(t *testing.T, s *Store, table string) (n int) {
	t.Helper()
	if err := s.read(t.Context(), func(t tx) error {
		return t.QueryRowContext(t.ctx, "select count(*) from "+table).Scan(&n)
	}); err != nil {
		t.Fatal(err)
	}
	return n
}

var at = time.UnixMilli(1_766_800_000_123).UTC()

// full puts a row in every table, with a value in every column.
func full(t *testing.T, s *Store) {
	t.Helper()
	code := 1
	use := &Usage{CPUMS: 10, RanMS: 20, PeakMemory: 30}
	history(t, s, func(h *HistoryTx) error {
		return errors.Join(
			h.PutRun(&Run{
				ID: 7, RunID: 8, Scope: "acme/app", Repository: "acme/app", WorkflowRef: "ci.yaml", Job: "test", Event: "push", Profile: "small",
				Host: "nas", Runner: "r-7", Result: "failed", ResultText: "Failed", Exit: "failed", ExitCode: &code, WaitReason: "no_capacity",
				WaitMS: 5, DurationMS: 6, QueuedAt: at, AssignedAt: at, StartedAt: at, FinishedAt: at, ExitedAt: at, EndedAt: at, SeenAt: at, Usage: use,
			}),
			h.PutBlob(7, &Blob{StoredAt: at, Log: "log", Diag: []byte("tar")}),
			h.PutExit(&Exit{Runner: "r-8", Host: "nas", At: at, Reason: "failed", Code: &code, Usage: use, Log: "log", Diag: []byte("tar")}),
			h.PutHostEvent(&HostEvent{At: at, Host: "nas", Kind: HostEventState, State: "ready", Detail: "d", Outcome: "o", Instance: "i", Profile: "p", Image: "m", Digest: "s", Count: 2}),
			h.PutProbe(&Probe{At: at, Host: "nas", Instance: "i", Unproven: "u", Failure: "f", Checks: []ProbeCheck{{Name: "dns"}}, Dropped: 1, Proven: true}),
			h.PutHostSeen("nas", &HostSeen{Instance: "i"}),
		)
	})
	if err := s.UpdateEnrol(t.Context(), func(e *EnrolTx) error {
		j := &Join{Name: "nas", CreatedAt: at, ExpiresAt: at, UsedAt: at}
		return errors.Join(
			e.PutCA(&CA{CreatedAt: at, SealedKey: "sealed", Cert: []byte("der")}),
			e.PutJoin([]byte("hash"), j),
			e.PutPin(&Pin{Name: "nas", EnrolledAt: at, LastPresented: at, Key: []byte("key")}),
			e.JournalEnrolled(j, true),
		)
	}); err != nil {
		t.Fatal(err)
	}
	if err := errors.Join(
		serve(t, s, 11, 12),
		s.PutCredential(t.Context(), &Credential{Key: "key", Name: "my App", Kind: CredentialApp, Binding: 1, Sealed: "sealed", Problem: "p"}),
		saved(s.SaveReading(t.Context(), &Account{ID: 1, Name: "alice", Credential: "key", Binding: 1, Installation: 5, Missing: []string{"actions:read"}, ReadAt: at}, []serving.Repository{{ID: 11, Name: "app", Private: true}, {ID: 12, Name: "web", Private: true}})),
		serve(t, s, 11), // the other one leaves
		s.Settle(t.Context(), []serving.Out{{Profile: "default", Repository: 12, Account: 1}}, nil, at),
		s.NoteReached(t.Context(), "key", 1, "p", []Account{{ID: 3, Name: "acme", Organization: true, Missing: []string{"actions:read"}, Problem: "installation_suspended"}}),
		s.RecordRoute(t.Context(), &Route{Repo: "repo/11", Variable: "MANADE_RUNNER", Value: "small", WrittenAt: at}),
		s.RecordScaleSets(t.Context(), []ScaleSet{{Scope: "repo/11", Profile: "small", ID: 3, EnsuredAt: at}}),
	); err != nil {
		t.Fatal(err)
	}
}

func TestTheTablesAndWhatABackupHolds(t *testing.T) {
	s := newStore(t)
	storetest.Rules(t, part)
	storetest.Schema(t, s.db, "testdata/schema.sql")
	storetest.Queries(t, s.db, ".")
	full(t, s)
	// No setting here has a secret, and the library keeps its table all the same.
	if err := s.save(t.Context(), func(t tx) error {
		return errors.Join(
			t.exec(`insert into settings_secrets(section, name, binding, text, at) values('hosts', 'none', 1, 'sealed', 1)`),
			t.exec(`insert into settingsapi_waits(effect, since) values('deletes', 1)`), // as before somebody has confirmed the settings
			t.exec(`insert into settingsapi_shorter(section, saved_at) values('history', 1)`),
		)
	}); err != nil {
		t.Fatal(err)
	}
	storetest.Backup(t, s.db, "testdata/backup.txt")
}

// The tables that grow with every job are never walked through to find a row.
func TestTheRunsAreFoundByAnIndex(t *testing.T) {
	s := newStore(t)
	for _, q := range []struct {
		table, query string
		args         []any
	}{
		{"runs", `select ` + runColumns + ` from runs where runner = ? and runner <> ''`, []any{"r"}},
		{"runs", `select ` + runColumns + ` from runs where host = ? and runner <> '' and exit = '' order by runner`, []any{"nas"}},
		{"host_events", `select id from host_events where host = ? and happened_at >= ? order by happened_at, id`, []any{"nas", 1}},
		{"probes", `select id from probes where host = ? order by ended_at desc, id desc`, []any{"nas"}},
	} {
		storetest.NoScan(t, s.db, q.table, q.query, q.args...)
	}
	// All of an index that holds the open ones alone.
	var id, parent, unused int
	var plan string
	if err := s.read(t.Context(), func(t tx) error {
		return t.QueryRowContext(t.ctx, `explain query plan select `+runColumns+unfinished).Scan(&id, &parent, &unused, &plan)
	}); err != nil || !strings.HasSuffix(plan, "USING INDEX runs_unfinished") {
		t.Errorf("the open runs are read by %q, %v", plan, err)
	}
}

func TestAStoreIsMadeOnceAndHeldByOne(t *testing.T) {
	dir := t.TempDir()
	s := open(t, dir)
	full(t, s)
	if _, err := Open(t.Context(), dir, Options{}); !errors.Is(err, sqlitestore.ErrLocked) {
		t.Errorf("a second holder = %v, want ErrLocked", err)
	}
	mustClose(t, s)
	if err := s.RecordRoute(t.Context(), &Route{Repo: "repo/11"}); !errors.Is(err, ErrClosed) {
		t.Errorf("a save after Close = %v, want ErrClosed", err)
	}
	if n := failed(t, s); n != 0 {
		t.Errorf("a save after Close counts as %d failures of the disk, want none", n)
	}
	again := open(t, dir)
	defer mustClose(t, again)
	if n := count(t, again, "runs"); n != 1 {
		t.Errorf("%d runs after a new start, want the one saved", n)
	}
}

// Where neither file opens, each says why by itself.
func TestEachFileHasItsOwnReason(t *testing.T) {
	dir := t.TempDir()
	s, err := Open(t.Context(), dir, Options{Log: slog.New(slog.DiscardHandler)})
	if err != nil || s.Close() != nil {
		t.Fatal(err)
	}
	if err := errors.Join(os.WriteFile(filepath.Join(dir, Folder, File+".db"), bytes.Repeat([]byte{0x5a}, 16<<10), 0o600), os.Remove(filepath.Join(dir, Folder, AccountsFile+".db"))); err != nil {
		t.Fatal(err)
	}
	_, err = Open(t.Context(), dir, Options{Log: slog.New(slog.DiscardHandler)})
	if own, accounts := Unopened(err, File), Unopened(err, AccountsFile); !errors.Is(own, sqlitestore.ErrDamaged) || errors.Is(accounts, sqlitestore.ErrDamaged) || !errors.Is(accounts, sqlitestore.ErrMissing) {
		t.Errorf("manade's own rows do not open for %v and the accounts for %v, want damaged and missing", own, accounts)
	}
}

// A store whose file is gone was lost, and is never taken for a first start,
// as long as anything of it or a backup is there.
func TestALostStoreIsNoFirstStart(t *testing.T) {
	dir := t.TempDir()
	lost := func(when string, o Options, want error) {
		t.Helper()
		if _, err := Open(t.Context(), dir, o); !errors.Is(err, want) {
			t.Errorf("%s: Open = %v, want %v", when, err, want)
		}
	}
	mustClose(t, open(t, dir))
	if err := os.Remove(filepath.Join(dir, Folder, File+".db")); err != nil {
		t.Fatal(err)
	}
	s, err := Open(t.Context(), dir, Options{})
	if err != nil {
		t.Fatalf("the file alone gone: %v, want the accounts open", err)
	}
	if _, err := s.Settings(t.Context()); !errors.Is(s.Fault(), sqlitestore.ErrMissing) || !errors.Is(err, sqlitestore.ErrMissing) || !errors.Is(err, ErrClosed) {
		t.Errorf("the file alone gone: Fault = %v and a read %v, want ErrMissing, which is ErrClosed too", s.Fault(), err)
	}
	mustClose(t, s)
	if err := errors.Join(os.RemoveAll(filepath.Join(dir, Folder)), os.Mkdir(filepath.Join(dir, backups), 0o700), os.WriteFile(filepath.Join(dir, backups, "manade-1.db"), nil, 0o600)); err != nil {
		t.Fatal(err)
	}
	lost("a backup there", Options{}, sqlitestore.ErrLost)
	// A person has chosen another folder for them, so none is here.
	if err := os.Rename(filepath.Join(dir, backups, "manade-1.db"), filepath.Join(dir, backups, "elsewhere")); err != nil {
		t.Fatal(err)
	}
	lost("the backups in another folder", Options{}, sqlitestore.ErrLost)
	if err := errors.Join(os.Remove(filepath.Join(dir, backups, "elsewhere")), os.Mkdir(filepath.Join(dir, backups, "lost+found"), 0o700)); err != nil {
		t.Fatal(err)
	}
	key := filepath.Join(dir, "manade.key")
	if err := os.WriteFile(key, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	lost("its key alone there", Options{KeyFile: key}, sqlitestore.ErrLost)
	place := t.TempDir()
	if err := os.Mkdir(filepath.Join(place, "usb"), 0o700); err != nil {
		t.Fatal(err)
	}
	stick := filepath.Join(place, "usb", "manade-20260101T000000Z.db")
	if err := os.WriteFile(stick, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := Open(t.Context(), dir, Options{Place: place}); !errors.Is(err, sqlitestore.ErrLost) || !strings.Contains(err.Error(), filepath.Join(place, "usb")) {
		t.Errorf("a backup on a stick: Open = %v, want ErrLost that names the folder", err)
	}
	if err := os.Rename(stick, filepath.Join(place, "usb", "notes-20260101T000000Z.db")); err != nil {
		t.Fatal(err)
	}
	s, err = Open(t.Context(), dir, Options{Place: place})
	if err != nil {
		t.Fatalf("beside another app's backup alone: %v, want a new store", err)
	}
	mustClose(t, s)
}

func TestWriteHealth(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		s := newStore(t)
		save := func(ctx context.Context) error { return s.RecordRoute(ctx, &Route{Repo: "repo/11", WrittenAt: at}) }
		gone, cancel := context.WithCancel(t.Context())
		cancel()
		if err := save(gone); err == nil || failed(t, s) != 0 {
			t.Errorf("a save whose caller left = %v with %d failures, want an error that counts as none", err, failed(t, s))
		}
		undo := storetest.RefuseSaves(t, s.db, sqlitestore.ErrFull)
		if err := save(t.Context()); !errors.Is(err, sqlitestore.ErrFull) || failed(t, s) != 1 || red(t, s) {
			t.Errorf("a full disk = %v, %d failures, healthy %v; want one failure that is no fault yet", err, failed(t, s), !red(t, s))
		}
		time.Sleep(2 * time.Minute)
		if !red(t, s) {
			t.Error("healthy after two minutes on a full disk")
		}
		undo()
		if err := save(t.Context()); err != nil || red(t, s) || failed(t, s) != 1 {
			t.Errorf("a save after the fault = %v, healthy %v, %d failures", err, !red(t, s), failed(t, s))
		}
	})
}

// red reports that a condition of manade's own file turns the container red.
func red(t *testing.T, s *Store) bool {
	t.Helper()
	files, err := s.Files(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	return slices.ContainsFunc(files[File].Conditions, func(c health.Condition) bool { return c.Unhealthy })
}

// failed counts the saves that the disk has refused.
func failed(t *testing.T, s *Store) (n uint64) {
	t.Helper()
	files, err := s.Files(context.WithoutCancel(t.Context()))
	if err != nil && !errors.Is(err, ErrClosed) {
		t.Fatal(err)
	}
	for _, f := range files {
		n += f.Failed
	}
	return n
}

func TestASaveNobodyKnowsOfStopsTheStore(t *testing.T) {
	s := open(t, t.TempDir())
	defer func() { _ = s.Close() }()
	storetest.LoseTrack(t, s.db, storetest.Lost)
	if err := s.RecordRoute(t.Context(), &Route{Repo: "repo/11", WrittenAt: at}); !errors.Is(err, sqlitestore.ErrUnknown) {
		t.Errorf("the save = %v, want ErrUnknown", err)
	}
	select {
	case <-s.Stopped():
	case <-time.After(5 * time.Second):
		t.Error("the store did not stop")
	}
}
