package api

import (
	"context"
	"net/http"
	"reflect"

	"github.com/cplieger/access"
	"github.com/cplieger/go/core/errcode"
	"github.com/cplieger/go/httpwire"
	"github.com/cplieger/go/storewire"
	"github.com/cplieger/manade/internal/codes"
	"github.com/cplieger/manade/internal/config"
	"github.com/cplieger/manade/internal/store"
	"github.com/cplieger/manade/internal/wire"
)

// hostHistory are the calls for what happened to a machine.
func hostHistory(o *Options) ([]httpwire.Endpoint, []httpwire.Binding) {
	params, unknown, owners := reflect.TypeFor[wire.HostParams](), []errcode.Code{codes.HostUnknown}, []*httpwire.Owner{storewire.Owner()}
	return []httpwire.Endpoint{
		{
			Name: "hosts.events", Method: http.MethodGet, Path: "/hosts/{name}/events", Access: scoped(access.RightView), List: true, Changes: []string{store.ListHostEvents, listHosts},
			Summary: "List what happened to a machine", Description: "Answers when a machine took jobs and when it did not, and why, its restarts, its new images, and each test with another result than the one before, newest first. manade keeps it for 30 days.",
			Params: params, Query: reflect.TypeFor[wire.HostEventsQuery](), Response: reflect.TypeFor[wire.Rows[wire.HostEvent]](), Codes: unknown, Owners: owners,
		},
		{
			Name: "hosts.tests", Method: http.MethodGet, Path: "/hosts/{name}/tests", Access: scoped(access.RightView), List: true, Changes: []string{store.ListHostTests, listHosts},
			Summary: "List a machine's tests", Description: "Answers the tests of what a machine's jobs can reach, newest first, and why one did not pass. hosts.tests.get has the checks of one. manade keeps them for 30 days.",
			Params: params, Query: reflect.TypeFor[wire.HostTestsQuery](), Response: reflect.TypeFor[httpwire.List[wire.HostTest]](), Codes: unknown, Owners: owners,
		},
		{
			Name: "hosts.tests.get", Method: http.MethodGet, Path: "/hosts/{name}/tests/{id}", Access: scoped(access.RightView), Changes: []string{store.ListHostTests, listHosts},
			Summary: "Read a test of a machine", Description: "Answers one test with its checks: what a job tried to reach, and what came of it.",
			Params: reflect.TypeFor[wire.HostTestParams](), Response: reflect.TypeFor[wire.HostTestView](), Codes: []errcode.Code{codes.HostUnknown, codes.HostTestUnknown}, Owners: owners,
		},
	}, []httpwire.Binding{
		bind(o, "hosts.events", func(ctx context.Context, c httpwire.Call[wire.HostParams, wire.HostEventsQuery, httpwire.None, httpwire.None]) (out wire.Rows[wire.HostEvent], err error) {
			if err := knownHost(ctx, o, c.Params.Name); err != nil {
				return out, err
			}
			return listed(c, "hosts.events:"+string(c.Params.Name), (*store.HostEvent).Place, hostEvent, func(from *store.Place, backward bool) (store.Listed[store.HostEvent], error) {
				return o.Store.HostEvents(ctx, string(c.Params.Name), texts(c.Query.Kind), from, backward, c.Limit+1, c.Query.Counts)
			})
		}),
		bind(o, "hosts.tests", func(ctx context.Context, c httpwire.Call[wire.HostParams, wire.HostTestsQuery, httpwire.None, httpwire.None]) (httpwire.List[wire.HostTest], error) {
			if err := knownHost(ctx, o, c.Params.Name); err != nil {
				return httpwire.List[wire.HostTest]{}, err
			}
			page, err := listed(c, "hosts.tests:"+string(c.Params.Name), (*store.Probe).Place, hostTest, func(from *store.Place, backward bool) (store.Listed[store.Probe], error) {
				return o.Store.Probes(ctx, string(c.Params.Name), from, backward, c.Limit+1)
			})
			return page.List, err
		}),
		bind(o, "hosts.tests.get", func(ctx context.Context, c httpwire.Call[wire.HostTestParams, httpwire.None, httpwire.None, httpwire.None]) (wire.HostTestView, error) {
			if err := knownHost(ctx, o, c.Params.Name); err != nil {
				return wire.HostTestView{}, err
			}
			p, found, err := o.Store.Probe(ctx, string(c.Params.Name), int64(c.Params.ID))
			if err == nil && !found {
				err = &httpwire.Error{Code: codes.HostTestUnknown, Message: "the machine has no test of this number"}
			}
			if err != nil {
				return wire.HostTestView{}, err
			}
			return wire.HostTestView{HostTest: hostTest(&p), Made: checksOf(&p)}, nil
		}),
	}
}

func knownHost(ctx context.Context, o *Options, name wire.HostName) error {
	set, err := o.Store.Settings(ctx)
	if err != nil {
		return err
	}
	if _, ok := set.Settings.Hosts[string(name)]; !ok {
		return missing(hostEntry(string(name)))
	}
	return nil
}

func hostEvent(e *store.HostEvent) wire.HostEvent {
	v := wire.HostEvent{
		ID: wire.RunID(e.ID), At: e.At, Kind: wire.HostEventKind(e.Kind), Is: wire.HostCondition(e.State), Detail: e.Detail,
		Profile: e.Profile, Image: e.Image, Digest: e.Digest, Times: config.Amount(e.Count), //nolint:gosec // G115: a count of starts
	}
	if e.Kind == store.HostEventProof {
		v.Passed = new(e.Outcome == store.ProofPassed)
	}
	return v
}

func hostTest(p *store.Probe) wire.HostTest {
	return wire.HostTest{ID: wire.RunID(p.ID), EndedAt: p.At, Passed: p.Failure == "", Reason: p.Code, Said: p.Failure, Checks: count(p.Made + p.Dropped)}
}

func checksOf(p *store.Probe) []wire.HostTestCheck {
	out := make([]wire.HostTestCheck, len(p.Checks))
	for i := range p.Checks {
		c := &p.Checks[i]
		out[i] = wire.HostTestCheck{
			Name: c.Name, Target: c.Target, Leg: c.Leg, Reason: c.Reason,
			Outcome: c.Outcome, Duration: config.Amount(max(c.DurationMS, 0)), Passed: c.Pass, Required: c.Required,
		}
	}
	return out
}
