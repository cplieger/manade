package store

import (
	"context"
	"fmt"
	"os"
	"time"

	"github.com/cplieger/bolttable/v2"
	"github.com/cplieger/go/filesafe"
	"github.com/cplieger/manade/internal/host/platform"
)

// writeLease is how long the store's writes may keep failing before it
// reads unhealthy, so one failed commit that the next write
// clears is no fault; a test seam.
var writeLease = 2 * time.Minute

// Update runs fn in one write transaction on the open file; ErrClosed
// before Open.
func (s *Store) Update(ctx context.Context, fn func(*bolttable.Tx) error) error {
	live, err := s.handle()
	if err != nil {
		return err
	}
	return closedAs(live.Update(ctx, fn))
}

// writes answers the handle's write record, empty before Open.
func (s *Store) writes() bolttable.WriteRecord {
	if s.live == nil {
		return bolttable.WriteRecord{}
	}
	return s.live.WriteHealth().Record()
}

// Healthy reports false while the open is fenced, and once the store's
// writes have failed for longer than writeLease with none committed since.
func (s *Store) Healthy() bool {
	rec := s.writes()
	return !rec.Fenced && (!rec.Failing || time.Since(rec.FirstFailed) <= writeLease)
}

// WriteFailures counts the writes whose commit failed since New.
func (s *Store) WriteFailures() uint64 { return s.writes().Failures }

// Size answers the file's size in bytes. Its error names what failed and
// the operating system's reason, never the path, which the operator
// configured.
func (s *Store) Size() (int64, error) {
	fi, err := os.Stat(s.path)
	if err != nil {
		return 0, fmt.Errorf("store: the file's size cannot be read: %w", filesafe.ReduceOSError(err))
	}
	return fi.Size(), nil
}

// VolumeFree answers the bytes free to the control plane on the
// filesystem holding the file.
func (s *Store) VolumeFree() (uint64, error) {
	u, err := platform.DataUsage(s.dir)
	return u.Free, err
}
