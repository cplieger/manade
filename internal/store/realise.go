package store

import (
	"bytes"
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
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

// BindingState is a binding's place in its lifecycle (design §9.5).
type BindingState string

// The binding states.
const (
	StateActive   BindingState = "active"
	StateDraining BindingState = "draining"
	StateCut      BindingState = "cut"
	StateDeleted  BindingState = "deleted"
)

// DrainClass is what caused a binding's drain, which decides the jobs it
// takes and when it ends (design §9.5's class table).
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
	QuietSince time.Time         `json:"quiet_since,omitzero"`
	ReadBackAt time.Time         `json:"read_back_at,omitzero"`
	Account    forge.ID          `json:"account"`
	ID         string            `json:"id"`
	Forge      forge.Kind        `json:"forge"`
	Profile    string            `json:"profile"`
	Strategy   Strategy          `json:"strategy"`
	State      BindingState      `json:"state"`
	Cause      string            `json:"cause,omitempty"`
	DrainClass DrainClass        `json:"drain_class,omitempty"`
	// ReplacedBy is a permission predecessor's current replacement.
	ReplacedBy string `json:"replaced_by,omitempty"`
	// NameHolder is a successor's undeleted predecessor that holds the
	// final name.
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
	WrittenAt  time.Time `json:"written_at,omitzero"`
	ReadBackAt time.Time `json:"read_back_at,omitzero"`
	// LeavingSince is a leaving member's drain start, zero while it is
	// pending; once recorded it is a fact no derive moves later.
	LeavingSince time.Time `json:"leaving_since,omitzero"`
	QuietSince   time.Time `json:"quiet_since,omitzero"`
	Repository   forge.ID  `json:"repository"`
	// Departure is how the member leaves a binding that is not active;
	// none on an active binding.
	Departure Departure `json:"departure,omitempty"`
	// LeavingSeq is a leaving member's derive sequence: that of the derive
	// at which its current settings departure began, so a result of an
	// earlier departure, cancelled and withdrawn again since, never lands
	// on this one (design §9.5 "A departure's sequence"). Zero on any other
	// member.
	LeavingSeq uint64 `json:"leaving_seq,omitempty"`
	// ReadBackGroup is, on a group binding, the REST ID of the runner group
	// whose list read the member back: the read-back is evidence for that
	// group alone, so one of a group that drift repair created again since
	// finishes no handoff (design §9.5 "Each member's departure").
	ReadBackGroup int64 `json:"read_back_group,omitzero"`
}

// Departure is how a member leaves a binding that is not active (design
// §9.5 "Each member's departure"). DepartureFinished, a recorded
// LeavingSince and LeavingSeq are facts; a handoff and a pending settings
// departure are projections for the row's readers, which each derive
// recomputes from the document and the facts and never reads.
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
	// Served is set once the group is first proven and never cleared, so a
	// group created again by drift repair keeps it while its new objects
	// wait for their own proof. The derive's never-served test reads it; a
	// handoff finishes only on the current group's proof (Ownership) and its
	// read-back (Member.ReadBackGroup).
	Served bool `json:"served,omitempty"`
}

// Ownership is how far a group binding's runner group is proven the
// binding's own (design §9.5 "A group's ownership has three recorded
// states"); empty before its create answered.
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
// over stored, the rows the store holds: each row well formed and given
// once, a stored row keeping its key, its recorded starts and its
// departures' sequences and never back from cut or deleted, and no key held
// by two active bindings once rows replace their stored copies.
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
	return oneActivePerKey(after)
}

// oneActivePerKey answers whether two of rows are active bindings of one
// key.
func oneActivePerKey(rows map[string]*Binding) error {
	keys := map[string]bool{}
	for _, b := range rows {
		if b.State != StateActive {
			continue
		}
		k := string(b.key())
		if keys[k] {
			return errors.New("store: a key holds two active bindings")
		}
		keys[k] = true
	}
	return nil
}

// checkTransition holds b to was, its stored copy when stored: a binding
// keeps its key, and a cut or deleted one never returns; a member's
// recorded start is never moved, only kept or cleared; and a leaving
// sequence is the one its departure began with, or seq, the derive's, for
// a departure that begins here, so no departure takes another's (§9.5 "A
// departure's sequence").
func checkTransition(was *Binding, stored bool, b *Binding, seq uint64) error {
	switch {
	case !stored:
	case !bytes.Equal(was.key(), b.key()):
		return errors.New("a stored binding keeps its key")
	case (was.State == StateCut || was.State == StateDeleted) && (b.State == StateActive || b.State == StateDraining):
		return errors.New("a cut binding returns")
	}
	for j := range b.Members {
		m := &b.Members[j]
		var before Member
		for k := range was.Members {
			if was.Members[k].Repository == m.Repository {
				before = was.Members[k]
			}
		}
		switch {
		case !before.LeavingSince.IsZero() && !m.LeavingSince.IsZero() && !m.LeavingSince.Equal(before.LeavingSince):
			return fmt.Errorf("member %d: a recorded start moved", j)
		case m.LeavingSeq != 0 && m.LeavingSeq != cmp.Or(before.LeavingSeq, seq):
			return fmt.Errorf("member %d: a leaving sequence of another departure", j)
		}
	}
	return nil
}

// checkBinding answers the first rule b breaks, named in fixed text: a
// row's ID or enum member can hold any bytes a hand-edited file or a bug
// put there, so no refusal echoes one (A12).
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
	for i := range b.Members {
		if slices.ContainsFunc(b.Members[:i], func(m Member) bool { return m.Repository == b.Members[i].Repository }) {
			return fmt.Errorf("member %d: a repository listed twice", i)
		}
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
	return checkLeaving(m, seq)
}

// checkReadBack holds a member's read-back to the group that made it: a
// group binding's member read back names that group and one not read back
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
// ownership, served once proven, and, until it is cut, a member.
func checkStrategy(b *Binding) error {
	switch b.Strategy {
	case StrategyRepository:
		switch {
		case len(b.Members) != 1:
			return fmt.Errorf("a repository binding serves one repository, not %d", len(b.Members))
		case b.GitHub.Group != nil || b.GitHub.GroupIntent != nil || b.GitHub.Ownership != "" || b.GitHub.Served:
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
		case b.GitHub.Ownership == OwnershipProven && !b.GitHub.Served:
			return errors.New("a proven group binding that has not served")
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

// checkLifecycle holds the class to the drain: a draining binding has one
// of the three, an active one none.
func checkLifecycle(st BindingState, c DrainClass) error {
	switch st {
	case StateActive:
		if c != "" {
			return errors.New("a drain class on an active binding")
		}
		return nil
	case StateDraining:
		if c == "" {
			return errors.New("a draining binding has a drain class")
		}
	case StateCut, StateDeleted:
		if c == "" {
			return nil
		}
	default:
		return errors.New("an unknown state")
	}
	switch c {
	case DrainSettings, DrainRealisation, DrainPermission:
		return nil
	}
	return errors.New("an unknown drain class")
}
