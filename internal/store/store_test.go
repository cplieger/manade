package store

import (
	"bytes"
	"errors"
	"fmt"
	"log/slog"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/cplieger/bolttable/v2"
)

func testPath(t *testing.T) string {
	t.Helper()
	return filepath.Join(t.TempDir(), File)
}

// open locks and opens the file at path as build, answering the open's
// error with the store still locked.
func open(t *testing.T, path, build string) (*Store, error) {
	t.Helper()
	s, err := New(path, Options{Build: build, Log: slog.New(slog.DiscardHandler)})
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	return s, s.Open()
}

func mustOpen(t *testing.T, path, build string) *Store {
	t.Helper()
	s, err := open(t, path, build)
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	return s
}

func mustClose(t *testing.T, s *Store) {
	t.Helper()
	if err := s.Close(); err != nil {
		t.Fatalf("Close: %v", err)
	}
}

// view runs fn in one read transaction of s's open file.
func view(t *testing.T, s *Store, fn func(*bolttable.ReadTx) error) {
	t.Helper()
	if err := s.live.View(t.Context(), fn); err != nil {
		t.Fatalf("view: %v", err)
	}
}

// journalRows answers every journal row in key order.
func journalRows(t *testing.T, s *Store) []entry {
	t.Helper()
	var out []entry
	view(t, s, func(r *bolttable.ReadTx) error {
		return journal.Scan(r, bolttable.Range{}, func(_ uint64, e *entry) (bool, error) {
			out = append(out, *e)
			return true, nil
		})
	})
	return out
}

func lockFree(t *testing.T, path string) {
	t.Helper()
	lock, err := bolttable.TryLockPath(path)
	if err != nil {
		t.Fatalf("the store left the file's lock held: %v", err)
	}
	if err := lock.Release(); err != nil {
		t.Fatal(err)
	}
}

func readFile(t *testing.T, path string) []byte {
	t.Helper()
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return b
}

// Each namespace holds the tables its first writer's batch declares (§5.3).
func TestOpenDeclaresItsNamespaces(t *testing.T) {
	s := mustOpen(t, testPath(t), "v1.0.0-dev.1")
	defer mustClose(t, s)
	got := map[string][]string{}
	for _, tb := range schema.Tables() {
		got[tb.Namespace] = append(got[tb.Namespace], tb.Name)
	}
	want := map[string][]string{
		"github": {"scalesets", "routes"}, "journal": {"journal"}, "meta": {"derived"},
		"history": {"runs", "runblobs", "exits", "hostevents", "probes", "hostseen"},
		"enrol":   {"ca", "joins", "pins"},
		"realise": {"bindings", "leftovers", "drain_jobs"},
	}
	if !maps.EqualFunc(got, want, slices.Equal) {
		t.Errorf("namespaces = %v, want %v", got, want)
	}
	var stored []string
	view(t, s, func(r *bolttable.ReadTx) error {
		ds, err := r.Declarations()
		for _, d := range ds {
			if d.Declared {
				stored = append(stored, d.Namespace)
			}
		}
		return err
	})
	if !slices.Equal(stored, slices.Sorted(maps.Keys(want))) {
		t.Errorf("the file stores %v, want every declared namespace", stored)
	}
}

// Only the pool CA's table holds a sealed value, so it alone is declared
// sealed and a key rotation re-seals it.
func TestOnlyTheCATableIsSealed(t *testing.T) {
	var sealed []string
	for _, tb := range schema.Tables() {
		if tb.Sealed {
			sealed = append(sealed, tb.ID)
		}
	}
	if !slices.Equal(sealed, []string{"enrol.ca"}) {
		t.Errorf("sealed tables = %v, want [enrol.ca]", sealed)
	}
}

const digestsGolden = "testdata/digests.golden"

// A namespace's digest decides whether a stored file still opens, so it
// changes only on purpose: a changed line here is a format change.
func TestNamespaceDigestsArePinned(t *testing.T) {
	s := mustOpen(t, testPath(t), "v1.0.0-dev.1")
	defer mustClose(t, s)
	var b strings.Builder
	view(t, s, func(r *bolttable.ReadTx) error {
		ds, err := r.Declarations()
		for _, d := range ds {
			fmt.Fprintf(&b, "%s %s\n", d.Namespace, bolttable.FormatDigest(d.Digest))
		}
		return err
	})
	got := []byte(b.String())
	if os.Getenv("UPDATE_GOLDEN") == "1" {
		if err := os.WriteFile(digestsGolden, got, 0o600); err != nil {
			t.Fatal(err)
		}
	}
	want, err := os.ReadFile(digestsGolden)
	if err != nil {
		t.Fatalf("%v; regenerate with UPDATE_GOLDEN=1 go test ./internal/store/ -run TestNamespaceDigestsArePinned", err)
	}
	if !bytes.Equal(got, want) {
		t.Errorf("namespace digests changed:\n%s\nwant:\n%s\nA change is a store format change; regenerate with UPDATE_GOLDEN=1 go test ./internal/store/ -run TestNamespaceDigestsArePinned", got, want)
	}
}

func TestNewRefusesASecondHolder(t *testing.T) {
	path := testPath(t)
	s := mustOpen(t, path, "v1.0.0-dev.1")
	_, err := New(path, Options{Build: "v1.0.0-dev.2"})
	if !errors.Is(err, bolttable.ErrLocked) {
		t.Errorf("a second New = %v, want ErrLocked", err)
	}
	if _, ok := bolttable.OutageClass(err); ok {
		t.Errorf("a held lock is classed as an outage: %v", err)
	}
	mustClose(t, s)
	lockFree(t, path)
	mustClose(t, mustOpen(t, path, "v1.0.0-dev.2"))
}

// The first open of an absent file creates it, and a later open of another
// build reads what the first wrote.
func TestOpenCreatesAnAbsentFileAndReopensIt(t *testing.T) {
	path := testPath(t)
	s := mustOpen(t, path, "v1.0.0-dev.1")
	update(t, s, func(h *HistoryTx) error { return h.PutHostSeen("voyager", &HostSeen{State: "serving"}) })
	mustClose(t, s)
	if fi, err := os.Stat(path); err != nil || fi.Mode().Perm() != 0o600 {
		t.Fatalf("the created file = %v, %v; want mode 0600", fi, err)
	}
	s = mustOpen(t, path, "v1.0.0-dev.2")
	defer mustClose(t, s)
	var seen HostSeen
	var found bool
	view(t, s, func(r *bolttable.ReadTx) (err error) {
		seen, found, err = hostSeen.Get(r, []byte("voyager"))
		return err
	})
	if !found || seen.State != "serving" {
		t.Errorf("voyager after a reopen = %+v, %v; want the first build's row", seen, found)
	}
}

// A file whose stored contract this build does not meet is refused with an
// outage class and left byte for byte as it was; the store keeps the lock
// until Close.
func TestOpenRefusesAFileOfAnotherContractUnchanged(t *testing.T) {
	path := testPath(t)
	other := bolttable.Must(bolttable.NewSchema(schemaName))
	ns := bolttable.Must(other.Namespace("realise", bolttable.NamespaceOptions{ID: "realise"}))
	bolttable.Must(bolttable.DefineTable(ns, prefixBindings, "bindings", bolttable.BytesKey{},
		bolttable.JSON[Binding](bolttable.JSONOptions{Revision: "later"}), bolttable.TableOptions{ID: "realise.bindings"}))
	db, err := bolttable.Create(t.Context(), path, other, bolttable.Options{Name: "product", Build: "v2.0.0"}, nil)
	if err != nil {
		t.Fatal(err)
	}
	if err := closeWithin(db.Close); err != nil {
		t.Fatal(err)
	}
	before := readFile(t, path)
	s, err := open(t, path, "v1.0.0-dev.9")
	if err == nil {
		t.Fatal("Open succeeded")
	}
	if _, ok := bolttable.OutageClass(err); !ok {
		t.Errorf("the refusal %v has no outage class", err)
	}
	if !bytes.Equal(readFile(t, path), before) {
		t.Error("the refused open changed the file")
	}
	if _, err := bolttable.TryLockPath(path); !errors.Is(err, bolttable.ErrLocked) {
		t.Errorf("the refused store let its lock go before Close: %v", err)
	}
	mustClose(t, s)
	lockFree(t, path)
}

// A write on a store whose file did not open is a skipped write, never a
// write failure.
func TestAStoreThatDidNotOpenAnswersErrClosed(t *testing.T) {
	path := testPath(t)
	if err := os.WriteFile(path, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	s, err := open(t, path, "v1.0.0-dev.1")
	if err == nil {
		t.Fatal("an empty file opened")
	}
	defer mustClose(t, s)
	if err := s.RecordRoute(t.Context(), &Route{Scope: "acme/app", Variable: "MANADE", Value: "small"}); !errors.Is(err, ErrClosed) {
		t.Errorf("a write on the closed store = %v, want ErrClosed", err)
	}
	if _, err := s.Routes(t.Context()); !errors.Is(err, ErrClosed) {
		t.Errorf("a read on the closed store = %v, want ErrClosed", err)
	}
	if n := s.WriteFailures(); n != 0 || !s.Healthy() {
		t.Errorf("WriteFailures = %d, Healthy = %v; a skipped write is no failure", n, s.Healthy())
	}
}
