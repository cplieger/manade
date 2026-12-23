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
		Target: "https://github.com/example-org", Account: gh(t, "github:900100"), Binding: "b-7", Profile: "build",
		Cause: LeftoverCreateAmbiguous, Since: at,
	}
}

// A leftover is evidence apart from every binding: it survives a restart
// and the cut of the binding it names.
func TestALeftoverOutlivesARestartAndItsBinding(t *testing.T) {
	path := testPath(t)
	at := time.Date(2026, 11, 20, 9, 0, 0, 0, time.UTC)
	s := mustOpen(t, path)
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
	seed(t, s, Derived{Revision: 1, Sequence: 1}, cut)
	mustClose(t, s)
	s = mustOpen(t, path)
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
			s := mustOpen(t, testPath(t))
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

// A drain's pre-cutoff jobs are the ones queued before its start that the last
// queue read saw, for the binding and for each leaving member, on every drain
// class, each replaced whole by the next read and kept across a restart.
func TestDrainJobsAreReplacedWholeByEachRead(t *testing.T) {
	path := testPath(t)
	at := time.Date(2026, 11, 20, 9, 0, 0, 0, time.UTC)
	s := mustOpen(t, path)
	since, read := at.Add(time.Hour), at.Add(2*time.Hour)
	realisation := frozenBinding(t, at)
	realisation.ID, realisation.DrainClass = "b-2", DrainRealisation
	settings := repoBinding(t, at)
	settings.State, settings.DrainClass, settings.Since = StateDraining, DrainSettings, since
	settings.Members[0].Departure, settings.Members[0].LeavingSince, settings.Members[0].LeavingSeq = DepartureSettings, since, 1
	seed(t, s, Derived{Revision: 1, Sequence: 1}, frozenBinding(t, at), realisation, settings)
	member, repo := gh(t, "github:32"), gh(t, "github:11")
	for _, j := range []DrainJobs{
		{Binding: "b-7", Since: since, ReadAt: read, JobIDs: []int64{901, 902, 903}},
		{Binding: "b-7", Member: &member, LeavingSeq: 1, ReadAt: read, JobIDs: []int64{904}},
		{Binding: "b-2", Since: since, ReadAt: read, JobIDs: []int64{801}},
		{Binding: "b-1", Since: since, ReadAt: read, JobIDs: []int64{701}},
		{Binding: "b-1", Member: &repo, LeavingSeq: 1, ReadAt: read, JobIDs: []int64{702}},
		{Binding: "b-7", Since: since, ReadAt: read.Add(time.Minute), JobIDs: []int64{903}},
	} {
		if err := s.PutDrainJobs(t.Context(), &j); err != nil {
			t.Fatalf("PutDrainJobs: %v", err)
		}
	}
	mustClose(t, s)
	s = mustOpen(t, path)
	defer mustClose(t, s)
	for id, want := range map[string][]DrainJobs{
		"b-7": {
			{Binding: "b-7", Since: since, ReadAt: read.Add(time.Minute), JobIDs: []int64{903}},
			{Binding: "b-7", Member: &member, LeavingSeq: 1, ReadAt: read, JobIDs: []int64{904}},
		},
		"b-2": {{Binding: "b-2", Since: since, ReadAt: read, JobIDs: []int64{801}}},
		"b-1": {
			{Binding: "b-1", Since: since, ReadAt: read, JobIDs: []int64{701}},
			{Binding: "b-1", Member: &repo, LeavingSeq: 1, ReadAt: read, JobIDs: []int64{702}},
		},
	} {
		if got, err := s.DrainJobs(t.Context(), id); err != nil || !reflect.DeepEqual(got, want) {
			t.Errorf("%s's drain jobs = %+v, %v; want %+v", id, got, err, want)
		}
	}
	if err := s.PutDrainJobs(t.Context(), &DrainJobs{Since: since, ReadAt: read}); err == nil {
		t.Error("wrote drain jobs naming no binding")
	}
	if err := s.PutDrainJobs(t.Context(), &DrainJobs{Binding: "b-7", Since: since}); err == nil {
		t.Error("wrote drain jobs with no read time")
	}
}

// Each transition that ends a drain or a departure refuses the samples read for
// it and keeps the stored ones as they were, while a sample of the drain or
// departure that runs now is written: a restore and a new drain move the
// binding's since, and a re-grant and a new withdrawal give the member a new
// sequence.
func TestASampleOfAnEndedDrainIsRefusedAfterItsTransition(t *testing.T) {
	at := time.Date(2026, 11, 20, 9, 0, 0, 0, time.UTC)
	member := gh(t, "github:32")
	own := func(since time.Time) DrainJobs {
		return DrainJobs{Binding: "b-7", Since: since, ReadAt: since.Add(time.Minute), JobIDs: []int64{901}}
	}
	left := func(seq uint64, read time.Time) DrainJobs {
		return DrainJobs{Binding: "b-7", Member: &member, LeavingSeq: seq, ReadAt: read, JobIDs: []int64{904}}
	}
	// open seeds b-7 active and answers the derive and take steps over it.
	open := func(t *testing.T) (derive func(uint64, Binding), take func([]DrainJobs, []DrainJobs)) {
		s := mustOpen(t, testPath(t))
		t.Cleanup(func() { mustClose(t, s) })
		seed(t, s, Derived{Revision: 1, Sequence: 1}, groupBinding(t, at))
		var stored []DrainJobs
		derive = func(seq uint64, b Binding) {
			t.Helper()
			if err := commit(t.Context(), s, Derived{Revision: 1, Sequence: seq}, []Binding{b}); err != nil {
				t.Fatalf("derive %d: %v", seq, err)
			}
		}
		take = func(write, refuse []DrainJobs) {
			t.Helper()
			for _, j := range refuse {
				if err := s.PutDrainJobs(t.Context(), &j); err == nil {
					t.Errorf("wrote %+v", j)
				}
			}
			for _, j := range write {
				if err := s.PutDrainJobs(t.Context(), &j); err != nil {
					t.Fatalf("refused %+v: %v", j, err)
				}
			}
			if len(write) > 0 {
				stored = write
			}
			if got, err := s.DrainJobs(t.Context(), "b-7"); err != nil || !reflect.DeepEqual(got, stored) {
				t.Errorf("stored %+v, %v; want %+v", got, err, stored)
			}
		}
		return derive, take
	}
	first, second, again := at.Add(time.Hour), at.Add(3*time.Hour), at.Add(5*time.Hour)
	t.Run("a drain restored and drained again", func(t *testing.T) {
		derive, take := open(t)
		drained := func(since time.Time) Binding {
			b := groupBinding(t, at)
			b.State, b.DrainClass, b.Since = StateDraining, DrainRealisation, since
			b.Members[0].Departure, b.Members[1].Departure = DepartureHandoff, DepartureHandoff
			return b
		}
		derive(2, drained(first))
		take([]DrainJobs{own(first)}, nil)
		restored := groupBinding(t, at)
		restored.Since = at.Add(2 * time.Hour)
		derive(3, restored)
		take(nil, []DrainJobs{own(first)})
		derive(4, drained(second))
		take([]DrainJobs{own(second)}, []DrainJobs{own(first)})
	})
	t.Run("a predecessor's member granted again and withdrawn again", func(t *testing.T) {
		derive, take := open(t)
		frozen := func(leaving time.Time, seq uint64) Binding {
			b := groupBinding(t, at)
			b.State, b.DrainClass, b.Since = StateDraining, DrainPermission, first
			b.Members[0].Departure, b.Members[1].Departure = DepartureHandoff, DepartureHandoff
			if seq != 0 {
				b.Members[1].Departure, b.Members[1].LeavingSince, b.Members[1].LeavingSeq = DepartureSettings, leaving, seq
			}
			return b
		}
		derive(2, frozen(first, 2))
		take([]DrainJobs{left(2, first.Add(time.Minute))}, nil)
		derive(3, frozen(time.Time{}, 0))
		take(nil, []DrainJobs{left(2, second)})
		derive(4, frozen(again, 4))
		take([]DrainJobs{left(4, again.Add(time.Minute))}, []DrainJobs{left(2, again)})
	})
}

// A drain-jobs sample is written only for the drain or the departure it was
// read for: the binding's own carries its drain's since and a leaving member's
// its leaving sequence, so a read taken before a restore or a re-grant, and
// landing after the next drain or withdrawal began, is refused. A sample read
// before its drain started, or for a member whose cutoff is not recorded yet,
// describes no job of that drain and is refused too.
func TestDrainJobsOfAnotherDrainAreRefused(t *testing.T) {
	at := time.Date(2026, 11, 20, 9, 0, 0, 0, time.UTC)
	since, leaving, staying, absent := at.Add(time.Hour), gh(t, "github:32"), gh(t, "github:31"), gh(t, "github:33")
	read := since.Add(time.Hour)
	active := groupBinding(t, at)
	active.ID = "b-8"
	pending := frozenBinding(t, at)
	pending.ID, pending.Members[1].LeavingSince = "b-6", time.Time{}
	for name, j := range map[string]DrainJobs{
		"the binding's sample of another drain":         {Binding: "b-7", Since: at, ReadAt: read},
		"the binding's sample with no since":            {Binding: "b-7", ReadAt: read},
		"the binding's sample of an active row":         {Binding: "b-8", Since: at, ReadAt: read},
		"the sample of no stored binding":               {Binding: "b-9", Since: since, ReadAt: read},
		"a member's sample of another departure":        {Binding: "b-7", Member: &leaving, LeavingSeq: 2, ReadAt: read},
		"a member's sample with no sequence":            {Binding: "b-7", Member: &leaving, ReadAt: read},
		"a member's sample of a member not leaving":     {Binding: "b-7", Member: &staying, ReadAt: read},
		"a member's sample with a since":                {Binding: "b-7", Member: &leaving, LeavingSeq: 1, Since: since, ReadAt: read},
		"the binding's sample with a sequence":          {Binding: "b-7", Since: since, LeavingSeq: 1, ReadAt: read},
		"a member's sample of no member":                {Binding: "b-7", Member: &absent, LeavingSeq: 1, ReadAt: read},
		"the binding's sample read before its drain":    {Binding: "b-7", Since: since, ReadAt: since.Add(-time.Second)},
		"a member's sample read before its cutoff":      {Binding: "b-7", Member: &leaving, LeavingSeq: 1, ReadAt: at},
		"a member's sample while its cutoff is pending": {Binding: "b-6", Member: &leaving, LeavingSeq: 1, ReadAt: read},
	} {
		t.Run(name, func(t *testing.T) {
			s := mustOpen(t, testPath(t))
			defer mustClose(t, s)
			seed(t, s, Derived{Revision: 1, Sequence: 1}, frozenBinding(t, at), active, pending)
			if err := s.PutDrainJobs(t.Context(), &j); err == nil {
				t.Fatal("wrote the sample")
			}
			if got, err := s.DrainJobs(t.Context(), j.Binding); err != nil || len(got) != 0 {
				t.Errorf("after the refusal: %+v, %v", got, err)
			}
		})
	}
}
