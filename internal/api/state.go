package api

import (
	"context"
	"net/http"
	"reflect"

	"github.com/cplieger/access"
	"github.com/cplieger/go/health/v2"
	"github.com/cplieger/go/httpwire"
	"github.com/cplieger/go/storewire/settingsapi"
	"github.com/cplieger/manade/internal/status"
	"github.com/cplieger/manade/internal/wire"
)

// Status says what is wrong now.
type Status interface {
	// Now answers also while the store cannot be read, and names that.
	Now(ctx context.Context) ([]health.Condition, map[string][]string)
}

type plainCall = httpwire.Call[httpwire.None, httpwire.None, httpwire.None, httpwire.None]

func state(o *Options) ([]httpwire.Endpoint, []httpwire.Binding) {
	return []httpwire.Endpoint{
		{
			Name: "status.get", Method: http.MethodGet, Path: "/status", Access: scoped(access.RightView), Changes: []string{listStatus},
			Summary: "Read what is wrong now", Description: "Answers what is wrong now, each as a code with its facts and since when, how many jobs run and wait, the time zone, and the version that runs. An empty list of conditions says that all is well. It answers also where the store does not open, without what stands in it, and names that among the conditions.",
			Response: reflect.TypeFor[wire.StatusView](),
		},
		{
			Name: "status.codes.all", Method: http.MethodGet, Path: "/status/codes/all", Access: scoped(access.RightView),
			Summary: "List what can be wrong", Description: "Answers every code that a condition in status.get can have: what it means, what its id names, and its facts.",
			Response: reflect.TypeFor[health.Codes](),
		},
	}, []httpwire.Binding{
		httpwire.Bind("status.get", func(ctx context.Context, _ plainCall) (wire.StatusView, error) { return statusNow(ctx, o), nil }),
		httpwire.Bind("status.codes.all", func(context.Context, plainCall) (health.Codes, error) { return status.Codes, nil }),
	}
}

func statusNow(ctx context.Context, o *Options) wire.StatusView {
	now, _ := o.Status.Now(ctx)
	v := wire.StatusView{StartedAt: o.Started, Version: o.Version, Conditions: httpwire.ConditionsOf[status.ConditionCode](ctx, now)}
	if o.Pool != nil {
		snap := o.Pool.Snapshot()
		v.Jobs = &wire.JobCounts{Running: count(len(snap.Busy)), Queued: count(len(snap.Waiting))}
		if set, err := o.Store.Settings(ctx); err == nil {
			v.Running = snap.Revision == set.Revision
		}
	}
	if zone, err := o.Store.Zone(ctx); err == nil {
		v.TimeZone = settingsapi.ZoneName(zone)
	}
	o.seen.look(listStatus, v)
	return v
}
