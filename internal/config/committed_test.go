package config

import (
	"reflect"
	"testing"
)

// A derive reads the committed document after facts the save never saw: a
// repository read public since, a host reporting a narrower ceiling. Its
// model is the one the save validated (design §5.7: a catch-up computes the
// same result from the new document and product state alone).
func TestACommittedDocumentOutlivesLaterFacts(t *testing.T) {
	t.Parallel()
	committed := served(`"github:501": {"default_profile": "small", "write_variable": true}, "github:601": {"default_profile": "small", "write_variable": true}`, `"small": {}`)
	saved, err := parseWith(nil, mixed, committed)
	if err != nil {
		t.Fatalf("the save: %v", err)
	}
	later := map[string]Facts{
		"a served repository read public": {Inventory: Inventory{
			id("github:501"): {Account: id("github:1001")},
			id("github:601"): {Account: id("github:2001"), Public: true},
		}},
		"a host reporting a narrower ceiling": {Ceilings: map[string]*Ceiling{"default": {NoInternet: true}}},
	}
	for name, facts := range later {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			if _, err := parseFixture([]byte(committed), saved, facts); err == nil {
				t.Fatal("a save under the later facts was accepted, so the case tests nothing")
			}
			got, err := committedFixture([]byte(committed))
			if err != nil {
				t.Fatalf("Committed: %v", err)
			}
			if !reflect.DeepEqual(got.Repositories, saved.Repositories) || !reflect.DeepEqual(got.Profiles, saved.Profiles) || !reflect.DeepEqual(got.Hosts, saved.Hosts) {
				t.Errorf("Committed answered\n%+v\n%+v\n%+v\nwant the saved model\n%+v\n%+v\n%+v",
					got.Repositories, got.Profiles, got.Hosts, saved.Repositories, saved.Profiles, saved.Hosts)
			}
		})
	}
}

func TestACommittedDocumentKeepsItsOwnRules(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name, doc, path, code string
	}{
		{"notADocument", served(`"github:501": {"default_profile": "small", "write_variable": true, "x": 1}`, `"small": {}`), "repositories[github:501]", "unknown"},
		{
			"defaultNotAllowed", served(`"github:501": {"default_profile": "build", "write_variable": true}`, `"small": {}, "build": {"access": ["github:601"]}`),
			"repositories[github:501].default_profile", "default_profile_not_allowed",
		},
		{
			"elevatedAll", served(`"github:501": {"default_profile": "small", "write_variable": true}`, `"small": {}, "d": {"hosts": ["open"], "privileged": true}`),
			"profiles[d].access", "access_all_elevated",
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			_, err := committedFixture([]byte(tc.doc))
			if fe := refusal(t, err, tc.path); string(fe.Code) != tc.code {
				t.Errorf("refusal = %+v, want code %q", fe, tc.code)
			}
		})
	}
}
