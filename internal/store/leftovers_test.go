package store

import (
	"reflect"
	"testing"
	"time"

	"github.com/cplieger/manade/internal/forge"
)

func leftover(t *testing.T, at time.Time) Leftover {
	return Leftover{
		ID: "l-1", Forge: forge.GitHub, Kind: LeftoverScaleSet, ObjectID: 3051, Name: "build",
		Target: "https://github.com/escarcelle", Account: gh(t, "github:900100"), Binding: "b-7", Profile: "build",
		Cause: LeftoverCreateAmbiguous, Since: at,
	}
}

// A leftover is evidence apart from every binding: it survives a restart
// and the cut of the binding it names.
func TestALeftoverOutlivesARestartAndItsBinding(t *testing.T) {
	path := testPath(t)
	at := time.Date(2026, 11, 20, 9, 0, 0, 0, time.UTC)
	s := mustOpen(t, path, "v1.0.0-dev.1")
	repo := Leftover{
		ID: "l-2", Forge: forge.GitHub, Kind: LeftoverGroup, ObjectID: 12, Name: "manade-build-q3z7k2m4pa",
		Target: "https://github.com/cplieger/app", Repository: new(gh(t, "github:11")), Account: gh(t, "github:583231"),
		Binding: "b-1", Profile: "default", Cause: LeftoverLeftOnGitHub, Since: at,
	}
	for _, l := range []Leftover{leftover(t, at), repo} {
		if err := s.PutLeftover(t.Context(), &l); err != nil {
			t.Fatalf("PutLeftover: %v", err)
		}
	}
	cut := groupBinding(t, at)
	cut.State, cut.Members, cut.Cause, cut.GitHub = StateCut, nil, "repository_unreachable", GitHubObjects{}
	if err := deriveCommit(t.Context(), s, Derived{Revision: 1, Sequence: 1}, []Binding{cut}); err != nil {
		t.Fatal(err)
	}
	mustClose(t, s)
	s = mustOpen(t, path, "v1.0.0-dev.2")
	defer mustClose(t, s)
	got, err := s.Leftovers(t.Context())
	if err != nil || !reflect.DeepEqual(got, []Leftover{leftover(t, at), repo}) {
		t.Errorf("leftovers after a restart = %+v, %v", got, err)
	}
}

func TestPutLeftoverRefusesAMalformedRow(t *testing.T) {
	at := time.Date(2026, 11, 20, 9, 0, 0, 0, time.UTC)
	for name, mutate := range map[string]func(*Leftover){
		"no ID":           func(l *Leftover) { l.ID = "" },
		"another forge":   func(l *Leftover) { l.Forge = "gitlab" },
		"no object ID":    func(l *Leftover) { l.ObjectID = 0 },
		"an unknown kind": func(l *Leftover) { l.Kind = "variable" },
		"an unknown cause": func(l *Leftover) {
			l.Cause = "transferred"
		},
		"an account of another forge": func(l *Leftover) { l.Account = forge.ID{} },
		"no time":                     func(l *Leftover) { l.Since = time.Time{} },
	} {
		t.Run(name, func(t *testing.T) {
			s := mustOpen(t, testPath(t), "v1.0.0-dev.1")
			defer mustClose(t, s)
			l := leftover(t, at)
			mutate(&l)
			if err := s.PutLeftover(t.Context(), &l); err == nil {
				t.Fatal("written")
			}
			if got, err := s.Leftovers(t.Context()); err != nil || len(got) != 0 {
				t.Errorf("after the refusal: %+v, %v", got, err)
			}
		})
	}
}

// A drain's pre-cutoff jobs are the ones queued before its start that the
// last queue read saw, for the binding and for each leaving member, each
// replaced whole by the next read and kept across a restart (§9.7).
func TestDrainJobsAreReplacedWholeByEachRead(t *testing.T) {
	path := testPath(t)
	at := time.Date(2026, 11, 20, 9, 0, 0, 0, time.UTC)
	s := mustOpen(t, path, "v1.0.0-dev.1")
	member := gh(t, "github:32")
	for _, j := range []DrainJobs{
		{Binding: "b-7", ReadAt: at, JobIDs: []int64{901, 902, 903}},
		{Binding: "b-7", Member: &member, ReadAt: at, JobIDs: []int64{904}},
		{Binding: "b-1", ReadAt: at, JobIDs: []int64{801}},
		{Binding: "b-7", ReadAt: at.Add(time.Minute), JobIDs: []int64{903}},
	} {
		if err := s.PutDrainJobs(t.Context(), &j); err != nil {
			t.Fatalf("PutDrainJobs: %v", err)
		}
	}
	mustClose(t, s)
	s = mustOpen(t, path, "v1.0.0-dev.2")
	defer mustClose(t, s)
	got, err := s.DrainJobs(t.Context(), "b-7")
	want := []DrainJobs{
		{Binding: "b-7", ReadAt: at.Add(time.Minute), JobIDs: []int64{903}},
		{Binding: "b-7", Member: &member, ReadAt: at, JobIDs: []int64{904}},
	}
	if err != nil || !reflect.DeepEqual(got, want) {
		t.Errorf("b-7's drain jobs = %+v, %v; want %+v", got, err, want)
	}
	if err := s.PutDrainJobs(t.Context(), &DrainJobs{ReadAt: at}); err == nil {
		t.Error("wrote drain jobs naming no binding")
	}
	if err := s.PutDrainJobs(t.Context(), &DrainJobs{Binding: "b-7"}); err == nil {
		t.Error("wrote drain jobs with no read time")
	}
}
