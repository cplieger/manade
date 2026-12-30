package api

import (
	"context"
	"net/http"
	"reflect"
	"strings"
	"sync/atomic"
	"time"

	"github.com/cplieger/go/httpwire"
	"github.com/cplieger/go/sqlitestore"
)

// The lists a page hears of when they change, beside those that the store says itself.
const (
	listHosts        = "hosts"
	listProfiles     = "profiles"
	listRepositories = "repositories"
	listConnections  = "connections"
	listJobs         = "jobs"
	listStatus       = "status"
)

const (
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

// ServeHTTP answers a call, and notes who listens.
func (a *API) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	if strings.HasPrefix(r.URL.Path, prefix+"/lists/") {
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

// Watch tells the open pages which list has changed, until ctx ends. The history says so
// itself with each save. What the other lists show comes from the settings, from GitHub,
// from the machines and from the clock, so Watch reads each as its call does, and one that
// shows something else than a moment ago has changed. It looks only while somebody listens:
// whoever begins to then hears once that every list has changed.
func (a *API) Watch(ctx context.Context) {
	defer a.o.Store.DB().OnSaved(func(saved []sqlitestore.Change) {
		for i := range saved {
			a.Moved(saved[i].Kind)
		}
	})()
	was := map[string]any{}
	tick := time.NewTicker(lookEvery)
	defer tick.Stop()
	for {
		if a.listening() {
			a.look(ctx, was)
		} else {
			clear(was) // a list read from now on can be another one, and as before at the next look
		}
		select {
		case <-ctx.Done():
			return
		case <-tick.C:
		}
	}
}

// look tells which list shows something else than was, and keeps what it shows now.
func (a *API) look(ctx context.Context, was map[string]any) {
	for list, read := range a.o.shown() {
		now, err := read(ctx)
		if err != nil { // whoever reads the list hears of it
			continue
		}
		if !reflect.DeepEqual(was[list], now) {
			a.Moved(list)
			was[list] = now
		}
	}
}

// shown is what each list shows, for whoever may do everything.
func (o *Options) shown() map[string]func(context.Context) (any, error) {
	return map[string]func(context.Context) (any, error){
		listHosts:        func(ctx context.Context) (any, error) { return hostViews(ctx, o) },
		listProfiles:     func(ctx context.Context) (any, error) { return profileViews(ctx, o) },
		listRepositories: func(ctx context.Context) (any, error) { return repositoryViews(ctx, o) },
		listConnections:  func(ctx context.Context) (any, error) { return views(ctx, o) },
		listJobs:         func(ctx context.Context) (any, error) { return openJobs(ctx, o) },
		listStatus:       func(ctx context.Context) (any, error) { return statusNow(ctx, o) },
	}
}
