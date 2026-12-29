package api

import (
	"context"
	"encoding/binary"

	"github.com/cplieger/go/httpwire"
)

// offered is the page of all that c asks for, each as view shows it, with what can be
// done with it where the call asks for that.
func offered[R, V, P, Q, B, H any](ctx context.Context, c httpwire.Call[P, Q, B, H], row string, all []R, ask bool, offer func(*R, context.Context) error, view func(*R) V) (httpwire.List[V], error) {
	rows, err := page(c, row, all)
	out := httpwire.List[V]{Items: make([]V, len(rows.Items)), NextCursor: rows.NextCursor, PrevCursor: rows.PrevCursor, Offset: rows.Offset, Total: rows.Total}
	for i := range rows.Items {
		if ask && err == nil {
			err = offer(&rows.Items[i], ctx)
		}
		out.Items[i] = view(&rows.Items[i])
	}
	return out, err
}

// page is one page of all, a list that is at hand whole. Its marker is the place in the
// list, so a list that changes between two pages can show an item twice or not at all.
func page[T, P, Q, B, H any](c httpwire.Call[P, Q, B, H], row string, all []T) (out httpwire.List[T], err error) {
	pos, backward, err := c.OpenCursor([]byte(row))
	if err != nil {
		return out, err
	}
	at := 0
	if len(pos) == 8 {
		at = min(int(binary.BigEndian.Uint64(pos)), len(all)) //nolint:gosec // G115: this function sealed it
	}
	from, to := at, min(at+c.Limit, len(all))
	if backward {
		from, to = max(0, at-c.Limit), at
	}
	mark := func(at int) []byte { return binary.BigEndian.AppendUint64(nil, uint64(at)) } //nolint:gosec // G115: a place in a list
	if to < len(all) {
		if out.NextCursor, err = c.SealNext(mark(to)); err != nil {
			return out, err
		}
	}
	if from > 0 {
		if out.PrevCursor, err = c.SealPrev(mark(from)); err != nil {
			return out, err
		}
	}
	out.Items, out.Offset, out.Total = all[from:to], int64(from), int64(len(all))
	return out, nil
}
