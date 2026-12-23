package config

import (
	"errors"
	"fmt"
	"slices"
	"strings"
	"testing"

	"github.com/cplieger/go/errcode"
	"github.com/cplieger/manade/internal/forge"
)

func id(s string) forge.ID {
	v, err := forge.ParseID(s)
	if err != nil {
		panic("fixture: " + err.Error())
	}
	return v
}

// mixed is the inventory of three accounts of mixed kinds: the personal
// accounts github:1001 and github:1002 own github:501 and github:502, and
// the organisation github:2001 owns github:601 and github:602.
var mixed = Inventory{
	id("github:501"): {Account: id("github:1001")},
	id("github:502"): {Account: id("github:1002")},
	id("github:601"): {Account: id("github:2001")},
	id("github:602"): {Account: id("github:2001")},
}

// served is a document holding the repositories and profiles members repos
// and profiles, on a closed host, default, and an open one, open.
func served(repos, profiles string) string {
	return `{"hosts": {"default": {}, "open": {"egress": {"open": true}}}, "repositories": {` + repos + `}, "profiles": {` + profiles + `}}`
}

// threeServed serves one repository of each account on small, every
// repository's profile, and github:601 by default on build, whose access
// lists build's repositories.
func threeServed(build string) string {
	return served(`"github:501": {"default_profile": "small", "write_variable": true}, "github:502": {"default_profile": "small", "write_variable": true}, "github:601": {"default_profile": "build", "write_variable": true}`,
		`"small": {}, "build": {"access": [`+build+`]}`)
}

func parseWith(prev *Config, inv Inventory, d string) (*Config, error) {
	return parseFixture([]byte(d), prev, Facts{Inventory: inv})
}

// refusal answers the field error err holds at path, failing when there is
// none.
func refusal(t *testing.T, err error, path string) FieldError {
	t.Helper()
	checkFields(t, err)
	var fe FieldErrors
	if !errors.As(err, &fe) {
		t.Fatalf("err = %v, want field errors", err)
	}
	for _, e := range fe {
		if e.Path == path {
			return e
		}
	}
	t.Fatalf("err = %v, want a refusal at %s", err, path)
	return FieldError{}
}

func TestServedRepositoriesAndAccessAcrossAccounts(t *testing.T) {
	t.Parallel()
	cfg, err := parseWith(nil, mixed, threeServed(`"github:501", "github:601", "github:602"`))
	if err != nil {
		t.Fatalf("Parse: %v", err)
	}
	want := []Repository{
		{ID: id("github:501"), DefaultProfile: "small", WriteVariable: true},
		{ID: id("github:502"), DefaultProfile: "small", WriteVariable: true},
		{ID: id("github:601"), DefaultProfile: "build", WriteVariable: true},
	}
	if !slices.Equal(cfg.Repositories, want) {
		t.Errorf("repositories = %+v, want %+v", cfg.Repositories, want)
	}
	small, build := profile(t, cfg, "small"), profile(t, cfg, "build")
	if !small.AccessAll || small.Access != nil || !small.Includes(id("github:502")) {
		t.Errorf("small access = %v, want every served repository", small.Access)
	}
	if !slices.Equal(build.Access, []forge.ID{id("github:501"), id("github:601"), id("github:602")}) {
		t.Errorf("build access = %v, want the three listed repositories of two accounts", build.Access)
	}
	if !build.Includes(id("github:501")) || build.Includes(id("github:502")) {
		t.Error("build includes github:502 or not github:501")
	}
	all := profile(t, mustBuildJSON(t, &Config{}, served(`"github:501": {"default_profile": "small", "write_variable": true}`, `"small": {"access": "all"}`)), "small")
	if !all.AccessAll || all.Access != nil {
		t.Errorf("access all = %v, want every served repository", all.Access)
	}
	empty := profile(t, mustBuildJSON(t, &Config{}, served(`"github:501": {"default_profile": "small", "write_variable": true}`, `"small": {}, "none": {"access": []}`)), "none")
	if empty.Access == nil || empty.Includes(id("github:501")) {
		t.Errorf("access [] = %#v, want a list that includes nothing", empty.Access)
	}
}

func TestRepositoryAndAccessRefusals(t *testing.T) {
	t.Parallel()
	one := func(repos string) string { return served(repos, `"small": {}`) }
	for _, tc := range []struct {
		name, doc, path, code, msg string
	}{
		{"keyNotAnIdentity", one(`"583231": {"default_profile": "small", "write_variable": true}`), "repositories", "pattern", "want a repository identity such as github:583231"},
		{"keyZero", one(`"github:0": {"default_profile": "small", "write_variable": true}`), "repositories", "pattern", "want a repository identity"},
		{"keyOtherForge", one(`"gitlab:3": {"default_profile": "small", "write_variable": true}`), "repositories", "forge_unknown", "names a forge this build does not serve"},
		{"defaultMissing", one(`"github:501": {}`), "repositories[github:501].default_profile", "required", "required: the profile this repository's jobs run on"},
		{"writeVariableMissing", one(`"github:501": {"default_profile": "small"}`), "repositories[github:501].write_variable", "required", "required"},
		{"writeVariableNull", one(`"github:501": {"default_profile": "small", "write_variable": null}`), "repositories[github:501].write_variable", "required", "required"},
		{"writeVariableWord", one(`"github:501": {"default_profile": "small", "write_variable": "yes"}`), "repositories[github:501].write_variable", "malformed", "want true or false"},
		{"writeVariableList", one(`"github:501": {"default_profile": "small", "write_variable": [true]}`), "repositories[github:501].write_variable", "malformed", "want true or false"},
		{"writeVariableQuoted", one(`"github:501": {"default_profile": "small", "write_variable": "true"}`), "repositories[github:501].write_variable", "malformed", "want true or false"},
		{"defaultNamesNoProfile", one(`"github:501": {"default_profile": "medium", "write_variable": true}`), "repositories[github:501].default_profile", "default_profile_not_allowed", "names no profile; define it or choose another"},
		{"defaultName", one(`"github:501": {"default_profile": "Big", "write_variable": true}`), "repositories[github:501].default_profile", "pattern", "want a lowercase DNS label"},
		{
			"defaultNotAllowed", served(`"github:501": {"default_profile": "build", "write_variable": true}`, `"small": {}, "build": {"access": ["github:601"]}`),
			"repositories[github:501].default_profile", "default_profile_not_allowed", "names a profile that may not serve this repository",
		},
		{
			"noProfile", served(`"github:501": {"default_profile": "build", "write_variable": true}`, `"build": {"access": ["github:601"]}`),
			"repositories[github:501]", "no_profile_left", "no profile may serve this repository",
		},
		{"accessWord", served(`"github:501": {"default_profile": "small", "write_variable": true}`, `"small": {"access": "some"}`), "profiles[small].access", "union", "want all or a list of repository identities"},
		{"accessNumber", served(`"github:501": {"default_profile": "small", "write_variable": true}`, `"small": {}, "b": {"access": [501]}`), "profiles[b].access[0]", "pattern", "want a repository identity"},
		{"accessMalformed", served(`"github:501": {"default_profile": "small", "write_variable": true}`, `"small": {}, "b": {"access": ["github:01"]}`), "profiles[b].access[0]", "pattern", "want a repository identity"},
		{"accessOtherForge", served(`"github:501": {"default_profile": "small", "write_variable": true}`, `"small": {}, "b": {"access": ["gitlab:1"]}`), "profiles[b].access[0]", "forge_unknown", "names a forge this build does not serve"},
		{"accessRepeated", served(`"github:501": {"default_profile": "small", "write_variable": true}`, `"small": {}, "b": {"access": ["github:501", "github:501"]}`), "profiles[b].access[1]", "duplicate", "repeats an earlier repository"},
		{
			"elevatedAll", served(`"github:501": {"default_profile": "small", "write_variable": true}`, `"small": {}, "d": {"hosts": ["open"], "privileged": true}`),
			"profiles[d].access", "access_all_elevated", "an elevated profile must list the repositories it serves (it sets privileged)",
		},
		{
			"elevatedAllWritten", served(`"github:501": {"default_profile": "small", "write_variable": true}`, `"small": {}, "d": {"hosts": ["open"], "privileged": true, "access": "all"}`),
			"profiles[d].access", "access_all_elevated", "an elevated profile must list",
		},
		{
			"elevatedHost", served(`"github:501": {"default_profile": "small", "write_variable": true}`, `"small": {}, "d": {"hosts": ["open"]}`),
			"profiles[d].access", "access_all_elevated", "the host it lists at hosts[0] is open, so every profile it serves lists the repositories it serves",
		},
		{"decodeUnderAKey", one(`"583231": {"x": 1}`), "repositories", "pattern", repositoryIdentityRule},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			_, err := parseWith(nil, mixed, tc.doc)
			fe := refusal(t, err, tc.path)
			if string(fe.Code) != tc.code || !strings.Contains(fe.Message, tc.msg) {
				t.Errorf("refusal = %+v, want code %q and %q", fe, tc.code, tc.msg)
			}
		})
	}
}

func TestAPublicRepositoryIsNeverServed(t *testing.T) {
	t.Parallel()
	inv := Inventory{id("github:501"): {Account: id("github:1001")}, id("github:601"): {Account: id("github:2001"), Public: true}}
	_, err := parseWith(nil, inv, served(`"github:501": {"default_profile": "small", "write_variable": true}, "github:601": {"default_profile": "small", "write_variable": true}`, `"small": {}`))
	if fe := refusal(t, err, "repositories[github:601]"); fe.Code != "repository_public" {
		t.Errorf("refusal = %+v, want repository_public", fe)
	}
	if got := paths(t, err); !slices.Equal(got, []string{"repositories[github:601]"}) {
		t.Errorf("refused %q, want github:601 alone", got)
	}
	if _, err := parseWith(nil, inv, served(`"github:501": {"default_profile": "small", "write_variable": true}`, `"small": {"access": ["github:501", "github:601"]}`)); err != nil {
		t.Errorf("an access list naming an unserved public repository: %v", err)
	}
}

// R4: a save may not strand a served repository's routing.
func TestASaveNeverStrandsARepository(t *testing.T) {
	t.Parallel()
	prev, err := parseWith(nil, mixed, threeServed(`"github:501", "github:601"`))
	if err != nil {
		t.Fatal(err)
	}
	moved := served(`"github:501": {"default_profile": "small", "write_variable": true}, "github:502": {"default_profile": "small", "write_variable": true}, "github:601": {"default_profile": "small", "write_variable": true}`,
		`"small": {}, "build": {"access": ["github:501"]}`)
	for _, tc := range []struct {
		name, doc, path, code string
	}{
		{"narrowedAccess", threeServed(`"github:501"`), "repositories[github:601].default_profile", "default_profile_retiring"},
		{"deletedProfile", served(`"github:501": {"default_profile": "small", "write_variable": true}, "github:601": {"default_profile": "build", "write_variable": true}`, `"small": {}`), "repositories[github:601].default_profile", "default_profile_retiring"},
		{
			"noProfileLeft", served(`"github:501": {"default_profile": "build", "write_variable": true}, "github:601": {"default_profile": "build", "write_variable": true}`, `"build": {"access": ["github:501"]}`),
			"repositories[github:601]", "no_profile_left",
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			_, err := parseWith(prev, mixed, tc.doc)
			if fe := refusal(t, err, tc.path); string(fe.Code) != tc.code {
				t.Errorf("refusal = %+v, want %s", fe, tc.code)
			}
		})
	}
	t.Run("aNewDefaultIsNotRetiring", func(t *testing.T) {
		t.Parallel()
		d := served(`"github:501": {"default_profile": "build", "write_variable": true}, "github:502": {"default_profile": "small", "write_variable": true}, "github:601": {"default_profile": "build", "write_variable": true}`,
			`"small": {}, "build": {"access": ["github:601"]}`)
		_, err := parseWith(prev, mixed, d)
		if fe := refusal(t, err, "repositories[github:501].default_profile"); fe.Code != "default_profile_not_allowed" {
			t.Errorf("refusal = %+v, want default_profile_not_allowed: the save names build afresh for github:501", fe)
		}
	})
	t.Run("aFirstDocumentRetiresNothing", func(t *testing.T) {
		t.Parallel()
		_, err := parseWith(nil, mixed, threeServed(`"github:501"`))
		if fe := refusal(t, err, "repositories[github:601].default_profile"); fe.Code != "default_profile_not_allowed" {
			t.Errorf("refusal = %+v, want default_profile_not_allowed", fe)
		}
	})
	t.Run("newDefaultInTheSameSave", func(t *testing.T) {
		t.Parallel()
		if _, err := parseWith(prev, mixed, moved); err != nil {
			t.Errorf("narrowing build with github:601's new default named: %v", err)
		}
	})
	t.Run("unservedInTheSameSave", func(t *testing.T) {
		t.Parallel()
		d := served(`"github:501": {"default_profile": "build", "write_variable": true}`, `"build": {"access": ["github:501"]}`)
		if _, err := parseWith(prev, mixed, d); err != nil {
			t.Errorf("leaving github:601 no profile while unserving it: %v", err)
		}
	})
}

func TestTheSaveNamesUnreachableRepositories(t *testing.T) {
	t.Parallel()
	inv := Inventory{id("github:501"): {Account: id("github:1001")}, id("github:601"): {Account: id("github:2001"), Unreachable: true}}
	cfg, err := parseWith(nil, inv, threeServed(`"github:601"`))
	if err != nil {
		t.Fatalf("an import naming repositories no connected account reaches: %v", err)
	}
	var got []string
	for _, n := range cfg.Notices(inv) {
		if n.Code != "repository_unreachable" {
			t.Errorf("notice %+v, want repository_unreachable alone", n)
		}
		got = append(got, n.Path)
	}
	if !slices.Equal(got, []string{"repositories[github:502]", "repositories[github:601]"}) {
		t.Errorf("unreachable notices at %q, want github:502 (not held) and github:601 (unreachable)", got)
	}
}

func TestElevatedAccessSpanningAccountsIsWarned(t *testing.T) {
	t.Parallel()
	const repos = `"github:501": {"default_profile": "small", "write_variable": true}, "github:502": {"default_profile": "small", "write_variable": true}, "github:601": {"default_profile": "small", "write_variable": true}`
	for _, tc := range []struct {
		inv                      Inventory
		name, access, privileged string
		want                     []string
	}{
		{name: "threeAccounts", access: `"github:501", "github:502", "github:601"`, privileged: "true", want: []string{"github:1001", "github:1002", "github:2001"}},
		{name: "oneUserOneOrganisation", access: `"github:502", "github:602"`, privileged: "true", want: []string{"github:1002", "github:2001"}},
		{name: "oneOrganisation", access: `"github:601", "github:602"`, privileged: "true"},
		{name: "oneAccountAndAnUnknownRepository", access: `"github:501", "github:999"`, privileged: "true"},
		{name: "notElevated", access: `"github:501", "github:601"`, privileged: "false"},
		{
			name: "anUnreachableRepositoryOfAnotherAccount", access: `"github:501", "github:601"`, privileged: "true",
			inv: Inventory{id("github:501"): {Account: id("github:1001")}, id("github:601"): {Account: id("github:2001"), Unreachable: true}},
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			cfg, err := parseWith(nil, mixed, served(repos, `"small": {}, "d": {"hosts": ["open"], "privileged": `+tc.privileged+`, "access": [`+tc.access+`]}`))
			if err != nil {
				t.Fatalf("Parse: %v", err)
			}
			inv := mixed
			if tc.inv != nil {
				inv = tc.inv
			}
			var warned []FieldError
			for _, n := range cfg.Notices(inv) {
				if n.Code == "elevated_access_spans_accounts" {
					warned = append(warned, n)
				}
			}
			if tc.want == nil {
				if len(warned) != 0 {
					t.Errorf("warned %+v, want none", warned)
				}
				return
			}
			if len(warned) != 1 || warned[0].Path != "profiles[d].access" {
				t.Fatalf("warned %+v, want one at profiles[d].access", warned)
			}
			if want := fmt.Sprintf("serves repositories of %d accounts", len(tc.want)); !strings.Contains(warned[0].Message, want) {
				t.Errorf("warning %q, want it to say it %s", warned[0].Message, want)
			}
		})
	}
}

// A host's section names no repository: its access is the pool's, and the
// host does not check it.
func TestASectionNamesNoRepository(t *testing.T) {
	t.Parallel()
	self := nasSelf()
	for _, tc := range []struct{ name, section, path string }{
		{"access", `{"hosts": {"nas": {}}, "profiles": {"p": {"access": ["github:501"]}}}`, "profiles[p].access"},
		{"repositories", `{"hosts": {"nas": {}}, "profiles": {"p": {}}, "repositories": {}}`, documentPath},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			_, err := sectionFixture(self, []byte(tc.section))
			if got := paths(t, err); !slices.Contains(got, tc.path) {
				t.Errorf("refused %q, want %s", got, tc.path)
			}
		})
	}
	t.Run("elevatedWithoutAccess", func(t *testing.T) {
		t.Parallel()
		if _, err := sectionFixture(self, []byte(`{"hosts": {"nas": {}}, "profiles": {"p": {"allow_root": true}}}`)); err != nil {
			t.Errorf("an elevated profile in a section: %v", err)
		}
	})
}

// A refused or missing access setting grants nothing: no rule reads it as
// every repository, so an elevated profile whose access does not stand is
// refused at its access alone, never as a profile serving every repository.
func TestARefusedOrMissingAccessGrantsNothing(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name, access string
		want         fieldRefusal
	}{
		{"missing", `null`, fieldRefusal{"profiles[p].access", errcode.FieldRequired, "required", nil}},
		{"refused", `5`, fieldRefusal{"profiles[p].access", errcode.FieldUnion, "want all or a list of repository identities", nil}},
		{"all", `"all"`, fieldRefusal{"profiles[p].access", codeAccessAllElevated, "an elevated profile must list the repositories it serves (it sets allow_root)", nil}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			d := object(`"hosts": {"default": {}}`, jsonProfile(`"allow_root": true, "access": `+tc.access))
			cfg, err := parseFixture([]byte(d), nil, Facts{})
			if cfg != nil {
				t.Errorf("cfg = %+v, want no model from a refused save", cfg)
			}
			wantRefusals(t, err, tc.want)
		})
	}
	t.Run("a section's profile", func(t *testing.T) {
		t.Parallel()
		cfg, err := sectionFixture(nasSelf(), []byte(`{"hosts": {"nas": {}}, "profiles": {"p": {}}}`))
		if err != nil {
			t.Fatal(err)
		}
		if pr := profile(t, cfg, "p"); pr.AccessAll || pr.Includes(id("github:501")) {
			t.Errorf("a section's profile includes github:501 (all %v), want it to serve none: its access is the pool's", pr.AccessAll)
		}
	})
}
