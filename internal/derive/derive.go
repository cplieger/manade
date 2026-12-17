// Package derive computes what a settings document calls for from the
// product state: the bindings that serve each account's repositories and
// each repository's routing variable (design §5.7, §9.5).
//
// Run is pure, and reads no previous document: everything a drain needs to
// know of the past is on the product rows (the binding rows and the routes
// manade wrote, with their read-back), so the derive of an account registry
// transaction, which reads the committed document alone, answers what the
// save's own derive would have over the same product state.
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

	"github.com/cplieger/bolttable/v2"
	"github.com/cplieger/manade/internal/config"
	"github.com/cplieger/manade/internal/forge"
	"github.com/cplieger/manade/internal/store"
)

// Input is the product state a derive reads beside the stored bindings.
type Input struct {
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
}

// State is the product state a derive reads.
type State struct {
	Input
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
	// manade wrote it; none for a repository whose write_variable is off.
	Routes map[forge.ID]string
	// Bindings are the active and draining rows after the derive and each
	// row it cut, ordered by ID. A row cut or deleted before it is left as it
	// was and is not among them.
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
	d := deriver{doc: doc, st: st, taken: map[string]bool{}}
	for i := range st.Bindings {
		d.taken[st.Bindings[i].ID] = true
	}
	want := d.desired()
	rows := liveRows(st.Bindings)
	claimed := map[key]bool{}
	for i := range rows {
		b := &rows[i]
		k := keyOf(b)
		if members, ok := want[k]; ok && !claimed[k] && b.DrainClass != store.DrainPermission {
			claimed[k] = true
			if successor, replaced := d.keep(b, &k, members, rows); replaced {
				rows = append(rows, successor)
			}
		} else {
			d.drop(b)
		}
	}
	for _, k := range slices.SortedFunc(maps.Keys(want), func(a, b key) int { return cmp.Compare(a.String(), b.String()) }) {
		if !claimed[k] {
			rows = append(rows, d.create(&k, want[k], rows))
		}
	}
	d.replacements(rows, want)
	d.settle(rows)
	slices.SortFunc(rows, func(a, b store.Binding) int { return cmp.Compare(a.ID, b.ID) })
	return Result{Routes: d.routes(), Bindings: rows}
}

// Commit runs the derive of doc over in and the bindings tx holds, and
// writes its rows with meta.derived at revision and the next sequence, in
// tx: the transaction that changed one of its inputs (design §5.7 "Derive").
// An error leaves tx to fail, so nothing of the derive commits.
func Commit(tx *bolttable.Tx, doc *config.Config, revision uint64, in *Input) (Result, error) {
	cur, rows, err := store.ReadDerive(tx.Read())
	if err != nil {
		return Result{}, err
	}
	st := State{Input: *in, Bindings: rows, Derived: store.Derived{Revision: revision, Sequence: cur.Sequence + 1}}
	res := Run(doc, &st)
	if err := store.WriteDerive(tx, st.Derived, res.Bindings); err != nil {
		return Result{}, err
	}
	return res, nil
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
	doc   *config.Config
	st    *State
	taken map[string]bool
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

// goneFrom reports a repository account no longer reaches: gone, or held
// by another account, which a move to another owner reads as (D36).
func (d *deriver) goneFrom(repo, account forge.ID) bool {
	return d.gone(repo) || d.st.Inventory[repo].Account != account
}

func (d *deriver) definition(profile string) json.RawMessage {
	pr, _ := d.doc.Profile(profile)
	return pr.Definition
}

func (d *deriver) privilege(profile string) json.RawMessage {
	pv := d.doc.Privilege(profile)
	b, err := json.Marshal(&pv)
	if err != nil {
		panic("derive: a privilege does not encode: " + err.Error())
	}
	return b
}

// keep makes b, whose key the document calls for, active on members. A
// group binding whose save drops a member or changes its privilege is not
// edited: it is frozen as a permission predecessor beside a successor once
// it has served, and superseded before then; either way keep answers the
// successor (§9.5 "A permission change replaces the group").
func (d *deriver) keep(b *store.Binding, k *key, members []forge.ID, rows []store.Binding) (store.Binding, bool) {
	if b.State != store.StateActive {
		b.State, b.DrainClass, b.Since = store.StateActive, "", d.st.At
		for i := range b.Members {
			b.Members[i].DrainStart = time.Time{}
		}
	}
	if b.Strategy == store.StrategyGroup && d.replaces(b, members) {
		if b.GitHub.Ownership == store.OwnershipProven {
			d.freeze(b, members)
		} else {
			b.State, b.Cause, b.Since = store.StateCut, causeSuperseded, d.st.At
		}
		return d.create(k, members, rows), true
	}
	b.Revision = d.st.Derived.Revision
	b.Snapshot, b.Privilege = d.definition(b.Profile), d.privilege(b.Profile)
	if b.Strategy == store.StrategyGroup {
		b.Members = d.groupMembers(b, members)
	}
	return store.Binding{}, false
}

// causeSuperseded cuts a group binding that a save replaced before it ever
// served, so its intent and proof are resolved and nothing drains.
const causeSuperseded = "superseded"

// causePublic cuts a repository binding whose repository turned public,
// so no runner of the pool takes a public repository's job (§9.8).
const causePublic = "repository_public"

// replaces reports whether keeping group binding b on members would drop a
// member its account still reaches or change its privilege over its
// snapshot.
func (d *deriver) replaces(b *store.Binding, members []forge.ID) bool {
	for i := range b.Members {
		if r := b.Members[i].Repository; !slices.Contains(members, r) && !d.goneFrom(r, b.Account) {
			return true
		}
	}
	var was config.Privilege
	if json.Unmarshal(b.Privilege, &was) != nil {
		return true
	}
	now := d.doc.Privilege(b.Profile)
	return was.Changes(&now)
}

// freeze drains b as a permission predecessor: its members, snapshot and
// revision kept, each member it lists that members does not leaving by
// settings, and a gone one written out.
func (d *deriver) freeze(b *store.Binding, members []forge.ID) {
	b.State, b.DrainClass, b.Since = store.StateDraining, store.DrainPermission, d.st.At
	b.Members = slices.DeleteFunc(b.Members, func(m store.Member) bool { return d.goneFrom(m.Repository, b.Account) })
	for i := range b.Members {
		m := &b.Members[i]
		if m.Leaving == "" && !slices.Contains(members, m.Repository) {
			m.Leaving, m.LeavingSince = store.DrainSettings, d.settingsStart(m.Repository, b.Profile)
		}
	}
}

// groupMembers answers a group binding's members: those it has, less each
// whose repository is gone, which is written out at once, and those
// members adds.
func (d *deriver) groupMembers(b *store.Binding, members []forge.ID) []store.Member {
	out := slices.DeleteFunc(b.Members, func(m store.Member) bool { return d.goneFrom(m.Repository, b.Account) })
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
// its account reads public is cut at once (§9.8); one whose repository is
// otherwise gone, or a group binding left with no member, keeps its state
// for the realiser's cut (§9.6); any other active binding drains.
func (d *deriver) drop(b *store.Binding) {
	if b.Strategy == store.StrategyGroup {
		b.Members = slices.DeleteFunc(b.Members, func(m store.Member) bool { return d.goneFrom(m.Repository, b.Account) })
		if len(b.Members) == 0 {
			return
		}
	}
	if b.Strategy == store.StrategyRepository {
		if f, ok := d.st.Inventory[b.Members[0].Repository]; ok && f.Public && f.Account == b.Account {
			b.State, b.Cause, b.Since = store.StateCut, causePublic, d.st.At
			return
		}
	}
	if b.State != store.StateActive || b.Strategy == store.StrategyRepository && d.goneFrom(b.Members[0].Repository, b.Account) {
		return
	}
	class := d.classOf(b)
	b.State, b.DrainClass, b.Since, b.Revision = store.StateDraining, class, d.st.At, d.st.Derived.Revision
	for i := range b.Members {
		m := &b.Members[i]
		switch {
		case m.Leaving != "":
		case class == store.DrainSettings:
			m.DrainStart = d.settingsStart(m.Repository, b.Profile)
		}
	}
}

// classOf answers what drains b (§9.5's class table): its account's
// strategy changed, or the operator's save.
func (d *deriver) classOf(b *store.Binding) store.DrainClass {
	if s := d.st.Accounts[b.Account]; s != "" && s != b.Strategy {
		return store.DrainRealisation
	}
	return store.DrainSettings
}

// settingsStart answers a settings drain's start for repo leaving profile:
// none yet where manade's variable routes repo to profile, since the
// realiser records it once it has changed that route; the derive's time
// otherwise, and always where repo's write_variable is off, since manade
// then changes no route (§9.5's settings times 1 and 2).
func (d *deriver) settingsStart(repo forge.ID, profile string) time.Time {
	if d.userOwned(repo) {
		return d.st.At
	}
	if r, ok := d.st.Routes[repo]; ok && r.Written == profile && r.Read == r.Written {
		return time.Time{}
	}
	return d.st.At
}

// userOwned reports a served repository whose write_variable is off: its
// routing variable is the user's, which manade never reads, writes or
// deletes (§9.7).
func (d *deriver) userOwned(repo forge.ID) bool {
	r, ok := d.doc.Repository(repo)
	return ok && !r.WriteVariable
}

// settle records each settings start an earlier derive left to the
// realiser where the repository's write_variable has since gone off: no
// route change of manade's will come to record it, so it starts at this
// derive's time (§9.5's settings time 2). A start already recorded is kept.
func (d *deriver) settle(rows []store.Binding) {
	for i := range rows {
		b := &rows[i]
		if b.State != store.StateActive && b.State != store.StateDraining {
			continue
		}
		for j := range b.Members {
			m := &b.Members[j]
			if !d.userOwned(m.Repository) {
				continue
			}
			switch {
			case m.Leaving == store.DrainSettings && m.LeavingSince.IsZero():
				m.LeavingSince = d.st.At
			case m.Leaving == "" && b.State == store.StateDraining && b.DrainClass == store.DrainSettings && m.DrainStart.IsZero():
				m.DrainStart = d.st.At
			}
		}
	}
}

// create binds k anew on members. Where k has permission predecessors, its
// name holder is the one that took the final name.
func (d *deriver) create(k *key, members []forge.ID, rows []store.Binding) store.Binding {
	b := store.Binding{
		ID: newID(k, d.st.Derived.Sequence, d.taken), Forge: k.account.Forge, Account: k.account,
		Profile: k.profile, Strategy: k.strategy, State: store.StateActive, Since: d.st.At,
		Revision: d.st.Derived.Revision, Snapshot: d.definition(k.profile), Privilege: d.privilege(k.profile),
		Members: make([]store.Member, 0, len(members)),
	}
	for _, r := range members {
		b.Members = append(b.Members, store.Member{Repository: r})
	}
	for _, p := range predecessors(rows, k) {
		if b.NameHolder == "" || p.NameHolder == "" {
			b.NameHolder = cmp.Or(p.NameHolder, p.ID)
		}
	}
	return b
}

// predecessors answers the draining permission rows of k, ordered by ID.
func predecessors(rows []store.Binding, k *key) []*store.Binding {
	var out []*store.Binding
	for i := range rows {
		if rows[i].State == store.StateDraining && rows[i].DrainClass == store.DrainPermission && keyOf(&rows[i]) == *k {
			out = append(out, &rows[i])
		}
	}
	slices.SortFunc(out, func(a, b *store.Binding) int { return cmp.Compare(a.ID, b.ID) })
	return out
}

// replacements names each permission predecessor's current replacement,
// its key's active row, and gives each of its staying members that want
// no longer calls for under its key the settings row: a member a later save
// dropped, and every member of a key left with no active row (§9.5 "a
// second save"). A start already recorded is kept.
func (d *deriver) replacements(rows []store.Binding, want map[key][]forge.ID) {
	active := map[key]string{}
	for i := range rows {
		if rows[i].State == store.StateActive {
			active[keyOf(&rows[i])] = rows[i].ID
		}
	}
	for i := range rows {
		p := &rows[i]
		if p.State != store.StateDraining || p.DrainClass != store.DrainPermission {
			continue
		}
		k := keyOf(p)
		p.ReplacedBy = active[k]
		for j := range p.Members {
			m := &p.Members[j]
			if m.Leaving == "" && (p.ReplacedBy == "" || !slices.Contains(want[k], m.Repository)) {
				m.Leaving, m.LeavingSince = store.DrainSettings, d.settingsStart(m.Repository, p.Profile)
			}
		}
	}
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
// repository manade wrote a variable for. A served repository whose
// write_variable is off has no route at all, since manade never reads,
// writes or deletes its variable (§9.7).
func (d *deriver) routes() map[forge.ID]string {
	out := make(map[forge.ID]string, len(d.st.Routes)+len(d.doc.Repositories))
	for repo := range d.st.Routes {
		out[repo] = ""
	}
	for _, r := range d.doc.Repositories {
		switch f := d.st.Inventory[r.ID]; {
		case !r.WriteVariable:
			delete(out, r.ID)
		case f.Blocked || f.Public:
			out[r.ID] = ""
		default:
			out[r.ID] = r.DefaultProfile
		}
	}
	return out
}
