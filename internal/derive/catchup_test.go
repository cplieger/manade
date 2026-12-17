package derive

import (
	"maps"
	"reflect"
	"testing"

	"github.com/cplieger/manade/internal/config"
	"github.com/cplieger/manade/internal/config/configtest"
	"github.com/cplieger/manade/internal/forge"
	"github.com/cplieger/manade/internal/store"
)

var (
	narrowedAccess = document(fourOwnersServing("github:11", "github:21", "github:31", "github:32", "github:41", "github:42"),
		with(fourOwnersProfiles, "team-ci", `{"access": ["github:41"]}`))
	unservedAndDeleted = document(fourOwnersServing("github:11", "github:31", "github:32", "github:41", "github:42"),
		with(fourOwnersProfiles, "team-ci", ""))
	redefined = document(fourOwnersServing("github:11", "github:21", "github:31", "github:32", "github:41", "github:42"),
		with(fourOwnersProfiles, "default", `{"cpus": 3}`))
	// importedAhead serves github:99, which no connected account holds yet.
	importedAhead = document(with(fourOwnersServing("github:11", "github:21", "github:31", "github:32", "github:41", "github:42"), "github:99", "default"),
		fourOwnersProfiles)
)

// productStates are the states a derive reads in the derive tests: a fresh
// pool, the four owners bound, and each change an account pass or an
// earlier save leaves on the rows.
func productStates(t *testing.T) map[string]State {
	t.Helper()
	st, base := servedBound(t)
	saved := afterSave(st, base, t1)
	pass := func(change func(*State)) State {
		next := afterPass(saved, Result{Bindings: saved.Bindings}, t1)
		change(&next)
		return next
	}
	after := func(doc string) State {
		return afterSave(saved, Run(parse(t, doc, saved.Inventory), &saved), t2)
	}
	return map[string]State{
		"a fresh pool":          fresh(),
		"the four owners bound": saved,
		"an organisation on Team now": pass(func(s *State) {
			s.Accounts[freeOrg] = store.StrategyGroup
		}),
		"a repository transferred": pass(func(s *State) {
			s.Inventory[id("github:11")] = config.RepositoryFacts{Account: freeOrg}
		}),
		"a group member transferred out": pass(func(s *State) {
			s.Inventory[id("github:41")] = config.RepositoryFacts{Account: bob}
		}),
		"a repository blocked": pass(func(s *State) {
			s.Inventory[id("github:31")] = config.RepositoryFacts{Account: freeOrg, Blocked: true}
		}),
		"a repository unreachable": pass(func(s *State) {
			s.Inventory[id("github:41")] = config.RepositoryFacts{Unreachable: true}
		}),
		"variables manade wrote": pass(func(s *State) {
			s.Routes = map[forge.ID]Route{
				id("github:12"): {Written: "default", Read: "default"},
				id("github:42"): {Written: "team-ci", Read: "team-ci"},
			}
		}),
		"a group replaced":  after(narrowedAccess),
		"bindings draining": after(unservedAndDeleted),
	}
}

// The derive of an account registry transaction reads the committed
// document alone, with no previous one, and answers what the save's own
// derive answered over the same product state (design §5.7,
// the kit's gate). The save's derive reads the model the save validated
// against the document it replaced and the facts it read.
func TestTheCommittedDocumentsDeriveAnswersTheSaves(t *testing.T) {
	saves := map[string]struct{ prev, next string }{
		"a first document":                         {"", fourOwners},
		"an import serving an unknown repository":  {"", importedAhead},
		"a save of another section":                {fourOwners, fourOwners},
		"access narrowed":                          {fourOwners, narrowedAccess},
		"access widened again":                     {narrowedAccess, fourOwners},
		"a repository unserved, a profile deleted": {fourOwners, unservedAndDeleted},
		"both taken back":                          {unservedAndDeleted, fourOwners},
		"a profile redefined":                      {fourOwners, redefined},
	}
	for stateName, st := range productStates(t) {
		for saveName, save := range saves {
			t.Run(stateName+", "+saveName, func(t *testing.T) {
				facts := config.Facts{Inventory: st.Inventory}
				var prev *config.Config
				if save.prev != "" {
					prev = parseAfter(t, save.prev, nil, facts)
				}
				live := Run(parseAfter(t, save.next, prev, facts), new(clone(st)))
				committed, err := config.Committed(configtest.Document(config.FirstStart, []byte(save.next)))
				if err != nil {
					t.Fatalf("Committed: %v", err)
				}
				caught := Run(committed, new(clone(st)))
				if !reflect.DeepEqual(caught, live) {
					t.Errorf("the committed document's derive:\n  %v\n  routes %v\nsave's derive:\n  %v\n  routes %v",
						lines(caught.Bindings), caught.Routes, lines(live.Bindings), live.Routes)
				}
			})
		}
	}
}

func parseAfter(t *testing.T, doc string, prev *config.Config, facts config.Facts) *config.Config {
	t.Helper()
	cfg, err := config.Parse(configtest.Document(config.FirstStart, []byte(doc)), prev, facts)
	if err != nil {
		t.Fatalf("the save of %s: %v", doc, err)
	}
	return cfg
}

// clone copies st's maps, so one derive cannot hand the next a changed state.
func clone(st State) State {
	st.Accounts, st.Inventory, st.Routes = maps.Clone(st.Accounts), maps.Clone(st.Inventory), maps.Clone(st.Routes)
	return st
}
