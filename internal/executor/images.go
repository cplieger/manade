package executor

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"slices"
)

// Fetch brings the job images up to date, one after the other. A runner uses
// the image that was there when it was ordered; a new one counts from the next
// order on. An image that cannot be fetched keeps the one the daemon has.
func (e *Executor) Fetch(ctx context.Context) error {
	var all []error
	for _, name := range slices.Sorted(maps.Keys(e.cfg.Images)) {
		ref := e.cfg.Images[name]
		pull := e.docker.PullImage(ctx, ref, "")
		img, found, err := e.docker.InspectImage(ctx, ref)
		if err == nil && !found {
			err = errors.New("the daemon does not have it")
		}
		if err != nil || pull != nil {
			all = append(all, fmt.Errorf("image %s: %w", name, errors.Join(pull, err)))
		}
		e.mu.Lock()
		if err == nil && e.images[name] != img.ID {
			e.images[name] = img.ID
			e.touch()
		}
		e.mu.Unlock()
	}
	return errors.Join(all...)
}
