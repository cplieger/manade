package store

import (
	"database/sql"
	"errors"
	"io/fs"
	"log/slog"
	"os"
	"path/filepath"
	"slices"
	"testing"

	"github.com/cplieger/go/sqlitestore"
	"github.com/cplieger/manade/internal/config"
	"github.com/cplieger/manade/internal/serving"
	"github.com/cplieger/manade/internal/settings"
)

func configBelow(t *testing.T, dir string) sqlitestore.Config {
	t.Helper()
	sections, err := settings.NewSections()
	if err != nil {
		t.Fatal(err)
	}
	return configOf(dir, &Options{Build: "test", Log: slog.New(slog.DiscardHandler)}, sections)
}

// restoreInto brings backup back into the store below dir, which is closed.
func restoreInto(t *testing.T, dir, backup string) {
	t.Helper()
	if err := sqlitestore.Restore(t.Context(), configBelow(t, dir), sqlitestore.Restoring{File: file, Backup: backup}); err != nil {
		t.Fatal(err)
	}
}

// table answers the rows of query, a text each.
func table(t *testing.T, s *Store, query string) (out []string) {
	t.Helper()
	if err := s.read(t.Context(), func(t tx) (err error) {
		out, err = sqlitestore.All(t.ctx, t, func(rows *sql.Rows) (line string, err error) { return line, rows.Scan(&line) }, query)
		return err
	}); err != nil {
		t.Fatal(err)
	}
	return out
}

func jobOf(name string, id int64, ended bool) *Run {
	r := &Run{ID: uint64(id), Key: "job-" + name, RunID: id, Scope: "repo/11", Repository: "alice/app", Job: name, Profile: "default", Host: "nas", Runner: "r-" + name, AssignedAt: at, SeenAt: at}
	if ended {
		r.EndedAt, r.ExitedAt, r.Exit = at, at, "failed"
	}
	return r
}

// yesterday is a store with a machine, a repository, a key and three jobs, and today
// what happened to it since.
func yesterday(t *testing.T, s *Store) {
	t.Helper()
	if err := errors.Join(
		serve(t, s, 11),
		s.PutCredential(t.Context(), &Credential{Key: "home", Name: "as before", Kind: CredentialToken, Binding: 1, Sealed: "old"}),
		s.PutCredential(t.Context(), &Credential{Key: "gone", Name: "leaked", Kind: CredentialToken, Binding: 1, Sealed: "leaked"}),
		saved(s.SaveReading(t.Context(), &Account{ID: 1, Name: "alice", Credential: "home", Binding: 1, ReadAt: at}, []serving.Repository{{ID: 11, Name: "app", Private: true}})),
		s.RecordScaleSets(t.Context(), []ScaleSet{{Scope: "repo/11", Profile: "default", ID: 3, EnsuredAt: at}}),
		s.RecordRoute(t.Context(), &Route{Repo: "repo/11", Variable: "MANADE_RUNNER", Value: "default", WrittenAt: at}),
		s.Edit(t.Context(), "alice", func(set *config.Settings) error {
			set.Hosts["nas"], set.Pool.RunnerVariable = config.NewHost(), "YESTERDAY"
			return nil
		}),
		s.UpdateEnrol(t.Context(), func(e *EnrolTx) error {
			return errors.Join(e.PutCA(&CA{CreatedAt: at, SealedKey: "yesterday", Cert: []byte("der")}), e.PutPin(&Pin{Name: "nas", EnrolledAt: at, Key: []byte("nas-1")}), e.PutPin(&Pin{Name: "default", EnrolledAt: at, Key: []byte("default-1")}))
		}),
	); err != nil {
		t.Fatal(err)
	}
	history(t, s, func(h *HistoryTx) error {
		return errors.Join(h.PutRun(jobOf("ended", 1, true)), h.PutBlob(1, &Blob{StoredAt: at, Log: "what it printed"}), h.PutRun(jobOf("running", 2, false)))
	})
}

func today(t *testing.T, s *Store) {
	t.Helper()
	if err := errors.Join(
		s.PutCredential(t.Context(), &Credential{Key: "home", Name: "by today's name", Kind: CredentialToken, Binding: 2, Sealed: "new"}),
		saved(s.RemoveConnection(t.Context(), &Actor{Kind: ActorPerson, ID: "1"}, "gone", 1)),
		s.PutCredential(t.Context(), &Credential{Key: "added", Name: "added", Kind: CredentialToken, Binding: 1, Sealed: "added"}),
		saved(s.SaveReading(t.Context(), &Account{ID: 1, Name: "alice", Credential: "home", Binding: 2, ReadAt: at.Add(1)}, []serving.Repository{{ID: 11, Name: "renamed", Private: true}, {ID: 12, Name: "web", Private: true}})),
		serve(t, s, 12), // the first one leaves
		s.RecordScaleSets(t.Context(), []ScaleSet{{Scope: "repo/12", Profile: "default", ID: 4, EnsuredAt: at}}),
		s.RecordRoute(t.Context(), &Route{Repo: "repo/12", Variable: "MANADE_RUNNER", Value: "default", WrittenAt: at}),
		s.Edit(t.Context(), "alice", func(set *config.Settings) error {
			set.Hosts["pi"], set.Pool.RunnerVariable = config.NewHost(), "TODAY"
			nas := set.Hosts["nas"]
			nas.Accepting = false
			set.Hosts["nas"] = nas
			delete(set.Hosts, "default")
			return nil
		}),
		s.UpdateEnrol(t.Context(), func(e *EnrolTx) error {
			return errors.Join(e.PutCA(&CA{CreatedAt: at, SealedKey: "today", Cert: []byte("der-2")}), e.PutPin(&Pin{Name: "pi", EnrolledAt: at, Key: []byte("pi-1")}))
		}),
	); err != nil {
		t.Fatal(err)
	}
	history(t, s, func(h *HistoryTx) error {
		return errors.Join(h.PutRun(jobOf("running", 2, true)), h.PutRun(jobOf("next", 3, false)), h.PutHostSeen("pi", &HostSeen{Instance: "i"}))
	})
}

// what are the parts of a store that a restore has to get right, each by one query.
var what = map[string]string{
	"the settings":              `select json_extract(body, '$.runner_variable') from settings_sections where name = 'pool'`,
	"the machines":              `select key from settings_sections, json_each(body) where settings_sections.name = 'hosts' order by key`,
	"whether nas takes jobs":    `select iif(json_extract(body, '$.nas.accepting'), 'yes', 'no') from settings_sections where name = 'hosts'`,
	"what machines sign in by":  `select name || ' ' || cast(key as text) from hosts order by name`,
	"the certificate's key":     `select coalesce(sealed_key, 'none') from ca`,
	"the keys for GitHub":       `select key || ' ' || name || ' ' || binding || ' ' || coalesce(sealed_text, 'none') from credentials order by key`,
	"the names at GitHub":       `select number || ' ' || name from repositories order by number`,
	"the scale sets":            `select scope || ' ' || github_id from scale_sets order by scope`,
	"the variables":             `select repo from routes order by repo`,
	"whom it serves":            `select repository || iif(leaving_at is null, ' serves', ' leaves') from serves order by repository`,
	"the jobs":                  `select id || ' ' || job || iif(ended_at is null, ' runs', ' ended') from runs order by id`,
	"what a failed job printed": `select run || ' ' || log from run_evidence order by run`,
	"how the machines were":     `select host from host_seen order by host`,
	"the last act":              `select action from journal order by id desc limit 1`,
	"the acts":                  `select action from journal where action in ('connection_removed') order by id`,
}

func wantStore(t *testing.T, s *Store, want map[string][]string) {
	t.Helper()
	for name, query := range what {
		if got := table(t, s, query); !slices.Equal(got, want[name]) {
			t.Errorf("%s: %q, want %q", name, got, want[name])
		}
	}
}

// A backup brings the settings back. The machines, the keys for GitHub, what stands there
// and the jobs stay as they are today.
func TestABackupComesBackIntoARunningStore(t *testing.T) {
	dir, backup := t.TempDir(), filepath.Join(t.TempDir(), "backup.db")
	s := open(t, dir)
	yesterday(t, s)
	if err := s.db.Backup(t.Context(), backup); err != nil {
		t.Fatal(err)
	}
	today(t, s)
	mustClose(t, s)
	restoreInto(t, dir, backup)
	s = open(t, dir)
	t.Cleanup(func() { mustClose(t, s) })
	want := map[string][]string{
		"the settings":              {"YESTERDAY"},
		"the machines":              {"default", "nas", "pi"},
		"whether nas takes jobs":    {"yes"},
		"what machines sign in by":  {"nas nas-1", "pi pi-1"},
		"the certificate's key":     {"today"},
		"the keys for GitHub":       {"added added 1 added", "gone leaked 1 none", "home by today's name 2 new"},
		"the names at GitHub":       {"11 renamed", "12 web"},
		"the scale sets":            {"repo/11 3", "repo/12 4"},
		"the variables":             {"repo/11", "repo/12"},
		"whom it serves":            {"11 leaves", "12 serves"},
		"the jobs":                  {"1 ended ended", "2 running ended", "3 next runs"},
		"what a failed job printed": {"1 what it printed"},
		"how the machines were":     {"pi"},
		"the last act":              {"store_restored"},
		"the acts":                  {"connection_removed"},
	}
	wantStore(t, s, want)
	if err := s.Serve(t.Context()); err != nil { // as each start does
		t.Fatal(err)
	}
	want["whom it serves"] = []string{"11 serves", "12 leaves"}
	wantStore(t, s, want)
}

// Into an empty installation comes what the backup has. Nobody can sign with its
// certificate, no key for GitHub has its text, and what ran then has ended somehow.
func TestABackupComesBackIntoAnEmptyInstallation(t *testing.T) {
	dir, backup := t.TempDir(), filepath.Join(t.TempDir(), "backup.db")
	s := open(t, t.TempDir())
	yesterday(t, s)
	if err := s.db.Backup(t.Context(), backup); err != nil {
		t.Fatal(err)
	}
	mustClose(t, s)
	mustClose(t, open(t, dir)) // the people's file, and one of manade's with nothing in it
	for _, p := range []string{file + ".db", file + ".db-wal", file + ".db-shm"} {
		if err := os.Remove(filepath.Join(dir, Folder, p)); err != nil && !errors.Is(err, fs.ErrNotExist) {
			t.Fatal(err)
		}
	}
	restoreInto(t, dir, backup)
	s = open(t, dir)
	t.Cleanup(func() { mustClose(t, s) })
	wantStore(t, s, map[string][]string{
		"the settings":           {"YESTERDAY"},
		"the machines":           {"default", "nas"},
		"whether nas takes jobs": {"yes"},
		"the keys for GitHub":    {"gone leaked 1 none", "home as before 1 none"},
		"the names at GitHub":    {"11 app"},
		"the scale sets":         {"repo/11 3"},
		"the variables":          {"repo/11"},
		"whom it serves":         {"11 serves"},
		"the jobs":               {"1 ended ended"},
		"the last act":           {"store_restored"},
	})
}

// A backup from another installation numbers its jobs by itself. Those of this one keep
// their numbers, and one that both know stands there once.
func TestTheJobsOfAnotherInstallation(t *testing.T) {
	dir, backup := t.TempDir(), filepath.Join(t.TempDir(), "backup.db")
	other := open(t, t.TempDir())
	twin := jobOf("next", 5, true)
	twin.Runner = "r-other"
	history(t, other, func(h *HistoryTx) error {
		return errors.Join(h.PutRun(jobOf("elsewhere", 1, true)), h.PutRun(jobOf("last", 4, true)), h.PutRun(twin))
	})
	if err := other.db.Backup(t.Context(), backup); err != nil {
		t.Fatal(err)
	}
	mustClose(t, other)
	s := open(t, dir)
	yesterday(t, s)
	today(t, s)
	mustClose(t, s)
	restoreInto(t, dir, backup)
	s = open(t, dir)
	t.Cleanup(func() { mustClose(t, s) })
	if got, want := table(t, s, what["the jobs"]), []string{"1 ended ended", "2 running ended", "3 next runs", "4 last ended"}; !slices.Equal(got, want) {
		t.Errorf("the jobs are %q, want %q", got, want)
	}
}

// Going back returns to the settings of then, and to nothing else: a key that somebody
// took away and a machine that was let go have no way in.
func TestGoingBackBringsNobodyBack(t *testing.T) {
	dir, backup := t.TempDir(), filepath.Join(t.TempDir(), "backup.db")
	s := open(t, dir)
	yesterday(t, s)
	if err := s.db.Backup(t.Context(), backup); err != nil {
		t.Fatal(err)
	}
	mustClose(t, s)
	restoreInto(t, dir, backup) // what it replaced is the state to go back to
	s = open(t, dir)
	today(t, s)
	mustClose(t, s)
	if err := sqlitestore.Back(t.Context(), configBelow(t, dir), ""); err != nil {
		t.Fatal(err)
	}
	s = open(t, dir)
	t.Cleanup(func() { mustClose(t, s) })
	wantStore(t, s, map[string][]string{
		"the settings":              {"YESTERDAY"},
		"the machines":              {"default", "nas", "pi"},
		"whether nas takes jobs":    {"yes"},
		"what machines sign in by":  {"nas nas-1", "pi pi-1"},
		"the certificate's key":     {"today"},
		"the keys for GitHub":       {"added added 1 added", "gone leaked 1 none", "home by today's name 2 new"},
		"the names at GitHub":       {"11 renamed", "12 web"},
		"the scale sets":            {"repo/11 3", "repo/12 4"},
		"the variables":             {"repo/11", "repo/12"},
		"whom it serves":            {"11 leaves", "12 serves"},
		"the jobs":                  {"1 ended ended", "2 running ended", "3 next runs"},
		"what a failed job printed": {"1 what it printed"},
		"how the machines were":     {"pi"},
		"the last act":              {"store_went_back"},
		"the acts":                  {"connection_removed"},
	})
}

// Each table is decided: a new one has to say whether a restore brings it back.
func TestEachTableIsDecided(t *testing.T) {
	s := newStore(t)
	decided := append([]string{"runs", "run_evidence"}, ofToday...) // copyRuns has the first two
	decided = append(decided, byKey...)
	decided = append(decided, "entries") // Serve gives each a new tag
	slices.Sort(decided)
	have := table(t, s, `select name from sqlite_schema where type = 'table' and name not like 'sqlite%' and name not like 'settings%' order by name`)
	if !slices.Equal(have, decided) {
		t.Errorf("the tables are %q, and decided are %q", have, decided)
	}
}
