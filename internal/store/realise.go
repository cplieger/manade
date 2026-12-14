package store

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"github.com/cplieger/bolttable"
	"github.com/cplieger/manade/internal/forge"
)

// Derived is what every derived row was computed from: the settings
// revision and the derive's sequence, which a derive after an account pass
// advances at the same revision.
type Derived struct {
	Revision uint64 `json:"revision"`
	Sequence uint64 `json:"sequence"`
}

// derivedKey is Derived's key in meta.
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
	DrainOwner       DrainClass = "owner"
)

// Binding is one row of realise.bindings: one scale set with its account,
// profile and the repositories it serves.
type Binding struct {
	Facts      map[string]string `json:"facts,omitempty"`
	GitHub     GitHubObjects     `json:"github"`
	Since      time.Time         `json:"since"`
	ReadBackAt time.Time         `json:"read_back_at,omitzero"`
	Account    forge.ID          `json:"account"`
	ID         string            `json:"id"`
	Forge      forge.Kind        `json:"forge"`
	Profile    string            `json:"profile"`
	Strategy   Strategy          `json:"strategy"`
	State      BindingState      `json:"state"`
	Cause      string            `json:"cause,omitempty"`
	DrainClass DrainClass        `json:"drain_class,omitempty"`
	// Snapshot is the profile's definition at Revision, which a draining
	// binding keeps so its runners start under it after the profile changes.
	Snapshot json.RawMessage `json:"profile_snapshot,omitempty"`
	Members  []Member        `json:"members"`
	Revision uint64          `json:"revision"`
}

// Member is one repository a binding serves.
type Member struct {
	WrittenAt  time.Time `json:"written_at,omitzero"`
	ReadBackAt time.Time `json:"read_back_at,omitzero"`
	// LeavingSince is a leaving member's drain start, zero until recorded.
	LeavingSince time.Time `json:"leaving_since,omitzero"`
	// DrainStart is the member's start while its binding drains, zero
	// until recorded or where its class records none.
	DrainStart time.Time `json:"drain_start,omitzero"`
	Repository forge.ID  `json:"repository"`
	// Leaving is the class of what drops the member from a group binding
	// that stays desired: settings or owner; empty for a member staying.
	Leaving DrainClass `json:"leaving,omitempty"`
}

// GitHubObjects is what GitHub's adapter recorded for a binding.
type GitHubObjects struct {
	ScaleSet       *ScaleSetRef    `json:"scale_set,omitempty"`
	Group          *RunnerGroup    `json:"group,omitempty"`
	GroupIntent    *GroupIntent    `json:"group_intent,omitempty"`
	ScaleSetIntent *ScaleSetIntent `json:"scale_set_intent,omitempty"`
}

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
// TemporaryName, which only this intent knows, then renamed to Name.
type GroupIntent struct {
	At            time.Time `json:"at"`
	Name          string    `json:"name"`
	TemporaryName string    `json:"temporary_name"`
	ID            int64     `json:"id,omitzero"`
}

// ScaleSetIntent is a scale set create outstanding. GitHubDate is the Date
// header of the lookup before the create: a set found later is this
// intent's only when GitHub created it at or after that time, less a margin.
type ScaleSetIntent struct {
	At         time.Time `json:"at"`
	GitHubDate time.Time `json:"github_date"`
	Name       string    `json:"name"`
}

// Bindings answers the committed derive and every binding row, ordered by
// ID; the zero Derived before any derive.
func (s *Store) Bindings(ctx context.Context) (Derived, []Binding, error) {
	var d Derived
	var out []Binding
	err := s.view(ctx, func(r *bolttable.ReadTx) error {
		var err error
		if d, err = readDerived(r); err != nil {
			return err
		}
		return bindings.Scan(r, bolttable.Range{}, func(_ []byte, v *Binding) (bool, error) {
			out = append(out, *v)
			return true, nil
		})
	})
	return d, out, err
}

// CommitDerive records d and writes rows, each replacing the row of its ID,
// in one transaction. d must take the next sequence at no older a revision
// (ErrDeriveOutOfTurn otherwise), and every row must be well formed; a
// refusal writes nothing.
func (s *Store) CommitDerive(ctx context.Context, d Derived, rows []Binding) error {
	for i := range rows {
		if err := checkBinding(&rows[i]); err != nil {
			return err
		}
	}
	return s.update(ctx, func(tx *bolttable.Tx) error { return commitDerive(tx, d, rows) })
}

func commitDerive(tx *bolttable.Tx, d Derived, rows []Binding) error {
	cur, err := readDerived(tx.Read())
	if err != nil {
		return err
	}
	if d.Sequence != cur.Sequence+1 || d.Revision < cur.Revision {
		return fmt.Errorf("%w: revision %d sequence %d after revision %d sequence %d",
			ErrDeriveOutOfTurn, d.Revision, d.Sequence, cur.Revision, cur.Sequence)
	}
	v, err := json.Marshal(d)
	if err != nil {
		return err
	}
	raw := json.RawMessage(v)
	if err := meta.Put(tx, derivedKey, &raw); err != nil {
		return err
	}
	for i := range rows {
		if err := bindings.Put(tx, []byte(rows[i].ID), &rows[i]); err != nil {
			return err
		}
	}
	return nil
}

func readDerived(r *bolttable.ReadTx) (Derived, error) {
	raw, found, err := meta.Get(r, derivedKey)
	if err != nil || !found {
		return Derived{}, err
	}
	var d Derived
	if err := json.Unmarshal(raw, &d); err != nil {
		return Derived{}, fmt.Errorf("%w: meta %s: %w", bolttable.ErrCorrupt, derivedKey, err)
	}
	return d, nil
}

func checkBinding(b *Binding) error {
	bad := func(what string) error { return fmt.Errorf("store: binding %q: %s", b.ID, what) }
	switch {
	case b.ID == "":
		return bad("no ID")
	case b.Profile == "":
		return bad("no profile")
	case !forge.Known(b.Forge):
		return bad(fmt.Sprintf("forge %q", b.Forge))
	case b.Account.Forge != b.Forge:
		return bad(fmt.Sprintf("account %q is not of forge %q", b.Account.String(), b.Forge))
	}
	if err := checkLifecycle(b.State, b.DrainClass); err != nil {
		return bad(err.Error())
	}
	for i := range b.Members {
		m := &b.Members[i]
		if m.Repository.Forge != b.Forge {
			return bad(fmt.Sprintf("member %d's repository is not of forge %q", i, b.Forge))
		}
		if err := checkLeaving(b.Strategy, m); err != nil {
			return bad(fmt.Sprintf("member %d: %v", i, err))
		}
	}
	switch b.Strategy {
	case StrategyRepository:
		if len(b.Members) != 1 {
			return bad(fmt.Sprintf("a repository binding serves one repository, not %d", len(b.Members)))
		}
		if b.GitHub.Group != nil || b.GitHub.GroupIntent != nil {
			return bad("a repository binding has no runner group")
		}
	case StrategyGroup:
	default:
		return bad(fmt.Sprintf("strategy %q", b.Strategy))
	}
	return nil
}

func checkLeaving(s Strategy, m *Member) error {
	switch m.Leaving {
	case "":
		if !m.LeavingSince.IsZero() {
			return errors.New("a leaving time on a member not leaving")
		}
		return nil
	case DrainSettings, DrainOwner:
		if s != StrategyGroup {
			return errors.New("only a group binding's member leaves it")
		}
		return nil
	}
	return fmt.Errorf("leaving class %q", m.Leaving)
}

// checkLifecycle holds the class to the drain: a draining binding has one
// of the three, an active one none.
func checkLifecycle(st BindingState, c DrainClass) error {
	switch st {
	case StateActive:
		if c != "" {
			return fmt.Errorf("an active binding has no drain class, not %q", c)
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
		return fmt.Errorf("state %q", st)
	}
	switch c {
	case DrainSettings, DrainRealisation, DrainOwner:
		return nil
	}
	return fmt.Errorf("drain class %q", c)
}
