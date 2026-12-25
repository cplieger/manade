package store

import (
	"context"
	"encoding/json"
	"errors"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/cplieger/bolttable/v2"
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
// intents outstanding: its group created under its temporary name, its proof
// pending, its scale set's create not yet answered.
func groupBinding(t *testing.T, at time.Time) Binding {
	return Binding{
		ID: "b-7", Forge: forge.GitHub, Account: gh(t, "github:900100"), Profile: "build", Strategy: StrategyGroup,
		State: StateActive, Since: at, Revision: 4,
		Privilege:  json.RawMessage(`{"grants":["allow_root"],"postures":{"default":{"internet":true}}}`),
		Credential: &CredentialRef{ID: "c-2", Generation: 3, InstallationID: 7701, Target: "https://github.com/example-org", AttachmentRevision: 2},
		Members: []Member{
			{Repository: gh(t, "github:31"), WrittenAt: at, ReadBackAt: at.Add(time.Second), ReadBackGroup: 12},
			{Repository: gh(t, "github:32"), WrittenAt: at},
		},
		GitHub: GitHubObjects{
			Ownership: OwnershipProofPending,
			Group:     &RunnerGroup{RESTID: 12, Name: "manade-build-q3z7k2m4pa"},
			GroupIntent: &GroupIntent{
				Name: "manade-build", TemporaryName: "manade-build-q3z7k2m4pa", At: at, ID: 12,
				ProofSetID: 40, ProofRunnerID: 41,
			},
			ScaleSetIntent: &ScaleSetIntent{Name: "build", Nonce: "h2k4m6p7r2", At: at.Add(2 * time.Second)},
		},
	}
}

// frozenBinding is groupBinding frozen as a permission predecessor at its
// first derive: its first member a handoff, its second leaving since a
// minute later, a departure that derive began.
func frozenBinding(t *testing.T, at time.Time) Binding {
	b := groupBinding(t, at)
	b.State, b.DrainClass, b.Since = StateDraining, DrainPermission, at.Add(time.Hour)
	b.Members[0].Departure = DepartureHandoff
	b.Members[1].Departure, b.Members[1].LeavingSince, b.Members[1].LeavingSeq = DepartureSettings, at.Add(time.Minute), 1
	return b
}

// repoBinding is a personal account's repository binding serving one
// repository through its recorded scale set.
func repoBinding(t *testing.T, at time.Time) Binding {
	return Binding{
		ID: "b-1", Forge: forge.GitHub, Account: gh(t, "github:583231"), Profile: "default", Strategy: StrategyRepository,
		State: StateActive, Since: at, Revision: 4,
		Credential: &CredentialRef{ID: "c-1", Generation: 1, Target: "https://github.com/cplieger/app"},
		Members:    []Member{{Repository: gh(t, "github:11"), WrittenAt: at}},
		GitHub:     GitHubObjects{ScaleSet: &ScaleSetRef{ID: 3, Name: "default"}},
	}
}

func TestADerivedRevisionAndItsBindingsSurviveARestart(t *testing.T) {
	path := testPath(t)
	at := time.Date(2026, 11, 20, 9, 0, 0, 0, time.UTC)
	s := mustOpen(t, path)
	rows := []Binding{groupBinding(t, at), repoBinding(t, at)}
	if err := commit(t.Context(), s, Derived{Revision: 4, Sequence: 1}, rows); err != nil {
		t.Fatalf("commit: %v", err)
	}
	mustClose(t, s)
	s = mustOpen(t, path)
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
	s := mustOpen(t, testPath(t))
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
	s := mustOpen(t, testPath(t))
	defer mustClose(t, s)
	ctx := t.Context()
	if err := commit(ctx, s, Derived{Revision: 4, Sequence: 1}, []Binding{repoBinding(t, at)}); err != nil {
		t.Fatal(err)
	}
	if err := commit(ctx, s, Derived{Revision: 4, Sequence: 2}, nil); err != nil {
		t.Fatalf("an account pass's derive at the same revision: %v", err)
	}
	moved := repoBinding(t, at)
	moved.State, moved.DrainClass = StateDraining, DrainRealisation
	moved.Members[0].Departure = DepartureHandoff
	for _, d := range []Derived{{Revision: 5, Sequence: 2}, {Revision: 5, Sequence: 4}, {Revision: 3, Sequence: 3}} {
		if err := commit(ctx, s, d, []Binding{moved}); !errors.Is(err, ErrDeriveOutOfTurn) {
			t.Errorf("WriteDerive(%+v) = %v, want ErrDeriveOutOfTurn", d, err)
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
	draining := func(c DrainClass, d Departure) func(*testing.T, time.Time) Binding {
		return func(t *testing.T, at time.Time) Binding {
			b := repoBinding(t, at)
			b.State, b.DrainClass, b.Since = StateDraining, c, at.Add(time.Hour)
			b.Members[0].Departure = d
			if d == DepartureSettings {
				b.Members[0].LeavingSeq = 2
			}
			return b
		}
	}
	frozenNow := func(t *testing.T, at time.Time) Binding {
		b := frozenBinding(t, at)
		b.Members[1].LeavingSeq = 2
		return b
	}
	for c, drain := range map[DrainClass]struct {
		active, drained func(*testing.T, time.Time) Binding
	}{
		DrainSettings:    {repoBinding, draining(DrainSettings, DepartureSettings)},
		DrainRealisation: {repoBinding, draining(DrainRealisation, DepartureHandoff)},
		DrainPermission:  {groupBinding, frozenNow},
	} {
		t.Run(string(c), func(t *testing.T) {
			s := mustOpen(t, testPath(t))
			defer mustClose(t, s)
			seed(t, s, Derived{Revision: 5, Sequence: 1}, drain.active(t, at))
			if err := commit(t.Context(), s, Derived{Revision: 5, Sequence: 2}, []Binding{drain.drained(t, at)}); err != nil {
				t.Fatalf("commit: %v", err)
			}
			_, got, err := s.Bindings(t.Context())
			if err != nil || len(got) != 1 || got[0].DrainClass != c {
				t.Errorf("read back %+v, %v", got, err)
			}
		})
	}
}

// The store refuses a row that breaks a binding's shape, so a bad derive never
// reaches the file.
func TestWriteDeriveRefusesAMalformedBinding(t *testing.T) {
	at := time.Date(2026, 11, 20, 9, 0, 0, 0, time.UTC)
	const (
		oneRepository = "a repository binding serves one repository"
		noGroup       = "a repository binding has no runner group"
		unknownClass  = "an unknown drain class"
		intent        = "a scale set intent needs its name, a nonce of 10 base32 characters and its time"
		notDraining   = "a drain class on a binding that is not draining"
	)
	cases := map[string]refusal{
		"no ID":                        {"no ID", func(b *Binding) { b.ID = "" }},
		"no profile":                   {"no profile", func(b *Binding) { b.Profile = "" }},
		"no forge":                     {"an unknown forge", func(b *Binding) { b.Forge = "" }},
		"another forge":                {"an unknown forge", func(b *Binding) { b.Forge = "gitlab" }},
		"no account":                   {"an account of another forge", func(b *Binding) { b.Account = forge.ID{} }},
		"an unknown strategy":          {"an unknown strategy", func(b *Binding) { b.Strategy = "enterprise" }},
		"an unknown state":             {"an unknown state", func(b *Binding) { b.State = "stopping" }},
		"draining with no class":       {"a draining binding with no drain class", func(b *Binding) { b.State = StateDraining }},
		"the credential class":         {unknownClass, func(b *Binding) { b.State, b.DrainClass = StateDraining, "credential" }},
		"an unknown class":             {unknownClass, func(b *Binding) { b.State, b.DrainClass = StateDraining, "operator" }},
		"active with a class":          {notDraining, func(b *Binding) { b.DrainClass = DrainSettings }},
		"a cut with a class":           {notDraining, func(b *Binding) { b.State, b.DrainClass, b.Cause = StateCut, DrainSettings, "superseded" }},
		"a deleted row with a class":   {notDraining, func(b *Binding) { b.State, b.DrainClass, b.Cause = StateDeleted, DrainRealisation, "superseded" }},
		"a repository binding of two":  {oneRepository, func(b *Binding) { b.Members = append(b.Members, Member{Repository: gh(t, "github:12")}) }},
		"a repository binding of none": {oneRepository, func(b *Binding) { b.Members = nil }},
		"a member with no repository":  {"a repository of another forge", func(b *Binding) { b.Members[0].Repository = forge.ID{} }},
		"a group on a repository":      {noGroup, func(b *Binding) { b.GitHub.Group = &RunnerGroup{RESTID: 1, Name: "manade-default"} }},
		"a group intent on a repository": {noGroup, func(b *Binding) {
			b.GitHub.GroupIntent = &GroupIntent{Name: "manade-default", TemporaryName: "manade-default-aaaaaaaaaa", At: at}
		}},
		"a read-back group on a repository binding": {"a read-back group on a repository binding", func(b *Binding) {
			b.Members[0].ReadBackAt, b.Members[0].ReadBackGroup = at, 3
		}},
		"the owner class": {unknownClass, func(b *Binding) { b.State, b.DrainClass = StateDraining, "owner" }},
		"a permission drain of a repository binding": {"a repository binding changes its privilege in place", func(b *Binding) {
			b.State, b.DrainClass, b.Members[0].Departure = StateDraining, DrainPermission, DepartureHandoff
		}},
		"a replacement on a settings drain": {"a replacement on a binding that is no permission predecessor", func(b *Binding) {
			b.State, b.DrainClass, b.ReplacedBy = StateDraining, DrainSettings, "b-9"
		}},
		"a cut keeping its replacement": {"a replacement on a binding that is no permission predecessor", func(b *Binding) {
			b.State, b.Cause, b.ReplacedBy = StateCut, "repository_unreachable", "b-9"
		}},
		"a credential with no ID":              {"a credential reference with no ID", func(b *Binding) { b.Credential.ID = "" }},
		"an ownership on a repository binding": {noGroup, func(b *Binding) { b.GitHub.Ownership = OwnershipProven }},
		"a scale set intent with no nonce": {intent, func(b *Binding) {
			b.GitHub.ScaleSetIntent = &ScaleSetIntent{Name: "default", At: at}
		}},
		"a nonce that is not 10 base32 characters": {intent, func(b *Binding) {
			b.GitHub.ScaleSetIntent = &ScaleSetIntent{Name: "default", Nonce: "h2k4m6p7r", At: at}
		}},
		"a scale set intent with no time": {intent, func(b *Binding) {
			b.GitHub.ScaleSetIntent = &ScaleSetIntent{Name: "default", Nonce: "h2k4m6p7r2"}
		}},
	}
	refusesEach(t, at, repoBinding, cases)
}

// Each member of a draining binding has one departure and an active binding's
// none; a leaving time and a leaving sequence go only with a settings
// departure, which always has its sequence, never one later than its derive's;
// and a draining binding that is no permission predecessor has its members'
// class.
func TestWriteDeriveRefusesAMalformedDeparture(t *testing.T) {
	at := time.Date(2026, 11, 20, 9, 0, 0, 0, time.UTC)
	const (
		leavingTime = "a leaving time on a member not leaving"
		classRule   = "a drain class its members do not give"
	)
	refusesEach(t, at, frozenBinding, map[string]refusal{
		"an unknown departure":               {"an unknown departure", func(b *Binding) { b.Members[1].Departure = "operator" }},
		"a class as a departure":             {"an unknown departure", func(b *Binding) { b.Members[1].Departure = Departure(DrainRealisation) }},
		"no departure on a draining binding": {"no departure on a draining binding", func(b *Binding) { b.Members[0].Departure = "" }},
		"a departure on an active binding":   {"a departure on an active binding", func(b *Binding) { b.State, b.DrainClass = StateActive, "" }},
		"a leaving time on a handoff":        {leavingTime, func(b *Binding) { b.Members[0].LeavingSince = at }},
		"a leaving time on a finished member": {leavingTime, func(b *Binding) {
			b.Members[1].Departure, b.Members[1].LeavingSeq = DepartureFinished, 0
		}},
		"a leaving sequence on a handoff":     {"a leaving sequence on a member not leaving", func(b *Binding) { b.Members[0].LeavingSeq = 1 }},
		"a leaving member with no sequence":   {"a leaving member with no sequence", func(b *Binding) { b.Members[1].LeavingSeq = 0 }},
		"a leaving sequence after its derive": {"a leaving sequence after its derive", func(b *Binding) { b.Members[1].LeavingSeq = 3 }},
		"a settings class with a handoff":     {classRule, func(b *Binding) { b.DrainClass = DrainSettings }},
		"a realisation class with none": {classRule, func(b *Binding) {
			b.DrainClass, b.Members[0].Departure, b.Members[0].LeavingSeq = DrainRealisation, DepartureSettings, 1
		}},
		"an unknown ownership": {"an unknown ownership", func(b *Binding) { b.GitHub.Ownership = "adopted" }},
		"a group intent with no temporary name": {"a group intent needs its name, temporary name and time", func(b *Binding) {
			b.GitHub.GroupIntent.TemporaryName = ""
		}},
	})
}

// Each departure, a pending settings start and a recorded one included,
// round-trips with its sequence.
func TestADepartureSurvivesARestart(t *testing.T) {
	at := time.Date(2026, 11, 20, 9, 0, 0, 0, time.UTC)
	path := testPath(t)
	s := mustOpen(t, path)
	b := frozenBinding(t, at)
	b.Members = append(b.Members, Member{Repository: gh(t, "github:33"), Departure: DepartureSettings, LeavingSeq: 1},
		Member{Repository: gh(t, "github:34"), Departure: DepartureFinished})
	seed(t, s, Derived{Revision: 1, Sequence: 1}, b)
	mustClose(t, s)
	s = mustOpen(t, path)
	defer mustClose(t, s)
	_, got, err := s.Bindings(t.Context())
	if err != nil || len(got) != 1 || !reflect.DeepEqual(got[0].Members, b.Members) {
		t.Errorf("read back %+v, %v; want %+v", got, err, b.Members)
	}
}

// A permission change on a group binding freezes it beside its successor, and a
// second save does so again, so one key holds any number of permission
// predecessors and at most one active binding.
func TestAKeyHoldsOneActiveBindingBesidePermissionPredecessors(t *testing.T) {
	at := time.Date(2026, 11, 20, 9, 0, 0, 0, time.UTC)
	s := mustOpen(t, testPath(t))
	defer mustClose(t, s)
	predecessor := func(id string) Binding {
		b := frozenBinding(t, at)
		b.ID, b.ReplacedBy, b.GitHub = id, "b-9", GitHubObjects{}
		return b
	}
	successor := groupBinding(t, at)
	successor.ID, successor.NameHolder = "b-9", "b-7"
	successor.GitHub.GroupIntent.Predecessor = "b-8"
	rows := []Binding{predecessor("b-7"), predecessor("b-8"), successor}
	refused(t, CheckDerive(nil, 1, rows), "a derive creates only an active binding")
	seed(t, s, Derived{Revision: 6, Sequence: 1}, rows...)
	if err := CheckDerive(rows, 2, rows); err != nil {
		t.Fatalf("CheckDerive of the stored rows written again: %v", err)
	}
	second := groupBinding(t, at)
	second.ID = "b-10"
	refused(t, CheckDerive(rows, 2, []Binding{asStored(nil, second)}), "a key holds two active bindings")
	refused(t, commit(t.Context(), s, Derived{Revision: 7, Sequence: 2}, []Binding{second}), "a key holds two active bindings")
	if d, after, err := s.Bindings(t.Context()); err != nil || d != (Derived{Revision: 6, Sequence: 1}) || !reflect.DeepEqual(after, rows) {
		t.Errorf("after the refusal: %+v, %+v, %v", d, after, err)
	}
	other := repoBinding(t, at)
	other.ID, other.Members[0].Repository = "b-11", gh(t, "github:12")
	if err := commit(t.Context(), s, Derived{Revision: 7, Sequence: 2}, []Binding{other}); err != nil {
		t.Errorf("an active binding of another key: %v", err)
	}
}

// A save that freezes a binding beside its successor commits whichever of
// the two sorts first: the predecessor's row gives up the key before the
// successor takes it, so the successor's ID may sort before its
// predecessor's.
func TestASuccessorMaySortBeforeItsPredecessor(t *testing.T) {
	at := time.Date(2026, 11, 20, 9, 0, 0, 0, time.UTC)
	s := mustOpen(t, testPath(t))
	defer mustClose(t, s)
	first := groupBinding(t, at)
	first.ID = "b-z"
	if err := commit(t.Context(), s, Derived{Revision: 1, Sequence: 1}, []Binding{first}); err != nil {
		t.Fatalf("first commit: %v", err)
	}
	predecessor := frozenBinding(t, at)
	predecessor.ID, predecessor.ReplacedBy, predecessor.GitHub = first.ID, "b-a", GitHubObjects{}
	predecessor.Members[1].LeavingSeq = 2
	successor := groupBinding(t, at)
	successor.ID, successor.NameHolder = "b-a", "b-z"
	successor.GitHub.GroupIntent.Predecessor = "b-z"
	rows := []Binding{successor, predecessor}
	if err := commit(t.Context(), s, Derived{Revision: 2, Sequence: 2}, rows); err != nil {
		t.Fatalf("commit of the successor and its predecessor: %v", err)
	}
	if _, got, err := s.Bindings(t.Context()); err != nil || !reflect.DeepEqual(got, rows) {
		t.Errorf("read back %+v, %v; want the successor and its predecessor", got, err)
	}
}

// A binding keeps its key for good: a derive that writes a stored ID with
// another account, profile, strategy or repository is refused, in either
// order of two rows that swap their keys, and nothing of it commits.
func TestWriteDeriveRefusesAStoredBindingsKeyChange(t *testing.T) {
	at := time.Date(2026, 11, 20, 9, 0, 0, 0, time.UTC)
	a, b := repoBinding(t, at), repoBinding(t, at)
	a.ID, b.ID, b.Members[0].Repository = "b-a", "b-b", gh(t, "github:12")
	swapped := func(rows ...Binding) []Binding {
		out := slices.Clone(rows)
		for i := range out {
			out[i].Members = slices.Clone(out[i].Members)
		}
		out[0].Members[0].Repository, out[1].Members[0].Repository = rows[1].Members[0].Repository, rows[0].Members[0].Repository
		return out
	}
	for name, rows := range map[string][]Binding{
		"in ID order":         swapped(a, b),
		"in reverse ID order": swapped(b, a),
	} {
		t.Run(name, func(t *testing.T) {
			s := mustOpen(t, testPath(t))
			defer mustClose(t, s)
			stored := []Binding{a, b}
			if err := commit(t.Context(), s, Derived{Revision: 1, Sequence: 1}, stored); err != nil {
				t.Fatalf("first commit: %v", err)
			}
			refused(t, commit(t.Context(), s, Derived{Revision: 2, Sequence: 2}, rows), "a stored binding keeps its key")
			if d, got, err := s.Bindings(t.Context()); err != nil || d != (Derived{Revision: 1, Sequence: 1}) || !reflect.DeepEqual(got, stored) {
				t.Errorf("after the refusal: %+v, %+v, %v; want the first commit", d, got, err)
			}
		})
	}
	t.Run("a profile change", func(t *testing.T) {
		s := mustOpen(t, testPath(t))
		defer mustClose(t, s)
		if err := commit(t.Context(), s, Derived{Revision: 1, Sequence: 1}, []Binding{a}); err != nil {
			t.Fatalf("first commit: %v", err)
		}
		moved := a
		moved.Profile = "build"
		refused(t, commit(t.Context(), s, Derived{Revision: 2, Sequence: 2}, []Binding{moved}), "a stored binding keeps its key")
	})
}

// A derive keeps what a stored row records: a cut or deleted row is never
// written again; a finished member stays on its row, finished; a recorded start
// is kept, or cleared with its departure, but never moved; a leaving sequence
// is the one its departure began with, a departure that begins at this derive
// taking this derive's, so none takes another's; a permission predecessor stays
// one until it is cut; and a draining row keeps its snapshot and privilege. A
// refusal leaves the stored row as it was.
func TestWriteDeriveRefusesAStoredBindingsFactChange(t *testing.T) {
	at := time.Date(2026, 11, 20, 9, 0, 0, 0, time.UTC)
	stored := func(t *testing.T, b Binding) *Store {
		t.Helper()
		s := mustOpen(t, testPath(t))
		t.Cleanup(func() { mustClose(t, s) })
		seed(t, s, Derived{Revision: 1, Sequence: 1}, b)
		return s
	}
	finished := func(t *testing.T, at time.Time) Binding {
		b := frozenBinding(t, at)
		b.Members[0].Departure = DepartureFinished
		return b
	}
	realisation := func(t *testing.T, at time.Time) Binding {
		b := frozenBinding(t, at)
		b.DrainClass = DrainRealisation
		return b
	}
	// restored is a whole restore as a derive writes it: active since the
	// derive, its departures cleared and the profile's definition taken anew.
	restored := func(b *Binding) {
		b.State, b.DrainClass, b.Since, b.Revision = StateActive, "", at.Add(3*time.Hour), 2
		b.Snapshot = json.RawMessage(`{"labels":["x"]}`)
		for i := range b.Members {
			b.Members[i].Departure, b.Members[i].LeavingSince, b.Members[i].LeavingSeq = "", time.Time{}, 0
		}
	}
	const (
		finishedUndone = "a finished member undone"
		startMoved     = "a recorded start moved or cleared"
		stopsBeing     = "a permission predecessor that stops being one"
		otherSequence  = "a leaving sequence of another departure"
		replacement    = "a permission predecessor names a replacement other than its key's active binding"
		deletes        = "a derive deletes no binding"
		writtenAgain   = "a cut or deleted binding written again"
	)
	// frozen is a freeze as a derive writes it over an active group binding:
	// a permission predecessor since the derive, its first member a handoff,
	// its second leaving from this derive's sequence.
	frozen := func(b *Binding) {
		b.State, b.DrainClass, b.Since = StateDraining, DrainPermission, at.Add(time.Hour)
		b.Members[0].Departure = DepartureHandoff
		b.Members[1].Departure, b.Members[1].LeavingSince, b.Members[1].LeavingSeq = DepartureSettings, at.Add(time.Hour), 2
	}
	for name, c := range map[string]struct {
		fixture func(*testing.T, time.Time) Binding
		mutate  func(*Binding)
		rule    string // "" for a transition the store accepts
	}{
		"a finished member written out": {fixture: finished, rule: "a finished member written out", mutate: func(b *Binding) { b.Members = b.Members[1:] }},
		"finished undone":               {fixture: finished, rule: finishedUndone, mutate: func(b *Binding) { b.Members[0].Departure = DepartureHandoff }},
		"a row holding a finished member restored": {fixture: func(t *testing.T, at time.Time) Binding {
			b := finished(t, at)
			b.DrainClass = DrainRealisation
			return b
		}, rule: finishedUndone, mutate: restored},
		"a recorded start cleared under its departure": {rule: startMoved, mutate: func(b *Binding) { b.Members[1].LeavingSince = time.Time{} }},
		"a permission class dropped":                   {rule: stopsBeing, mutate: func(b *Binding) { b.DrainClass = DrainRealisation }},
		"a permission predecessor restored":            {rule: stopsBeing, mutate: restored},
		"a drain frozen as a permission predecessor": {fixture: realisation, mutate: func(b *Binding) {
			b.DrainClass, b.Since = DrainPermission, at.Add(2*time.Hour)
		}},
		"a realisation drain restored":         {fixture: realisation, mutate: restored},
		"a draining row's snapshot rewritten":  {rule: "a predecessor's derive rewrites profile_snapshot", mutate: func(b *Binding) { b.Snapshot = json.RawMessage(`{"labels":["x"]}`) }},
		"a draining row's privilege rewritten": {rule: "a predecessor's derive rewrites privilege", mutate: func(b *Binding) { b.Privilege = json.RawMessage(`{"grants":[]}`) }},
		"a draining row's revision rewritten":  {rule: "a predecessor's derive rewrites revision", mutate: func(b *Binding) { b.Revision = 5 }},
		"a drain's start moved":                {rule: "a predecessor's derive rewrites since", mutate: func(b *Binding) { b.Since = at.Add(2 * time.Hour) }},
		"a drain's start cleared":              {rule: "a predecessor's derive rewrites since", mutate: func(b *Binding) { b.Since = time.Time{} }},
		"a realisation drain's start moved":    {fixture: realisation, rule: "a drain's derive rewrites since", mutate: func(b *Binding) { b.Since = at.Add(2 * time.Hour) }},
		"an active row's start moved":          {fixture: groupBinding, rule: "a keep rewrites since", mutate: func(b *Binding) { b.Since = at.Add(time.Hour) }},
		"a name holder set on a stored row":    {rule: "a predecessor's derive rewrites name_holder", mutate: func(b *Binding) { b.NameHolder = "b-3" }},
		"an active row's credential replaced": {fixture: groupBinding, rule: "a keep rewrites credential", mutate: func(b *Binding) {
			b.Credential = &CredentialRef{ID: "c-3", Generation: 1}
		}},
		"a permission predecessor cut at its write-out": {mutate: func(b *Binding) {
			b.State, b.DrainClass, b.Cause, b.Since, b.Members = StateCut, "", "repository_unreachable", at.Add(2*time.Hour), nil
		}},
		"a predecessor cut with its privilege rewritten": {rule: "a cut rewrites privilege", mutate: func(b *Binding) {
			b.State, b.DrainClass, b.Cause, b.Members = StateCut, "", "repository_unreachable", nil
			b.Privilege = json.RawMessage(`{"grants":[]}`)
		}},
		"a predecessor cut with its snapshot rewritten": {rule: "a cut rewrites profile_snapshot", mutate: func(b *Binding) {
			b.State, b.DrainClass, b.Cause, b.Members = StateCut, "", "repository_unreachable", nil
			b.Snapshot = json.RawMessage(`{"labels":["x"]}`)
		}},
		"an active row cut with its snapshot rewritten": {fixture: groupBinding, rule: "a cut rewrites profile_snapshot", mutate: func(b *Binding) {
			b.State, b.Cause, b.Snapshot = StateCut, "superseded", json.RawMessage(`{"labels":["x"]}`)
		}},
		"a predecessor cut with its revision rewritten": {rule: "a cut rewrites revision", mutate: func(b *Binding) {
			b.State, b.DrainClass, b.Cause, b.Members, b.Revision = StateCut, "", "repository_unreachable", nil, 5
		}},
		"an active row cut at a later revision": {fixture: groupBinding, rule: "a cut rewrites revision", mutate: func(b *Binding) {
			b.State, b.Cause, b.Since, b.Revision = StateCut, "superseded", at.Add(time.Hour), 5
		}},
		"an active row cut": {fixture: groupBinding, mutate: func(b *Binding) {
			b.State, b.Cause, b.Since = StateCut, "superseded", at.Add(time.Hour)
		}},
		"a recorded start moved later":   {rule: startMoved, mutate: func(b *Binding) { b.Members[1].LeavingSince = at.Add(2 * time.Minute) }},
		"a recorded start moved earlier": {rule: startMoved, mutate: func(b *Binding) { b.Members[1].LeavingSince = at }},
		"a leaving sequence changed":     {rule: otherSequence, mutate: func(b *Binding) { b.Members[1].LeavingSeq = 2 }},
		"a new departure taking an old sequence": {rule: otherSequence, mutate: func(b *Binding) {
			b.Members[0].Departure, b.Members[0].LeavingSeq = DepartureSettings, 1
		}},
		"a new departure taking this derive's sequence": {mutate: func(b *Binding) {
			b.Members[0].Departure, b.Members[0].LeavingSeq = DepartureSettings, 2
		}},
		"a recorded start cleared": {mutate: func(b *Binding) {
			b.Members[1].Departure, b.Members[1].LeavingSince, b.Members[1].LeavingSeq = DepartureHandoff, time.Time{}, 0
		}},
		"a predecessor's cause written":           {rule: "a predecessor's derive rewrites cause", mutate: func(b *Binding) { b.Cause = "superseded" }},
		"an active row's cause written":           {fixture: groupBinding, rule: "a keep rewrites cause", mutate: func(b *Binding) { b.Cause = "superseded" }},
		"a predecessor replaced by itself":        {rule: replacement, mutate: func(b *Binding) { b.ReplacedBy = b.ID }},
		"a predecessor replaced by no stored row": {rule: replacement, mutate: func(b *Binding) { b.ReplacedBy = "b-404" }},
		"a predecessor written deleted": {rule: deletes, mutate: func(b *Binding) {
			b.State, b.DrainClass, b.Cause, b.Members = StateDeleted, "", "repository_unreachable", nil
		}},
		"an active row written deleted": {fixture: groupBinding, rule: deletes, mutate: func(b *Binding) {
			b.State, b.Cause = StateDeleted, "superseded"
		}},
		"a recorded start cleared on a drain that is no predecessor": {fixture: realisation, rule: startMoved, mutate: func(b *Binding) {
			b.Members[1].Departure, b.Members[1].LeavingSince, b.Members[1].LeavingSeq = DepartureHandoff, time.Time{}, 0
		}},
		"a member added to a predecessor": {rule: "member 2: a predecessor's derive adds a member", mutate: func(b *Binding) {
			b.Members = append(b.Members, Member{Repository: gh(t, "github:33"), Departure: DepartureHandoff})
		}},
		"an active row frozen at a new revision": {fixture: groupBinding, rule: "a freeze rewrites revision", mutate: func(b *Binding) {
			frozen(b)
			b.Revision = 5
		}},
		"an active row frozen": {fixture: groupBinding, mutate: frozen},
		"a drain's class switched by a withdrawal": {fixture: realisation, mutate: func(b *Binding) {
			b.DrainClass, b.Members[0].Departure, b.Members[0].LeavingSeq = DrainSettings, DepartureSettings, 2
		}},
	} {
		t.Run(name, func(t *testing.T) {
			fixture := c.fixture
			if fixture == nil {
				fixture = frozenBinding
			}
			first := fixture(t, at)
			s := stored(t, first)
			next := fixture(t, at)
			c.mutate(&next)
			err := commit(t.Context(), s, Derived{Revision: 1, Sequence: 2}, []Binding{next})
			if c.rule == "" {
				if err != nil {
					t.Fatalf("refused: %v", err)
				}
				return
			}
			refused(t, err, c.rule)
			if _, got, err := s.Bindings(t.Context()); err != nil || !reflect.DeepEqual(got, []Binding{first}) {
				t.Errorf("after the refusal: %+v, %v", got, err)
			}
		})
	}
	t.Run("a predecessor replaced by another key's active binding", func(t *testing.T) {
		other := repoBinding(t, at)
		s := stored(t, frozenBinding(t, at))
		seed(t, s, Derived{Revision: 1, Sequence: 1}, other)
		next := frozenBinding(t, at)
		next.ReplacedBy = other.ID
		refused(t, commit(t.Context(), s, Derived{Revision: 1, Sequence: 2}, []Binding{next, other}), replacement)
	})
	t.Run("a successor cut while its stored predecessor still names it", func(t *testing.T) {
		pred, succ := frozenBinding(t, at), groupBinding(t, at)
		succ.ID, pred.ReplacedBy = "b-8", "b-8"
		s := stored(t, pred)
		seed(t, s, Derived{Revision: 1, Sequence: 1}, succ)
		next := succ
		next.State, next.Cause, next.Since = StateCut, "superseded", at.Add(2*time.Hour)
		refused(t, commit(t.Context(), s, Derived{Revision: 1, Sequence: 2}, []Binding{next}), replacement)
	})
	t.Run("a cut binding returns", func(t *testing.T) {
		cut := groupBinding(t, at)
		cut.State, cut.Cause = StateCut, "superseded"
		s := stored(t, cut)
		refused(t, commit(t.Context(), s, Derived{Revision: 1, Sequence: 2}, []Binding{groupBinding(t, at)}), writtenAgain)
	})
	t.Run("a cut binding written again", func(t *testing.T) {
		cut := groupBinding(t, at)
		cut.State, cut.Cause = StateCut, "superseded"
		s := stored(t, cut)
		again := cut
		again.Cause = "repository_unreachable"
		refused(t, commit(t.Context(), s, Derived{Revision: 1, Sequence: 2}, []Binding{again}), writtenAgain)
	})
	t.Run("a deleted binding cut", func(t *testing.T) {
		deleted := groupBinding(t, at)
		deleted.State = StateDeleted
		s := stored(t, deleted)
		cut := deleted
		cut.State, cut.Cause = StateCut, "superseded"
		refused(t, commit(t.Context(), s, Derived{Revision: 1, Sequence: 2}, []Binding{cut}), writtenAgain)
	})
	t.Run("a deleted binding returns", func(t *testing.T) {
		deleted := groupBinding(t, at)
		deleted.State = StateDeleted
		s := stored(t, deleted)
		for _, back := range []Binding{groupBinding(t, at), frozenBinding(t, at)} {
			refused(t, commit(t.Context(), s, Derived{Revision: 1, Sequence: 2}, []Binding{back}), writtenAgain)
		}
	})
	t.Run("a deleted binding written again", func(t *testing.T) {
		deleted := groupBinding(t, at)
		deleted.State, deleted.Cause = StateDeleted, "superseded"
		s := stored(t, deleted)
		again := deleted
		again.Cause = "repository_unreachable"
		refused(t, commit(t.Context(), s, Derived{Revision: 1, Sequence: 2}, []Binding{again}), writtenAgain)
		if _, got, err := s.Bindings(t.Context()); err != nil || !reflect.DeepEqual(got, []Binding{deleted}) {
			t.Errorf("after the refusal: %+v, %v", got, err)
		}
	})
	t.Run("a pending start a later derive records under its departure's sequence", func(t *testing.T) {
		pending := frozenBinding(t, at)
		pending.Members[1].LeavingSince = time.Time{}
		s := stored(t, pending)
		if err := commit(t.Context(), s, Derived{Revision: 1, Sequence: 2}, []Binding{frozenBinding(t, at)}); err != nil {
			t.Fatalf("refused the start recorded with the sequence its departure began with: %v", err)
		}
		_, rows, err := s.Bindings(t.Context())
		if err != nil || len(rows) != 1 {
			t.Fatalf("stored %+v, %v, want one row", rows, err)
		}
		leaving := pending.Members[1].Repository
		i := slices.IndexFunc(rows[0].Members, func(m Member) bool { return m.Repository == leaving })
		if i < 0 || !rows[0].Members[i].LeavingSince.Equal(at.Add(time.Minute)) || rows[0].Members[i].LeavingSeq != 1 {
			t.Errorf("stored %+v, want the start recorded at %v under sequence 1", rows[0].Members, at.Add(time.Minute))
		}
	})
	refusesEach(t, at, groupBinding, map[string]refusal{
		"a repository listed twice": {"a repository listed twice", func(b *Binding) { b.Members[1].Repository = b.Members[0].Repository }},
	})
}

// A derive gives each binding one row: two rows of one ID would be written
// in WriteDerive's order, inactive first, so the store would hold the
// active one whatever CheckDerive read last.
func TestWriteDeriveRefusesTwoRowsOfOneBinding(t *testing.T) {
	at := time.Date(2026, 11, 20, 9, 0, 0, 0, time.UTC)
	cut := groupBinding(t, at)
	cut.State, cut.Cause = StateCut, "superseded"
	sibling := groupBinding(t, at)
	sibling.ID = "b-8"
	for name, rows := range map[string][]Binding{
		"active then cut":                {groupBinding(t, at), cut},
		"active, its key's sibling, cut": {groupBinding(t, at), sibling, cut},
	} {
		t.Run(name, func(t *testing.T) {
			for i := range rows {
				rows[i] = asStored(nil, rows[i]) // new rows, as a derive writes them
			}
			refused(t, CheckDerive(nil, 1, rows), "a second row of one binding")
			s := mustOpen(t, testPath(t))
			defer mustClose(t, s)
			refused(t, deriveCommit(t.Context(), s, Derived{Revision: 1, Sequence: 1}, rows), "a second row of one binding")
			if d, got, err := s.Bindings(t.Context()); err != nil || d != (Derived{}) || len(got) != 0 {
				t.Errorf("after the refusal: %+v, %+v, %v", d, got, err)
			}
		})
	}
}

// refusal is a change to a well-formed fixture and the rule the store's
// refusal of it names, so a case refused by another rule fails.
type refusal struct {
	rule   string
	mutate func(*Binding)
}

// refused fails t unless err names rule.
func refused(t *testing.T, err error, rule string) {
	t.Helper()
	if err == nil || !strings.Contains(err.Error(), rule) {
		t.Fatalf("got %v, want the refusal %q", err, rule)
	}
}

// refusesEach writes each case's change over the fixture, stored, as a
// derive and the realiser's record of it, and checks the refusal names its
// rule and leaves the fixture as stored.
func refusesEach(t *testing.T, at time.Time, fixture func(*testing.T, time.Time) Binding, cases map[string]refusal) {
	t.Helper()
	for name, c := range cases {
		t.Run(name, func(t *testing.T) {
			s := mustOpen(t, testPath(t))
			defer mustClose(t, s)
			first := fixture(t, at)
			seed(t, s, Derived{Revision: 1, Sequence: 1}, first)
			b := fixture(t, at)
			c.mutate(&b)
			refused(t, commit(t.Context(), s, Derived{Revision: 1, Sequence: 2}, []Binding{b}), c.rule)
			if d, got, err := s.Bindings(t.Context()); err != nil || d != (Derived{Revision: 1, Sequence: 1}) || !reflect.DeepEqual(got, []Binding{first}) {
				t.Errorf("after the refusal: %+v, %+v, %v", d, got, err)
			}
		})
	}
}

// A refusal of a malformed row names the rule it breaks, never a value the
// row holds: an ID or an enum member a hand-edited file or a bug supplied
// can carry a path or a secret.
func TestAStoreRefusalEchoesNoValueOfTheRow(t *testing.T) {
	const needle = "/run/secrets/token x"
	at := time.Date(2026, 11, 20, 9, 0, 0, 0, time.UTC)
	echoesNothing := func(t *testing.T, err error) {
		t.Helper()
		if err == nil {
			t.Fatal("committed")
		}
		if strings.Contains(err.Error(), needle) {
			t.Errorf("refusal %q echoes the row's value", err)
		}
	}
	for name, c := range map[string]struct {
		fixture func(*testing.T, time.Time) Binding
		rule    string
		mutate  func(*Binding)
	}{
		"an ID beside no profile":  {repoBinding, "no profile", func(b *Binding) { b.ID, b.Profile = needle, "" }},
		"a forge":                  {repoBinding, "an unknown forge", func(b *Binding) { b.Forge = needle }},
		"a strategy":               {repoBinding, "an unknown strategy", func(b *Binding) { b.Strategy = needle }},
		"a state":                  {repoBinding, "an unknown state", func(b *Binding) { b.State = needle }},
		"a drain class":            {repoBinding, "an unknown drain class", func(b *Binding) { b.State, b.DrainClass = StateDraining, needle }},
		"a class on an active row": {repoBinding, "a drain class on a binding that is not draining", func(b *Binding) { b.DrainClass = needle }},
		"an ownership":             {groupBinding, "an unknown ownership", func(b *Binding) { b.GitHub.Ownership = needle }},
		"a departure":              {frozenBinding, "an unknown departure", func(b *Binding) { b.Members[1].Departure = needle }},
	} {
		t.Run(name, func(t *testing.T) {
			s := mustOpen(t, testPath(t))
			defer mustClose(t, s)
			b := c.fixture(t, at)
			b.ID = needle
			c.mutate(&b)
			err := commit(t.Context(), s, Derived{Revision: 1, Sequence: 1}, []Binding{b})
			echoesNothing(t, err)
			refused(t, err, c.rule)
		})
	}
	t.Run("a stored ID whose key moves", func(t *testing.T) {
		s := mustOpen(t, testPath(t))
		defer mustClose(t, s)
		b := repoBinding(t, at)
		b.ID = needle
		if err := commit(t.Context(), s, Derived{Revision: 1, Sequence: 1}, []Binding{b}); err != nil {
			t.Fatalf("first commit: %v", err)
		}
		b.Profile = "build"
		err := commit(t.Context(), s, Derived{Revision: 2, Sequence: 2}, []Binding{b})
		echoesNothing(t, err)
		refused(t, err, "a stored binding keeps its key")
	})
	for name, mutate := range map[string]func(*Leftover){
		"a leftover's ID beside no object ID": func(l *Leftover) { l.ID, l.ObjectID = needle, 0 },
		"a leftover's kind":                   func(l *Leftover) { l.ID, l.Kind = needle, needle },
		"a leftover's cause":                  func(l *Leftover) { l.ID, l.Cause = needle, needle },
	} {
		t.Run(name, func(t *testing.T) {
			s := mustOpen(t, testPath(t))
			defer mustClose(t, s)
			l := leftover(t, at)
			mutate(&l)
			echoesNothing(t, s.PutLeftover(t.Context(), &l))
		})
	}
}

// Each of a group's ownership states round-trips.
func TestAGroupKeepsItsOwnershipState(t *testing.T) {
	at := time.Date(2026, 11, 20, 9, 0, 0, 0, time.UTC)
	for _, o := range []Ownership{"", OwnershipProofPending, OwnershipAssociated, OwnershipProven} {
		t.Run(string(o), func(t *testing.T) {
			s := mustOpen(t, testPath(t))
			defer mustClose(t, s)
			b := groupBinding(t, at)
			b.GitHub.Ownership = o
			if err := commit(t.Context(), s, Derived{Revision: 1, Sequence: 1}, []Binding{b}); err != nil {
				t.Fatalf("commit: %v", err)
			}
			if _, got, err := s.Bindings(t.Context()); err != nil || len(got) != 1 || got[0].GitHub.Ownership != o {
				t.Errorf("read back %+v, %v; want ownership %q", got, err, o)
			}
		})
	}
}

// A group's evidence holds together: a member's read-back names the group that
// made it and one not read back names none, and a group proven now has its
// group. The evidence is the realiser's, so its write is the one refused.
func TestARealiserWriteRefusesIncoherentGroupEvidence(t *testing.T) {
	at := time.Date(2026, 11, 20, 9, 0, 0, 0, time.UTC)
	const readBack = "a group member's read-back without the group that made it"
	refusesEach(t, at, groupBinding, map[string]refusal{
		"a read-back naming no group":         {readBack, func(b *Binding) { b.Members[0].ReadBackGroup = 0 }},
		"a read-back group with no read-back": {readBack, func(b *Binding) { b.Members[1].ReadBackGroup = 12 }},
		"proven with no group": {"store: realised 0: a proven group binding with no group", func(b *Binding) {
			b.GitHub.Ownership, b.GitHub.Group = OwnershipProven, nil
		}},
	})
}

// A service the realiser attests anew is on the binding's current objects:
// its scale set and its group, proven, with the member read back in that
// group. A service already stored stays when the objects change, which the
// writers' test checks.
func TestARealiserAttestsServiceOnTheCurrentObjectsOnly(t *testing.T) {
	at := time.Date(2026, 11, 20, 9, 0, 0, 0, time.UTC)
	stored := func() Binding {
		b := groupBinding(t, at)
		b.GitHub.Ownership, b.GitHub.Served = OwnershipProven, true
		b.GitHub.ScaleSet = &ScaleSetRef{ID: 5, Name: "build"}
		b.Members[0].ServedOn = &ServedOn{Group: 12, ScaleSet: 5}
		return b
	}
	readBack := func(b *Binding, group int64) {
		b.Members[1].ReadBackAt, b.Members[1].ReadBackGroup = at.Add(time.Hour), group
	}
	const notProven = "a service attested on a group not proven the binding's"
	const early = "a service attested before the member reads back in its group"
	for name, c := range map[string]refusal{
		"on the current objects": {"", func(b *Binding) { readBack(b, 12); b.Members[1].ServedOn = &ServedOn{Group: 12, ScaleSet: 5} }},
		"on another scale set": {"a service attested on another scale set than the binding's", func(b *Binding) {
			readBack(b, 12)
			b.Members[1].ServedOn = &ServedOn{Group: 12, ScaleSet: 6}
		}},
		"on another group": {notProven, func(b *Binding) { readBack(b, 12); b.Members[1].ServedOn = &ServedOn{Group: 13, ScaleSet: 5} }},
		"on a group no longer proven": {notProven, func(b *Binding) {
			readBack(b, 12)
			b.GitHub.Ownership, b.Members[1].ServedOn = OwnershipAssociated, &ServedOn{Group: 12, ScaleSet: 5}
		}},
		"before the member reads back":    {early, func(b *Binding) { b.Members[1].ServedOn = &ServedOn{Group: 12, ScaleSet: 5} }},
		"on a read-back in another group": {early, func(b *Binding) { readBack(b, 13); b.Members[1].ServedOn = &ServedOn{Group: 12, ScaleSet: 5} }},
	} {
		t.Run(name, func(t *testing.T) {
			s := mustOpen(t, testPath(t))
			defer mustClose(t, s)
			seed(t, s, Derived{Revision: 1, Sequence: 1}, stored())
			b := stored()
			c.mutate(&b)
			err := s.Update(t.Context(), func(tx *bolttable.Tx) error { return WriteRealised(tx, []Binding{b}) })
			if c.rule == "" {
				if err != nil {
					t.Errorf("write: %v", err)
				}
				return
			}
			refused(t, err, c.rule)
		})
	}
}

// served is set at a binding's first usable session open on either strategy, so
// a group proven whose session has not opened yet is a stored state, and a
// repository binding serves too.
func TestServedFollowsTheSessionOpenNotTheProof(t *testing.T) {
	at := time.Date(2026, 11, 20, 9, 0, 0, 0, time.UTC)
	proven := groupBinding(t, at)
	proven.GitHub.Ownership = OwnershipProven
	repo := repoBinding(t, at)
	repo.GitHub.Served = true
	repo.Members[0].ServedOn = &ServedOn{ScaleSet: 3}
	for name, b := range map[string]Binding{"a proven group not yet opened": proven, "a served repository binding": repo} {
		t.Run(name, func(t *testing.T) {
			if err := CheckDerive([]Binding{b}, 2, []Binding{b}); err != nil {
				t.Errorf("refused: %v", err)
			}
		})
	}
}

// A member's served_on names the objects a usable session of its binding served
// it through: only a binding that has served has one, always with a scale set,
// and with a group exactly on a group binding.
func TestCheckDeriveRefusesIncoherentService(t *testing.T) {
	at := time.Date(2026, 11, 20, 9, 0, 0, 0, time.UTC)
	served := func(t *testing.T, at time.Time) Binding {
		b := groupBinding(t, at)
		b.GitHub.Ownership, b.GitHub.Served = OwnershipProven, true
		b.Members[0].ServedOn = &ServedOn{Group: 12, ScaleSet: 5}
		return b
	}
	servedRepo := func(t *testing.T, at time.Time) Binding {
		b := repoBinding(t, at)
		b.GitHub.Served = true
		b.Members[0].ServedOn = &ServedOn{ScaleSet: 3}
		return b
	}
	const strategy = "a member served through a group its strategy does not give"
	for name, c := range map[string]struct {
		fixture func(*testing.T, time.Time) Binding
		refusal
	}{
		"a member served by a binding that has not served": {served, refusal{"a member served by a binding that has not served", func(b *Binding) { b.GitHub.Served = false }}},
		"a group member served through no scale set":       {served, refusal{"a member served through no scale set", func(b *Binding) { b.Members[0].ServedOn.ScaleSet = 0 }}},
		"a group member served through no group":           {served, refusal{strategy, func(b *Binding) { b.Members[0].ServedOn.Group = 0 }}},
		"a repository member served through no scale set":  {servedRepo, refusal{"a member served through no scale set", func(b *Binding) { b.Members[0].ServedOn.ScaleSet = 0 }}},
		"a repository member served through a group":       {servedRepo, refusal{strategy, func(b *Binding) { b.Members[0].ServedOn.Group = 12 }}},
	} {
		t.Run(name, func(t *testing.T) {
			ok := c.fixture(t, at)
			if err := CheckDerive([]Binding{ok}, 2, []Binding{ok}); err != nil {
				t.Fatalf("refused the coherent fixture: %v", err)
			}
			b := c.fixture(t, at)
			c.mutate(&b)
			refused(t, CheckDerive([]Binding{b}, 2, []Binding{b}), c.rule)
		})
	}
}

// The derive and the realiser write disjoint facts: GitHub's objects, the
// binding's facts and read-back, and each member's write, read-back and
// served_on are the realiser's alone, so a derive writes them as stored and a
// new row or member carries none, and a realiser write changes nothing else. A
// derive's write-out of a member that is not finished drops its facts with it;
// served, once set, is cleared by neither.
func TestEachWriterRefusesTheOthersFacts(t *testing.T) {
	const (
		derivesRealised = "a derive changes a realiser fact"
		realisesDerived = "a realiser write changes a derive fact"
	)
	at := time.Date(2026, 11, 20, 9, 0, 0, 0, time.UTC)
	stored := func() Binding {
		b := groupBinding(t, at)
		b.GitHub.Ownership, b.GitHub.Served = OwnershipProven, true
		b.GitHub.ScaleSet = &ScaleSetRef{ID: 5, Name: "build"}
		b.Members[0].ServedOn = &ServedOn{Group: 12, ScaleSet: 5}
		b.Facts, b.ReadBackAt = map[string]string{"read": "ok"}, at
		return b
	}
	seededWith := func(t *testing.T, b Binding) *Store {
		t.Helper()
		s := mustOpen(t, testPath(t))
		t.Cleanup(func() { mustClose(t, s) })
		if err := s.Update(t.Context(), func(tx *bolttable.Tx) error {
			if err := derived.Put(tx, derivedKey, &Derived{Revision: 1, Sequence: 1}); err != nil {
				return err
			}
			return PutBindingRaw(tx, &b)
		}); err != nil {
			t.Fatal(err)
		}
		return s
	}
	seeded := func(t *testing.T) *Store { return seededWith(t, stored()) }
	realiser := map[string]func(*Binding){
		"ownership":          func(b *Binding) { b.GitHub.Ownership = OwnershipAssociated },
		"the group":          func(b *Binding) { b.GitHub.Group = &RunnerGroup{RESTID: 13, Name: "manade-build"} },
		"the scale set":      func(b *Binding) { b.GitHub.ScaleSet = &ScaleSetRef{ID: 6, Name: "build"} },
		"a group intent":     func(b *Binding) { b.GitHub.GroupIntent = nil },
		"a scale set intent": func(b *Binding) { b.GitHub.ScaleSetIntent = nil },
		"the facts":          func(b *Binding) { b.Facts = map[string]string{"read": "failed"} },
		"the read-back":      func(b *Binding) { b.ReadBackAt = at.Add(time.Hour) },
		"a member's write":   func(b *Binding) { b.Members[1].WrittenAt = at.Add(time.Hour) },
		"a member's read-back": func(b *Binding) {
			b.Members[1].ReadBackAt, b.Members[1].ReadBackGroup = at.Add(time.Hour), 12
		},
		"a member's read-back group": func(b *Binding) { b.Members[0].ReadBackGroup = 13 },
		"the quiet day":              func(b *Binding) { b.QuietSince = at.Add(time.Hour) },
		"a member's quiet day":       func(b *Binding) { b.Members[1].QuietSince = at.Add(time.Hour) },
		"a served_on cleared":        func(b *Binding) { b.Members[0].ServedOn = nil },
		"a served_on moved": func(b *Binding) {
			b.GitHub.ScaleSet, b.Members[0].ServedOn = &ScaleSetRef{ID: 6, Name: "build"}, &ServedOn{Group: 12, ScaleSet: 6}
		},
		"a served_on written": func(b *Binding) {
			b.Members[1].ReadBackAt, b.Members[1].ReadBackGroup = at.Add(time.Hour), 12
			b.Members[1].ServedOn = &ServedOn{Group: 12, ScaleSet: 5}
		},
	}
	derive := map[string]func(*Binding){
		"the state":                   func(b *Binding) { b.State, b.Cause = StateCut, "superseded" },
		"the revision":                func(b *Binding) { b.Revision++ },
		"the snapshot":                func(b *Binding) { b.Snapshot = json.RawMessage(`{"labels":["x"]}`) },
		"a served member written out": func(b *Binding) { b.Members = b.Members[1:] },
		"a member added":              func(b *Binding) { b.Members = append(b.Members, Member{Repository: gh(t, "github:33")}) },
		"a member's departure": func(b *Binding) {
			b.State, b.DrainClass, b.Members[1].Departure = StateDraining, DrainPermission, DepartureHandoff
			b.Members[0].Departure = DepartureHandoff
		},
	}
	// neither holds the changes no writer makes, each with the rule each
	// writer's refusal names.
	neither := map[string]struct {
		mutate func(*Binding)
		rule   map[string]string
	}{
		"served cleared": {
			func(b *Binding) { b.GitHub.Served = false; b.Members[0].ServedOn = nil },
			map[string]string{"derive": derivesRealised, "realiser": "served cleared"},
		},
		"a new member carrying a realiser fact": {
			func(b *Binding) {
				b.Members = append(b.Members, Member{Repository: gh(t, "github:33"), WrittenAt: at})
			},
			map[string]string{"derive": derivesRealised, "realiser": realisesDerived},
		},
	}
	other := map[string]string{"derive": derivesRealised, "realiser": realisesDerived}
	write := func(writer string) func(context.Context, *Store, Binding) error {
		if writer == "derive" {
			return func(ctx context.Context, s *Store, b Binding) error {
				return deriveCommit(ctx, s, Derived{Revision: 1, Sequence: 2}, []Binding{b})
			}
		}
		return func(ctx context.Context, s *Store, b Binding) error {
			return s.Update(ctx, func(tx *bolttable.Tx) error { return WriteRealised(tx, []Binding{b}) })
		}
	}
	for _, writer := range []string{"derive", "realiser"} {
		for kind, cases := range map[string]map[string]func(*Binding){"realiser": realiser, "derive": derive} {
			for name, mutate := range cases {
				t.Run(writer+" writes "+name, func(t *testing.T) {
					s := seeded(t)
					b := stored()
					mutate(&b)
					err := write(writer)(t.Context(), s, b)
					if writer == kind {
						if err != nil {
							t.Errorf("write: %v", err)
						}
						return
					}
					refused(t, err, other[writer])
				})
			}
		}
		for name, c := range neither {
			t.Run(writer+" writes "+name, func(t *testing.T) {
				b := stored()
				c.mutate(&b)
				refused(t, write(writer)(t.Context(), seeded(t), b), c.rule[writer])
			})
		}
		t.Run(writer+" writes the row as stored", func(t *testing.T) {
			if err := write(writer)(t.Context(), seeded(t), stored()); err != nil {
				t.Errorf("write: %v", err)
			}
		})
		t.Run(writer+" records the first open", func(t *testing.T) {
			unserved := stored()
			unserved.GitHub.Served, unserved.Members[0].ServedOn = false, nil
			err := write(writer)(t.Context(), seededWith(t, unserved), stored())
			if writer == "derive" {
				refused(t, err, derivesRealised)
			} else if err != nil {
				t.Errorf("write: %v", err)
			}
		})
	}
	t.Run("a realiser write of two rows of one binding", func(t *testing.T) {
		s := seeded(t)
		a, b := stored(), stored()
		a.ReadBackAt, b.ReadBackAt = at.Add(time.Hour), at.Add(2*time.Hour)
		refused(t, s.Update(t.Context(), func(tx *bolttable.Tx) error { return WriteRealised(tx, []Binding{a, b}) }), "a second row of one binding")
	})
	t.Run("a new row carrying a realiser fact", func(t *testing.T) {
		s := mustOpen(t, testPath(t))
		defer mustClose(t, s)
		b := repoBinding(t, at)
		refused(t, deriveCommit(t.Context(), s, Derived{Revision: 1, Sequence: 1}, []Binding{b}), derivesRealised)
	})
	t.Run("a realiser write of no stored binding", func(t *testing.T) {
		s := seeded(t)
		b := stored()
		b.ID = "b-9"
		refused(t, s.Update(t.Context(), func(tx *bolttable.Tx) error { return WriteRealised(tx, []Binding{b}) }), "no stored binding")
	})
	t.Run("a malformed realiser write", func(t *testing.T) {
		b := stored()
		b.Members[0].ServedOn.ScaleSet = 0
		refused(t, seeded(t).Update(t.Context(), func(tx *bolttable.Tx) error { return WriteRealised(tx, []Binding{b}) }), "a member served through no scale set")
	})
}

// A timed drain's quiet day runs 24 hours from the later of its current start
// and quiet_since, the end of its last held assignment, so a stale quiet_since
// never shortens it; a pending start, a member not leaving and a binding whose
// end is untimed have none.
func TestAQuietDayRunsFromTheLaterOfItsStartAndItsLastAssignment(t *testing.T) {
	at := time.Date(2026, 11, 20, 9, 0, 0, 0, time.UTC)
	freeze, leaving := at.Add(time.Hour), at.Add(time.Minute)
	for name, c := range map[string]struct {
		mutate          func(*Binding)
		binding, member time.Time
	}{
		"nothing held since the start": {func(*Binding) {}, freeze.Add(24 * time.Hour), leaving.Add(24 * time.Hour)},
		"a leaving member's later start": {
			func(b *Binding) { b.Members[1].LeavingSince = at.Add(2 * time.Hour) },
			at.Add(26 * time.Hour), at.Add(26 * time.Hour),
		},
		"an assignment ended since": {
			func(b *Binding) { b.QuietSince, b.Members[1].QuietSince = at.Add(3*time.Hour), at.Add(2*time.Hour) },
			at.Add(27 * time.Hour), at.Add(26 * time.Hour),
		},
		"a stale quiet_since": {
			func(b *Binding) { b.QuietSince, b.Members[1].QuietSince = at.Add(-time.Hour), at.Add(-time.Hour) },
			freeze.Add(24 * time.Hour), leaving.Add(24 * time.Hour),
		},
		"a pending start":        {func(b *Binding) { b.Members[1].LeavingSince = time.Time{} }, time.Time{}, time.Time{}},
		"an untimed realisation": {func(b *Binding) { b.DrainClass = DrainRealisation }, time.Time{}, leaving.Add(24 * time.Hour)},
		"an active binding": {
			func(b *Binding) {
				b.State, b.DrainClass = StateActive, ""
				b.Members[1] = Member{Repository: b.Members[1].Repository}
			},
			time.Time{},
			time.Time{},
		},
	} {
		t.Run(name, func(t *testing.T) {
			b := frozenBinding(t, at)
			c.mutate(&b)
			if got := b.QuietUntil(); !got.Equal(c.binding) {
				t.Errorf("binding quiet until %v, want %v", got, c.binding)
			}
			if got := b.Members[1].QuietUntil(); !got.Equal(c.member) {
				t.Errorf("leaving member quiet until %v, want %v", got, c.member)
			}
			if got := b.Members[0].QuietUntil(); !got.IsZero() {
				t.Errorf("handoff member quiet until %v, want none", got)
			}
		})
	}
}

// A group binding holds no member only once cut: the write-out that leaves it
// with none cuts it, so an active or draining one with none, which would serve
// no repository and take a class from no member, is refused.
func TestAGroupBindingHoldsNoMemberOnlyOnceCut(t *testing.T) {
	at := time.Date(2026, 11, 20, 9, 0, 0, 0, time.UTC)
	s := mustOpen(t, testPath(t))
	defer mustClose(t, s)
	seed(t, s, Derived{Revision: 1, Sequence: 1}, groupBinding(t, at))
	b := groupBinding(t, at)
	b.Members, b.State, b.Cause = nil, StateCut, "repository_unreachable"
	if err := commit(t.Context(), s, Derived{Revision: 1, Sequence: 2}, []Binding{b}); err != nil {
		t.Errorf("commit: %v", err)
	}
	const none = "a group binding with no member that is not cut"
	refusesEach(t, at, frozenBinding, map[string]refusal{
		"an active group of none":    {none, func(b *Binding) { b.State, b.DrainClass, b.Members = StateActive, "", nil }},
		"a permission drain of none": {none, func(b *Binding) { b.Members = nil }},
		"a settings drain of none":   {none, func(b *Binding) { b.DrainClass, b.Members = DrainSettings, nil }},
	})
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

// seed writes d and rows as stored, with none of a derive's checks: the
// state a test reads its transitions from.
func seed(t *testing.T, s *Store, d Derived, rows ...Binding) {
	t.Helper()
	if err := s.Update(t.Context(), func(tx *bolttable.Tx) error {
		if err := derived.Put(tx, derivedKey, &d); err != nil {
			return err
		}
		for i := range rows {
			if err := PutBindingRaw(tx, &rows[i]); err != nil {
				return err
			}
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
}

// deriveCommit writes rows as a derive at d alone.
func deriveCommit(ctx context.Context, s *Store, d Derived, rows []Binding) error {
	return s.Update(ctx, func(tx *bolttable.Tx) error { return WriteDerive(tx, d, rows) })
}

// commit writes rows as a derive at d whose result the realiser then
// records, in one transaction: the derive writes each row with the
// realiser's facts as stored (none on a new row or member), and
// WriteRealised writes the rows' own.
func commit(ctx context.Context, s *Store, d Derived, rows []Binding) error {
	return s.Update(ctx, func(tx *bolttable.Tx) error {
		_, stored, err := ReadDerive(tx.Read())
		if err != nil {
			return err
		}
		derive := make([]Binding, len(rows))
		for i := range rows {
			derive[i] = asStored(stored, rows[i])
		}
		if err := WriteDerive(tx, d, derive); err != nil {
			return err
		}
		return WriteRealised(tx, rows)
	})
}

// asStored is b with the realiser's facts of its stored copy in stored,
// none when it has none.
func asStored(stored []Binding, b Binding) Binding {
	var was Binding
	for i := range stored {
		if stored[i].ID == b.ID {
			was = stored[i]
		}
	}
	f := was.realised()
	b.setRealised(&f)
	b.Members = slices.Clone(b.Members)
	for j := range b.Members {
		var f memberFacts
		for k := range was.Members {
			if was.Members[k].Repository == b.Members[j].Repository {
				f = was.Members[k].realised()
			}
		}
		b.Members[j].setRealised(&f)
	}
	return b
}
