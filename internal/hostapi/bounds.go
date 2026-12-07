package hostapi

import (
	"math"
	"time"
)

// maxSafe is the largest integer a JSON number holds exactly in a
// JavaScript or float64 reader (RFC 8259 section 6).
const maxSafe = 1<<53 - 1

// Count is a non-negative counter or tally.
type Count int64

// Range bounds a Count to the integers a JSON number holds exactly.
func (Count) Range() (lo, hi int64) { return 0, maxSafe }

// CountOf answers n as a Count, capped at the largest value Count holds on
// the wire.
func CountOf(n uint64) Count { return Count(min(n, maxSafe)) }

// Uint64 answers c as a uint64, a negative c, which no host sends, as 0.
func (c Count) Uint64() uint64 {
	if c < 0 {
		return 0
	}
	return uint64(c)
}

// Quantity is a non-negative amount of a unit its field names: milli-CPUs,
// processes, addresses or runners.
type Quantity int64

// Range bounds a Quantity to the integers a JSON number holds exactly.
func (Quantity) Range() (lo, hi int64) { return 0, maxSafe }

// Bytes is a size in bytes.
type Bytes int64

// Range bounds Bytes to the integers a JSON number holds exactly.
func (Bytes) Range() (lo, hi int64) { return 0, maxSafe }

// BytesOf answers n as Bytes, capped at the largest value Bytes holds on the
// wire.
func BytesOf(n uint64) Bytes { return Bytes(min(n, maxSafe)) }

// Millis is a duration in whole milliseconds, the form durations cross the
// wire in.
type Millis int64

// Range bounds Millis to the integers a JSON number holds exactly.
func (Millis) Range() (lo, hi int64) { return 0, maxSafe }

// MillisOf answers d in whole milliseconds, a negative d as 0.
func MillisOf(d time.Duration) Millis { return Millis(max(0, d.Milliseconds())) }

// Duration answers m as a time.Duration.
func (m Millis) Duration() time.Duration { return time.Duration(m) * time.Millisecond }

// Revision is a settings revision.
type Revision int64

// Range bounds a Revision to the integers a JSON number holds exactly.
func (Revision) Range() (lo, hi int64) { return 0, maxSafe }

// RunnerID is the forge's ID of a registered runner; 0 is none.
type RunnerID int64

// Range bounds a RunnerID to the integers a JSON number holds exactly.
func (RunnerID) Range() (lo, hi int64) { return 0, maxSafe }

// ExitCode is a container's exit status as Docker reports it.
type ExitCode int

// Range bounds an ExitCode to Docker's 32-bit status.
func (ExitCode) Range() (lo, hi int64) { return math.MinInt32, math.MaxInt32 }
