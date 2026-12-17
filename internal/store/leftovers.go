package store

import (
	"context"
	"errors"
	"slices"
	"time"

	"github.com/cplieger/bolttable/v2"
	"github.com/cplieger/bolttable/v2/ordkey"
	"github.com/cplieger/manade/internal/forge"
)

// LeftoverKind is the kind of GitHub object a leftover records.
type LeftoverKind string

// The leftover kinds.
const (
	LeftoverGroup    LeftoverKind = "group"
	LeftoverScaleSet LeftoverKind = "scale_set"
	LeftoverRunner   LeftoverKind = "runner"
)

// LeftoverCause is why manade keeps a leftover rather than the object.
type LeftoverCause string

// The leftover causes.
const (
	// LeftoverCreateAmbiguous is an object an unanswered create may have
	// made, which no recorded ID proves manade's.
	LeftoverCreateAmbiguous LeftoverCause = "create_ambiguous"
	// LeftoverLeftOnGitHub is an object manade owned and could not delete.
	LeftoverLeftOnGitHub LeftoverCause = "left_on_github"
)

// Leftover is one row of realise.leftovers: a GitHub object manade cannot
// prove is its own or could not delete (design §9.5 "Leftovers"). No
// live-ownership path reads it, and it outlives its binding and account.
type Leftover struct {
	Since      time.Time         `json:"since"`
	Facts      map[string]string `json:"facts,omitempty"`
	Repository *forge.ID         `json:"repository,omitempty"`
	Account    forge.ID          `json:"account"`
	ID         string            `json:"id"`
	Forge      forge.Kind        `json:"forge"`
	Kind       LeftoverKind      `json:"kind"`
	Name       string            `json:"name"`
	// Target is the registration target or organisation the object sits in.
	Target   string        `json:"target"`
	Binding  string        `json:"binding"`
	Profile  string        `json:"profile"`
	Cause    LeftoverCause `json:"cause"`
	ObjectID int64         `json:"object_id"`
}

// PutLeftover records l, replacing the row of its ID; a malformed row is
// refused and writes nothing.
func (s *Store) PutLeftover(ctx context.Context, l *Leftover) error {
	if err := checkLeftover(l); err != nil {
		return err
	}
	return s.Update(ctx, func(tx *bolttable.Tx) error { return leftovers.Put(tx, []byte(l.ID), l) })
}

// Leftovers answers every leftover, ordered by ID.
func (s *Store) Leftovers(ctx context.Context) ([]Leftover, error) {
	var out []Leftover
	err := s.view(ctx, func(r *bolttable.ReadTx) error {
		return leftovers.Scan(r, bolttable.Range{}, func(_ []byte, v *Leftover) (bool, error) {
			out = append(out, *v)
			return true, nil
		})
	})
	return out, err
}

// checkLeftover answers the first rule l breaks, in fixed text like
// checkBinding's.
func checkLeftover(l *Leftover) error {
	bad := func(what string) error { return errors.New("store: leftover: " + what) }
	switch {
	case l.ID == "":
		return bad("no ID")
	case !forge.Known(l.Forge) || l.Account.Forge != l.Forge || (l.Repository != nil && l.Repository.Forge != l.Forge):
		return bad("an identity of another forge")
	case l.ObjectID <= 0:
		return bad("no object ID")
	case l.Since.IsZero():
		return bad("no time")
	}
	switch l.Kind {
	case LeftoverGroup, LeftoverScaleSet, LeftoverRunner:
	default:
		return bad("an unknown kind")
	}
	switch l.Cause {
	case LeftoverCreateAmbiguous, LeftoverLeftOnGitHub:
	default:
		return bad("an unknown cause")
	}
	return nil
}

// DrainJobs is one row of realise.drain_jobs: the jobs still queued before
// a draining binding's start, or a leaving member's, that a queue read saw
// (design §9.7). Each read replaces it whole.
type DrainJobs struct {
	ReadAt time.Time `json:"read_at"`
	// Since is the binding's own sample's drain start, the binding's Since.
	Since time.Time `json:"since,omitzero"`
	// Member is the leaving member's repository; nil for the binding's own.
	Member  *forge.ID `json:"member,omitempty"`
	Binding string    `json:"binding"`
	JobIDs  []int64   `json:"job_ids"`
	// LeavingSeq is a leaving member's sample's departure sequence, the
	// member's LeavingSeq.
	LeavingSeq uint64 `json:"leaving_seq,omitempty"`
}

// drainJobsKey keys j by its binding, the binding's own row first.
func drainJobsKey(j *DrainJobs) []byte {
	k := ordkey.AppendString(nil, j.Binding)
	if j.Member != nil {
		k = ordkey.AppendString(k, j.Member.String())
	}
	return k
}

// PutDrainJobs records j, replacing the row of its binding and member, in
// a transaction that refuses it unless it is the current drain's: the
// binding draining since j.Since, or j.Member leaving under j.LeavingSeq, so
// a read taken before a restore or a re-grant never lands on the next drain
// (design §9.5 "A departure's sequence").
func (s *Store) PutDrainJobs(ctx context.Context, j *DrainJobs) error {
	if j.Binding == "" || j.ReadAt.IsZero() {
		return errors.New("store: drain jobs need their binding and read time")
	}
	return s.Update(ctx, func(tx *bolttable.Tx) error {
		b, _, err := bindings.Get(tx.Read(), []byte(j.Binding))
		if err != nil {
			return err
		}
		if !b.drains(j) {
			return errors.New("store: drain jobs of another drain")
		}
		return drainJobs.Put(tx, drainJobsKey(j), j)
	})
}

// drains reports whether j samples b's current drain: b draining since
// j.Since, or j.Member leaving b under j.LeavingSeq.
func (b *Binding) drains(j *DrainJobs) bool {
	if b.State != StateDraining {
		return false
	}
	if j.Member == nil {
		return j.LeavingSeq == 0 && j.Since.Equal(b.Since)
	}
	i := slices.IndexFunc(b.Members, func(m Member) bool { return m.Repository == *j.Member })
	return i >= 0 && j.Since.IsZero() && b.Members[i].Departure == DepartureSettings && b.Members[i].LeavingSeq == j.LeavingSeq
}

// DrainJobs answers the drain jobs of the binding id: its own row first,
// then each leaving member's.
func (s *Store) DrainJobs(ctx context.Context, id string) ([]DrainJobs, error) {
	var out []DrainJobs
	err := s.view(ctx, func(r *bolttable.ReadTx) error {
		return drainJobs.Scan(r, bolttable.Range{Prefix: ordkey.AppendString(nil, id)}, func(_ []byte, v *DrainJobs) (bool, error) {
			out = append(out, *v)
			return true, nil
		})
	})
	return out, err
}
