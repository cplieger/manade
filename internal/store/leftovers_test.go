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
	if err := commit(t.Context(), s, Derived{Revision: 1, Sequence: 1}, []Binding{cut}); err != nil {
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
	other := frozenBinding(t, at)
	other.ID = "b-1"
	if err := commit(t.Context(), s, Derived{Revision: 1, Sequence: 1}, []Binding{frozenBinding(t, at), other}); err != nil {
		t.Fatal(err)
	}
	since, member := at.Add(time.Hour), gh(t, "github:32")
	for _, j := range []DrainJobs{
		{Binding: "b-7", Since: since, ReadAt: at, JobIDs: []int64{901, 902, 903}},
		{Binding: "b-7", Member: &member, LeavingSeq: 1, ReadAt: at, JobIDs: []int64{904}},
		{Binding: "b-1", Since: since, ReadAt: at, JobIDs: []int64{801}},
		{Binding: "b-7", Since: since, ReadAt: at.Add(time.Minute), JobIDs: []int64{903}},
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
		{Binding: "b-7", Since: since, ReadAt: at.Add(time.Minute), JobIDs: []int64{903}},
		{Binding: "b-7", Member: &member, LeavingSeq: 1, ReadAt: at, JobIDs: []int64{904}},
	}
	if err != nil || !reflect.DeepEqual(got, want) {
		t.Errorf("b-7's drain jobs = %+v, %v; want %+v", got, err, want)
	}
	if err := s.PutDrainJobs(t.Context(), &DrainJobs{Since: since, ReadAt: at}); err == nil {
		t.Error("wrote drain jobs naming no binding")
	}
	if err := s.PutDrainJobs(t.Context(), &DrainJobs{Binding: "b-7", Since: since}); err == nil {
		t.Error("wrote drain jobs with no read time")
	}
}

// A drain-jobs sample is written only for the drain or the departure it was
// read for: the binding's own carries its drain's since and a leaving
// member's its leaving sequence, so a read taken before a restore or a
// re-grant, and landing after the next drain or withdrawal began, is
// refused (§9.7, §9.5 "A departure's sequence").
func TestDrainJobsOfAnotherDrainAreRefused(t *testing.T) {
	at := time.Date(2026, 11, 20, 9, 0, 0, 0, time.UTC)
	since, leaving, staying, absent := at.Add(time.Hour), gh(t, "github:32"), gh(t, "github:31"), gh(t, "github:33")
	active := groupBinding(t, at)
	active.ID = "b-8"
	for name, j := range map[string]DrainJobs{
		"the binding's sample of another drain":     {Binding: "b-7", Since: at, ReadAt: at},
		"the binding's sample with no since":        {Binding: "b-7", ReadAt: at},
		"the binding's sample of an active row":     {Binding: "b-8", Since: at, ReadAt: at},
		"the sample of no stored binding":           {Binding: "b-9", Since: since, ReadAt: at},
		"a member's sample of another departure":    {Binding: "b-7", Member: &leaving, LeavingSeq: 2, ReadAt: at},
		"a member's sample with no sequence":        {Binding: "b-7", Member: &leaving, ReadAt: at},
		"a member's sample of a member not leaving": {Binding: "b-7", Member: &staying, ReadAt: at},
		"a member's sample with a since":            {Binding: "b-7", Member: &leaving, LeavingSeq: 1, Since: since, ReadAt: at},
		"the binding's sample with a sequence":      {Binding: "b-7", Since: since, LeavingSeq: 1, ReadAt: at},
		"a member's sample of no member":            {Binding: "b-7", Member: &absent, LeavingSeq: 1, ReadAt: at},
	} {
		t.Run(name, func(t *testing.T) {
			s := mustOpen(t, testPath(t), "v1.0.0-dev.1")
			defer mustClose(t, s)
			if err := commit(t.Context(), s, Derived{Revision: 1, Sequence: 1}, []Binding{frozenBinding(t, at), active}); err != nil {
				t.Fatal(err)
			}
			if err := s.PutDrainJobs(t.Context(), &j); err == nil {
				t.Fatal("wrote the sample")
			}
			if got, err := s.DrainJobs(t.Context(), j.Binding); err != nil || len(got) != 0 {
				t.Errorf("after the refusal: %+v, %v", got, err)
			}
		})
	}
}
