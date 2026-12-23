package store

import (
	"bytes"
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"regexp"
	"slices"
	"time"

	"github.com/cplieger/bolttable/v2"
	"github.com/cplieger/bolttable/v2/ordkey"
	"github.com/cplieger/manade/internal/forge"
)

// Derived is what every derived row was computed from: the settings
// revision and the derive's sequence, which a derive after an account pass
// advances at the same revision.
type Derived struct {
	Revision uint64 `json:"revision"`
	Sequence uint64 `json:"sequence"`
}

// derivedKey is Derived's one row.
var derivedKey = []byte("derived")

// ErrDeriveOutOfTurn is a derive committed with a sequence other than the
// next one, or a revision older than the committed one's.
var ErrDeriveOutOfTurn = errors.New("store: a derive committed out of turn")

// Strategy is how a binding's account realises it.
type Strategy string

// The strategies.
const (
	// StrategyRepository serves one repository through a repository-level
	// scale set.
	StrategyRepository Strategy = "repository"
	// StrategyGroup serves an organisation's repositories through a runner
	// group and one organisation-level scale set.
	StrategyGroup Strategy = "group"
)

// BindingState is a binding's place in its lifecycle.
type BindingState string

// The binding states.
const (
	StateActive   BindingState = "active"
	StateDraining BindingState = "draining"
	StateCut      BindingState = "cut"
	StateDeleted  BindingState = "deleted"
)

// DrainClass is what caused a binding's drain, which decides the jobs it takes
// and when it ends.
type DrainClass string

// The drain classes.
const (
	DrainSettings    DrainClass = "settings"
	DrainRealisation DrainClass = "realisation"
	// DrainPermission is a group binding frozen beside its successor by a
	// change of its profile's privilege or a dropped member; it never
	// returns to active.
	DrainPermission DrainClass = "permission"
)

// Binding is one row of realise.bindings: one scale set with its account,
// profile and the repositories it serves.
type Binding struct {
	Facts      map[string]string `json:"facts,omitempty"`
	Credential *CredentialRef    `json:"credential,omitempty"`
	GitHub     GitHubObjects     `json:"github"`
	Since      time.Time         `json:"since"`
	// QuietSince is the end of the binding's last held assignment, the
	// pool's record through WriteRealised; QuietUntil reads it.
	QuietSince time.Time    `json:"quiet_since,omitzero"`
	ReadBackAt time.Time    `json:"read_back_at,omitzero"`
	Account    forge.ID     `json:"account"`
	ID         string       `json:"id"`
	Forge      forge.Kind   `json:"forge"`
	Profile    string       `json:"profile"`
	Strategy   Strategy     `json:"strategy"`
	State      BindingState `json:"state"`
	Cause      string       `json:"cause,omitempty"`
	DrainClass DrainClass   `json:"drain_class,omitempty"`
	// ReplacedBy is a permission predecessor's current replacement.
	ReplacedBy string `json:"replaced_by,omitempty"`
	// NameHolder is the derive's hint, set at a successor's create, at the
	// predecessor holding the final name; no derive updates it when that
	// row is renamed or deleted.
	NameHolder string `json:"name_holder,omitempty"`
	// Snapshot is the profile's definition as the last derive that kept the
	// binding active read it; a draining binding keeps it, so its runners
	// start under it after the profile changes. A settings or realisation
	// drain advances Revision and leaves Snapshot as it was; a permission
	// predecessor keeps both as they were when it froze.
	Snapshot json.RawMessage `json:"profile_snapshot,omitempty"`
	// Privilege is the profile's privilege beside Snapshot, with the posture
	// each host it lists had: config's Privilege encoded.
	Privilege json.RawMessage `json:"privilege,omitempty"`
	Members   []Member        `json:"members"`
	Revision  uint64          `json:"revision"`
}

// CredentialRef is the credential a binding realises under, recorded at
// its create, from which its own clients are built at boot.
type CredentialRef struct {
	ID string `json:"id"`
	// Target is the registration target its scale set registers runners
	// under.
	Target string `json:"target,omitempty"`
	// Generation is the credential's secret generation, which a new secret
	// draws anew.
	Generation uint64 `json:"generation"`
	// InstallationID is an App's installation, zero for a token.
	InstallationID int64 `json:"installation_id,omitzero"`
	// AttachmentRevision is the account's attachment revision at the last
	// change that reached the binding.
	AttachmentRevision uint64 `json:"attachment_revision"`
}

// Member is one repository a binding serves.
type Member struct {
	// ServedOn names the objects through which a usable session of the binding
	// served the member, written by the realiser alone and never by a derive. A
	// handoff to this binding finishes only while they are the binding's current
	// ones, so evidence of a group or scale set created again since finishes none.
	ServedOn   *ServedOn `json:"served_on,omitempty"`
	WrittenAt  time.Time `json:"written_at,omitzero"`
	ReadBackAt time.Time `json:"read_back_at,omitzero"`
	// LeavingSince is a leaving member's drain start, zero while it is
	// pending; once recorded it is a fact no derive moves later.
	LeavingSince time.Time `json:"leaving_since,omitzero"`
	// QuietSince is the end of the last held assignment of a job the member
	// queued before LeavingSince, the pool's record through WriteRealised.
	QuietSince time.Time `json:"quiet_since,omitzero"`
	Repository forge.ID  `json:"repository"`
	// Departure is how the member leaves a binding that is not active;
	// none on an active binding.
	Departure Departure `json:"departure,omitempty"`
	// LeavingSeq is a leaving member's derive sequence: that of the derive at
	// which its current settings departure began, so a result of an earlier
	// departure, cancelled and withdrawn again since, never lands on this one.
	// Zero on any other member.
	LeavingSeq uint64 `json:"leaving_seq,omitempty"`
	// ReadBackGroup is, on a group binding, the REST ID of the runner group
	// whose list read the member back.
	ReadBackGroup int64 `json:"read_back_group,omitzero"`
}

// ServedOn is the runner group (none on a repository binding) and the
// scale set a member was served through.
type ServedOn struct {
	Group    int64 `json:"group,omitzero"`
	ScaleSet int64 `json:"scale_set"`
}

// Departure is how a member leaves a binding that is not active.
// DepartureFinished, a recorded LeavingSince and LeavingSeq are facts; a
// handoff and a pending settings departure are projections for the row's
// readers, which each derive recomputes from the document and the facts and
// never reads.
type Departure string

// The departures.
const (
	// DepartureHandoff serves the member until its replacement serves it.
	DepartureHandoff Departure = "handoff"
	// DepartureSettings is a leaving member: the document no longer grants
	// it the binding's profile, or it did not when its cutoff was recorded,
	// which a later grant under another key or privilege leaves standing.
	DepartureSettings Departure = "settings"
	// DepartureFinished is a handoff whose replacement took over: the
	// binding never takes a new job of the member again.
	DepartureFinished Departure = "finished"
)

// quietDay is how long a timed drain runs on once quiet: GitHub cancels a
// job that has waited 24 hours for a self-hosted runner ("Actions limits"),
// so after it no job queued before the drain's start still waits.
const quietDay = 24 * time.Hour

// QuietUntil answers when b's quiet day runs out: 24 hours from the later of
// its start, Since or any leaving member's LeavingSince, and QuietSince. Zero
// while a leaving member's start is pending, and on a binding whose end is
// untimed: one that is not draining, or a realisation drain.
func (b *Binding) QuietUntil() time.Time {
	if b.State != StateDraining || b.DrainClass == DrainRealisation {
		return time.Time{}
	}
	from := later(b.Since, b.QuietSince)
	for i := range b.Members {
		if m := &b.Members[i]; m.Departure == DepartureSettings {
			if m.LeavingSince.IsZero() {
				return time.Time{}
			}
			from = later(from, m.LeavingSince)
		}
	}
	return from.Add(quietDay)
}

// QuietUntil answers when a leaving m's quiet day runs out: 24 hours from
// the later of its LeavingSince and QuietSince; zero while its start is
// pending and on a member not leaving.
func (m *Member) QuietUntil() time.Time {
	if m.Departure != DepartureSettings || m.LeavingSince.IsZero() {
		return time.Time{}
	}
	return later(m.LeavingSince, m.QuietSince).Add(quietDay)
}

func later(a, b time.Time) time.Time {
	if b.After(a) {
		return b
	}
	return a
}

// ClassOf answers the class of a draining binding that is no permission
// predecessor: settings when every member is leaving, realisation
// otherwise.
func ClassOf(members []Member) DrainClass {
	for i := range members {
		if members[i].Departure != DepartureSettings {
			return DrainRealisation
		}
	}
	return DrainSettings
}

// GitHubObjects is what GitHub's adapter recorded for a binding.
type GitHubObjects struct {
	ScaleSet       *ScaleSetRef    `json:"scale_set,omitempty"`
	Group          *RunnerGroup    `json:"group,omitempty"`
	GroupIntent    *GroupIntent    `json:"group_intent,omitempty"`
	ScaleSetIntent *ScaleSetIntent `json:"scale_set_intent,omitempty"`
	Ownership      Ownership       `json:"ownership,omitempty"`
	// Served is set at the binding's first usable session open, on either
	// strategy, and never cleared, so objects drift repair creates again
	// keep it. The derive's never-served test reads it: a group proven whose
	// session never opened has not served.
	Served bool `json:"served,omitempty"`
}

// Ownership is how far a group binding's runner group is proven the binding's
// own; empty before its create answered.
type Ownership string

// The ownership states. Only a proven binding opens a session, so only one
// has ever served.
const (
	OwnershipProofPending Ownership = "proof_pending"
	OwnershipAssociated   Ownership = "associated"
	OwnershipProven       Ownership = "proven"
)

// ScaleSetRef is a binding's recorded scale set, reopened by its ID.
type ScaleSetRef struct {
	Name string `json:"name"`
	ID   int64  `json:"id"`
}

// RunnerGroup is a group binding's recorded runner group, by its REST and
// scale set service IDs, which GitHub does not document as equal.
type RunnerGroup struct {
	Name      string `json:"name"`
	RESTID    int64  `json:"rest_id"`
	ServiceID int64  `json:"service_id,omitzero"`
}

// GroupIntent is a runner group create outstanding: created under
// TemporaryName, which only this intent knows, then renamed to Name. Only
// the ID its create returned makes a group the binding's.
type GroupIntent struct {
	At            time.Time `json:"at"`
	Name          string    `json:"name"`
	TemporaryName string    `json:"temporary_name"`
	// Predecessor is a permission successor's predecessor, which holds
	// Name until it is deleted.
	Predecessor   string `json:"predecessor,omitempty"`
	ID            int64  `json:"id,omitzero"`
	ProofSetID    int64  `json:"proof_set_id,omitzero"`
	ProofRunnerID int64  `json:"proof_runner_id,omitzero"`
}

// ScaleSetIntent is a scale set create outstanding, its Nonce naming the
// attempt in its journal rows. Only the ID its create returned makes a set
// the binding's.
type ScaleSetIntent struct {
	At    time.Time `json:"at"`
	Name  string    `json:"name"`
	Nonce string    `json:"nonce"`
}

// nonceRe is a create attempt's nonce: 10 random base32 characters.
var nonceRe = regexp.MustCompile(`^[a-z2-7]{10}$`)

// key is the binding's key, on which at most one binding is active: its
// account, profile and strategy, and under the repository strategy its one
// repository.
func (b *Binding) key() []byte {
	k := ordkey.AppendString(ordkey.AppendString(ordkey.AppendString(nil, b.Account.String()), b.Profile), string(b.Strategy))
	if b.Strategy == StrategyRepository && len(b.Members) == 1 {
		k = ordkey.AppendString(k, b.Members[0].Repository.String())
	}
	return k
}

// Bindings answers the committed derive and every binding row, ordered by
// ID; the zero Derived before any derive.
func (s *Store) Bindings(ctx context.Context) (Derived, []Binding, error) {
	var d Derived
	var out []Binding
	err := s.view(ctx, func(r *bolttable.ReadTx) error {
		var err error
		d, out, err = ReadDerive(r)
		return err
	})
	return d, out, err
}

// ReadDerive is Bindings in the caller's transaction.
func ReadDerive(r *bolttable.ReadTx) (Derived, []Binding, error) {
	d, _, err := derived.Get(r, derivedKey)
	if err != nil {
		return Derived{}, nil, err
	}
	var out []Binding
	err = bindings.Scan(r, bolttable.Range{}, func(_ []byte, v *Binding) (bool, error) {
		out = append(out, *v)
		return true, nil
	})
	return d, out, err
}

// WriteDerive records d and writes rows, each replacing the row of its ID,
// in tx: d must take the next sequence at no older a revision
// (ErrDeriveOutOfTurn otherwise), and CheckDerive must accept rows over the
// stored ones. On a refusal tx must not commit.
func WriteDerive(tx *bolttable.Tx, d Derived, rows []Binding) error {
	cur, stored, err := ReadDerive(tx.Read())
	if err != nil {
		return err
	}
	if d.Sequence != cur.Sequence+1 || d.Revision < cur.Revision {
		return fmt.Errorf("%w: revision %d sequence %d after revision %d sequence %d",
			ErrDeriveOutOfTurn, d.Revision, d.Sequence, cur.Revision, cur.Sequence)
	}
	if err := CheckDerive(stored, d.Sequence, rows); err != nil {
		return err
	}
	if err := derived.Put(tx, derivedKey, &d); err != nil {
		return err
	}
	// The rows giving up an active key go first, so a successor may take
	// its predecessor's key whatever their order in rows.
	for _, active := range []bool{false, true} {
		for i := range rows {
			if (rows[i].State == StateActive) != active {
				continue
			}
			if err := bindings.Put(tx, []byte(rows[i].ID), &rows[i]); err != nil {
				return err
			}
		}
	}
	return nil
}

// CheckDerive answers the first rule rows break as a derive at sequence seq
// over stored, the rows the store holds: each row well formed, given once
// and held to its stored copy (checkTransition); once rows replace their
// stored copies, no key held by two active bindings and each permission
// predecessor naming its key's active binding.
//
//deadset:ignore DS1102 -- derive's table tests hold every scenario's rows to it
func CheckDerive(stored []Binding, seq uint64, rows []Binding) error {
	after := make(map[string]*Binding, len(stored)+len(rows))
	for i := range stored {
		after[stored[i].ID] = &stored[i]
	}
	given := make(map[string]bool, len(rows))
	for i := range rows {
		was, ok := after[rows[i].ID]
		if !ok {
			was = &Binding{}
		}
		if err := checkBinding(&rows[i], seq); err != nil {
			return fmt.Errorf("store: binding %d: %w", i, err)
		}
		if given[rows[i].ID] {
			return fmt.Errorf("store: binding %d: a second row of one binding", i)
		}
		given[rows[i].ID] = true
		if err := checkTransition(was, ok, &rows[i], seq); err != nil {
			return fmt.Errorf("store: binding %d: %w", i, err)
		}
	}
	for i := range rows {
		after[rows[i].ID] = &rows[i]
	}
	return checkKeys(after)
}

// checkKeys answers the first key rule the rows after a write break: no key
// held by two active bindings, and each permission predecessor, written or
// only stored, naming its key's active binding, none when the key has none.
func checkKeys(after map[string]*Binding) error {
	active, err := activeByKey(after)
	if err != nil {
		return err
	}
	for _, p := range after {
		if p.DrainClass == DrainPermission && p.ReplacedBy != active[string(p.key())] {
			return errors.New("store: a permission predecessor names a replacement other than its key's active binding")
		}
	}
	return nil
}

// activeByKey answers the ID of each key's active binding among rows, or
// the refusal when two are active bindings of one key.
func activeByKey(rows map[string]*Binding) (map[string]string, error) {
	keys := map[string]string{}
	for _, b := range rows {
		if b.State != StateActive {
			continue
		}
		k := string(b.key())
		if _, ok := keys[k]; ok {
			return nil, errors.New("store: a key holds two active bindings")
		}
		keys[k] = b.ID
	}
	return keys, nil
}

// writes is what one transition of a binding writes over its stored copy: every
// field it does not name is held, so a field the store gains is held until a
// transition names it.
type writes struct {
	name string
	// identity is a create's: the row's ID, forge, account, profile,
	// strategy, credential and name holder.
	identity                              bool
	state, class, cause, since            bool
	revision, definition, replacedBy      bool
	addMembers, removeMembers, departures bool
}

// The transitions a derive writes (derive.Run): a create, a keep, a restore
// of a drain, the start of a settings or realisation drain, a freeze into a
// permission predecessor, a later derive of a drain or of a predecessor, and
// a cut.
var (
	creates      = writes{name: "a create", identity: true, state: true, since: true, revision: true, definition: true, addMembers: true}
	keeps        = writes{name: "a keep", revision: true, definition: true, addMembers: true, removeMembers: true}
	restores     = writes{name: "a restore", state: true, class: true, since: true, revision: true, definition: true, addMembers: true, removeMembers: true, departures: true}
	drainStarts  = writes{name: "a drain's start", state: true, class: true, since: true, revision: true, removeMembers: true, departures: true}
	freezes      = writes{name: "a freeze", state: true, class: true, since: true, replacedBy: true, removeMembers: true, departures: true}
	drains       = writes{name: "a drain's derive", class: true, removeMembers: true, departures: true}
	predecessors = writes{name: "a predecessor's derive", replacedBy: true, removeMembers: true, departures: true}
	cuts         = writes{name: "a cut", state: true, class: true, cause: true, since: true, replacedBy: true, removeMembers: true, departures: true}
)

// transitionOf answers the transition a derive writes from was, the stored
// copy (not stored: none), to b, or the refusal of one no derive writes.
func transitionOf(was *Binding, stored bool, b *Binding) (*writes, error) {
	switch {
	case !stored && b.State != StateActive:
		return nil, errors.New("a derive creates only an active binding")
	case !stored:
		return &creates, nil
	}
	if err := refusedTransition(was, b); err != nil {
		return nil, err
	}
	return liveTransition(was, b), nil
}

// refusedTransition answers the refusal of b, a write over was, a stored
// row, that no derive makes: another key, a cut or deleted row written
// again, a delete, or a permission predecessor that stops being one before
// its cut.
func refusedTransition(was, b *Binding) error {
	switch {
	case !bytes.Equal(was.key(), b.key()):
		return errors.New("a stored binding keeps its key")
	case was.State == StateCut || was.State == StateDeleted:
		return errors.New("a cut or deleted binding written again")
	case b.State == StateDeleted:
		return errors.New("a derive deletes no binding")
	case b.State != StateCut && was.DrainClass == DrainPermission && b.DrainClass != DrainPermission:
		return errors.New("a permission predecessor that stops being one")
	}
	return nil
}

// liveTransition answers the transition from was, a stored active or
// draining row, to b.
func liveTransition(was, b *Binding) *writes {
	switch {
	case b.State == StateCut:
		return &cuts
	case b.State == StateActive && was.State == StateActive:
		return &keeps
	case b.State == StateActive:
		return &restores
	case b.DrainClass == DrainPermission && was.DrainClass == DrainPermission:
		return &predecessors
	case b.DrainClass == DrainPermission:
		return &freezes
	case was.State == StateActive:
		return &drainStarts
	}
	return &drains
}

// checkTransition answers the first rule b, a derive's row at sequence seq,
// breaks over was, its stored copy, or an empty binding when it is not
// stored: no realiser fact changed, and nothing changed that b's transition
// does not write, on the row or on a member.
func checkTransition(was *Binding, stored bool, b *Binding, seq uint64) error {
	if !same(b.realised(), was.realised()) {
		return errors.New("a derive changes a realiser fact")
	}
	w, err := transitionOf(was, stored, b)
	if err != nil {
		return err
	}
	if err := checkMemberTransitions(was, b, w, seq); err != nil {
		return err
	}
	x := *was
	w.overlay(&x, b)
	x.Members = b.Members
	if f := firstChange(&x, b); f != "" {
		return fmt.Errorf("%s rewrites %s", w.name, f)
	}
	return nil
}

// overlay copies onto x the fields of b that w writes.
func (w *writes) overlay(x, b *Binding) {
	if w.identity {
		x.ID, x.Forge, x.Account, x.Profile, x.Strategy = b.ID, b.Forge, b.Account, b.Profile, b.Strategy
		x.Credential, x.NameHolder = b.Credential, b.NameHolder
	}
	if w.state {
		x.State = b.State
	}
	if w.class {
		x.DrainClass = b.DrainClass
	}
	if w.cause {
		x.Cause = b.Cause
	}
	if w.since {
		x.Since = b.Since
	}
	if w.revision {
		x.Revision = b.Revision
	}
	if w.definition {
		x.Snapshot, x.Privilege = b.Snapshot, b.Privilege
	}
	if w.replacedBy {
		x.ReplacedBy = b.ReplacedBy
	}
}

// checkMemberTransitions answers the first rule b's members break over was's
// under w at the derive's sequence seq: a member added only by a transition
// that adds, removed only by one that removes and never once finished, and each
// member changed only in its departure, where w writes departures.
func checkMemberTransitions(was, b *Binding, w *writes, seq uint64) error {
	stored := make(map[forge.ID]*Member, len(was.Members))
	for k := range was.Members {
		stored[was.Members[k].Repository] = &was.Members[k]
	}
	for j := range b.Members {
		m := &b.Members[j]
		before, ok := stored[m.Repository]
		switch {
		case ok:
			delete(stored, m.Repository)
		case !w.addMembers:
			return fmt.Errorf("member %d: %s adds a member", j, w.name)
		default:
			before = &Member{Repository: m.Repository}
		}
		if err := checkDeparture(before, m, b, seq); err != nil {
			return fmt.Errorf("member %d: %w", j, err)
		}
		x := *before
		if w.departures {
			x.Departure, x.LeavingSince, x.LeavingSeq = m.Departure, m.LeavingSince, m.LeavingSeq
		}
		if f := firstChange(&x, m); f != "" {
			return fmt.Errorf("member %d: %s rewrites %s", j, w.name, f)
		}
	}
	for _, m := range stored {
		switch {
		case m.Departure == DepartureFinished:
			return errors.New("a finished member written out")
		case !w.removeMembers:
			return fmt.Errorf("%s removes a member", w.name)
		}
	}
	return nil
}

// checkDeparture answers the first rule m, a derive's member of b at
// sequence seq, breaks over before, its stored copy: no realiser fact
// changed; finished kept; a recorded start kept while b drains, cleared
// only by a restore or at a permission predecessor's regrant, which makes
// m a handoff; and a leaving sequence its departure's own.
func checkDeparture(before, m *Member, b *Binding, seq uint64) error {
	regrant := b.State == StateDraining && b.DrainClass == DrainPermission && m.Departure == DepartureHandoff
	switch {
	case !same(m.realised(), before.realised()):
		return errors.New("a derive changes a realiser fact")
	case before.Departure == DepartureFinished && m.Departure != DepartureFinished:
		return errors.New("a finished member undone")
	case !before.LeavingSince.IsZero() && b.State != StateActive && !regrant && !m.LeavingSince.Equal(before.LeavingSince):
		return errors.New("a recorded start moved or cleared")
	case m.LeavingSeq != 0 && m.LeavingSeq != cmp.Or(before.LeavingSeq, seq):
		return errors.New("a leaving sequence of another departure")
	}
	return nil
}

// firstChange answers the name of the first field, in the order of their
// names, whose encoding differs between x and b, "" when none.
func firstChange[T any](x, b *T) string {
	fx, okX := fields(x)
	fb, okB := fields(b)
	if !okX || !okB {
		return "a field that does not encode"
	}
	names := slices.Sorted(maps.Keys(fx))
	for k := range fb {
		if _, ok := fx[k]; !ok {
			names = append(names, k)
		}
	}
	slices.Sort(names)
	for _, k := range names {
		if !bytes.Equal(fx[k], fb[k]) {
			return k
		}
	}
	return ""
}

// fields answers v's encoding as the store writes it, by field name.
func fields(v any) (map[string]json.RawMessage, bool) {
	raw, err := json.Marshal(v)
	if err != nil {
		return nil, false
	}
	var out map[string]json.RawMessage
	return out, json.Unmarshal(raw, &out) == nil
}

// realiserFacts is what the realiser alone writes on a binding, from what
// GitHub answered and the pool saw; no derive writes any of it.
type realiserFacts struct {
	Facts      map[string]string `json:"facts,omitempty"`
	ReadBackAt time.Time         `json:"read_back_at"`
	QuietSince time.Time         `json:"quiet_since"`
	GitHub     GitHubObjects     `json:"github"`
}

// memberFacts is what the realiser alone writes on a member.
type memberFacts struct {
	WrittenAt     time.Time `json:"written_at"`
	ReadBackAt    time.Time `json:"read_back_at"`
	QuietSince    time.Time `json:"quiet_since"`
	ServedOn      *ServedOn `json:"served_on,omitempty"`
	ReadBackGroup int64     `json:"read_back_group"`
}

func (b *Binding) realised() realiserFacts {
	return realiserFacts{Facts: b.Facts, ReadBackAt: b.ReadBackAt, QuietSince: b.QuietSince, GitHub: b.GitHub}
}

func (b *Binding) setRealised(f *realiserFacts) {
	b.Facts, b.ReadBackAt, b.QuietSince, b.GitHub = f.Facts, f.ReadBackAt, f.QuietSince, f.GitHub
}

func (m *Member) realised() memberFacts {
	return memberFacts{WrittenAt: m.WrittenAt, ReadBackAt: m.ReadBackAt, QuietSince: m.QuietSince, ServedOn: m.ServedOn, ReadBackGroup: m.ReadBackGroup}
}

func (m *Member) setRealised(f *memberFacts) {
	m.WrittenAt, m.ReadBackAt, m.QuietSince, m.ServedOn, m.ReadBackGroup = f.WrittenAt, f.ReadBackAt, f.QuietSince, f.ServedOn, f.ReadBackGroup
}

// same answers whether a and b encode alike, as the store would write them.
func same[T any](a, b T) bool {
	x, errA := json.Marshal(a)
	y, errB := json.Marshal(b)
	return errA == nil && errB == nil && bytes.Equal(x, y)
}

// WriteRealised writes rows, the realiser's records, each over its stored
// row in tx: a row is given once, changes only the realiser's facts
// (realiserFacts and each member's memberFacts), never clears served and
// stays well formed. On a refusal tx must not commit.
func WriteRealised(tx *bolttable.Tx, rows []Binding) error {
	cur, stored, err := ReadDerive(tx.Read())
	if err != nil {
		return err
	}
	byID := make(map[string]*Binding, len(stored))
	for i := range stored {
		byID[stored[i].ID] = &stored[i]
	}
	given := make(map[string]bool, len(rows))
	for i := range rows {
		was, ok := byID[rows[i].ID]
		switch {
		case !ok:
			return fmt.Errorf("store: realised %d: no stored binding", i)
		case given[rows[i].ID]:
			return fmt.Errorf("store: realised %d: a second row of one binding", i)
		case !onlyRealised(was, &rows[i]):
			return fmt.Errorf("store: realised %d: a realiser write changes a derive fact", i)
		case was.GitHub.Served && !rows[i].GitHub.Served:
			return fmt.Errorf("store: realised %d: served cleared", i)
		}
		given[rows[i].ID] = true
		if err := checkBinding(&rows[i], cur.Sequence); err != nil {
			return fmt.Errorf("store: realised %d: %w", i, err)
		}
		if err := checkAttested(was, &rows[i]); err != nil {
			return fmt.Errorf("store: realised %d: %w", i, err)
		}
		if err := bindings.Put(tx, []byte(rows[i].ID), &rows[i]); err != nil {
			return err
		}
	}
	return nil
}

// checkAttested holds each served_on b records and was does not to b's
// current objects: its scale set and, on a group binding, its group, proven,
// with the member read back on that group, so no service is attested on
// objects the binding no longer holds or before its member is in the group.
// A served_on already stored stays when the objects change. b's members are
// was's, as onlyRealised checked.
func checkAttested(was, b *Binding) error {
	g := &b.GitHub
	for j := range b.Members {
		m := &b.Members[j]
		if m.ServedOn == nil || was.Members[j].ServedOn != nil && *was.Members[j].ServedOn == *m.ServedOn {
			continue
		}
		switch on := m.ServedOn; {
		case g.ScaleSet == nil || on.ScaleSet != g.ScaleSet.ID:
			return fmt.Errorf("member %d: a service attested on another scale set than the binding's", j)
		case b.Strategy != StrategyGroup:
		case g.Group == nil || on.Group != g.Group.RESTID || g.Ownership != OwnershipProven:
			return fmt.Errorf("member %d: a service attested on a group not proven the binding's", j)
		case m.ReadBackGroup != on.Group:
			return fmt.Errorf("member %d: a service attested before the member reads back in its group", j)
		}
	}
	return nil
}

// onlyRealised answers whether b differs from was in the realiser's facts
// alone.
func onlyRealised(was, b *Binding) bool {
	if len(was.Members) != len(b.Members) {
		return false
	}
	x := *was
	f := b.realised()
	x.setRealised(&f)
	x.Members = slices.Clone(was.Members)
	for j := range x.Members {
		mf := b.Members[j].realised()
		x.Members[j].setRealised(&mf)
	}
	return same(&x, b)
}

// checkBinding answers the first rule b breaks, named in fixed text: a
// row's ID or enum member can hold any bytes a hand-edited file or a bug
// put there, so no refusal echoes one.
func checkBinding(b *Binding, seq uint64) error {
	switch {
	case b.ID == "":
		return errors.New("no ID")
	case b.Profile == "":
		return errors.New("no profile")
	case !forge.Known(b.Forge):
		return errors.New("an unknown forge")
	case b.Account.Forge != b.Forge:
		return errors.New("an account of another forge")
	case b.Credential != nil && b.Credential.ID == "":
		return errors.New("a credential reference with no ID")
	case b.ReplacedBy != "" && b.DrainClass != DrainPermission:
		return errors.New("a replacement on a binding that is no permission predecessor")
	}
	if err := checkLifecycle(b.State, b.DrainClass); err != nil {
		return err
	}
	if err := checkIntents(&b.GitHub); err != nil {
		return err
	}
	if err := checkMembers(b, seq); err != nil {
		return err
	}
	return checkStrategy(b)
}

// checkMembers holds each member to its own repository, listed once, and
// its departure to its binding's state: none on an active binding, one on
// each member of a draining one, whose class, unless it is a permission
// predecessor, is its members' (ClassOf); and a leaving member's sequence to
// its departure, no later than seq, the derive's.
func checkMembers(b *Binding, seq uint64) error {
	seen := make(map[forge.ID]bool, len(b.Members))
	for i := range b.Members {
		if seen[b.Members[i].Repository] {
			return fmt.Errorf("member %d: a repository listed twice", i)
		}
		seen[b.Members[i].Repository] = true
		if err := checkMember(b, &b.Members[i], seq); err != nil {
			return fmt.Errorf("member %d: %w", i, err)
		}
	}
	if b.State == StateDraining && b.DrainClass != DrainPermission && b.DrainClass != ClassOf(b.Members) {
		return errors.New("a drain class its members do not give")
	}
	return nil
}

// checkMember holds m to its binding's forge and state: no departure on an
// active binding, one of the known departures on each member of a draining
// one.
func checkMember(b *Binding, m *Member, seq uint64) error {
	switch {
	case m.Repository.Forge != b.Forge:
		return errors.New("a repository of another forge")
	case m.Departure != "" && m.Departure != DepartureHandoff && m.Departure != DepartureSettings && m.Departure != DepartureFinished:
		return errors.New("an unknown departure")
	case b.State == StateActive && m.Departure != "":
		return errors.New("a departure on an active binding")
	case b.State == StateDraining && m.Departure == "":
		return errors.New("no departure on a draining binding")
	}
	if err := checkReadBack(b, m); err != nil {
		return err
	}
	if err := checkServedOn(b, m); err != nil {
		return err
	}
	return checkLeaving(m, seq)
}

// checkReadBack holds a member's read-back group to its binding's strategy:
// a group binding's member read back names a group and one not read back
// names none; a repository binding's member names no group.
func checkReadBack(b *Binding, m *Member) error {
	switch {
	case b.Strategy == StrategyRepository && m.ReadBackGroup != 0:
		return errors.New("a read-back group on a repository binding")
	case b.Strategy == StrategyGroup && m.ReadBackAt.IsZero() != (m.ReadBackGroup == 0):
		return errors.New("a group member's read-back without the group that made it")
	}
	return nil
}

// checkServedOn holds a member's service to its binding: only a binding
// that has served served a member, through a scale set and, on a group
// binding, a group; a repository binding names no group.
func checkServedOn(b *Binding, m *Member) error {
	switch on := m.ServedOn; {
	case on == nil:
	case !b.GitHub.Served:
		return errors.New("a member served by a binding that has not served")
	case on.ScaleSet == 0:
		return errors.New("a member served through no scale set")
	case (b.Strategy == StrategyGroup) != (on.Group != 0):
		return errors.New("a member served through a group its strategy does not give")
	}
	return nil
}

// checkLeaving holds a leaving time and a leaving sequence to a settings
// departure, which always has its sequence, never one later than seq, the
// derive's.
func checkLeaving(m *Member, seq uint64) error {
	leaving := m.Departure == DepartureSettings
	switch {
	case !m.LeavingSince.IsZero() && !leaving:
		return errors.New("a leaving time on a member not leaving")
	case m.LeavingSeq != 0 && !leaving:
		return errors.New("a leaving sequence on a member not leaving")
	case leaving && m.LeavingSeq == 0:
		return errors.New("a leaving member with no sequence")
	case m.LeavingSeq > seq:
		return errors.New("a leaving sequence after its derive")
	}
	return nil
}

// checkStrategy holds a repository binding to its one repository, with no
// runner group and no permission drain, and a group binding to a known
// ownership, a group while proven and, until it is cut, a member.
func checkStrategy(b *Binding) error {
	switch b.Strategy {
	case StrategyRepository:
		switch {
		case len(b.Members) != 1:
			return fmt.Errorf("a repository binding serves one repository, not %d", len(b.Members))
		case b.GitHub.Group != nil || b.GitHub.GroupIntent != nil || b.GitHub.Ownership != "":
			return errors.New("a repository binding has no runner group")
		case b.DrainClass == DrainPermission:
			return errors.New("a repository binding changes its privilege in place")
		}
	case StrategyGroup:
		switch b.GitHub.Ownership {
		case "", OwnershipProofPending, OwnershipAssociated, OwnershipProven:
		default:
			return errors.New("an unknown ownership")
		}
		switch {
		case b.GitHub.Ownership == OwnershipProven && b.GitHub.Group == nil:
			return errors.New("a proven group binding with no group")
		case len(b.Members) == 0 && (b.State == StateActive || b.State == StateDraining):
			return errors.New("a group binding with no member that is not cut")
		}
	default:
		return errors.New("an unknown strategy")
	}
	return nil
}

// checkIntents holds each outstanding create to the fields its recovery
// reads.
func checkIntents(g *GitHubObjects) error {
	if i := g.GroupIntent; i != nil && (i.Name == "" || i.TemporaryName == "" || i.At.IsZero()) {
		return errors.New("a group intent needs its name, temporary name and time")
	}
	if i := g.ScaleSetIntent; i != nil && (i.Name == "" || !nonceRe.MatchString(i.Nonce) || i.At.IsZero()) {
		return errors.New("a scale set intent needs its name, a nonce of 10 base32 characters and its time")
	}
	return nil
}

// checkLifecycle holds a binding's class to its state: one of the three on a
// draining binding, none on any other.
func checkLifecycle(st BindingState, c DrainClass) error {
	switch st {
	case StateActive, StateCut, StateDeleted:
		if c != "" {
			return errors.New("a drain class on a binding that is not draining")
		}
		return nil
	case StateDraining:
		switch c {
		case DrainSettings, DrainRealisation, DrainPermission:
			return nil
		case "":
			return errors.New("a draining binding with no drain class")
		}
		return errors.New("an unknown drain class")
	}
	return errors.New("an unknown state")
}
