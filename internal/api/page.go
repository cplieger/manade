package api

import (
	"context"
	"slices"
	"strings"

	"github.com/cplieger/go/httpwire"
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
