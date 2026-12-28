package api

import (
	"encoding/binary"

	"github.com/cplieger/go/httpwire"
)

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
