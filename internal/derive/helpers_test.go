package derive

import (
	"fmt"
	"maps"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/cplieger/manade/internal/config"
	"github.com/cplieger/manade/internal/config/configtest"
	"github.com/cplieger/manade/internal/forge"
	"github.com/cplieger/manade/internal/store"
)

func id(s string) forge.ID {
	v, err := forge.ParseID(s)
	if err != nil {
		panic("fixture: " + err.Error())
	}
	return v
}

// The fixture's owners: two personal accounts and two organisations, one on
// Free and one on Team, each owning two repositories.
var (
	alice   = id("github:1001")
	bob     = id("github:1002")
	freeOrg = id("github:2001")
	teamOrg = id("github:2002")

	t0 = time.Date(2026, 11, 21, 9, 0, 0, 0, time.UTC)
	t1 = t0.Add(time.Hour)
	t2 = t0.Add(2 * time.Hour)
)

func strategies() map[forge.ID]store.Strategy {
	return map[forge.ID]store.Strategy{
		alice: store.StrategyRepository, bob: store.StrategyRepository,
		freeOrg: store.StrategyRepository, teamOrg: store.StrategyGroup,
	}
}

func inventory() config.Inventory {
	return config.Inventory{
		id("github:11"): {Account: alice}, id("github:12"): {Account: alice},
		id("github:21"): {Account: bob}, id("github:22"): {Account: bob},
		id("github:31"): {Account: freeOrg}, id("github:32"): {Account: freeOrg},
		id("github:41"): {Account: teamOrg}, id("github:42"): {Account: teamOrg},
	}
}

// fourOwners serves one repository of each personal account and both
// repositories of each organisation, all on default, the profile across all
// four, and each account's own profile.
var fourOwners = document(map[string]string{
	"github:11": "default", "github:21": "default",
	"github:31": "default", "github:32": "default",
	"github:41": "default", "github:42": "default",
}, map[string]string{
	"default":  `{}`,
	"alice-ci": `{"access": ["github:11"]}`,
	"bob-ci":   `{"access": ["github:21"]}`,
	"free-ci":  `{"access": ["github:31", "github:32"]}`,
	"team-ci":  `{"access": ["github:41", "github:42"]}`,
})

// document is a settings document serving repos, each on its default
// profile, with profiles, on the one host default.
func document(repos, profiles map[string]string) string {
	return documentOn(`{"default": {}}`, repos, profiles)
}

// documentOn is document on hosts.
func documentOn(hosts string, repos, profiles map[string]string) string {
	var rs, ps []string
	for _, k := range slices.Sorted(maps.Keys(repos)) {
		rs = append(rs, fmt.Sprintf("%q: {\"default_profile\": %q, \"write_variable\": true}", k, repos[k]))
	}
	for _, k := range slices.Sorted(maps.Keys(profiles)) {
		ps = append(ps, fmt.Sprintf("%q: %s", k, profiles[k]))
	}
	return `{"hosts": ` + hosts + `, "repositories": {` + strings.Join(rs, ", ") + `}, "profiles": {` + strings.Join(ps, ", ") + `}}`
}

func parse(t *testing.T, doc string, inv config.Inventory) *config.Config {
	t.Helper()
	cfg, err := config.Parse(configtest.Document(config.FirstStart, []byte(doc)), nil, config.Facts{Inventory: inv})
	if err != nil {
		t.Fatalf("parse %s: %v", doc, err)
	}
	return cfg
}

// fresh is the product state of a pool that has derived nothing, at t0.
func fresh() State {
	return State{
		At: t0, Derived: store.Derived{Revision: 1, Sequence: 1},
		Accounts: strategies(), Inventory: inventory(),
	}
}

// run is Run held to the store's write contract: it fails t when
// store.CheckDerive refuses the result's rows over st's rows, as
// WriteDerive would over a store holding them.
func run(t *testing.T, doc *config.Config, st *State) Result {
	t.Helper()
	in := *st
	in.Input = withReach(in.Input)
	res := Run(doc, &in)
	if err := store.CheckDerive(st.Bindings, st.Derived.Sequence, res.Bindings); err != nil {
		t.Fatalf("the store refuses the derive's rows: %v\n  %s", err, strings.Join(lines(res.Bindings), "\n  "))
	}
	return res
}

// withReach is in with each connected account's reach read from its resolved
// rows when in gives none, so a fixture whose accounts' reads agree sets
// Inventory alone: an account whose rows all read unreachable read them too.
func withReach(in Input) Input {
	if in.Reach == nil {
		in.Reach = reachOf(in.Inventory)
		for account := range in.Accounts {
			if in.Reach[account] == nil {
				in.Reach[account] = config.Inventory{}
			}
		}
	}
	return in
}

// route is repo's routing variable under the first start's name.
func route(repo string) Route { return Route{Repository: id(repo), Name: "MANADE_RUNNER"} }

func reachOf(inv config.Inventory) map[forge.ID]config.Inventory {
	out := map[forge.ID]config.Inventory{}
	for repo, f := range inv {
		if f.Account.IsZero() {
			continue
		}
		if out[f.Account] == nil {
			out[f.Account] = config.Inventory{}
		}
		out[f.Account][repo] = f
	}
	return out
}

func cloneReach(reach map[forge.ID]config.Inventory) map[forge.ID]config.Inventory {
	if reach == nil {
		return nil
	}
	out := make(map[forge.ID]config.Inventory, len(reach))
	for account, inv := range reach {
		out[account] = maps.Clone(inv)
	}
	return out
}

// afterSave is the state the derive of a save at at reads once result was
// committed: the next revision.
func afterSave(prev State, result Result, at time.Time) State {
	st := afterPass(prev, result, at)
	st.Derived.Revision++
	return st
}

// afterPass is the state an account pass's derive at at reads once result
// was committed: the same revision, the next sequence, the rows the store
// then holds and the route records of only the routes result's Routes names.
func afterPass(prev State, result Result, at time.Time) State {
	routes := maps.Clone(prev.Routes)
	maps.DeleteFunc(routes, func(rt Route, _ string) bool {
		_, ok := result.Routes[rt]
		return !ok
	})
	return State{
		At: at, Derived: store.Derived{Revision: prev.Derived.Revision, Sequence: prev.Derived.Sequence + 1},
		Accounts: maps.Clone(prev.Accounts), Inventory: maps.Clone(prev.Inventory), Reach: cloneReach(prev.Reach), Routes: routes,
		Bindings: written(prev.Bindings, result.Bindings),
	}
}

// written is what the store holds once WriteDerive wrote rows over stored:
// each row in place of the row of its ID, and every other stored row, a
// row cut or deleted by an earlier derive included, ordered by ID as
// store.ReadDerive answers them.
func written(stored, rows []store.Binding) []store.Binding {
	byID := make(map[string]store.Binding, len(stored)+len(rows))
	for _, b := range stored {
		byID[b.ID] = b
	}
	for _, b := range rows {
		byID[b.ID] = b
	}
	return slices.SortedFunc(maps.Values(byID), func(a, b store.Binding) int { return strings.Compare(a.ID, b.ID) })
}

// asDeleted is rows with the row of id deleted, as the realiser leaves a
// binding whose objects it deleted after its cut: the row stays, so its ID
// stays taken, with no drain class and no replacement, as its cut left it.
func asDeleted(rows []store.Binding, id string) []store.Binding {
	out := slices.Clone(rows)
	for i := range out {
		if out[i].ID == id {
			out[i].State, out[i].DrainClass, out[i].ReplacedBy = store.StateDeleted, "", ""
		}
	}
	return out
}

// line writes a binding as its key, its members and its lifecycle, so a
// table reads as the design's: each member's departure after it, a leaving
// member's as "settings <time>", t- for a start not recorded.
func line(b store.Binding) string {
	ms := make([]string, 0, len(b.Members))
	for _, m := range b.Members {
		s := m.Repository.String()
		if m.Departure != "" {
			s += " " + string(m.Departure)
		}
		if m.Departure == store.DepartureSettings {
			s += " " + when(m.LeavingSince)
		}
		ms = append(ms, s)
	}
	state := string(b.State)
	if b.DrainClass != "" {
		state += " " + string(b.DrainClass)
	}
	if b.Cause != "" {
		state += " " + b.Cause
	}
	return fmt.Sprintf("%s %s %s [%s] %s", b.Strategy, b.Account, b.Profile, strings.Join(ms, ", "), state)
}

func when(at time.Time) string {
	switch at {
	case time.Time{}:
		return "t-"
	case t0:
		return "t0"
	case t1:
		return "t1"
	case t2:
		return "t2"
	}
	return at.Format(time.RFC3339)
}

func lines(rows []store.Binding) []string {
	out := make([]string, 0, len(rows))
	for i := range rows {
		out = append(out, line(rows[i]))
	}
	slices.Sort(out)
	return out
}

func wantLines(t *testing.T, got []store.Binding, want ...string) {
	t.Helper()
	want = slices.Sorted(slices.Values(want))
	g := lines(got)
	if !slices.Equal(g, want) {
		t.Errorf("bindings:\n  %s\nwant:\n  %s", strings.Join(g, "\n  "), strings.Join(want, "\n  "))
	}
}

// byKey answers the row of strategy, account, profile and, for a
// repository binding, its repository.
func byKey(t *testing.T, rows []store.Binding, account forge.ID, profile, repository string) store.Binding {
	t.Helper()
	for i := range rows {
		b := rows[i]
		if b.Account != account || b.Profile != profile {
			continue
		}
		if repository == "" && b.Strategy == store.StrategyGroup ||
			b.Strategy == store.StrategyRepository && b.Members[0].Repository.String() == repository {
			return b
		}
	}
	t.Fatalf("no binding of %s %s %s", account, profile, repository)
	return store.Binding{}
}

// The four owners' bindings after their first derive.
var fourOwnersBound = []string{
	"repository github:1001 default [github:11] active",
	"repository github:1001 alice-ci [github:11] active",
	"repository github:1002 default [github:21] active",
	"repository github:1002 bob-ci [github:21] active",
	"repository github:2001 default [github:31] active",
	"repository github:2001 default [github:32] active",
	"repository github:2001 free-ci [github:31] active",
	"repository github:2001 free-ci [github:32] active",
	"group github:2002 default [github:41, github:42] active",
	"group github:2002 team-ci [github:41, github:42] active",
}
