package settings

import (
	"slices"
	"testing"

	"github.com/cplieger/go/errcode"
	"github.com/cplieger/manade/internal/config"
)

// A finding that is new is refused, also where its rule names no field the save has
// changed.
func TestANewFindingIsRefused(t *testing.T) {
	t.Parallel()
	of := func(path string, on ...string) config.Finding {
		return config.Finding{Field: errcode.Field{Path: path, Code: errcode.FieldRange}, RestsOn: on}
	}
	old, other := of("pool.name", "pool.name"), of("history.runs_days", "history.runs_days")
	got := refused([]config.Finding{old}, []config.Finding{old, other}, []string{"log.level"})
	if want := (errcode.FieldErrors{other.Field}); !slices.Equal(got, want) {
		t.Errorf("refused = %v, want %v", got, want)
	}
	if got := refused([]config.Finding{old}, []config.Finding{old}, []string{"pool.name"}); len(got) != 1 {
		t.Errorf("an old fault where it is touched: %v, want it refused", got)
	}
}
