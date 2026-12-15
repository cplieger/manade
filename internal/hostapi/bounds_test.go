package hostapi_test

import (
	"math"
	"testing"

	"github.com/cplieger/go/jsonx"
	"github.com/cplieger/manade/internal/hostapi"
)

func TestCountsStayInsideTheWireBound(t *testing.T) {
	t.Run("a count past 2^53-1 crosses as 2^53-1", func(t *testing.T) {
		if got := hostapi.CountOf(math.MaxUint64); got != jsonx.MaxSafeInteger {
			t.Errorf("CountOf(MaxUint64) = %d, want %d", got, jsonx.MaxSafeInteger)
		}
	})
	t.Run("a count inside the bound is unchanged", func(t *testing.T) {
		if got := hostapi.CountOf(7); got != 7 {
			t.Errorf("CountOf(7) = %d, want 7", got)
		}
	})
	t.Run("a negative count from a peer reads as 0", func(t *testing.T) {
		if got := hostapi.Count(-3).Uint64(); got != 0 {
			t.Errorf("Count(-3).Uint64() = %d, want 0", got)
		}
	})
}
