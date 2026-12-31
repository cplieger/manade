package api

import (
	"context"
	"net/http"
	"reflect"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/cplieger/go/httpwire"
)

// The lists a page hears of when they change, beside those that the store says itself.
const (
	listHosts        = "hosts"
	listProfiles     = "profiles"
	listRepositories = "repositories"
	listAccounts     = "accounts"
	listConnections  = "connections"
	listJobs         = "jobs"
	listStatus       = "status"
	// listToday changes with each day, in every time zone, and with the one of the settings.
	listToday = "today"
)

// Test seams.
var (
	// lookEvery is how often Watch looks, and so how late a page can hear of a change.
	lookEvery = time.Second
	// listensFor is how long somebody who asks again and again, in place of holding a line
	// open, counts as listening.
	listensFor = time.Minute
)

// API are the calls, and what tells the open pages which list has changed.
type API struct {
	*httpwire.API
	o *Options
	// open is how many ask for the lists now, and asked when the last one ended.
	open  atomic.Int64
	asked atomic.Int64
}

// ServeHTTP answers a call, and notes who listens. Whoever begins to hears of what has
// changed while nobody did.
func (a *API) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	if strings.HasPrefix(r.URL.Path, prefix+"/lists/") {
		if !a.listening() {
			a.look(r.Context())
		}
		a.open.Add(1)
		defer func() {
			a.asked.Store(time.Now().UnixNano())
			a.open.Add(-1)
		}()
	}
	a.API.ServeHTTP(w, r)
}

func (a *API) listening() bool {
	return a.open.Load() > 0 || time.Since(time.Unix(0, a.asked.Load())) < listensFor
}

// Watch looks at the lists while somebody listens, until ctx ends. What they show comes from
// the settings, from GitHub, from the machines and from the clock, so each is read as its
// call reads it, which tells the open pages of a change.
func (a *API) Watch(ctx context.Context) {
	if a.o.Store.Fault() != nil {
		return
	}
	tick := time.NewTicker(lookEvery)
	defer tick.Stop()
	for {
		if a.listening() {
			a.look(ctx)
		}
		select {
		case <-ctx.Done():
			return
		case <-tick.C:
		}
	}
}

// look reads each list. One that can be read no more has changed too: whoever has it open
// reads it, and hears why.
func (a *API) look(ctx context.Context) {
	for list, err := range map[string]error{
		listHosts:        fault(hostViews(ctx, a.o)),
		listProfiles:     fault(profileViews(ctx, a.o)),
		listRepositories: fault(repositoryViews(ctx, a.o)),
		listAccounts:     fault(accountViews(ctx, a.o)),
		listConnections:  fault(views(ctx, a.o)),
		listJobs:         fault(openJobs(ctx, a.o)),
		listStatus:       fault(statusNow(ctx, a.o)),
	} {
		if err != nil && ctx.Err() == nil {
			a.o.seen.look(list, "not to be read")
		}
	}
	zone, err := a.o.Store.Zone(ctx)
	if err != nil {
		return // the lists above say it
	}
	a.o.seen.look(listToday, [2]string{time.Now().UTC().Truncate(15 * time.Minute).String(), zone.String()}) // midnight is at one of these everywhere
}

func fault[T any](_ T, err error) error { return err }

// seen is what each list showed when it was read last.
type seen struct {
	moved func(list string, persons ...string)
	was   map[string]any
	mu    sync.Mutex
}

// look tells the open pages that list has changed where now is something else than before.
// Every read comes by here: one that shows what is over a moment later would else have the
// version of what was before it and is there again.
func (s *seen) look(list string, now any) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if !reflect.DeepEqual(s.was[list], now) {
		s.was[list] = now
		s.moved(list)
	}
}

// saw is look for the rows of a list, of which the caller goes on to sort and change its
// own.
func saw[R any](o *Options, list string, rows []R) []R {
	o.seen.look(list, slices.Clone(rows))
	return rows
}
