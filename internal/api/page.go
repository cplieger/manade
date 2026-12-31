package api

import (
	"context"
	"slices"
	"strings"

	"github.com/cplieger/go/httpwire"
	"github.com/cplieger/manade/internal/store"
)

// offered is the page of all that c asks for, each as view shows it, with what can be
// done with it where the call asks for that.
func offered[R, V, P, Q, B, H any](ctx context.Context, c httpwire.Call[P, Q, B, H], row string, all []R, place func(*R) string, ask bool, offer func(*R, context.Context) error, view func(*R) V) (httpwire.List[V], error) {
	rows, err := page(c, row, all, place)
	out := httpwire.List[V]{Items: make([]V, len(rows.Items)), NextCursor: rows.NextCursor, PrevCursor: rows.PrevCursor, Offset: rows.Offset, Total: rows.Total}
	for i := range rows.Items {
		if ask && err == nil {
			err = offer(&rows.Items[i], ctx)
		}
		out.Items[i] = view(&rows.Items[i])
	}
	return out, err
}

// filter is a filter of a list that is read whole: its name, what somebody asks for, empty
// for all, and what a row has there, "" for nothing.
type filter[R any] struct {
	of   func(*R) string
	name string
	want []string
}

// narrowed answers the rows of all that found finds and that the filters take, and with
// count the numbers behind them.
func narrowed[R any](all []R, found func(*R) bool, filters []filter[R], count bool) (rows []R, counts httpwire.Counted) {
	s := newSieve(filters)
	for i := range all {
		if r := &all[i]; found(r) && s.takes(r) {
			rows = append(rows, *r)
		}
	}
	if count {
		counts = s.counts()
	}
	return rows, counts
}

// sieve takes the rows that have one of what each filter asks for. For each value of a
// filter it counts the rows that there would be with that one alone in place of the
// filter's own.
type sieve[R any] struct {
	// first reports whether r is the first to count for a value of a filter, where several
	// rows are one in the list. Nil counts them all.
	first   func(r *R, filter, value string) bool
	filters []filter[R]
	want    store.Wanted
	behind  []map[string]int64
}

func newSieve[R any](filters []filter[R]) *sieve[R] {
	s := &sieve[R]{filters: filters, want: make(store.Wanted, len(filters)), behind: make([]map[string]int64, len(filters))}
	for i := range filters {
		s.want[i], s.behind[i] = filters[i].want, map[string]int64{}
	}
	return s
}

func (s *sieve[R]) takes(r *R) bool {
	values := make([]string, len(s.filters))
	for i := range s.filters {
		values[i] = s.filters[i].of(r)
	}
	in, behind := s.want.Take(values)
	for _, i := range behind {
		if v := values[i]; v != "" && (s.first == nil || s.first(r, s.filters[i].name, v)) {
			s.behind[i][v]++
		}
	}
	return in
}

func (s *sieve[R]) counts() (out httpwire.Counted) {
	for i, rows := range s.behind {
		out.Count(s.filters[i].name, rows)
	}
	return out
}

// The filters that several lists have, and the fields that a search looks through.
const (
	byAccount     = "account"
	byRepository  = "repository"
	byProfile     = "profile"
	byHost        = "host"
	fieldAccounts = "accounts"
)

// searchedJobs are the fields of a job that a search looks through.
var searchedJobs = []string{byRepository, "job", "workflow"}

// texts are the values of a filter.
func texts[T ~string](all []T) []string {
	out := make([]string, len(all))
	for i, v := range all {
		out[i] = string(v)
	}
	return out
}

// accountIn is the account of the repository "owner/name", by its name.
func accountIn(repository string) string {
	owner, _, _ := strings.Cut(repository, "/")
	return owner
}

// page is one page of all, which place sorts. A marker is the place of a row, so a row that
// comes or goes between two pages moves no other one to another page.
func page[T, P, Q, B, H any](c httpwire.Call[P, Q, B, H], row string, all []T, place func(*T) string) (out httpwire.List[T], err error) {
	pos, backward, err := c.OpenCursor([]byte(row))
	if err != nil {
		return out, err
	}
	slices.SortFunc(all, func(a, b T) int { return strings.Compare(place(&a), place(&b)) })
	from := 0
	if pos != nil {
		at, found := slices.BinarySearchFunc(all, string(pos), func(r T, at string) int { return strings.Compare(place(&r), at) })
		if from = at; found && !backward {
			from++
		}
	}
	if backward { // the first page where fewer come before
		from = max(0, from-c.Limit)
	}
	to := min(from+c.Limit, len(all))
	out.Items, out.Offset, out.Total = all[from:to], int64(from), int64(len(all))
	if to < len(all) {
		if out.NextCursor, err = c.SealNext([]byte(place(&all[to-1]))); err != nil {
			return out, err
		}
	}
	if from == len(all) && from > 0 { // what came after has gone since
		out.PrevCursor, err = c.SealPrev([]byte(place(&all[from-1]) + "\x00"))
	} else if from > 0 {
		out.PrevCursor, err = c.SealPrev([]byte(place(&all[from])))
	}
	return out, err
}
