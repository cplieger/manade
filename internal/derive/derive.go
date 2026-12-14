// Package derive computes what a settings document calls for from the
// product state: the bindings that serve each account's repositories and
// each repository's routing variable (design §5.7, §9.5).
//
// Run is pure, and reads no previous document: everything a drain needs to
// know of the past is on the binding rows, so a derive after an archive
// import or at start answers what the save's own derive would have.
package derive

import (
	"cmp"
	"crypto/sha256"
	"encoding/base32"
	"encoding/json"
	"fmt"
	"maps"
	"slices"
	"time"

	"github.com/cplieger/manade/internal/config"
	"github.com/cplieger/manade/internal/forge"
	"github.com/cplieger/manade/internal/store"
)

// State is the product state a derive reads.
type State struct {
	// At is the derive's time: the start it records where a drain's class
	// has the derive record it.
	At time.Time
	// Accounts holds each connected account's strategy, empty for one no
	// plan read has given a strategy yet.
	Accounts map[forge.ID]store.Strategy
	// Inventory holds the repositories the accounts' passes read.
	Inventory config.Inventory
	// Routes holds each routing variable manade wrote, by repository.
	Routes map[forge.ID]Route
	// Bindings are the stored binding rows.
	Bindings []store.Binding
	// Derived is what the derive commits.
	Derived store.Derived
}

// Route is one routing variable manade wrote: the value it wrote and the
// value its last read back found.
type Route struct {
	Written, Read string
}

// Result is what a derive commits.
type Result struct {
	// Routes holds the value each repository's variable is to hold: a served
	// repository's default profile, or "" for a variable deleted where
	// manade wrote it.
	Routes map[forge.ID]string
	// Bindings are the active and draining rows after the derive, ordered by
	// ID. A cut or deleted row is left as it was and is not among them.
	Bindings []store.Binding
}

// key is what a binding serves: under the repository strategy one
// repository, under the group strategy every member of its account.
type key struct {
	strategy   store.Strategy
	account    forge.ID
	repository forge.ID
	profile    string
}

func keyOf(b *store.Binding) key {
	k := key{strategy: b.Strategy, account: b.Account, profile: b.Profile}
	if b.Strategy == store.StrategyRepository && len(b.Members) == 1 {
		k.repository = b.Members[0].Repository
	}
	return k
}

func (k key) String() string {
	return fmt.Sprintf("%s|%s|%s|%s", k.strategy, k.account, k.repository, k.profile)
}

// Run answers the bindings and routes doc calls for over st.
func Run(doc *config.Config, st *State) Result {
	d := deriver{doc: doc, st: st}
	want := d.desired()
	rows := liveRows(st.Bindings)
	claimed := map[key]bool{}
	for i := range rows {
		b := &rows[i]
		k := keyOf(b)
		if members, ok := want[k]; ok && !claimed[k] {
			claimed[k] = true
			d.keep(b, members)
		} else {
			d.drop(b)
		}
	}
	taken := map[string]bool{}
	for i := range st.Bindings {
		taken[st.Bindings[i].ID] = true
	}
	for _, k := range slices.SortedFunc(maps.Keys(want), func(a, b key) int { return cmp.Compare(a.String(), b.String()) }) {
		if !claimed[k] {
			rows = append(rows, d.create(&k, want[k], taken))
		}
	}
	slices.SortFunc(rows, func(a, b store.Binding) int { return cmp.Compare(a.ID, b.ID) })
	return Result{Routes: d.routes(), Bindings: rows}
}

// liveRows copies the active and draining rows, active first, so a key
// desired again reclaims its active row before a draining one.
func liveRows(stored []store.Binding) []store.Binding {
	var out []store.Binding
	for _, s := range []store.BindingState{store.StateActive, store.StateDraining} {
		for i := range stored {
			if stored[i].State == s {
				b := stored[i]
				b.Members = slices.Clone(b.Members)
				out = append(out, b)
			}
		}
	}
	return out
}

type deriver struct {
	doc *config.Config
	st  *State
}

// desired answers each key the served repositories call for with its
// members, sorted. A repository no account reaches, a public one, and one
// whose account has no strategy call for none.
func (d *deriver) desired() map[key][]forge.ID {
	want := map[key][]forge.ID{}
	for _, r := range d.doc.Repositories {
		if d.gone(r.ID) {
			continue
		}
		account := d.st.Inventory[r.ID].Account
		s := d.st.Accounts[account]
		if s == "" {
			continue
		}
		for i := range d.doc.Profiles {
			pr := &d.doc.Profiles[i]
			if !pr.Includes(r.ID) {
				continue
			}
			k := key{strategy: s, account: account, profile: pr.Name}
			if s == store.StrategyRepository {
				k.repository = r.ID
			}
			want[k] = append(want[k], r.ID)
		}
	}
	return want
}

// gone reports a repository no binding may serve: one no account reaches,
// or one turned public.
func (d *deriver) gone(repo forge.ID) bool {
	f, ok := d.st.Inventory[repo]
	return !ok || f.Unreachable || f.Public || f.Account.IsZero()
}

// moved reports a repository another account now holds.
func (d *deriver) moved(repo, from forge.ID) bool {
	return !d.gone(repo) && d.st.Inventory[repo].Account != from
}

func (d *deriver) definition(profile string) json.RawMessage {
	pr, _ := d.doc.Profile(profile)
	return pr.Definition
}

// keep makes b, whose key the document calls for, active on members.
func (d *deriver) keep(b *store.Binding, members []forge.ID) {
	if b.State != store.StateActive {
		b.State, b.DrainClass, b.Since = store.StateActive, "", d.st.At
		for i := range b.Members {
			b.Members[i].DrainStart = time.Time{}
		}
	}
	b.Revision = d.st.Derived.Revision
	b.Snapshot = d.definition(b.Profile)
	if b.Strategy == store.StrategyGroup {
		b.Members = d.groupMembers(b, members)
	}
}

// groupMembers answers a group binding's members: those called for, each
// leaving one called for again staying, and each other one leaving, unless
// its repository is gone, which writes it out at once.
func (d *deriver) groupMembers(b *store.Binding, members []forge.ID) []store.Member {
	out := make([]store.Member, 0, len(members))
	for i := range b.Members {
		m := b.Members[i]
		switch {
		case slices.Contains(members, m.Repository):
			m.Leaving, m.LeavingSince = "", time.Time{}
		case d.gone(m.Repository):
			continue
		case m.Leaving != "":
		case d.moved(m.Repository, b.Account):
			m.Leaving, m.LeavingSince = store.DrainOwner, d.st.At
		default:
			m.Leaving, m.LeavingSince = store.DrainSettings, d.settingsStart(m.Repository, b.Profile)
		}
		out = append(out, m)
	}
	for _, r := range members {
		if !slices.ContainsFunc(out, func(m store.Member) bool { return m.Repository == r }) {
			out = append(out, store.Member{Repository: r})
		}
	}
	slices.SortFunc(out, func(a, b store.Member) int { return cmp.Compare(a.Repository.String(), b.Repository.String()) })
	return out
}

// drop handles b, whose key the document no longer calls for. A gone
// group member is written out of it; a repository binding whose repository
// is gone, or a group binding left with no member, keeps its state for the
// realiser's cut; any other active binding drains.
func (d *deriver) drop(b *store.Binding) {
	if b.Strategy == store.StrategyGroup {
		b.Members = slices.DeleteFunc(b.Members, func(m store.Member) bool { return d.gone(m.Repository) })
		if len(b.Members) == 0 {
			return
		}
	}
	if b.State != store.StateActive || b.Strategy == store.StrategyRepository && d.gone(b.Members[0].Repository) {
		return
	}
	class := d.classOf(b)
	b.State, b.DrainClass, b.Since, b.Revision = store.StateDraining, class, d.st.At, d.st.Derived.Revision
	for i := range b.Members {
		m := &b.Members[i]
		switch {
		case m.Leaving != "":
		case class == store.DrainOwner:
			m.DrainStart = d.st.At
		case class == store.DrainSettings:
			m.DrainStart = d.settingsStart(m.Repository, b.Profile)
		}
	}
}

// classOf answers what drains b (§9.5's class table): its repositories
// transferred, its account's strategy changed, or the operator's save.
func (d *deriver) classOf(b *store.Binding) store.DrainClass {
	if !slices.ContainsFunc(b.Members, func(m store.Member) bool { return !d.moved(m.Repository, b.Account) }) {
		return store.DrainOwner
	}
	if s := d.st.Accounts[b.Account]; s != "" && s != b.Strategy {
		return store.DrainRealisation
	}
	return store.DrainSettings
}

// settingsStart answers a settings drain's start for repo leaving profile:
// none yet where manade's variable routes repo to profile, since the
// realiser records it once it has changed that route; the derive's time
// otherwise.
func (d *deriver) settingsStart(repo forge.ID, profile string) time.Time {
	if r, ok := d.st.Routes[repo]; ok && r.Written == profile && r.Read == r.Written {
		return time.Time{}
	}
	return d.st.At
}

func (d *deriver) create(k *key, members []forge.ID, taken map[string]bool) store.Binding {
	b := store.Binding{
		ID: newID(k, d.st.Derived.Sequence, taken), Forge: k.account.Forge, Account: k.account,
		Profile: k.profile, Strategy: k.strategy, State: store.StateActive, Since: d.st.At,
		Revision: d.st.Derived.Revision, Snapshot: d.definition(k.profile),
		Members: make([]store.Member, 0, len(members)),
	}
	for _, r := range members {
		b.Members = append(b.Members, store.Member{Repository: r})
	}
	return b
}

var idEncoding = base32.NewEncoding("abcdefghijklmnopqrstuvwxyz234567").WithPadding(base32.NoPadding)

// newID answers a binding ID no row holds, from the key and the derive's
// sequence, so a key bound again after its binding was cut gets an ID of
// its own and a rerun of one derive answers the same IDs.
func newID(k *key, seq uint64, taken map[string]bool) string {
	for n := 0; ; n++ {
		sum := sha256.Sum256(fmt.Appendf(nil, "%s|%d|%d", k, seq, n))
		id := idEncoding.EncodeToString(sum[:10])
		if !taken[id] {
			taken[id] = true
			return id
		}
	}
}

// routes answers each served repository's default profile, "" for one
// the runner policy blocks or one turned public, and "" for each other
// repository manade wrote a variable for.
func (d *deriver) routes() map[forge.ID]string {
	out := make(map[forge.ID]string, len(d.st.Routes)+len(d.doc.Repositories))
	for repo := range d.st.Routes {
		out[repo] = ""
	}
	for _, r := range d.doc.Repositories {
		if f := d.st.Inventory[r.ID]; f.Blocked || f.Public {
			out[r.ID] = ""
		} else {
			out[r.ID] = r.DefaultProfile
		}
	}
	return out
}
