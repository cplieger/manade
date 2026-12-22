// Package derive computes what a settings document calls for from the
// product state: the bindings that serve each account's repositories and
// each repository's routing variable (design §5.7, §9.5).
//
// Run is pure, and reads no previous document: everything a drain needs to
// know of the past is on the product rows (the binding rows and the
// read-back of each routing variable manade owns), so the derive of an
// account registry transaction, which reads the committed document alone,
// answers what the save's own derive would have over the same product state.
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
	// Inventory holds each repository's resolved row: its owner and state
	// as the accounts' applied reads resolve them. It chooses only the
	// account under which a repository's new bindings are desired.
	Inventory config.Inventory
	// Reach holds, by account, the rows that account's own applied reads
	// gave: a binding's member is reached only through its own account's
	// (D36).
	Reach map[forge.ID]config.Inventory
	// Routes holds, by repository, the value the last read-back found of
	// each routing variable manade owns ("" for none): one it wrote while the
	// repository's write_variable is on, or one it still deletes.
	Routes map[forge.ID]string
}

// State is the product state a derive reads.
type State struct {
	Input
	// Bindings are the stored binding rows.
	Bindings []store.Binding
	// Derived is what the derive commits.
	Derived store.Derived
}

// Result is what a derive commits.
type Result struct {
	// Routes names each repository whose routing variable is manade's after
	// the derive, with the value it is to hold: a served repository's
	// default profile, or "" for a variable manade deletes. A repository of
	// Input.Routes it does not name, one whose write_variable is off, is the
	// user's from this derive: its transaction drops that route record, so
	// no later derive deletes the user's variable (§9.7).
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
	finish(rows)
	claimed := map[key]bool{}
	for i := range rows {
		b := &rows[i]
		k := keyOf(b)
		if members, ok := want[k]; ok && !claimed[k] && !neverRestored(b) {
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
	replacements(rows)
	d.departures(rows, want)
	routes := d.routes()
	d.starts(rows, routes)
	slices.SortFunc(rows, func(a, b store.Binding) int { return cmp.Compare(a.ID, b.ID) })
	return Result{Routes: routes, Bindings: rows}
}

// Commit runs the derive of doc over in and the bindings tx holds, and
// writes its rows with meta.derived at revision and the next sequence, in
// tx: the transaction that changed one of its inputs (design §5.7 "Derive").
// The caller keeps in tx the route record of only the repositories the
// result's Routes names. An error leaves tx to fail, so nothing of the
// derive commits.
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
// members, sorted. A served repository is desired under its resolved owner,
// when that account has a strategy and reaches it by its own reads, and
// under the key of each binding of another account that holds it and still
// reaches it by that account's own reads, when that binding is active or
// its key is desired anyway (lead 6800 (c)): a move, or a read applied out
// of order, takes it off that binding only at that account's own read,
// never as a permission change, and restores no draining binding alone.
func (d *deriver) desired() map[key][]forge.ID {
	want, served := d.owned()
	d.hold(want, served)
	for k, members := range want {
		slices.SortFunc(members, func(a, b forge.ID) int { return cmp.Compare(a.String(), b.String()) })
		want[k] = slices.Compact(members)
	}
	return want
}

// owned answers each key the served repositories call for under their
// resolved owner, and the served repositories.
func (d *deriver) owned() (want map[key][]forge.ID, served map[forge.ID]bool) {
	want = map[key][]forge.ID{}
	served = make(map[forge.ID]bool, len(d.doc.Repositories))
	for _, r := range d.doc.Repositories {
		served[r.ID] = true
		account := d.st.Inventory[r.ID].Account
		s := d.st.Accounts[account]
		if s == "" || d.goneFrom(r.ID, account) {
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
	return want, served
}

// hold adds to want, under its binding's key, each served member that a
// binding holds for an account other than its repository's resolved owner
// and still reaches by that account's own reads, when the binding is active
// or want holds its key already.
func (d *deriver) hold(want map[key][]forge.ID, served map[forge.ID]bool) {
	owned := make(map[key]bool, len(want))
	for k := range want {
		owned[k] = true
	}
	for i := range d.st.Bindings {
		b := &d.st.Bindings[i]
		pr, ok := d.doc.Profile(b.Profile)
		live := b.State == store.StateActive || b.State == store.StateDraining && owned[keyOf(b)]
		if !live || d.st.Accounts[b.Account] != b.Strategy || !ok {
			continue
		}
		for j := range b.Members {
			r := b.Members[j].Repository
			if served[r] && pr.Includes(r) && d.st.Inventory[r].Account != b.Account && !d.goneFrom(r, b.Account) {
				want[keyOf(b)] = append(want[keyOf(b)], r)
			}
		}
	}
}

// goneFrom reports a repository account does not reach by its own applied
// reads: one they hold no row of, or read unreachable, public or another
// owner's (D36).
func (d *deriver) goneFrom(repo, account forge.ID) bool {
	f, ok := d.st.Reach[account][repo]
	return !ok || f.Unreachable || f.Public || f.Account != account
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

// keep makes b, whose key the document calls for, active on members; a
// draining b is restored whole, its departures cleared. A group binding
// whose save drops a member or changes its privilege is not edited: it is
// frozen as a permission predecessor beside a successor once it has served,
// and superseded before then; either way keep answers the successor (§9.5
// "A permission change replaces the group"). The successor is created
// before the frozen row's write-out, so a predecessor that write-out cuts
// is still its name-holder hint.
func (d *deriver) keep(b *store.Binding, k *key, members []forge.ID, rows []store.Binding) (store.Binding, bool) {
	if b.Strategy == store.StrategyGroup && d.replaces(b, members) {
		if !b.GitHub.Served {
			d.cut(b, causeSuperseded)
			return d.create(k, members, rows), true
		}
		d.freeze(b)
		successor := d.create(k, members, rows)
		d.writeOut(b)
		return successor, true
	}
	if b.State != store.StateActive {
		b.State, b.DrainClass, b.Since = store.StateActive, "", d.st.At
		for i := range b.Members {
			m := &b.Members[i]
			m.Departure, m.LeavingSince, m.LeavingSeq = "", time.Time{}, 0
		}
	}
	b.Revision = d.st.Derived.Revision
	b.Snapshot, b.Privilege = d.definition(b.Profile), d.privilege(b.Profile)
	if b.Strategy == store.StrategyGroup {
		b.Members = d.groupMembers(b, members)
	}
	return store.Binding{}, false
}

// causeSuperseded cuts a group binding that a save replaced or a derive
// dropped before it ever served, so its intent and proof are resolved and
// nothing drains (§9.5 "Each member's departure").
const causeSuperseded = "superseded"

func (d *deriver) cut(b *store.Binding, cause string) {
	b.State, b.DrainClass, b.Cause, b.Since, b.ReplacedBy = store.StateCut, "", cause, d.st.At, ""
}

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
	return d.privilegeChanged(b)
}

// freeze drains b as a permission predecessor, its snapshot, revision and
// members kept; departures gives each member its departure.
func (d *deriver) freeze(b *store.Binding) {
	b.State, b.DrainClass, b.Since = store.StateDraining, store.DrainPermission, d.st.At
}

// causeUnreachable cuts a group binding that the write-out of its gone
// members leaves with no member, since it serves no repository (§9.6).
const causeUnreachable = "repository_unreachable"

// reached answers b's members less each whose repository its account no
// longer reaches, written out at once (§9.5's unreachable member row, §9.8),
// except a finished one: it is on no GitHub list and stays on its row
// whatever a later derive reads, so the row is never restored.
func (d *deriver) reached(b *store.Binding) []store.Member {
	return slices.DeleteFunc(b.Members, func(m store.Member) bool {
		return m.Departure != store.DepartureFinished && d.goneFrom(m.Repository, b.Account)
	})
}

// writeOut keeps the members of group binding b that reached keeps and
// cuts it once none is left, reporting that cut (§5.7 Derive step 1, §9.6).
func (d *deriver) writeOut(b *store.Binding) bool {
	if b.Members = d.reached(b); len(b.Members) > 0 {
		return false
	}
	d.cut(b, causeUnreachable)
	return true
}

// groupMembers answers a group binding's members: those reached keeps and
// those members adds.
func (d *deriver) groupMembers(b *store.Binding, members []forge.ID) []store.Member {
	out := d.reached(b)
	for _, r := range members {
		if !slices.ContainsFunc(out, func(m store.Member) bool { return m.Repository == r }) {
			out = append(out, store.Member{Repository: r})
		}
	}
	slices.SortFunc(out, func(a, b store.Member) int { return cmp.Compare(a.Repository.String(), b.Repository.String()) })
	return out
}

// drop handles b, whose key the document no longer calls for: a group
// binding is written out, and cut once it has no member (§9.6); a
// repository binding whose repository its account reads public is cut
// (§9.8), and one whose repository is otherwise gone keeps its state for
// the realiser's cut (§9.6); an active group binding that has not served is
// superseded; any other active binding drains.
func (d *deriver) drop(b *store.Binding) {
	if b.Strategy == store.StrategyGroup && d.writeOut(b) {
		return
	}
	if b.Strategy == store.StrategyRepository {
		if f := d.st.Reach[b.Account][b.Members[0].Repository]; f.Public && f.Account == b.Account {
			d.cut(b, causePublic)
			return
		}
	}
	switch {
	case b.State != store.StateActive || d.leftToCut(b):
		return
	case b.Strategy == store.StrategyGroup && !b.GitHub.Served:
		d.cut(b, causeSuperseded)
		return
	}
	b.State, b.Since, b.Revision = store.StateDraining, d.st.At, d.st.Derived.Revision
}

// finish latches, before any row is kept, frozen or created, each handoff
// of a draining binding (no recorded cutoff) its replacement served: the
// key's active binding, else the account's active binding for the member's
// pair, records the member served on its current scale set and, on a group
// binding, its current group, proven now (servedNow). Nothing else finishes
// a member, and a finished one stays so whatever a later derive reads
// (§9.5 "Each member's departure").
func finish(rows []store.Binding) {
	r := replacersOf(rows)
	for i := range rows {
		p := &rows[i]
		if p.State != store.StateDraining {
			continue
		}
		for j := range p.Members {
			m := &p.Members[j]
			if m.Departure != store.DepartureFinished && m.LeavingSince.IsZero() && servedNow(r.of(p, m.Repository), m.Repository) {
				m.Departure, m.LeavingSeq = store.DepartureFinished, 0
			}
		}
	}
}

type replacers struct{ byKey, byPair map[key]*store.Binding }

func replacersOf(rows []store.Binding) replacers {
	r := replacers{byKey: map[key]*store.Binding{}, byPair: map[key]*store.Binding{}}
	for i := range rows {
		a := &rows[i]
		if a.State != store.StateActive {
			continue
		}
		r.byKey[keyOf(a)] = a
		for j := range a.Members {
			r.byPair[key{account: a.Account, repository: a.Members[j].Repository, profile: a.Profile}] = a
		}
	}
	return r
}

// of answers the replacement of p's member repo: the active binding of p's
// key, else, as after a plan change, the account's active binding for the
// member's pair; nil when neither exists.
func (r replacers) of(p *store.Binding, repo forge.ID) *store.Binding {
	if a, ok := r.byKey[keyOf(p)]; ok {
		return a
	}
	return r.byPair[key{account: p.Account, repository: repo, profile: p.Profile}]
}

// servedNow reports whether r, when there is one, records repo served on
// its current objects: its scale set and, on a group binding, its group,
// proven now.
func servedNow(r *store.Binding, repo forge.ID) bool {
	if r == nil {
		return false
	}
	g := r.GitHub
	if g.ScaleSet == nil || r.Strategy == store.StrategyGroup && (g.Group == nil || g.Ownership != store.OwnershipProven) {
		return false
	}
	now := store.ServedOn{ScaleSet: g.ScaleSet.ID}
	if g.Group != nil {
		now.Group = g.Group.RESTID
	}
	i := slices.IndexFunc(r.Members, func(m store.Member) bool { return m.Repository == repo })
	return i >= 0 && r.Members[i].ServedOn != nil && *r.Members[i].ServedOn == now
}

// departures gives each member of each draining binding its departure by
// depart, except on a repository binding left to its cut (§9.6), and each
// draining binding that is no permission predecessor its class from its
// members' departures. It reads facts only (§9.5 "Each member's
// departure").
func (d *deriver) departures(rows []store.Binding, want map[key][]forge.ID) {
	granted := map[key]bool{}
	for k, members := range want {
		for _, r := range members {
			granted[key{account: k.account, repository: r, profile: k.profile}] = true
		}
	}
	for i := range rows {
		b := &rows[i]
		if b.State != store.StateDraining {
			continue
		}
		if !d.leftToCut(b) {
			regrant := b.DrainClass == store.DrainPermission && !d.privilegeChanged(b)
			for j := range b.Members {
				m := &b.Members[j]
				again := regrant && slices.Contains(want[keyOf(b)], m.Repository)
				depart(m, again, granted[key{account: b.Account, repository: m.Repository, profile: b.Profile}], d.st.Derived.Sequence)
			}
		}
		if b.DrainClass != store.DrainPermission {
			b.DrainClass = store.ClassOf(b.Members)
		}
	}
}

// depart gives m its departure, the first rule that matches deciding
// (§9.5's precedence table): finished stays finished; a recorded cutoff is
// cleared, m a handoff, when again, the document granting m once more under
// its permission predecessor's key at the frozen privilege, and kept, m
// leaving, otherwise; m is a handoff while granted and leaving otherwise. A
// leaving m keeps its sequence or takes seq, the derive's; any other has
// none (§9.5 "A departure's sequence").
func depart(m *store.Member, again, granted bool, seq uint64) {
	switch {
	case m.Departure == store.DepartureFinished:
	case !m.LeavingSince.IsZero() && again:
		m.Departure, m.LeavingSince = store.DepartureHandoff, time.Time{}
	case !m.LeavingSince.IsZero():
		m.Departure = store.DepartureSettings
	case granted:
		m.Departure = store.DepartureHandoff
	default:
		m.Departure = store.DepartureSettings
	}
	switch {
	case m.Departure != store.DepartureSettings:
		m.LeavingSeq = 0
	case m.LeavingSeq == 0:
		m.LeavingSeq = seq
	}
}

// leftToCut reports a repository binding whose repository its account no
// longer reaches, which keeps its state and its members for the realiser's
// cut (§9.6).
func (d *deriver) leftToCut(b *store.Binding) bool {
	return b.Strategy == store.StrategyRepository && d.goneFrom(b.Members[0].Repository, b.Account)
}

// privilegeChanged reports whether the profile's privilege now differs
// from b's snapshot, a stored privilege that does not decode included.
func (d *deriver) privilegeChanged(b *store.Binding) bool {
	var was config.Privilege
	if json.Unmarshal(b.Privilege, &was) != nil {
		return true
	}
	now := d.doc.Privilege(b.Profile)
	return was.Changes(&now)
}

// starts records each leaving member's pending start by one rule whatever
// drained it (§9.5 "The start rule"): none yet while manade's own variable
// routes the repository to the profile it leaves and routes changes it, so
// the realiser records the start at that change's read-back or its refusal
// (times 1 and 3); the derive's time otherwise (time 2). A recorded start
// is kept, and a binding left to its cut takes none.
func (d *deriver) starts(rows []store.Binding, routes map[forge.ID]string) {
	for i := range rows {
		b := &rows[i]
		if b.State != store.StateDraining || d.leftToCut(b) {
			continue
		}
		for j := range b.Members {
			if m := &b.Members[j]; m.Departure == store.DepartureSettings && m.LeavingSince.IsZero() {
				m.LeavingSince = d.settingsStart(m.Repository, b.Profile, routes)
			}
		}
	}
}

// settingsStart answers the start of repo's settings drain from profile:
// zero where the read-back of manade's variable names profile and routes
// changes it, the derive's time otherwise.
func (d *deriver) settingsStart(repo forge.ID, profile string, routes map[forge.ID]string) time.Time {
	if read, owned := d.st.Routes[repo]; owned && read == profile {
		if v, ok := routes[repo]; ok && v != profile {
			return time.Time{}
		}
	}
	return d.st.At
}

// create binds k anew on members, with its predecessors' name-holder hint.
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

// neverRestored reports a draining row no derive makes active again: a
// permission predecessor, whose key is its successor's, and a row holding a
// finished member, since finished is terminal (§9.5 "Why the rows differ").
func neverRestored(b *store.Binding) bool {
	return b.DrainClass == store.DrainPermission ||
		slices.ContainsFunc(b.Members, func(m store.Member) bool { return m.Departure == store.DepartureFinished })
}

// predecessors answers the draining rows of k no derive restores, ordered by
// ID, among which create finds k's name holder.
func predecessors(rows []store.Binding, k *key) []*store.Binding {
	var out []*store.Binding
	for i := range rows {
		if rows[i].State == store.StateDraining && neverRestored(&rows[i]) && keyOf(&rows[i]) == *k {
			out = append(out, &rows[i])
		}
	}
	slices.SortFunc(out, func(a, b *store.Binding) int { return cmp.Compare(a.ID, b.ID) })
	return out
}

// replacements names each permission predecessor's current replacement,
// its key's active row, none when the key has none (§9.5 "a second save").
func replacements(rows []store.Binding) {
	active := map[key]string{}
	for i := range rows {
		if rows[i].State == store.StateActive {
			active[keyOf(&rows[i])] = rows[i].ID
		}
	}
	for i := range rows {
		if p := &rows[i]; p.State == store.StateDraining && p.DrainClass == store.DrainPermission {
			p.ReplacedBy = active[keyOf(p)]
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
// repository whose variable manade owns. A served repository whose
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
