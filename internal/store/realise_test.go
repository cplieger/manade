package store

import (
	"encoding/json"
	"errors"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/cplieger/manade/internal/forge"
)

func gh(t *testing.T, s string) forge.ID {
	t.Helper()
	id, err := forge.ParseID(s)
	if err != nil {
		t.Fatal(err)
	}
	return id
}

// groupBinding is a group binding of an organisation with both create
// intents outstanding: its group created under its temporary name and not
// yet renamed, its scale set's create not yet answered.
func groupBinding(t *testing.T, at time.Time) Binding {
	return Binding{
		ID: "b-7", Forge: forge.GitHub, Account: gh(t, "github:900100"), Profile: "build", Strategy: StrategyGroup,
		State: StateActive, Since: at, Revision: 4,
		Members: []Member{
			{Repository: gh(t, "github:31"), WrittenAt: at, ReadBackAt: at.Add(time.Second)},
			{Repository: gh(t, "github:32"), WrittenAt: at, Leaving: DrainSettings, LeavingSince: at.Add(time.Minute)},
		},
		GitHub: GitHubObjects{
			Group:          &RunnerGroup{RESTID: 12, Name: "manade-build-q3z7k2m4pa"},
			GroupIntent:    &GroupIntent{Name: "manade-build", TemporaryName: "manade-build-q3z7k2m4pa", At: at, ID: 12},
			ScaleSetIntent: &ScaleSetIntent{Name: "build", At: at.Add(2 * time.Second), GitHubDate: at.Add(time.Second)},
		},
	}
}

// repoBinding is a personal account's repository binding serving one
// repository through its recorded scale set.
func repoBinding(t *testing.T, at time.Time) Binding {
	return Binding{
		ID: "b-1", Forge: forge.GitHub, Account: gh(t, "github:583231"), Profile: "default", Strategy: StrategyRepository,
		State: StateActive, Since: at, Revision: 4,
		Members: []Member{{Repository: gh(t, "github:11"), WrittenAt: at}},
		GitHub:  GitHubObjects{ScaleSet: &ScaleSetRef{ID: 3, Name: "default"}},
	}
}

func TestADerivedRevisionAndItsBindingsSurviveARestart(t *testing.T) {
	path := testPath(t)
	at := time.Date(2026, 11, 20, 9, 0, 0, 0, time.UTC)
	s := mustOpen(t, path, "v1.0.0-dev.1")
	rows := []Binding{groupBinding(t, at), repoBinding(t, at)}
	if err := s.CommitDerive(t.Context(), Derived{Revision: 4, Sequence: 1}, rows); err != nil {
		t.Fatalf("commit: %v", err)
	}
	mustClose(t, s)
	s = mustOpen(t, path, "v1.0.0-dev.2")
	defer mustClose(t, s)
	d, got, err := s.Bindings(t.Context())
	if err != nil {
		t.Fatalf("read: %v", err)
	}
	if d != (Derived{Revision: 4, Sequence: 1}) {
		t.Errorf("derived = %+v, want revision 4 sequence 1", d)
	}
	want := []Binding{repoBinding(t, at), groupBinding(t, at)}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("bindings after a restart:\n%+v\nwant, ordered by ID:\n%+v", got, want)
	}
}

func TestAFreshStoreHasDerivedNothing(t *testing.T) {
	s := mustOpen(t, testPath(t), "v1.0.0-dev.1")
	defer mustClose(t, s)
	d, got, err := s.Bindings(t.Context())
	if err != nil || d != (Derived{}) || len(got) != 0 {
		t.Errorf("Bindings = %+v, %v, %v; want the zero Derived and none", d, got, err)
	}
}

// A derive after an account pass advances the sequence at the same
// revision; a commit that skips or repeats a sequence, or goes back a
// revision, is refused and leaves every row as it was.
func TestEachDeriveTakesTheNextSequence(t *testing.T) {
	at := time.Date(2026, 11, 20, 9, 0, 0, 0, time.UTC)
	s := mustOpen(t, testPath(t), "v1.0.0-dev.1")
	defer mustClose(t, s)
	ctx := t.Context()
	if err := s.CommitDerive(ctx, Derived{Revision: 4, Sequence: 1}, []Binding{repoBinding(t, at)}); err != nil {
		t.Fatal(err)
	}
	if err := s.CommitDerive(ctx, Derived{Revision: 4, Sequence: 2}, nil); err != nil {
		t.Fatalf("an account pass's derive at the same revision: %v", err)
	}
	moved := repoBinding(t, at)
	moved.State, moved.DrainClass = StateDraining, DrainSettings
	for _, d := range []Derived{{Revision: 5, Sequence: 2}, {Revision: 5, Sequence: 4}, {Revision: 3, Sequence: 3}} {
		if err := s.CommitDerive(ctx, d, []Binding{moved}); !errors.Is(err, ErrDeriveOutOfTurn) {
			t.Errorf("CommitDerive(%+v) = %v, want ErrDeriveOutOfTurn", d, err)
		}
	}
	d, got, err := s.Bindings(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if d != (Derived{Revision: 4, Sequence: 2}) || len(got) != 1 || got[0].State != StateActive {
		t.Errorf("after the refusals: %+v, %+v", d, got)
	}
}

func TestADrainCarriesOneOfItsClasses(t *testing.T) {
	at := time.Date(2026, 11, 20, 9, 0, 0, 0, time.UTC)
	for _, c := range []DrainClass{DrainSettings, DrainRealisation, DrainOwner} {
		t.Run(string(c), func(t *testing.T) {
			s := mustOpen(t, testPath(t), "v1.0.0-dev.1")
			defer mustClose(t, s)
			b := repoBinding(t, at)
			b.State, b.DrainClass, b.Since = StateDraining, c, at.Add(time.Hour)
			if err := s.CommitDerive(t.Context(), Derived{Revision: 5, Sequence: 1}, []Binding{b}); err != nil {
				t.Fatalf("commit: %v", err)
			}
			_, got, err := s.Bindings(t.Context())
			if err != nil || len(got) != 1 || got[0].DrainClass != c {
				t.Errorf("read back %+v, %v", got, err)
			}
		})
	}
}

// The store refuses a row that breaks a binding's shape (§5.3, §9.5), so a
// bad derive never reaches the file.
func TestCommitDeriveRefusesAMalformedBinding(t *testing.T) {
	at := time.Date(2026, 11, 20, 9, 0, 0, 0, time.UTC)
	cases := map[string]func(*Binding){
		"no ID":                        func(b *Binding) { b.ID = "" },
		"no profile":                   func(b *Binding) { b.Profile = "" },
		"no forge":                     func(b *Binding) { b.Forge = "" },
		"another forge":                func(b *Binding) { b.Forge = "gitlab" },
		"no account":                   func(b *Binding) { b.Account = forge.ID{} },
		"an unknown strategy":          func(b *Binding) { b.Strategy = "enterprise" },
		"an unknown state":             func(b *Binding) { b.State = "stopping" },
		"draining with no class":       func(b *Binding) { b.State = StateDraining },
		"the credential class":         func(b *Binding) { b.State, b.DrainClass = StateDraining, "credential" },
		"an unknown class":             func(b *Binding) { b.State, b.DrainClass = StateDraining, "operator" },
		"active with a class":          func(b *Binding) { b.DrainClass = DrainSettings },
		"a repository binding of two":  func(b *Binding) { b.Members = append(b.Members, Member{Repository: gh(t, "github:12")}) },
		"a repository binding of none": func(b *Binding) { b.Members = nil },
		"a member with no repository":  func(b *Binding) { b.Members[0].Repository = forge.ID{} },
		"a group on a repository":      func(b *Binding) { b.GitHub.Group = &RunnerGroup{RESTID: 1, Name: "manade-default"} },
		"a group intent on a repository": func(b *Binding) {
			b.GitHub.GroupIntent = &GroupIntent{Name: "manade-default", TemporaryName: "manade-default-aaaaaaaaaa", At: at}
		},
		"a leaving member of a repository binding": func(b *Binding) { b.Members[0].Leaving = DrainSettings },
	}
	refusesEach(t, at, repoBinding, cases)
}

// A leaving member is one a group binding that stays desired is losing, on a
// save or at a transfer (§9.5's class table), so it carries one of those two
// classes, and a time only with its class.
func TestCommitDeriveRefusesAMalformedLeavingMember(t *testing.T) {
	at := time.Date(2026, 11, 20, 9, 0, 0, 0, time.UTC)
	refusesEach(t, at, groupBinding, map[string]func(*Binding){
		"the realisation class": func(b *Binding) { b.Members[1].Leaving = DrainRealisation },
		"an unknown class":      func(b *Binding) { b.Members[1].Leaving = "operator" },
		"a time with no class":  func(b *Binding) { b.Members[0].LeavingSince = at },
	})
}

func TestALeavingMemberKeepsItsClass(t *testing.T) {
	at := time.Date(2026, 11, 20, 9, 0, 0, 0, time.UTC)
	for _, c := range []DrainClass{DrainSettings, DrainOwner} {
		t.Run(string(c), func(t *testing.T) {
			s := mustOpen(t, testPath(t), "v1.0.0-dev.1")
			defer mustClose(t, s)
			b := groupBinding(t, at)
			b.Members[0].Leaving = c
			if err := s.CommitDerive(t.Context(), Derived{Revision: 1, Sequence: 1}, []Binding{b}); err != nil {
				t.Fatalf("commit: %v", err)
			}
			_, got, err := s.Bindings(t.Context())
			if err != nil || len(got) != 1 || got[0].Members[0].Leaving != c || !got[0].Members[0].LeavingSince.IsZero() {
				t.Errorf("read back %+v, %v; want the first member leaving %s with its time not yet recorded", got, err, c)
			}
		})
	}
}

func refusesEach(t *testing.T, at time.Time, fixture func(*testing.T, time.Time) Binding, cases map[string]func(*Binding)) {
	t.Helper()
	for name, mutate := range cases {
		t.Run(name, func(t *testing.T) {
			s := mustOpen(t, testPath(t), "v1.0.0-dev.1")
			defer mustClose(t, s)
			b := fixture(t, at)
			mutate(&b)
			if err := s.CommitDerive(t.Context(), Derived{Revision: 1, Sequence: 1}, []Binding{b}); err == nil {
				t.Fatal("committed")
			}
			if d, got, err := s.Bindings(t.Context()); err != nil || d != (Derived{}) || len(got) != 0 {
				t.Errorf("after the refusal: %+v, %+v, %v", d, got, err)
			}
		})
	}
}

// A group binding with no member is the state §9.6's cut leaves it in.
func TestAGroupBindingMayHoldNoMember(t *testing.T) {
	at := time.Date(2026, 11, 20, 9, 0, 0, 0, time.UTC)
	s := mustOpen(t, testPath(t), "v1.0.0-dev.1")
	defer mustClose(t, s)
	b := groupBinding(t, at)
	b.Members, b.State, b.Cause = nil, StateCut, "repository_unreachable"
	if err := s.CommitDerive(t.Context(), Derived{Revision: 1, Sequence: 1}, []Binding{b}); err != nil {
		t.Errorf("commit: %v", err)
	}
}

// The row's identities are written <forge>:<id>, so another forge's IDs
// never collide with GitHub's.
func TestABindingRowWritesItsIdentities(t *testing.T) {
	at := time.Date(2026, 11, 20, 9, 0, 0, 0, time.UTC)
	b, err := json.Marshal(repoBinding(t, at))
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{`"forge":"github"`, `"account":"github:583231"`, `"repository":"github:11"`} {
		if !strings.Contains(string(b), want) {
			t.Errorf("row %s lacks %s", b, want)
		}
	}
}
