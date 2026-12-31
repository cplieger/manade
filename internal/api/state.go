package api

import (
	"context"
	"net/http"
	"reflect"

	"github.com/cplieger/access"
	"github.com/cplieger/go/health/v2"
	"github.com/cplieger/go/httpwire"
	"github.com/cplieger/go/storewire"
	"github.com/cplieger/go/storewire/settingsapi"
	"github.com/cplieger/manade/internal/status"
	"github.com/cplieger/manade/internal/wire"
)

// Status says what is wrong now.
type Status interface {
	Now(ctx context.Context) ([]health.Condition, error)
}

type plainCall = httpwire.Call[httpwire.None, httpwire.None, httpwire.None, httpwire.None]

func state(o *Options) ([]httpwire.Endpoint, []httpwire.Binding) {
	owners := []*httpwire.Owner{storewire.Owner()}
	return []httpwire.Endpoint{
		{
			Name: "status.get", Method: http.MethodGet, Path: "/status", Access: scoped(access.RightView), Owners: owners, Changes: []string{listStatus},
			Summary: "Read what is wrong now", Description: "Answers what is wrong now, each as a code with its facts and since when, how many jobs run and wait, the time zone, and the version that runs. An empty list of conditions says that all is well.",
			Response: reflect.TypeFor[wire.StatusView](),
		},
		{
			Name: "status.codes.all", Method: http.MethodGet, Path: "/status/codes/all", Access: scoped(access.RightView),
			Summary: "List what can be wrong", Description: "Answers every code that a condition in status.get can have: what it means, what its id names, and its facts.",
			Response: reflect.TypeFor[health.Codes](),
		},
	}, []httpwire.Binding{
		httpwire.Bind("status.get", func(ctx context.Context, _ plainCall) (wire.StatusView, error) { return statusNow(ctx, o) }),
		httpwire.Bind("status.codes.all", func(context.Context, plainCall) (health.Codes, error) { return status.Codes, nil }),
	}
}

func statusNow(ctx context.Context, o *Options) (wire.StatusView, error) {
	now, err := o.Status.Now(ctx)
	if err != nil {
		return wire.StatusView{}, err
	}
	set, err := o.Store.Settings(ctx)
	if err != nil {
		return wire.StatusView{}, err
	}
	zone, err := o.Store.Zone(ctx)
	if err != nil {
		return wire.StatusView{}, err
	}
	snap := o.Pool.Snapshot()
	v := wire.StatusView{
		StartedAt: o.Started, Version: o.Version, TimeZone: settingsapi.ZoneName(zone), Conditions: httpwire.ConditionsOf[status.ConditionCode](ctx, now), Running: snap.Revision == set.Revision,
		Jobs: wire.JobCounts{Running: count(len(snap.Busy)), Queued: count(len(snap.Waiting))},
	}
	o.seen.look(listStatus, v)
	return v, nil
}
