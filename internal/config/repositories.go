package config

import (
	"errors"
	"fmt"
	"maps"
	"slices"
	"strconv"
	"strings"

	"github.com/cplieger/go/errcode"
	"github.com/cplieger/manade/internal/forge"
)

// The codes of the repository rules, as the API answers them.
const (
	codeForgeUnknown          errcode.Code = "forge_unknown"
	codeDefaultNotAllowed     errcode.Code = "default_profile_not_allowed"
	codeDefaultRetiring       errcode.Code = "default_profile_retiring"
	codeNoProfileLeft         errcode.Code = "no_profile_left"
	codeRepositoryPublic      errcode.Code = "repository_public"
	codeAccessAllElevated     errcode.Code = "access_all_elevated"
	codeRepositoryUnreachable errcode.Code = "repository_unreachable"
	codeElevatedSpansAccounts errcode.Code = "elevated_access_spans_accounts"
)

const repositoryIdentityRule = "want a repository identity such as github:583231"

type docRepository struct {
	DefaultProfile string  `json:"default_profile"`
	WriteVariable  boolean `json:"write_variable"`
}

// Repository is one served repository: an entry in the settings'
// repositories section.
type Repository struct {
	ID forge.ID
	// DefaultProfile is the value of the repository's routing variable.
	DefaultProfile string
	// WriteVariable reports whether manade writes the routing variable;
	// off, the variable is the user's alone, never read, written or
	// deleted (design §9.7, D37).
	WriteVariable bool
}

// Inventory is what the accounts' passes read of each repository, by
// identity. A repository it does not hold is unreachable.
type Inventory map[forge.ID]RepositoryFacts

// RepositoryFacts is one inventory row's facts.
type RepositoryFacts struct {
	// Account is the owner account's identity.
	Account     forge.ID
	Public      bool
	Unreachable bool
	// Blocked is a repository its organisation's self-hosted runner policy
	// gives no runner job, where the account's strategy makes the policy
	// apply.
	Blocked bool
}

// Includes reports whether the profile may serve the repository id.
func (p *Profile) Includes(id forge.ID) bool {
	return p.Access == nil || slices.Contains(p.Access, id)
}

// repositoryPath is the field path of the repositories entry keyed key, the
// identity an element as in "repositories[github:583231]"; a key that is not
// an identity is not repeated, so the path names the table alone.
func repositoryPath(key string) string {
	if id, err := forge.ParseID(key); err == nil {
		return repositoriesTable + "[" + id.String() + "]"
	}
	return repositoriesTable
}

// identity parses one repository identity at path.
func identity(p *problems, path, raw string) (forge.ID, bool) {
	id, err := forge.ParseID(raw)
	switch {
	case errors.Is(err, forge.ErrUnknown):
		p.refuse(path, codeForgeUnknown, "names a forge this build does not serve")
	case err != nil:
		p.add(path, mismatch(repositoryIdentityRule))
	}
	return id, err == nil
}

func (d *document) repositories(p *problems) []Repository {
	out := make([]Repository, 0, len(d.Repositories))
	for _, key := range slices.Sorted(maps.Keys(d.Repositories)) {
		path := repositoryPath(key)
		id, ok := identity(p, path, key)
		dr := d.Repositories[key]
		switch {
		case dr.DefaultProfile == "":
			p.refuse(path+".default_profile", errcode.FieldRequired, "required: the profile this repository's jobs run on")
		case !profileNameRe.MatchString(dr.DefaultProfile):
			p.add(path+".default_profile", mismatch(profileNameRule))
		}
		write := need(p, path+".write_variable", dr.WriteVariable, parseBool)
		if ok {
			out = append(out, Repository{ID: id, DefaultProfile: dr.DefaultProfile, WriteVariable: write})
		}
	}
	return out
}

// access parses a profile's access: all, or a list of repository
// identities, none twice.
func access(p *problems, path string, raw any) []forge.ID {
	switch v := raw.(type) {
	case nil:
		return nil
	case string:
		if v == "all" {
			return nil
		}
	case []any:
		out, seen := []forge.ID{}, make(map[forge.ID]bool, len(v))
		for i, item := range v {
			at := path + "[" + strconv.Itoa(i) + "]"
			s, isString := item.(string)
			if !isString {
				p.refuse(at, errcode.FieldPattern, "%s", repositoryIdentityRule)
				continue
			}
			id, ok := identity(p, at, s)
			switch {
			case !ok:
			case seen[id]:
				p.refuse(at, errcode.FieldDuplicate, "repeats an earlier repository")
			default:
				out, seen[id] = append(out, id), true
			}
		}
		return out
	}
	p.refuse(path, errcode.FieldUnion, "want all or a list of repository identities")
	return nil
}

// checkAccess refuses an elevated profile, or one an elevated host serves,
// that may serve every repository: a job there reaches every job on its
// hosts, so the operator names whose jobs those are.
func (c *Config) checkAccess(p *problems) {
	for i := range c.Profiles {
		pr := &c.Profiles[i]
		if pr.Access != nil {
			continue
		}
		at := profilePath(pr.Name) + ".access"
		if g := pr.Grants(); len(g) > 0 {
			p.refuse(at, codeAccessAllElevated, "an elevated profile must list the repositories it serves (it sets %s)", strings.Join(g, ", "))
			continue
		}
		for _, name := range pr.Hosts {
			if h, ok := c.Host(name); ok && h.elevated() != "" {
				p.refuse(at, codeAccessAllElevated, "required: %s %s, so every profile it serves lists the repositories it serves", HostPath(name), h.elevated())
			}
		}
	}
}

// checkServed runs the repository rules over every served repository: the
// pool serves no public repository, and a save never leaves a served
// repository's routing variable naming a profile that may not serve it.
// prev, the model the save replaces, tells a default the save retires from
// one it names afresh.
func (c *Config) checkServed(prev *Config, inv Inventory, p *problems) {
	for _, r := range c.Repositories {
		at := repositoryPath(r.ID.String())
		if f, ok := inv[r.ID]; ok && f.Public && !f.Unreachable {
			p.refuse(at, codeRepositoryPublic, "the inventory reads this repository as public, and the pool serves private repositories only; take its entry out")
		}
		if !slices.ContainsFunc(c.Profiles, func(pr Profile) bool { return pr.Includes(r.ID) }) {
			p.refuse(at, codeNoProfileLeft, "no profile may serve this repository: give a profile access to it, or take its entry out in the same save")
			continue
		}
		pr, ok := c.Profile(r.DefaultProfile)
		switch {
		case r.DefaultProfile == "" || ok && pr.Includes(r.ID):
		case prev.retires(r):
			p.refuse(at+".default_profile", codeDefaultRetiring, "its default profile can no longer serve it; name its new default profile in the same save")
		case !ok:
			p.refuse(at+".default_profile", errcode.FieldEnum, "names no profile; define it or choose another")
		default:
			p.refuse(at+".default_profile", codeDefaultNotAllowed, "names a profile that may not serve this repository; choose another default profile, or add the repository to that profile's access")
		}
	}
}

// retires reports whether c, the model a save replaces, served r with the
// same default profile and let that profile serve it.
func (c *Config) retires(r Repository) bool {
	if c == nil {
		return false
	}
	i := slices.IndexFunc(c.Repositories, func(o Repository) bool { return o.ID == r.ID })
	if i < 0 || c.Repositories[i].DefaultProfile != r.DefaultProfile {
		return false
	}
	pr, ok := c.Profile(r.DefaultProfile)
	return ok && pr.Includes(r.ID)
}

// Notices answers what a save of c tells the person beside its outcome,
// each at its field path and never a refusal: each served repository inv
// does not reach, and each elevated profile whose access names repositories
// of more than one account.
func (c *Config) Notices(inv Inventory) []FieldError {
	var out []FieldError
	for _, r := range c.Repositories {
		if f, ok := inv[r.ID]; !ok || f.Unreachable {
			out = append(out, FieldError{Path: repositoryPath(r.ID.String()), Code: codeRepositoryUnreachable, Message: "no connected account reaches this repository: it is served once an account that holds it is added"})
		}
	}
	for i := range c.Profiles {
		pr := &c.Profiles[i]
		g := pr.Grants()
		if len(g) == 0 {
			continue
		}
		var accounts []string
		for _, id := range pr.Access {
			if f, ok := inv[id]; ok && !f.Unreachable && !slices.Contains(accounts, f.Account.String()) {
				accounts = append(accounts, f.Account.String())
			}
		}
		if len(accounts) > 1 {
			slices.Sort(accounts)
			out = append(out, FieldError{
				Path: profilePath(pr.Name) + ".access", Code: codeElevatedSpansAccounts,
				Message: fmt.Sprintf("is elevated (it sets %s) and serves repositories of %d accounts: a job on its hosts can reach the other accounts' jobs there",
					strings.Join(g, ", "), len(accounts)),
			})
		}
	}
	return out
}
